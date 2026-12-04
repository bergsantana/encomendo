package melhorenvio_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/melhorenvio"
	appshipping "github.com/bergsantana/encomendo/backend/internal/app/shipping"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
)

var bg = context.Background()

func calcInput(t *testing.T) appshipping.CalcInput {
	t.Helper()
	p := box(t, 800, 10, 20, 30)
	return appshipping.CalcInput{
		From: "04538132", To: "20040020", Declare: true,
		Parcels: []shipping.Parcel{{Ref: "item:aaaa", Name: "Retrovisor", Package: &p, Quantity: 2, Value: brl(t, 10001)}},
	}
}

func cartInput(t *testing.T) appshipping.CartInput {
	t.Helper()
	origin, err := shipping.NewOrigin(shipping.OriginInput{
		Name: "Moto Peças Ltda", Document: "11.222.333/0001-81", Phone: "(11) 98765-4321", Email: "loja@exemplo.com.br",
		PostalCode: "04538-132", Street: "Av. Brigadeiro Faria Lima", Number: "1000", Complement: "sala 2",
		District: "Itaim Bibi", City: "São Paulo", State: "SP",
	})
	if err != nil {
		t.Fatal(err)
	}
	doc, err := shipping.ParseRecipientDocument("529.982.247-25")
	if err != nil {
		t.Fatal(err)
	}
	in := calcInput(t)
	return appshipping.CartInput{
		ServiceID: "1", From: origin, Declare: true, Tag: "ship-1", OrderNumber: "P-0231", InvoiceKey: "",
		To: shipping.Recipient{
			Name: "Ana Souza", Phone: "(21) 98765-4321", Email: "ana@exemplo.com.br", Document: doc,
			Address: shipping.Address{PostalCode: "20040020", Street: "Rua da Assembleia", Number: "10", District: "Centro", City: "Rio de Janeiro", State: "RJ"},
		},
		Plan: shipping.LabelPlan{
			Volume: 1, Parcels: in.Parcels,
			Volumes: []shipping.Volume{{Package: *in.Parcels[0].Package, Products: []shipping.VolumeProduct{{Ref: "item:aaaa", Quantity: 2}}}},
		},
	}
}

func TestNew_RefusesWhatCannotWork(t *testing.T) {
	t.Parallel()
	ok := melhorenvio.Options{BaseURL: "https://sandbox.melhorenvio.com.br", ClientID: "id", RedirectURL: testRedirect}
	for name, mod := range map[string]func(*melhorenvio.Options){
		"a base that is not a URL":      func(o *melhorenvio.Options) { o.BaseURL = "melhorenvio" },
		"a base with another scheme":    func(o *melhorenvio.Options) { o.BaseURL = "ftp://melhorenvio.com.br" },
		"an authorize base that is bad": func(o *melhorenvio.Options) { o.AuthorizeBaseURL = "::" },
		"no client id":                  func(o *melhorenvio.Options) { o.ClientID = "" },
		"no redirect URL":               func(o *melhorenvio.Options) { o.RedirectURL = "" },
	} {
		o := ok
		mod(&o)
		if _, err := melhorenvio.New(o); err == nil {
			t.Errorf("%s: New succeeded", name)
		}
	}
	if _, err := melhorenvio.New(ok); err != nil {
		t.Errorf("New with valid options: %v", err)
	}
}

func TestAuthorizeURL(t *testing.T) {
	t.Parallel()
	c := newClient(t, "https://sandbox.melhorenvio.com.br/")
	got := c.AuthorizeURL("state/with+chars&x")
	u, err := url.Parse(got)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	if u.Scheme+"://"+u.Host+u.Path != "https://sandbox.melhorenvio.com.br/oauth/authorize" {
		t.Errorf("authorize address = %s", got)
	}
	for k, want := range map[string]string{
		"client_id": "client-id-1", "redirect_uri": testRedirect, "response_type": "code", "state": "state/with+chars&x",
	} {
		if q.Get(k) != want {
			t.Errorf("%s = %q, want %q", k, q.Get(k), want)
		}
	}
	scopes := strings.Fields(q.Get("scope"))
	for _, want := range []string{"cart-read", "cart-write", "shipping-calculate", "shipping-checkout", "shipping-generate", "shipping-print", "shipping-tracking", "shipping-cancel", "orders-read", "users-read"} {
		found := false
		for _, s := range scopes {
			found = found || s == want
		}
		if !found {
			t.Errorf("scope %s is missing from %q", want, q.Get("scope"))
		}
	}
	if strings.Contains(got, testSecret) {
		t.Error("the authorize URL carries the client secret")
	}
}

func TestAuthorizeURL_UsesTheBrowserFacingBase(t *testing.T) {
	t.Parallel()
	c := newClient(t, "http://fakemelhorenvio:8083", func(o *melhorenvio.Options) { o.AuthorizeBaseURL = "http://localhost:8084" })
	if got := c.AuthorizeURL("s"); !strings.HasPrefix(got, "http://localhost:8084/oauth/authorize?") {
		t.Errorf("AuthorizeURL = %s", got)
	}
}

