package mefake_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/melhorenvio"
	"github.com/bergsantana/encomendo/backend/internal/adapter/melhorenvio/mefake"
	appshipping "github.com/bergsantana/encomendo/backend/internal/app/shipping"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
)

const (
	secret   = "fake-secret"
	redirect = "http://admin.localhost:5173/api/v1/shipping/melhor-envio/callback"
)

var (
	bg  = context.Background()
	now = time.Date(2026, 12, 4, 18, 30, 0, 0, time.UTC)
)

type env struct {
	fake   *mefake.Server
	srv    *httptest.Server
	client *melhorenvio.Client
}

func newEnv(t *testing.T, mod ...func(*mefake.Options)) env {
	t.Helper()
	opts := mefake.Options{ClientID: "cid", ClientSecret: secret, Now: func() time.Time { return now }}
	for _, m := range mod {
		m(&opts)
	}
	fake := mefake.New(opts)
	srv := httptest.NewServer(fake.Handler())
	t.Cleanup(srv.Close)
	client, err := melhorenvio.New(melhorenvio.Options{
		BaseURL: srv.URL, ClientID: "cid", ClientSecret: melhorenvio.StaticSecret(secret), RedirectURL: redirect,
		Contact: "dev@encomendo.test", RetryDelay: func() time.Duration { return 0 },
	})
	if err != nil {
		t.Fatal(err)
	}
	return env{fake, srv, client}
}

// connect exchanges a fresh code, as an owner who approved the app.
func (e env) connect(t *testing.T) appshipping.Tokens {
	t.Helper()
	tokens, err := e.client.Exchange(bg, e.fake.IssueCode())
	if err != nil {
		t.Fatal(err)
	}
	return tokens
}

func money(t *testing.T, cents int64) shared.Money {
	t.Helper()
	m, err := shared.NewMoney(cents, "BRL")
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func calc(t *testing.T, to string, grams, qty int) appshipping.CalcInput {
	t.Helper()
	p, err := shipping.RestorePackage(grams, 10, 20, 30)
	if err != nil {
		t.Fatal(err)
	}
	return appshipping.CalcInput{From: "01310100", To: to, Parcels: []shipping.Parcel{{Ref: "item:1", Name: "Peça", Package: &p, Quantity: qty, Value: money(t, 5000)}}}
}

func prices(t *testing.T, e env, access appshipping.Secret, in appshipping.CalcInput) map[string]int64 {
	t.Helper()
	opts, err := e.client.Calculate(bg, access, in)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]int64{}
	for _, o := range opts {
		out[o.ServiceName] = o.Price.Cents()
	}
	return out
}

func TestAuthorize_ApprovesAtOnceAndSendsTheBrowserBack(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	noFollow := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	// get returns the status and the Location of the authorize page.
	get := func(q url.Values) (int, *url.URL) {
		resp, err := noFollow.Get(e.srv.URL + "/oauth/authorize?" + q.Encode())
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = resp.Body.Close() }()
		loc, _ := resp.Location() // absent unless it redirects
		return resp.StatusCode, loc
	}
	status, loc := get(url.Values{"client_id": {"cid"}, "redirect_uri": {redirect}, "state": {"st-1"}, "response_type": {"code"}})
	if status != http.StatusFound || loc == nil {
		t.Fatalf("authorize = %d, %v", status, loc)
	}
	if loc.Query().Get("state") != "st-1" || loc.Query().Get("code") == "" || loc.Host != "admin.localhost:5173" {
		t.Errorf("redirect = %s", loc)
	}
	if _, err := e.client.Exchange(bg, loc.Query().Get("code")); err != nil {
		t.Errorf("the code the page gave does not exchange: %v", err)
	}
	_, loc = get(url.Values{"client_id": {"cid"}, "redirect_uri": {redirect}, "state": {"st-2"}, "deny": {"1"}})
	if loc == nil || loc.Query().Get("error") != "access_denied" || loc.Query().Get("code") != "" || loc.Query().Get("state") != "st-2" {
		t.Errorf("denied redirect = %v", loc)
	}
	if status, _ := get(url.Values{"client_id": {"other"}, "redirect_uri": {redirect}}); status != http.StatusUnauthorized {
		t.Errorf("an unknown client = %d, want 401", status)
	}
	if status, _ := get(url.Values{"client_id": {"cid"}, "redirect_uri": {"javascript:alert(1)"}}); status != http.StatusBadRequest {
		t.Errorf("a bad redirect_uri = %d, want 400", status)
	}
}

