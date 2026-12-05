package asaasfake_test

import (
	"context"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/asaas"
	"github.com/bergsantana/encomendo/backend/internal/adapter/asaas/asaasfake"
	"github.com/bergsantana/encomendo/backend/internal/app/charge"
)

const parentKey = "parent-key"

var now = time.Date(2026, 12, 2, 12, 0, 0, 0, time.FixedZone("BRT", -3*3600))

type env struct {
	fake   *asaasfake.Server
	srv    *httptest.Server
	client *asaas.Client
	mu     sync.Mutex
	hooks  []hook
}

type hook struct {
	URL, Token string
	Body       []byte
}

func newEnv(t *testing.T, opts asaasfake.Options) *env {
	t.Helper()
	e := &env{}
	opts.ParentKey, opts.Now = parentKey, func() time.Time { return now }
	opts.Deliver = func(_ context.Context, url, token string, body []byte) error {
		e.mu.Lock()
		defer e.mu.Unlock()
		e.hooks = append(e.hooks, hook{url, token, body})
		return nil
	}
	e.fake = asaasfake.New(opts)
	e.srv = httptest.NewServer(e.fake.Handler())
	t.Cleanup(e.srv.Close)
	var err error
	e.client, err = asaas.New(asaas.Config{
		BaseURL: e.srv.URL + "/v3", ParentKey: charge.NewSecret(parentKey), Now: func() time.Time { return now },
		RetryDelay: func(int) time.Duration { return 0 },
	})
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func (e *env) events(t *testing.T) []string {
	t.Helper()
	e.mu.Lock()
	defer e.mu.Unlock()
	var out []string
	for _, h := range e.hooks {
		ev, err := asaas.ParseWebhook(h.Body)
		if err != nil {
			t.Fatalf("the fake sent a body the parser rejects: %v\n%s", err, h.Body)
		}
		out = append(out, ev.Type)
	}
	return out
}

func account(t *testing.T, e *env) (charge.CreatedAccount, string) {
	t.Helper()
	acc, err := e.client.CreateAccount(t.Context(), charge.AccountInput{
		Name: "Moto Peças", Email: "a@b.com", CPFCNPJ: charge.NewSecret("52998224725"), MobilePhone: "11999999999", IncomeCents: 100000,
		Street: "Rua A", Number: "1", District: "Centro", PostalCode: "89223005", Site: "https://motopecas.encomendo.com.br",
		WebhookURL: "https://api.example.com/hook/ref", WebhookToken: charge.NewSecret("token-0123456789-0123456789-0123456789"), WebhookEmail: "ops@example.com",
	})
	if err != nil {
		t.Fatal(err)
	}
	cus, err := e.client.CreateCustomer(t.Context(), acc.APIKey, charge.CustomerInput{Name: "Marcelo", CPFCNPJ: charge.NewSecret("24971563792")})
	if err != nil {
		t.Fatal(err)
	}
	return acc, cus
}

func input(cus string, m charge.Method, cents int64, n int, success string) charge.PaymentInput {
	return charge.PaymentInput{
		CustomerID: cus, Method: m, AmountCents: cents, Installments: n, ExternalReference: "order:1", SuccessURL: success,
		Split: charge.Split{WalletID: "11111111-1111-4111-8111-111111111111", FeeCents: cents / 100},
	}
}

func TestFake_KeyAtTheRootAndOptionalEndpoints(t *testing.T) {
	t.Parallel()
	e := newEnv(t, asaasfake.Options{KeyAtRoot: true, NoFees: true, NoAnticipation: true})
	acc, _ := account(t, e)
	if acc.APIKey.IsZero() {
		t.Fatal("the adapter found no key at the root")
	}
	if _, err := e.client.AccountFees(t.Context(), acc.APIKey); !errors.Is(err, charge.ErrUnsupported) {
		t.Errorf("fees = %v, want unsupported", err)
	}
	if _, err := e.client.Anticipation(t.Context(), acc.APIKey); !errors.Is(err, charge.ErrUnsupported) {
		t.Errorf("anticipation = %v, want unsupported", err)
	}
}

// The anticipation rates of GET /myAccount/fees are the fake's to set, or
// to leave out, so the server's table prices (ADR 0048 choice F).
func TestFake_AnticipationFees(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		opts     asaasfake.Options
		one, ins int
	}{
		"the default":      {asaasfake.Options{}, 249, 200},
		"set":              {asaasfake.Options{AnticipationFees: &asaasfake.AnticipationFees{OneBP: 180, InstallmentBP: 451}}, 180, 451},
		"left out":         {asaasfake.Options{NoAnticipationFees: true}, 0, 0},
		"left out, if set": {asaasfake.Options{NoAnticipationFees: true, AnticipationFees: &asaasfake.AnticipationFees{OneBP: 1}}, 0, 0},
	} {
		e := newEnv(t, c.opts)
		acc, _ := account(t, e)
		fees, err := e.client.AccountFees(t.Context(), acc.APIKey)
		if err != nil || fees.AnticipationOneBP != c.one || fees.AnticipationInstallmentBP != c.ins || fees.CardOneBP != 299 {
			t.Errorf("%s: fees = %+v, %v; want anticipation %d and %d", name, fees, err, c.one, c.ins)
		}
	}
}