func TestExchangeAndRefresh_SendTheGrantAndReadTheTokens(t *testing.T) {
	t.Parallel()
	srv := newRecorder(t, func(w http.ResponseWriter, _ *http.Request, _ int) { answer(w, 200, fixture(t, "token.json")) })
	c := newClient(t, srv.URL)
	tokens, err := c.Exchange(bg, "the-code")
	if err != nil || tokens.Access.Reveal() != "access-secret-aaaa" || tokens.Refresh.Reveal() != "refresh-secret-bbbb" ||
		tokens.AccessExpiresIn != 30*24*time.Hour {
		t.Fatalf("Exchange = %+v, %v", tokens, err)
	}
	if _, err := c.Refresh(bg, appshipping.NewSecret("old-refresh")); err != nil {
		t.Fatal(err)
	}
	reqs := srv.requests()
	var first, second map[string]string
	if err := json.Unmarshal(reqs[0].Body, &first); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(reqs[1].Body, &second); err != nil {
		t.Fatal(err)
	}
	if reqs[0].Path != "/oauth/token" || first["grant_type"] != "authorization_code" || first["code"] != "the-code" ||
		first["client_id"] != "client-id-1" || first["client_secret"] != testSecret || first["redirect_uri"] != testRedirect {
		t.Errorf("exchange request = %s %v", reqs[0].Path, first)
	}
	if second["grant_type"] != "refresh_token" || second["refresh_token"] != "old-refresh" || second["code"] != "" {
		t.Errorf("refresh request = %v", second)
	}
	if reqs[0].Header.Get("Authorization") != "" {
		t.Error("a token request carries an Authorization header")
	}
}

func TestExchange_DefaultsTheLifetimeAndRefusesAnAnswerWithoutTokens(t *testing.T) {
	t.Parallel()
	body := fixture(t, "token_no_expiry.json")
	srv := newRecorder(t, func(w http.ResponseWriter, _ *http.Request, _ int) { answer(w, 200, body) })
	tokens, err := newClient(t, srv.URL).Exchange(bg, "c")
	if err != nil || tokens.AccessExpiresIn != 30*24*time.Hour {
		t.Errorf("Exchange without expires_in = %+v, %v; want 30 days", tokens, err)
	}
	body = []byte(`{"token_type":"Bearer","expires_in":10}`)
	if _, err := newClient(t, srv.URL).Exchange(bg, "c"); !errors.Is(err, appshipping.ErrProviderUnavailable) {
		t.Errorf("Exchange without tokens error = %v, want ErrProviderUnavailable", err)
	}
}

func TestEveryCall_SendsTheHeadersMelhorEnvioRequires(t *testing.T) {
	t.Parallel()
	srv := newRecorder(t, func(w http.ResponseWriter, _ *http.Request, _ int) { answer(w, 200, []byte(`[]`)) })
	c := newClient(t, srv.URL)
	if _, err := c.Calculate(bg, token, calcInput(t)); err != nil {
		t.Fatal(err)
	}
	h := srv.requests()[0].Header
	for k, want := range map[string]string{
		"Authorization": "Bearer tok-secret-123", "Accept": "application/json", "Content-Type": "application/json",
		"User-Agent": "Encomendo (contato@encomendo.com.br)",
	} {
		if got := h.Get(k); got != want {
			t.Errorf("%s = %q, want %q", k, got, want)
		}
	}
}

func TestCalculate_SendsIntegersAsDecimalsAndTheDeclaredValuePerUnit(t *testing.T) {
	t.Parallel()
	srv := newRecorder(t, func(w http.ResponseWriter, _ *http.Request, _ int) { answer(w, 200, fixture(t, "calculate.json")) })
	c := newClient(t, srv.URL)
	in := calcInput(t)
	in.ServiceID = "1"
	if _, err := c.Calculate(bg, token, in); err != nil {
		t.Fatal(err)
	}
	r := srv.requests()[0]
	if r.Path != "/api/v2/me/shipment/calculate" || r.Method != http.MethodPost {
		t.Errorf("request = %s %s", r.Method, r.Path)
	}
	for _, want := range []string{
		`"from":{"postal_code":"04538132"}`, `"to":{"postal_code":"20040020"}`, `"weight":0.800`, `"width":20`, `"height":10`,
		`"length":30`, `"quantity":2`, `"insurance_value":50.00`, `"id":"item:aaaa"`, `"services":"1"`, `"receipt":false`, `"own_hand":false`,
	} {
		if !strings.Contains(string(r.Body), want) {
			t.Errorf("the quote request lacks %s: %s", want, r.Body)
		}
	}
	in.Declare = false
	if _, err := c.Calculate(bg, token, in); err != nil {
		t.Fatal(err)
	}
	if body := srv.requests()[1].Body; !strings.Contains(string(body), `"insurance_value":0.00`) {
		t.Errorf("with Declare off the insurance is not 0.00: %s", body)
	}
}