func TestToken_ACodeServesOnceAndARefreshRotatesBothTokens(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	code := e.fake.IssueCode()
	first, err := e.client.Exchange(bg, code)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.client.Exchange(bg, code); !errors.Is(err, appshipping.ErrProviderRefused) {
		t.Errorf("a code used twice error = %v, want ErrProviderRefused", err)
	}
	second, err := e.client.Refresh(bg, first.Refresh)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.client.Refresh(bg, first.Refresh); !errors.Is(err, appshipping.ErrProviderRefused) {
		t.Errorf("an old refresh token error = %v, want ErrProviderRefused", err)
	}
	if _, err := e.client.Balance(bg, first.Access); !errors.Is(err, appshipping.ErrProviderUnauthorized) {
		t.Errorf("the old access token error = %v, want ErrProviderUnauthorized", err)
	}
	if _, err := e.client.Balance(bg, second.Access); err != nil {
		t.Errorf("the new access token: %v", err)
	}
}

func TestToken_RefusesAnotherApp(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	other, err := melhorenvio.New(melhorenvio.Options{
		BaseURL: e.srv.URL, ClientID: "cid", ClientSecret: melhorenvio.StaticSecret("not-the-secret"), RedirectURL: redirect,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := other.Exchange(bg, e.fake.IssueCode()); !errors.Is(err, appshipping.ErrProviderUnauthorized) {
		t.Errorf("Exchange with the wrong secret error = %v, want ErrProviderUnauthorized", err)
	}
}

func TestCalculate_IsDeterministicAndFollowsRegionAndWeight(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	access := e.connect(t).Access
	near := prices(t, e, access, calc(t, "01001000", 800, 1))
	if again := prices(t, e, access, calc(t, "01001000", 800, 1)); again["PAC"] != near["PAC"] || near["PAC"] != 1500 {
		t.Errorf("PAC in the same region = %d then %d, want 1500 both times", near["PAC"], again["PAC"])
	}
	far := prices(t, e, access, calc(t, "80010000", 800, 1))
	heavy := prices(t, e, access, calc(t, "01001000", 800, 4))
	for _, service := range []string{"PAC", "SEDEX", ".Package"} {
		if far[service] <= near[service] || heavy[service] <= near[service] {
			t.Errorf("%s: near %d, far %d, heavy %d; want both above near", service, near[service], far[service], heavy[service])
		}
	}
	if len(near) != 3 {
		t.Errorf("services = %v, want Correios PAC and SEDEX and Jadlog", near)
	}
}

func TestCalculate_ReturnsErrorEntriesTheAdapterDrops(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	access := e.connect(t).Access
	if p := prices(t, e, access, calc(t, "99010000", 800, 1)); len(p) != 2 || p[".Package"] != 0 {
		t.Errorf("a CEP Jadlog does not serve: %v, want PAC and SEDEX only", p)
	}
	if p := prices(t, e, access, calc(t, "01001000", 20000, 2)); len(p) != 1 || p[".Package"] == 0 {
		t.Errorf("40 kg: %v, want Jadlog only (Correios stops at 30 kg)", p)
	}
	one := calc(t, "01001000", 800, 1)
	one.ServiceID = "2"
	if p := prices(t, e, access, one); len(p) != 1 || p["SEDEX"] == 0 {
		t.Errorf("services=2: %v, want SEDEX only", p)
	}
}

// Melhor Envio answers one service asked with that option alone, an object;
// the fake must too, or the label path is never tried against that shape.
func TestCalculate_AnswersOneServiceAsAnObject(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	access := e.connect(t).Access
	post := func(services string) string {
		body := `{"from":{"postal_code":"01310100"},"to":{"postal_code":"01001000"},"services":"` + services +
			`","products":[{"id":"item:1","width":20,"height":10,"length":30,"weight":0.8,"insurance_value":50,"quantity":1}]}`
		req, err := http.NewRequest(http.MethodPost, e.srv.URL+"/api/v2/me/shipment/calculate", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+access.Reveal())
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = resp.Body.Close() }()
		raw, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(string(raw))
	}
	if got := post("2"); !strings.HasPrefix(got, "{") {
		t.Errorf("services=2 answered %.40s…, want one object", got)
	}
	if got := post("1,2"); !strings.HasPrefix(got, "[") {
		t.Errorf("services=1,2 answered %.40s…, want a list", got)
	}
}

func TestCart_JadlogAsksForTheRecipientCPF(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	access := e.connect(t).Access
	in := cartIn(t, "3", "")
	_, err := e.client.AddToCart(bg, access, in)
	var refused *appshipping.RefusedError
	if !errors.As(err, &refused) || !strings.Contains(strings.Join(refused.Reasons, " "), "CPF do destinatário") {
		t.Fatalf("Jadlog without a CPF error = %v, want a refusal naming the CPF", err)
	}
	in = cartIn(t, "3", "529.982.247-25")
	if _, err := e.client.AddToCart(bg, access, in); err != nil {
		t.Errorf("Jadlog with a CPF: %v", err)
	}
}

func cartIn(t *testing.T, service, cpf string) appshipping.CartInput {
	t.Helper()
	origin, err := shipping.NewOrigin(shipping.OriginInput{
		Name: "Loja", Document: "529.982.247-25", Phone: "11987654321", Email: "l@exemplo.com.br", PostalCode: "01310100",
		Street: "Av. Paulista", Number: "1", District: "Bela Vista", City: "São Paulo", State: "SP",
	})
	if err != nil {
		t.Fatal(err)
	}
	var doc shipping.Document
	if cpf != "" {
		if doc, err = shipping.ParseRecipientDocument(cpf); err != nil {
			t.Fatal(err)
		}
	}
	in := calc(t, "20040020", 800, 1)
	return appshipping.CartInput{
		ServiceID: service, From: origin, Tag: "tag-" + service,
		To: shipping.Recipient{Name: "Ana", Phone: "21987654321", Email: "a@exemplo.com.br", Document: doc,
			Address: shipping.Address{PostalCode: "20040020", Street: "Rua A", Number: "2", District: "Centro", City: "Rio", State: "RJ"}},
		Plan: shipping.LabelPlan{Volume: 1, Parcels: in.Parcels, Volumes: []shipping.Volume{{Package: *in.Parcels[0].Package}}},
	}
}

func TestAccounts_AreIsolated(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	a, b := e.connect(t).Access, e.connect(t).Access
	item, err := e.client.AddToCart(bg, a, cartIn(t, "1", ""))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.client.OrderStatus(bg, b, item.ID); !errors.Is(err, appshipping.ErrProviderNotFound) {
		t.Errorf("another account reads the label: %v", err)
	}
	if _, ok, err := e.client.FindInCart(bg, b, "tag-1"); ok || err != nil {
		t.Errorf("another account finds the label in its cart: %v, %v", ok, err)
	}
	accA, _ := e.client.Account(bg, a)
	accB, _ := e.client.Account(bg, b)
	if accA.Email == accB.Email {
		t.Error("two accounts share an email")
	}
}

func TestDevBalance_MakesTheNextCheckoutFailForWantOfBalance(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	access := e.connect(t).Access
	item, err := e.client.AddToCart(bg, access, cartIn(t, "1", ""))
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.Post(e.srv.URL+"/dev/balance?cents=0", "", nil)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("POST /dev/balance = %v, %v", resp, err)
	}
	_ = resp.Body.Close()
	if err := e.client.Checkout(bg, access, []string{item.ID}); !errors.Is(err, appshipping.ErrInsufficientBalance) {
		t.Errorf("Checkout error = %v, want ErrInsufficientBalance", err)
	}
	if bal, _ := e.client.Balance(bg, access); bal.Cents() != 0 {
		t.Errorf("balance = %d, want 0", bal.Cents())
	}
	bad, _ := http.Post(e.srv.URL+"/dev/balance?cents=-1", "", nil)
	if bad.StatusCode != http.StatusBadRequest {
		t.Errorf("a negative balance = %d, want 400", bad.StatusCode)
	}
	_ = bad.Body.Close()
}