func TestFake_AuthenticatesEveryKeyApart(t *testing.T) {
	t.Parallel()
	e := newEnv(t, asaasfake.Options{})
	a, cusA := account(t, e)
	b, err := e.client.CreateAccount(t.Context(), charge.AccountInput{
		Name: "Outra", Email: "outra@b.com", CPFCNPJ: charge.NewSecret("11144477735"), MobilePhone: "11999999999",
		Street: "Rua B", PostalCode: "89223005", WebhookURL: "https://x", WebhookToken: charge.NewSecret("t"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if a.APIKey.Reveal() == b.APIKey.Reveal() || a.WalletID == b.WalletID {
		t.Fatal("two accounts share a key or a wallet")
	}
	p, err := e.client.CreatePayment(t.Context(), a.APIKey, input(cusA, charge.MethodPix, 10000, 1, ""))
	if err != nil {
		t.Fatal(err)
	}
	// Account B cannot read A's payment (404, as Asaas answers) nor use A's customer.
	if _, err := e.client.GetPayment(t.Context(), b.APIKey, p.ID); !errors.Is(err, charge.ErrNotFound) {
		t.Errorf("another account's payment = %v, want ErrNotFound", err)
	}
	if _, err := e.client.CreatePayment(t.Context(), b.APIKey, input(cusA, charge.MethodPix, 10000, 1, "")); !errors.Is(err, charge.ErrProviderRefused) {
		t.Errorf("another account's customer = %v, want a refusal", err)
	}
	// A wrong key, the parent key on an account route, and a disabled key.
	if _, err := e.client.AccountStatus(t.Context(), charge.NewSecret("nope")); !errors.Is(err, charge.ErrProviderUnauthorized) {
		t.Errorf("wrong key = %v", err)
	}
	if _, err := e.client.AccountStatus(t.Context(), charge.NewSecret(parentKey)); !errors.Is(err, charge.ErrProviderUnauthorized) {
		t.Errorf("parent key on an account route = %v", err)
	}
	if err := e.fake.DisableKey(a.ProviderAccountID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.client.AccountStatus(t.Context(), a.APIKey); !errors.Is(err, charge.ErrProviderUnauthorized) {
		t.Errorf("disabled key = %v", err)
	}
	if _, err := e.client.CreateAccount(t.Context(), charge.AccountInput{}); err == nil {
		t.Error("an empty account was accepted")
	}
}

func TestFake_RefusesWhatAsaasRefuses(t *testing.T) {
	t.Parallel()
	e := newEnv(t, asaasfake.Options{})
	acc, cus := account(t, e)
	ok := input(cus, charge.MethodCard, 10000, 1, "https://motopecas.encomendo.com.br/minhas-encomendas/P-1")
	for name, mutate := range map[string]func(*charge.PaymentInput){
		"an unknown customer":      func(p *charge.PaymentInput) { p.CustomerID = "cus_nobody" },
		"below the minimum":        func(p *charge.PaymentInput) { p.AmountCents = 499; p.Split.FeeCents = 0 },
		"a fee above the value":    func(p *charge.PaymentInput) { p.Split.FeeCents = 20000 },
		"the account's own wallet": func(p *charge.PaymentInput) { p.Split.WalletID = acc.WalletID },
		"too many installments":    func(p *charge.PaymentInput) { p.Installments = 22 },
	} {
		in := ok
		mutate(&in)
		if _, err := e.client.CreatePayment(t.Context(), acc.APIKey, in); !errors.Is(err, charge.ErrProviderRefused) {
			t.Errorf("%s: error = %v, want a refusal", name, err)
		}
	}
	// Exactly the minimum is fine.
	in := ok
	in.AmountCents, in.Split.FeeCents = 500, 5
	if _, err := e.client.CreatePayment(t.Context(), acc.APIKey, in); err != nil {
		t.Errorf("R$ 5,00: %v", err)
	}
}

func TestFake_SuccessURLMustBeOnTheAccountSite(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name        string
		ignore      bool
		successURL  string
		wantDropped bool
	}{
		{"same host", false, "https://motopecas.encomendo.com.br/minhas-encomendas/P-1", false},
		{"another host: Asaas refuses, the adapter drops the return", false, "https://evil.example.com/x", true},
		{"another host, check off", true, "https://evil.example.com/x", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			e := newEnv(t, asaasfake.Options{IgnoreSuccessURL: tt.ignore})
			acc, cus := account(t, e)
			p, err := e.client.CreatePayment(t.Context(), acc.APIKey, input(cus, charge.MethodCard, 10000, 1, tt.successURL))
			if err != nil || p.ReturnDropped != tt.wantDropped {
				t.Errorf("payment = %+v, %v; want ReturnDropped = %v", p, err, tt.wantDropped)
			}
		})
	}
}

func TestFake_SendsWebhooksOnEveryChange(t *testing.T) {
	t.Parallel()
	e := newEnv(t, asaasfake.Options{})
	acc, cus := account(t, e)
	if err := e.fake.Approve(acc.ProviderAccountID); err != nil {
		t.Fatal(err)
	}
	pix, err := e.client.CreatePayment(t.Context(), acc.APIKey, input(cus, charge.MethodPix, 10000, 1, ""))
	if err != nil {
		t.Fatal(err)
	}
	card, err := e.client.CreatePayment(t.Context(), acc.APIKey, input(cus, charge.MethodCard, 12000, 3, ""))
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{pix.ID, card.ID} {
		if err := e.fake.Pay(id); err != nil {
			t.Fatal(err)
		}
	}
	if err := e.fake.Settle(card.ID); err != nil {
		t.Fatal(err)
	}
	if err := e.fake.Settle(pix.ID); err == nil {
		t.Error("Settle accepted a Pix, which is received at once and never only confirmed")
	}
	if err := e.fake.Refund(pix.ID, 0, nil); err != nil {
		t.Fatal(err)
	}
	if err := e.fake.Chargeback(card.ID); err != nil {
		t.Fatal(err)
	}
	got := strings.Join(e.events(t), " ")
	// Account approved; one PAYMENT_CREATED is not subscribed (the adapter asks for HandledEvents only).
	want := "ACCOUNT_STATUS_GENERAL_APPROVAL_APPROVED PAYMENT_RECEIVED PAYMENT_CONFIRMED PAYMENT_CONFIRMED PAYMENT_CONFIRMED PAYMENT_RECEIVED PAYMENT_REFUNDED PAYMENT_CHARGEBACK_REQUESTED"
	if got != want {
		t.Errorf("events:\n got %s\nwant %s", got, want)
	}
	for _, h := range e.hooks {
		if h.URL != "https://api.example.com/hook/ref" || h.Token != "token-0123456789-0123456789-0123456789" {
			t.Errorf("delivered to %s with token %q", h.URL, h.Token)
		}
		ev, _ := asaas.ParseWebhook(h.Body)
		if ev.AccountID != acc.ProviderAccountID || !strings.Contains(ev.ID, "&") {
			t.Errorf("event = %+v, want this account and an id with '&'", ev)
		}
	}
	if len(e.fake.Deliveries()) != len(e.hooks) {
		t.Errorf("Deliveries() has %d, delivered %d", len(e.fake.Deliveries()), len(e.hooks))
	}
}

func TestFake_PayingAnInstallmentPaysEveryPayment(t *testing.T) {
	t.Parallel()
	e := newEnv(t, asaasfake.Options{})
	acc, cus := account(t, e)
	first, _ := e.client.CreatePayment(t.Context(), acc.APIKey, input(cus, charge.MethodCard, 10000, 3, ""))
	if err := e.fake.Pay(first.ID); err != nil {
		t.Fatal(err)
	}
	if err := e.fake.Pay(first.ID); err == nil {
		t.Error("a paid payment was paid twice")
	}
	paid := 0
	for _, p := range e.fake.Payments() {
		if p.Status == "CONFIRMED" {
			paid++
		}
	}
	if paid != 3 {
		t.Errorf("%d of 3 payments are confirmed", paid)
	}
}

func TestFake_DevPages(t *testing.T) {
	t.Parallel()
	e := newEnv(t, asaasfake.Options{})
	acc, cus := account(t, e)
	p, err := e.client.CreatePayment(t.Context(), acc.APIKey, input(cus, charge.MethodCard, 10000, 1, "https://motopecas.encomendo.com.br/minhas-encomendas/P-1"))
	if err != nil {
		t.Fatal(err)
	}

	page := get(t, e.srv.URL+"/dev")
	for _, want := range []string{"FAKE ASAAS — desenvolvimento", "Moto Peças", p.ID, "Pagar", "Devolver tudo", "Contestar", "APPROVED"} {
		if !strings.Contains(page, want) {
			t.Errorf("/dev lacks %q", want)
		}
	}
	// "/" leads to it.
	noRedirect := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	if r := send(t, noRedirect, http.MethodGet, e.srv.URL+"/", nil); r.Location != "/dev" {
		t.Errorf("GET / redirects to %q, want /dev", r.Location)
	}

	// Approve from the page.
	postForm(t, noRedirect, e.srv.URL+"/dev/accounts/"+acc.ProviderAccountID+"/status", url.Values{"status": {"APPROVED"}})
	if st, _ := e.client.AccountStatus(t.Context(), acc.APIKey); st.State != charge.AccountApproved {
		t.Errorf("after the page's approve: %+v", st)
	}

	// The invoice page: the card button pays and returns to the store.
	if inv := get(t, p.InvoiceURL); !strings.Contains(inv, "Pagar com cartão (fake)") || !strings.Contains(inv, "FAKE ASAAS") {
		t.Errorf("invoice page = %s", inv)
	}
	resp := postForm(t, noRedirect, p.InvoiceURL+"/pay", nil)
	if resp.Status != http.StatusSeeOther || resp.Location != "https://motopecas.encomendo.com.br/minhas-encomendas/P-1" {
		t.Errorf("paying the invoice: %d to %q, want a redirect to the store", resp.Status, resp.Location)
	}
	if got, _ := e.client.GetPayment(t.Context(), acc.APIKey, p.ID); got.Status != charge.StatusConfirmed {
		t.Errorf("after the invoice page: %+v", got)
	}

	// Refund half and chargeback from the page.
	postForm(t, noRedirect, e.srv.URL+"/dev/payments/"+p.ID+"/refund-half", nil)
	if got, _ := e.client.GetPayment(t.Context(), acc.APIKey, p.ID); got.RefundedCents() != 5000 || got.Refunds[0].Splits[0].AmountCents != 50 {
		t.Errorf("after refund-half: refunded %d, %+v", got.RefundedCents(), got.Refunds)
	}
	postForm(t, noRedirect, e.srv.URL+"/dev/payments/"+p.ID+"/chargeback", nil)
	if got, _ := e.client.GetPayment(t.Context(), acc.APIKey, p.ID); got.Status != charge.StatusChargebackRequested || got.Chargeback != "REQUESTED" {
		t.Errorf("after chargeback: %+v", got)
	}
	if r := postForm(t, noRedirect, e.srv.URL+"/dev/payments/"+p.ID+"/nonsense", nil); r.Status != http.StatusNotFound {
		t.Errorf("an unknown action answered %d", r.Status)
	}
}

func TestFake_PixQRCodeIsAPNG(t *testing.T) {
	t.Parallel()
	e := newEnv(t, asaasfake.Options{})
	acc, cus := account(t, e)
	p, _ := e.client.CreatePayment(t.Context(), acc.APIKey, input(cus, charge.MethodPix, 10000, 1, ""))
	code, err := e.client.PixCode(t.Context(), acc.APIKey, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	img, err := base64.StdEncoding.DecodeString(code.ImagePNGBase64)
	if err != nil || len(img) < 100 || string(img[1:4]) != "PNG" {
		t.Errorf("the QR image is not a PNG: %d bytes, %v", len(img), err)
	}
	if !strings.Contains(code.Payload, p.ID) {
		t.Errorf("payload %q does not name the payment", code.Payload)
	}
	// 23:59:59 on the due day, Brasília time.
	if want := time.Date(2026, 12, 2, 23, 59, 59, 0, time.FixedZone("BRT", -3*3600)); !code.ExpiresAt.Equal(want) {
		t.Errorf("expires %v, want %v", code.ExpiresAt, want)
	}
	// A card has no Pix code.
	card, _ := e.client.CreatePayment(t.Context(), acc.APIKey, input(cus, charge.MethodCard, 10000, 1, ""))
	if _, err := e.client.PixCode(t.Context(), acc.APIKey, card.ID); !errors.Is(err, charge.ErrProviderRefused) {
		t.Errorf("Pix code of a card = %v", err)
	}
}

func TestFake_RefundRules(t *testing.T) {
	t.Parallel()
	e := newEnv(t, asaasfake.Options{})
	acc, cus := account(t, e)
	p, _ := e.client.CreatePayment(t.Context(), acc.APIKey, input(cus, charge.MethodPix, 10000, 1, ""))
	if _, err := e.client.RefundPayment(t.Context(), acc.APIKey, p.ID, charge.RefundInput{}); !errors.Is(err, charge.ErrProviderRefused) {
		t.Errorf("refunding an unpaid payment = %v", err)
	}
	if err := e.fake.Pay(p.ID); err != nil {
		t.Fatal(err)
	}
	split := p.Splits[0].ID
	for name, in := range map[string]charge.RefundInput{
		"more than paid":          {AmountCents: 10001},
		"a split above its own":   {AmountCents: 100, SplitRefunds: []charge.SplitRefund{{SplitID: split, AmountCents: 101}}},
		"a split that is not one": {AmountCents: 100, SplitRefunds: []charge.SplitRefund{{SplitID: "nope", AmountCents: 1}}},
	} {
		if _, err := e.client.RefundPayment(t.Context(), acc.APIKey, p.ID, in); !errors.Is(err, charge.ErrProviderRefused) {
			t.Errorf("%s: error = %v", name, err)
		}
	}
	// A partial refund that names no split gives none of the fee back.
	got, err := e.client.RefundPayment(t.Context(), acc.APIKey, p.ID, charge.RefundInput{AmountCents: 4000})
	if err != nil || len(got.Refunds[0].Splits) != 0 || got.Status != charge.StatusReceived {
		t.Fatalf("partial refund = %+v, %v", got, err)
	}
	// The rest, with no split named, gives back the fee that is left.
	got, err = e.client.RefundPayment(t.Context(), acc.APIKey, p.ID, charge.RefundInput{})
	if err != nil || got.RefundedCents() != 10000 || got.Refunds[1].Splits[0].AmountCents != 100 {
		t.Fatalf("refund of the rest = %+v, %v", got, err)
	}
	if _, err := e.client.RefundPayment(t.Context(), acc.APIKey, p.ID, charge.RefundInput{}); !errors.Is(err, charge.ErrProviderRefused) {
		t.Errorf("refunding twice = %v", err)
	}
	// An installment cannot be refunded in part by this fake.
	first, _ := e.client.CreatePayment(t.Context(), acc.APIKey, input(cus, charge.MethodCard, 10000, 2, ""))
	if err := e.fake.Pay(first.ID); err != nil {
		t.Fatal(err)
	}
	if err := e.client.RefundInstallment(t.Context(), acc.APIKey, first.InstallmentID, charge.RefundInput{AmountCents: 100}); !errors.Is(err, charge.ErrProviderRefused) {
		t.Errorf("partial installment refund = %v", err)
	}
}

func TestFake_RequiresUserAgentAndNoBodyOnGet(t *testing.T) {
	t.Parallel()
	e := newEnv(t, asaasfake.Options{})
	acc, _ := account(t, e)
	for name, build := range map[string]func() (*http.Request, error){
		"no User-Agent": func() (*http.Request, error) {
			r, err := http.NewRequest(http.MethodGet, e.srv.URL+"/v3/myAccount/status", nil)
			if err == nil {
				r.Header.Set("User-Agent", "")
				r.Header.Set("access_token", acc.APIKey.Reveal())
			}
			return r, err
		},
		"a body on a GET": func() (*http.Request, error) {
			r, err := http.NewRequest(http.MethodGet, e.srv.URL+"/v3/myAccount/status", strings.NewReader(`{}`))
			if err == nil {
				r.Header.Set("User-Agent", "test")
				r.Header.Set("access_token", acc.APIKey.Reveal())
			}
			return r, err
		},
	} {
		req, err := build()
		if err != nil {
			t.Fatal(err)
		}
		tr := &http.Transport{DisableCompression: true}
		resp, err := (&http.Client{Transport: tr}).Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusForbidden {
			t.Errorf("%s: status %d, want 403", name, resp.StatusCode)
		}
	}
}

func TestFake_SandboxEndpoints(t *testing.T) {
	t.Parallel()
	e := newEnv(t, asaasfake.Options{})
	acc, cus := account(t, e)
	do := func(method, path string) int {
		req, _ := http.NewRequest(method, e.srv.URL+path, strings.NewReader(`{}`))
		req.Header.Set("User-Agent", "test")
		req.Header.Set("access_token", acc.APIKey.Reveal())
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		return resp.StatusCode
	}
	if s := do("POST", "/v3/sandbox/myAccount/approve"); s != 200 {
		t.Errorf("sandbox approve = %d", s)
	}
	if st, _ := e.client.AccountStatus(t.Context(), acc.APIKey); st.State != charge.AccountApproved {
		t.Errorf("status after sandbox approve = %+v", st)
	}
	p, _ := e.client.CreatePayment(t.Context(), acc.APIKey, input(cus, charge.MethodPix, 10000, 1, ""))
	if s := do("POST", "/v3/sandbox/payment/"+p.ID+"/confirm"); s != 200 {
		t.Errorf("sandbox confirm = %d", s)
	}
	if got, _ := e.client.GetPayment(t.Context(), acc.APIKey, p.ID); !got.Status.IsPaid() {
		t.Errorf("payment after sandbox confirm: %+v", got)
	}
}

func get(t *testing.T, u string) string {
	t.Helper()
	resp, err := http.Get(u)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, _ := io.ReadAll(resp.Body)
	return string(b)
}

// reply is what the tests read of an answer, whose body is already closed.
type reply struct {
	Status   int
	Location string
}

func send(t *testing.T, c *http.Client, method, u string, v url.Values) reply {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, u, strings.NewReader(v.Encode()))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	return reply{Status: resp.StatusCode, Location: resp.Header.Get("Location")}
}

func postForm(t *testing.T, c *http.Client, u string, v url.Values) reply {
	t.Helper()
	return send(t, c, http.MethodPost, u, v)
}