// Melhor Envio answers a quote for one service (services "2") with that
// option alone, an object instead of a list; a label buys exactly one service.
func TestCalculate_ReadsTheSingleOptionOfAOneServiceQuote(t *testing.T) {
	t.Parallel()
	body := `{"id":2,"name":"SEDEX","price":"60.07","custom_price":"60.07","custom_delivery_time":6,
	 "packages":[{"price":"60.07","format":"box","dimensions":{"height":18,"width":20,"length":24},"weight":"0.50","insurance_value":"1.00","products":[{"id":"kit:a","quantity":1}]}],
	 "company":{"id":1,"name":"Correios"}}`
	srv := newRecorder(t, func(w http.ResponseWriter, _ *http.Request, _ int) { answer(w, 200, []byte(body)) })
	in := calcInput(t)
	in.ServiceID = "2"
	got, err := newClient(t, srv.URL).Calculate(bg, token, in)
	if err != nil || len(got) != 1 {
		t.Fatalf("Calculate = %+v, %v; want the one option", got, err)
	}
	if o := got[0]; o.Service != "2" || o.Price.Cents() != 6007 || len(o.Packed) != 1 || o.Packed[0].Products[0].Ref != "kit:a" {
		t.Errorf("option = %+v", o)
	}
}

func TestCalculate_RefusesAnAnswerThatIsNeitherAListNorAnOption(t *testing.T) {
	t.Parallel()
	for _, body := range []string{`"ok"`, `null`, `42`} {
		srv := newRecorder(t, func(w http.ResponseWriter, _ *http.Request, _ int) { answer(w, 200, []byte(body)) })
		if _, err := newClient(t, srv.URL).Calculate(bg, token, calcInput(t)); !errors.Is(err, appshipping.ErrProviderUnavailable) {
			t.Errorf("answer %s: err = %v, want ErrProviderUnavailable", body, err)
		}
	}
}

func TestCalculate_DropsWhatItCannotUse(t *testing.T) {
	t.Parallel()
	body := `[
	 {"id":1,"name":"PAC","price":"10.00","custom_price":"9.00","custom_delivery_time":4,"company":{"name":"Correios"},"packages":[]},
	 {"id":2,"name":"SEDEX","error":"CEP não atendido","company":{"name":"Correios"}},
	 {"id":3,"name":"x","custom_price":"1.234","company":{"name":"Jadlog"}},
	 {"id":4,"name":"y","company":{"name":"Jadlog"}},
	 {"id":"abc","name":"z","custom_price":"5.00","company":{"name":"Jadlog"}},
	 {"id":5,"name":"w","price":"20.00","delivery_range":{"min":2,"max":9},"company":{"name":"Loggi"}}]`
	srv := newRecorder(t, func(w http.ResponseWriter, _ *http.Request, _ int) { answer(w, 200, []byte(body)) })
	got, err := newClient(t, srv.URL).Calculate(bg, token, calcInput(t))
	if err != nil || len(got) != 2 {
		t.Fatalf("Calculate = %+v, %v; want the two usable options", got, err)
	}
	if got[0].Service != "1" || got[0].Price.Cents() != 900 || got[0].Days != 4 {
		t.Errorf("first option = %+v, want the account's own price and days", got[0])
	}
	if got[1].Service != "5" || got[1].Price.Cents() != 2000 || got[1].Days != 9 || got[1].Carrier != shipping.CarrierLoggi {
		t.Errorf("second option = %+v, want the list price and range when there is no custom one", got[1])
	}
}

func TestCalculate_AParcelWithoutAPackageIsNotSent(t *testing.T) {
	t.Parallel()
	srv := newRecorder(t, func(w http.ResponseWriter, _ *http.Request, _ int) { answer(w, 200, []byte(`[]`)) })
	in := calcInput(t)
	in.Parcels[0].Package = nil
	if _, err := newClient(t, srv.URL).Calculate(bg, token, in); !errors.Is(err, shipping.ErrInvalidPackage) {
		t.Errorf("Calculate error = %v, want ErrInvalidPackage", err)
	}
	if srv.count() != 0 {
		t.Error("a request was sent")
	}
}

func TestBalanceAndAccount_ReadNumbersAndStrings(t *testing.T) {
	t.Parallel()
	for file, want := range map[string]int64{"balance.json": 12350, "balance_string.json": 123405} {
		srv := newRecorder(t, func(w http.ResponseWriter, _ *http.Request, _ int) { answer(w, 200, fixture(t, file)) })
		got, err := newClient(t, srv.URL).Balance(bg, token)
		if err != nil || got.Cents() != want || got.Currency() != "BRL" {
			t.Errorf("%s: Balance = %v, %v; want %d", file, got, err, want)
		}
	}
	srv := newRecorder(t, func(w http.ResponseWriter, _ *http.Request, _ int) { answer(w, 200, fixture(t, "account.json")) })
	acc, err := newClient(t, srv.URL).Account(bg, token)
	if err != nil || acc.Name != "Maria da Silva" || acc.Email != "maria@lojateste.com.br" {
		t.Errorf("Account = %+v, %v", acc, err)
	}
	bad := newRecorder(t, func(w http.ResponseWriter, _ *http.Request, _ int) { answer(w, 200, []byte(`{"balance":"12,50"}`)) })
	if _, err := newClient(t, bad.URL).Balance(bg, token); !errors.Is(err, appshipping.ErrProviderUnavailable) {
		t.Errorf("Balance with an unreadable amount error = %v, want ErrProviderUnavailable", err)
	}
}