func TestEvent_PostsASignedWebhookTheAdapterAccepts(t *testing.T) {
	t.Parallel()
	var (
		mu       sync.Mutex
		gotBody  []byte
		gotSig   string
		gotAgent string
	)
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		gotBody, gotSig, gotAgent = b, r.Header.Get(melhorenvio.SignatureHeader), r.UserAgent()
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(api.Close)
	e := newEnv(t, func(o *mefake.Options) { o.WebhookURL = api.URL })
	access := e.connect(t).Access
	item, err := e.client.AddToCart(bg, access, cartIn(t, "1", ""))
	if err != nil {
		t.Fatal(err)
	}
	if err := e.client.Checkout(bg, access, []string{item.ID}); err != nil {
		t.Fatal(err)
	}
	if err := e.client.Generate(bg, access, []string{item.ID}); err != nil {
		t.Fatal(err)
	}
	delivered, err := e.fake.Event(bg, item.ID, "posted", "AB123456789BR", true)
	if err != nil || !delivered {
		t.Fatalf("Event = %v, %v", delivered, err)
	}
	mu.Lock()
	body, sig, agent := gotBody, gotSig, gotAgent
	mu.Unlock()
	if !melhorenvio.VerifySignature(melhorenvio.StaticSecret(secret), body, sig) {
		t.Fatalf("the webhook's signature does not verify: %q over %s", sig, body)
	}
	if melhorenvio.VerifySignature(melhorenvio.StaticSecret("other"), body, sig) {
		t.Error("the webhook verifies under another secret")
	}
	if agent == "" {
		t.Error("the webhook has no User-Agent")
	}
	ev, err := melhorenvio.ParseWebhook(body)
	if err != nil || ev.ProviderOrderID != item.ID || ev.Event.Kind != shipping.EventPosted || ev.Event.Code != "AB123456789BR" || !ev.Event.At.Equal(now) {
		t.Errorf("event = %+v, %v; want posted %s at %v", ev, err, item.ID, now)
	}
	if po, err := e.client.OrderStatus(bg, access, item.ID); err != nil || po.Status != "posted" || po.Tracking != "AB123456789BR" {
		t.Errorf("the label after the event = %+v, %v", po, err)
	}
	if n := len(e.fake.Deliveries()); n != 1 {
		t.Errorf("deliveries = %d, want 1", n)
	}
}