func TestAddToCart_SendsTheContentDeclaration(t *testing.T) {
	t.Parallel()
	srv := newRecorder(t, func(w http.ResponseWriter, _ *http.Request, _ int) { answer(w, 201, fixture(t, "cart_added.json")) })
	c := newClient(t, srv.URL)
	item, err := c.AddToCart(bg, token, cartInput(t))
	if err != nil || item.ID != "9d3e7c52-1f0a-4b7e-8c44-7e2f1a0b3c11" || item.Protocol != "ORD-20261204123456" || item.Price.Cents() != 1550 {
		t.Fatalf("AddToCart = %+v, %v", item, err)
	}
	var req struct {
		Service json.Number       `json:"service"`
		From    map[string]string `json:"from"`
		To      map[string]string `json:"to"`
		Product []struct {
			Name     string      `json:"name"`
			Quantity int         `json:"quantity"`
			Value    json.Number `json:"unitary_value"`
		} `json:"products"`
		Volumes []struct {
			Weight json.Number `json:"weight"`
			Height int         `json:"height"`
		} `json:"volumes"`
		Options struct {
			Insurance     json.Number `json:"insurance_value"`
			NonCommercial bool        `json:"non_commercial"`
			Invoice       *struct{}   `json:"invoice"`
			Tags          []struct {
				Tag string `json:"tag"`
			} `json:"tags"`
		} `json:"options"`
	}
	if err := json.Unmarshal(srv.requests()[0].Body, &req); err != nil {
		t.Fatal(err)
	}
	if req.Service != "1" || req.From["company_document"] != "11222333000181" || req.From["document"] != "" ||
		req.From["postal_code"] != "04538132" || req.From["state_abbr"] != "SP" || req.From["country_id"] != "BR" || req.From["phone"] != "11987654321" {
		t.Errorf("sender = %v", req.From)
	}
	if req.To["document"] != "52998224725" || req.To["phone"] != "21987654321" || req.To["address"] != "Rua da Assembleia" || req.To["state_abbr"] != "RJ" {
		t.Errorf("recipient = %v", req.To)
	}
	// 10001 cents over 2 units does not divide: one line of quantity 1, the quantity in the name.
	if len(req.Product) != 1 || req.Product[0].Quantity != 1 || req.Product[0].Value != "100.01" || req.Product[0].Name != "2x Retrovisor" {
		t.Errorf("products = %+v", req.Product)
	}
	if len(req.Volumes) != 1 || req.Volumes[0].Weight != "0.800" || req.Volumes[0].Height != 10 {
		t.Errorf("volumes = %+v", req.Volumes)
	}
	if req.Options.Insurance != "100.01" || !req.Options.NonCommercial || req.Options.Invoice != nil ||
		len(req.Options.Tags) != 2 || req.Options.Tags[0].Tag != "ship-1" || req.Options.Tags[1].Tag != "P-0231" {
		t.Errorf("options = %+v", req.Options)
	}
}

func TestAddToCart_DeclareOffKeepsTheValueInTheContentButNotTheInsurance(t *testing.T) {
	t.Parallel()
	srv := newRecorder(t, func(w http.ResponseWriter, _ *http.Request, _ int) { answer(w, 201, fixture(t, "cart_added.json")) })
	in := cartInput(t)
	in.Declare = false
	in.InvoiceKey = strings.Repeat("1", 44)
	in.Plan.Parcels[0].Value = brl(t, 10000)
	if _, err := newClient(t, srv.URL).AddToCart(bg, token, in); err != nil {
		t.Fatal(err)
	}
	body := string(srv.requests()[0].Body)
	for _, want := range []string{`"insurance_value":0.00`, `"unitary_value":50.00`, `"quantity":2`, `"non_commercial":false`, `"invoice":{"key":"` + strings.Repeat("1", 44) + `"}`} {
		if !strings.Contains(body, want) {
			t.Errorf("the cart request lacks %s: %s", want, body)
		}
	}
}

func TestFindInCart_PagesUntilTheTagOrTheLastPage(t *testing.T) {
	t.Parallel()
	srv := newRecorder(t, func(w http.ResponseWriter, r *http.Request, _ int) {
		if r.URL.Query().Get("page") == "2" {
			answer(w, 200, fixture(t, "cart_list_page2.json"))
			return
		}
		answer(w, 200, fixture(t, "cart_list.json"))
	})
	c := newClient(t, srv.URL)
	item, ok, err := c.FindInCart(bg, token, "11111111-1111-4111-8111-111111111111")
	if err != nil || !ok || item.ID != "aaaaaaaa-0000-4000-8000-000000000002" || item.Price.Cents() != 1550 {
		t.Fatalf("FindInCart = %+v, %v, %v", item, ok, err)
	}
	if n := srv.count(); n != 2 {
		t.Errorf("requests = %d, want 2 pages", n)
	}
	if _, ok, err := c.FindInCart(bg, token, "missing"); ok || err != nil {
		t.Errorf("FindInCart(missing) = %v, %v", ok, err)
	}
	if n := srv.count(); n != 4 {
		t.Errorf("requests after a miss = %d, want 4 (it stops at last_page)", n)
	}
}

func TestLabelCalls_SendTheOrdersTheDocumentationShows(t *testing.T) {
	t.Parallel()
	srv := newRecorder(t, func(w http.ResponseWriter, r *http.Request, _ int) {
		switch r.URL.Path {
		case "/api/v2/me/shipment/print":
			answer(w, 200, fixture(t, "print.json"))
		case "/api/v2/me/shipment/cancel":
			answer(w, 200, fixture(t, "cancel_ok.json"))
		default:
			answer(w, 200, []byte(`{}`))
		}
	})
	c := newClient(t, srv.URL)
	ids := []string{"id-1", "id-2"}
	if err := c.Checkout(bg, token, ids); err != nil {
		t.Fatal(err)
	}
	if err := c.Generate(bg, token, ids); err != nil {
		t.Fatal(err)
	}
	if got, err := c.Print(bg, token, ids); err != nil || got != "https://sandbox.melhorenvio.com.br/imprimir/aaaa-bbbb-cccc" {
		t.Fatalf("Print = %q, %v", got, err)
	}
	if err := c.Cancel(bg, token, "id-1", "Cliente desistiu"); err != nil {
		t.Fatal(err)
	}
	if err := c.RemoveFromCart(bg, token, "id/1"); err != nil {
		t.Fatal(err)
	}
	want := []struct{ method, path, body string }{
		{"POST", "/api/v2/me/shipment/checkout", `{"orders":["id-1","id-2"]}`},
		{"POST", "/api/v2/me/shipment/generate", `{"orders":["id-1","id-2"]}`},
		{"POST", "/api/v2/me/shipment/print", `{"mode":"public","orders":["id-1","id-2"]}`},
		{"POST", "/api/v2/me/shipment/cancel", `{"order":{"id":"id-1","reason_id":"2","description":"Cliente desistiu"}}`},
		{"DELETE", "/api/v2/me/cart/id%2F1", ``},
	}
	got := srv.requests()
	for i, w := range want {
		r := got[i]
		if r.Method != w.method || r.EscapedPath != w.path || string(r.Body) != w.body {
			t.Errorf("request %d = %s %s %s, want %s %s %s", i, r.Method, r.EscapedPath, r.Body, w.method, w.path, w.body)
		}
	}
}

func TestPrint_AnAnswerWithoutAnAddressIsAnOutage(t *testing.T) {
	t.Parallel()
	srv := newRecorder(t, func(w http.ResponseWriter, _ *http.Request, _ int) {
		answer(w, 200, []byte(`{"url":"javascript:alert(1)"}`))
	})
	if _, err := newClient(t, srv.URL).Print(bg, token, []string{"x"}); !errors.Is(err, appshipping.ErrProviderUnavailable) {
		t.Errorf("Print error = %v, want ErrProviderUnavailable", err)
	}
}

func TestTrackAndOrderStatus_ReadEveryTimeInItsLayout(t *testing.T) {
	t.Parallel()
	srv := newRecorder(t, func(w http.ResponseWriter, r *http.Request, _ int) {
		if strings.HasSuffix(r.URL.Path, "/tracking") {
			answer(w, 200, fixture(t, "tracking.json"))
			return
		}
		answer(w, 200, fixture(t, "order_delivered_iso.json"))
	})
	c := newClient(t, srv.URL)
	got, err := c.Track(bg, token, []string{"aaaaaaaa-0000-4000-8000-000000000001", "aaaaaaaa-0000-4000-8000-000000000002", "absent"})
	if err != nil || len(got) != 2 {
		t.Fatalf("Track = %+v, %v", got, err)
	}
	posted := got["aaaaaaaa-0000-4000-8000-000000000002"]
	if posted.Status != "posted" || posted.Tracking != "AA123456789BR" ||
		!posted.PostedAt.Equal(time.Date(2026, 12, 4, 18, 30, 0, 0, time.UTC)) || !posted.DeliveredAt.IsZero() {
		t.Errorf("posted label = %+v", posted)
	}
	if first := got["aaaaaaaa-0000-4000-8000-000000000001"]; first.Status != "released" || first.Tracking != "" || !first.PaidAt.Equal(time.Date(2026, 12, 4, 11, 1, 0, 0, time.UTC)) {
		t.Errorf("released label = %+v", first)
	}
	po, err := c.OrderStatus(bg, token, "aaaaaaaa-0000-4000-8000-000000000002")
	if err != nil {
		t.Fatal(err)
	}
	if po.Status != "delivered" || !po.PaidAt.Equal(time.Date(2026, 12, 4, 12, 1, 0, 0, time.UTC)) ||
		!po.GeneratedAt.Equal(time.Date(2026, 12, 4, 12, 2, 0, 0, time.UTC)) ||
		!po.DeliveredAt.Equal(time.Date(2026, 12, 9, 14, 0, 0, 0, time.UTC)) || !po.CanceledAt.IsZero() {
		t.Errorf("delivered label = %+v", po)
	}
	bad := newRecorder(t, func(w http.ResponseWriter, _ *http.Request, _ int) {
		answer(w, 200, []byte(`{"status":"posted","posted_at":"ontem"}`))
	})
	if _, err := newClient(t, bad.URL).OrderStatus(bg, token, "x"); !errors.Is(err, appshipping.ErrProviderUnavailable) {
		t.Errorf("OrderStatus with an unreadable time error = %v, want ErrProviderUnavailable", err)
	}
}