func TestEvent_WithoutApplyLeavesTheLabelWhereItWas(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	access := e.connect(t).Access
	item, err := e.client.AddToCart(bg, access, cartIn(t, "1", ""))
	if err != nil {
		t.Fatal(err)
	}
	delivered, err := e.fake.Event(bg, item.ID, "delivered", "", false)
	if err != nil || delivered {
		t.Errorf("Event with no webhook URL = %v, %v; want recorded, not delivered", delivered, err)
	}
	if po, _ := e.client.OrderStatus(bg, access, item.ID); po.Status != "pending" {
		t.Errorf("a forged event moved the label to %q", po.Status)
	}
	if d := e.fake.Deliveries(); len(d) != 1 || !melhorenvio.VerifySignature(melhorenvio.StaticSecret(secret), d[0].Body, d[0].Signature) {
		t.Errorf("deliveries = %+v, want one signed event", d)
	}
	if _, err := e.fake.Event(bg, "no-such", "posted", "", true); !errors.Is(err, mefake.ErrNoSuchOrder) {
		t.Errorf("Event on an unknown label error = %v", err)
	}
	if _, err := e.fake.Event(bg, item.ID, "exploded", "", true); err == nil {
		t.Error("an unknown event kind was accepted")
	}
}

func TestDevEndpoints_PlayEventsAndRevokeOverHTTP(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	tokens := e.connect(t)
	item, err := e.client.AddToCart(bg, tokens.Access, cartIn(t, "1", ""))
	if err != nil {
		t.Fatal(err)
	}
	post := func(path string) int {
		resp, err := http.Post(e.srv.URL+path, "", nil)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = resp.Body.Close() }()
		return resp.StatusCode
	}
	if status := post("/dev/orders/" + item.ID + "/event?event=cancelled"); status != http.StatusOK {
		t.Errorf("event = %d", status)
	}
	if status := post("/dev/orders/nope/event?event=posted"); status != http.StatusNotFound {
		t.Errorf("event on an unknown label = %d, want 404", status)
	}
	if status := post("/dev/orders/" + item.ID + "/event?event=bogus"); status != http.StatusBadRequest {
		t.Errorf("a bogus event = %d, want 400", status)
	}
	page, err := http.Get(e.srv.URL + "/dev")
	if err != nil {
		t.Fatal(err)
	}
	html, _ := io.ReadAll(page.Body)
	_ = page.Body.Close()
	if page.StatusCode != 200 || !strings.Contains(string(html), item.ID) || !strings.Contains(string(html), "canceled") {
		t.Errorf("/dev = %d %s", page.StatusCode, html)
	}
	acc, _ := e.client.Account(bg, tokens.Access)
	id := accountID(t, string(html), acc.Email)
	if status := post("/dev/accounts/" + id + "/revoke"); status != http.StatusOK {
		t.Fatalf("revoke = %d", status)
	}
	if _, err := e.client.Account(bg, tokens.Access); !errors.Is(err, appshipping.ErrProviderUnauthorized) {
		t.Errorf("Account after revoke error = %v, want ErrProviderUnauthorized", err)
	}
	if status := post("/dev/accounts/nope/revoke"); status != http.StatusNotFound {
		t.Errorf("revoke of an unknown account = %d, want 404", status)
	}
}