func TestPerOrderRefusals(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		file string
		call func(*melhorenvio.Client) error
	}{
		"generate": {"generate_refused.json", func(c *melhorenvio.Client) error { return c.Generate(bg, token, []string{"x"}) }},
		"cancel":   {"cancel_refused.json", func(c *melhorenvio.Client) error { return c.Cancel(bg, token, "x", "r") }},
	} {
		srv := newRecorder(t, func(w http.ResponseWriter, _ *http.Request, _ int) { answer(w, 200, fixture(t, tc.file)) })
		err := tc.call(newClient(t, srv.URL))
		var refused *appshipping.RefusedError
		if !errors.Is(err, appshipping.ErrProviderRefused) || !errors.As(err, &refused) || len(refused.Reasons) != 1 {
			t.Errorf("%s: error = %v, want one refusal", name, err)
			continue
		}
		if strings.Contains(err.Error(), "123.456.789-09") {
			t.Errorf("%s: the refusal carries a CPF: %v", name, err)
		}
	}
}

func TestErrors_MapEveryStatus(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		status int
		body   string
		call   func(*melhorenvio.Client) error
		want   error
		not    error
	}{
		{"401 on a read", 401, `{"message":"Unauthenticated."}`, func(c *melhorenvio.Client) error { _, err := c.Account(bg, token); return err }, appshipping.ErrProviderUnauthorized, nil},
		{"403 is a token without the scope", 403, `{}`, func(c *melhorenvio.Client) error { _, err := c.Balance(bg, token); return err }, appshipping.ErrProviderUnauthorized, nil},
		{"404", 404, `{}`, func(c *melhorenvio.Client) error { _, err := c.OrderStatus(bg, token, "x"); return err }, appshipping.ErrProviderNotFound, nil},
		{"404 is also shared.ErrNotFound", 404, `{}`, func(c *melhorenvio.Client) error { return c.RemoveFromCart(bg, token, "x") }, shared.ErrNotFound, nil},
		{"429", 429, `{}`, func(c *melhorenvio.Client) error { _, err := c.Calculate(bg, token, calcInput(t)); return err }, appshipping.ErrProviderUnavailable, nil},
		{"500", 500, `oops`, func(c *melhorenvio.Client) error { return c.Checkout(bg, token, []string{"x"}) }, appshipping.ErrProviderUnavailable, appshipping.ErrInsufficientBalance},
		{"502", 502, ``, func(c *melhorenvio.Client) error { _, err := c.AddToCart(bg, token, cartInput(t)); return err }, appshipping.ErrProviderUnavailable, nil},
		{"408", 408, ``, func(c *melhorenvio.Client) error { return c.Generate(bg, token, []string{"x"}) }, appshipping.ErrProviderUnavailable, nil},
		{"422 on checkout naming the balance", 422, string(fixture(t, "error_balance.json")), func(c *melhorenvio.Client) error { return c.Checkout(bg, token, []string{"x"}) }, appshipping.ErrInsufficientBalance, appshipping.ErrProviderRefused},
		{"400 on checkout naming the balance", 400, `{"error":"Saldo insuficiente"}`, func(c *melhorenvio.Client) error { return c.Checkout(bg, token, []string{"x"}) }, appshipping.ErrInsufficientBalance, nil},
		{"422 on checkout for another reason", 422, `{"message":"A etiqueta já foi paga."}`, func(c *melhorenvio.Client) error { return c.Checkout(bg, token, []string{"x"}) }, appshipping.ErrProviderRefused, appshipping.ErrInsufficientBalance},
		{"422 naming the balance anywhere but checkout", 422, string(fixture(t, "error_balance.json")), func(c *melhorenvio.Client) error { return c.Generate(bg, token, []string{"x"}) }, appshipping.ErrProviderRefused, appshipping.ErrInsufficientBalance},
		{"422 with fields", 422, string(fixture(t, "error_fields.json")), func(c *melhorenvio.Client) error { _, err := c.AddToCart(bg, token, cartInput(t)); return err }, appshipping.ErrProviderRefused, nil},
		{"400 with an unreadable body", 400, `<html>`, func(c *melhorenvio.Client) error { return c.Cancel(bg, token, "x", "r") }, appshipping.ErrProviderRefused, nil},
		{"an OAuth grant refused", 400, string(fixture(t, "error_invalid_grant.json")), func(c *melhorenvio.Client) error { _, err := c.Exchange(bg, "x"); return err }, appshipping.ErrProviderRefused, nil},
		{"the app refused at the token endpoint", 401, `{"error":"invalid_client"}`, func(c *melhorenvio.Client) error { _, err := c.Refresh(bg, token); return err }, appshipping.ErrProviderUnauthorized, nil},
		{"a 200 that is not JSON", 200, `<html>maintenance</html>`, func(c *melhorenvio.Client) error { _, err := c.Account(bg, token); return err }, appshipping.ErrProviderUnavailable, nil},
	} {
		srv := newRecorder(t, func(w http.ResponseWriter, _ *http.Request, _ int) { answer(w, tc.status, []byte(tc.body)) })
		err := tc.call(newClient(t, srv.URL))
		if !errors.Is(err, tc.want) {
			t.Errorf("%s: error = %v, want %v", tc.name, err, tc.want)
		}
		if tc.not != nil && errors.Is(err, tc.not) {
			t.Errorf("%s: error %v also matches %v", tc.name, err, tc.not)
		}
		if err != nil && (strings.Contains(err.Error(), "tok-secret-123") || strings.Contains(err.Error(), testSecret)) {
			t.Errorf("%s: the error carries a secret: %v", tc.name, err)
		}
	}
}

func TestRefusal_KeepsEveryReasonAndMasksDocuments(t *testing.T) {
	t.Parallel()
	srv := newRecorder(t, func(w http.ResponseWriter, _ *http.Request, n int) {
		if n == 1 {
			answer(w, 422, fixture(t, "error_fields.json"))
			return
		}
		answer(w, 422, fixture(t, "error_echoes_document.json"))
	})
	c := newClient(t, srv.URL)
	_, err := c.AddToCart(bg, token, cartInput(t))
	var refused *appshipping.RefusedError
	if !errors.As(err, &refused) {
		t.Fatalf("error = %v, want a RefusedError", err)
	}
	joined := strings.Join(refused.Reasons, " | ")
	for _, want := range []string{"The given data was invalid", "O CPF do destinatário é obrigatório", "O peso é obrigatório"} {
		if !strings.Contains(joined, want) {
			t.Errorf("reasons lack %q: %s", want, joined)
		}
	}
	if strings.Contains(joined, "123.456.789-09") || !strings.Contains(joined, "[redacted]") {
		t.Errorf("a formatted CPF was not masked: %s", joined)
	}
	_, err = c.AddToCart(bg, token, cartInput(t))
	if !errors.As(err, &refused) {
		t.Fatalf("error = %v, want a RefusedError", err)
	}
	for _, doc := range []string{"12.345.678/0001-90", "52998224725", "529.982.247-25"} {
		if strings.Contains(strings.Join(refused.Reasons, " "), doc) || strings.Contains(err.Error(), doc) || strings.Contains(refused.Message(), doc) {
			t.Errorf("the refusal carries the document %s: %v", doc, refused.Reasons)
		}
	}
}

func TestRefusal_IsShortened(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("a", 2000)
	srv := newRecorder(t, func(w http.ResponseWriter, _ *http.Request, _ int) { answer(w, 422, []byte(`{"message":"`+long+`"}`)) })
	err := newClient(t, srv.URL).Cancel(bg, token, "x", "r")
	var refused *appshipping.RefusedError
	if !errors.As(err, &refused) || len([]rune(refused.Reasons[0])) > 301 {
		t.Errorf("reasons = %v", refused)
	}
}

func TestRetry_AReadIsRetriedOnceAWriteNever(t *testing.T) {
	t.Parallel()
	failTwice := func(w http.ResponseWriter, _ *http.Request, n int) {
		if n <= 2 {
			answer(w, 503, []byte(`busy`))
			return
		}
		answer(w, 200, fixture(t, "account.json"))
	}
	srv := newRecorder(t, failTwice)
	c := newClient(t, srv.URL)
	if _, err := c.Account(bg, token); !errors.Is(err, appshipping.ErrProviderUnavailable) {
		t.Errorf("Account after two failures error = %v, want ErrProviderUnavailable", err)
	}
	if n := srv.count(); n != 2 {
		t.Errorf("a failing read was sent %d times, want 2", n)
	}
	if _, err := c.Account(bg, token); err != nil {
		t.Errorf("Account on the third try: %v", err)
	}

	once := newRecorder(t, func(w http.ResponseWriter, _ *http.Request, n int) {
		if n == 1 {
			answer(w, 502, []byte(`bad gateway`))
			return
		}
		answer(w, 200, fixture(t, "account.json"))
	})
	if _, err := newClient(t, once.URL).Account(bg, token); err != nil || once.count() != 2 {
		t.Errorf("a read that fails once: err = %v after %d requests, want success after 2", err, once.count())
	}

	for name, call := range map[string]func(*melhorenvio.Client) error{
		"AddToCart": func(c *melhorenvio.Client) error { _, err := c.AddToCart(bg, token, cartInput(t)); return err },
		"Checkout":  func(c *melhorenvio.Client) error { return c.Checkout(bg, token, []string{"x"}) },
		"Generate":  func(c *melhorenvio.Client) error { return c.Generate(bg, token, []string{"x"}) },
		"Cancel":    func(c *melhorenvio.Client) error { return c.Cancel(bg, token, "x", "r") },
		"Remove":    func(c *melhorenvio.Client) error { return c.RemoveFromCart(bg, token, "x") },
		"Exchange":  func(c *melhorenvio.Client) error { _, err := c.Exchange(bg, "code"); return err },
		"Refresh":   func(c *melhorenvio.Client) error { _, err := c.Refresh(bg, token); return err },
	} {
		w := newRecorder(t, func(w http.ResponseWriter, _ *http.Request, _ int) { answer(w, 503, []byte(`busy`)) })
		if err := call(newClient(t, w.URL)); !errors.Is(err, appshipping.ErrProviderUnavailable) {
			t.Errorf("%s: error = %v, want ErrProviderUnavailable", name, err)
		}
		if n := w.count(); n != 1 {
			t.Errorf("%s was sent %d times, want exactly once", name, n)
		}
	}
}

func TestRetry_ARateLimitIsNotRetried(t *testing.T) {
	t.Parallel()
	srv := newRecorder(t, func(w http.ResponseWriter, _ *http.Request, _ int) { answer(w, 429, []byte(`slow down`)) })
	if _, err := newClient(t, srv.URL).Balance(bg, token); !errors.Is(err, appshipping.ErrProviderUnavailable) {
		t.Errorf("error = %v, want ErrProviderUnavailable", err)
	}
	if n := srv.count(); n != 1 {
		t.Errorf("a 429 was sent %d times, want 1", n)
	}
}