// accountID finds the account id the /dev page prints next to the email.
func accountID(t *testing.T, html, email string) string {
	t.Helper()
	_, rest, ok := strings.Cut(html, email)
	if !ok {
		t.Fatalf("the page does not list %s", email)
	}
	_, rest, _ = strings.Cut(rest, "<code>")
	id, _, _ := strings.Cut(rest, "</code>")
	return id
}

func TestPrintAddress_ServesAPDF(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	access := e.connect(t).Access
	item, err := e.client.AddToCart(bg, access, cartIn(t, "1", ""))
	if err != nil {
		t.Fatal(err)
	}
	if err := e.client.Checkout(bg, access, []string{item.ID}); err != nil {
		t.Fatal(err)
	}
	if err := e.client.Generate(bg, access, []string{item.ID}); err != nil {
		t.Fatal(err)
	}
	address, err := e.client.Print(bg, access, []string{item.ID})
	if err != nil || !strings.HasPrefix(address, e.srv.URL+"/labels/") {
		t.Fatalf("Print = %q, %v", address, err)
	}
	resp, err := http.Get(address)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.Header.Get("Content-Type") != "application/pdf" || !strings.HasPrefix(string(b), "%PDF-") || !strings.HasSuffix(strings.TrimSpace(string(b)), "%%EOF") {
		t.Errorf("label = %s %q", resp.Header.Get("Content-Type"), b)
	}
}