func TestTimeout_IsAnOutageAndOnlyAReadIsRetried(t *testing.T) {
	t.Parallel()
	slow := func(w http.ResponseWriter, r *http.Request, _ int) {
		select {
		case <-r.Context().Done():
		case <-time.After(2 * time.Second):
		}
		answer(w, 200, []byte(`{}`))
	}
	// The timeout leaves room for a loaded machine to deliver the request, and
	// the server's count is polled: the server records a request after the
	// client has given up on it, so reading the count at once races.
	withTimeout := func(o *melhorenvio.Options) { o.Timeout = 300 * time.Millisecond }
	read := newRecorder(t, slow)
	if _, err := newClient(t, read.URL, withTimeout).Balance(bg, token); !errors.Is(err, appshipping.ErrProviderUnavailable) {
		t.Errorf("read timeout error = %v, want ErrProviderUnavailable", err)
	}
	if n := waitForCount(read, 2); n != 2 {
		t.Errorf("a read that timed out was sent %d times, want 2", n)
	}
	write := newRecorder(t, slow)
	err := newClient(t, write.URL, withTimeout).Checkout(bg, token, []string{"x"})
	if !errors.Is(err, appshipping.ErrProviderUnavailable) {
		t.Errorf("write timeout error = %v, want ErrProviderUnavailable", err)
	}
	if n := waitForCount(write, 1); n != 1 {
		t.Errorf("a write that timed out was sent %d times, want 1", n)
	}
	if err != nil && strings.Contains(err.Error(), write.URL) {
		t.Errorf("the error names the full URL: %v", err)
	}
}

// waitForCount polls the recorder until it has seen at least want requests or
// five seconds pass, and returns the count then. A client that gave up has
// already made every attempt it will make, so a count above want is a real
// extra attempt, not a late one.
func waitForCount(r *recorder, want int) int {
	deadline := time.Now().Add(5 * time.Second)
	for r.count() < want && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	return r.count()
}

func TestContext_AQuoteIsBoundedByTheCallersDeadline(t *testing.T) {
	t.Parallel()
	srv := newRecorder(t, func(w http.ResponseWriter, r *http.Request, _ int) {
		select {
		case <-r.Context().Done():
		case <-time.After(2 * time.Second):
		}
	})
	ctx, cancel := context.WithTimeout(bg, 60*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := newClient(t, srv.URL, func(o *melhorenvio.Options) { o.RetryDelay = func() time.Duration { return time.Second } }).
		Calculate(ctx, token, calcInput(t))
	if !errors.Is(err, appshipping.ErrProviderUnavailable) {
		t.Errorf("error = %v, want ErrProviderUnavailable", err)
	}
	if took := time.Since(start); took > time.Second {
		t.Errorf("Calculate took %v with a 60 ms deadline", took)
	}
}

func TestConnectionRefused_IsAnOutage(t *testing.T) {
	t.Parallel()
	srv := newRecorder(t, func(http.ResponseWriter, *http.Request, int) {})
	base := srv.URL
	srv.Close()
	if _, err := newClient(t, base).Account(bg, token); !errors.Is(err, appshipping.ErrProviderUnavailable) {
		t.Errorf("error = %v, want ErrProviderUnavailable", err)
	}
}

func TestLog_NamesTheCallAndNothingElse(t *testing.T) {
	t.Parallel()
	srv := newRecorder(t, func(w http.ResponseWriter, _ *http.Request, _ int) { answer(w, 201, fixture(t, "cart_added.json")) })
	var buf bytes.Buffer
	log := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	c := newClient(t, srv.URL, func(o *melhorenvio.Options) { o.Log = log })
	if _, err := c.AddToCart(bg, token, cartInput(t)); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	for _, want := range []string{"/api/v2/me/cart", "status=201", "method=POST"} {
		if !strings.Contains(out, want) {
			t.Errorf("the log lacks %s: %s", want, out)
		}
	}
	for _, leak := range []string{"tok-secret-123", "52998224725", "529.982.247-25", "Ana", "ana@", testSecret, "Retrovisor"} {
		if strings.Contains(out, leak) {
			t.Errorf("the log carries %q: %s", leak, out)
		}
	}
}

// A recipient with a CNPJ (the order's own document, ADR 0042) goes as
// company_document, a CPF as document; never both.
func TestAddToCart_RecipientCNPJIsTheCompanyDocument(t *testing.T) {
	t.Parallel()
	srv := newRecorder(t, func(w http.ResponseWriter, _ *http.Request, _ int) { answer(w, 201, fixture(t, "cart_added.json")) })
	c := newClient(t, srv.URL)
	in := cartInput(t)
	doc, err := shipping.RecipientDocumentOf(shipping.DocumentCNPJ, "12ABC34501DE35")
	if err != nil {
		t.Fatal(err)
	}
	in.To.Document = doc
	if _, err := c.AddToCart(bg, token, in); err != nil {
		t.Fatal(err)
	}
	var req struct {
		To map[string]string `json:"to"`
	}
	if err := json.Unmarshal(srv.requests()[0].Body, &req); err != nil {
		t.Fatal(err)
	}
	if req.To["company_document"] != "12ABC34501DE35" || req.To["document"] != "" {
		t.Errorf("to = %v", req.To)
	}
}
