package asaas_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/asaas"
	"github.com/bergsantana/encomendo/backend/internal/app/charge"
)

const (
	storeKey = "$aact_hmlg_STORE-KEY-1111"
	storeCPF = "52998224725"
	payerCPF = "24971563792"
	hookTok  = "webhook-token-0123456789abcdef-0123456789"
)

var secrets = []string{storeKey, parentKey, storeCPF, payerCPF, hookTok, "249.715.637-92"}

func accountInput() charge.AccountInput {
	return charge.AccountInput{
		Name: "Moto Peças do Zé", Email: "ze@motopecas.com.br", CPFCNPJ: charge.NewSecret(storeCPF),
		CompanyType: "MEI", MobilePhone: "11993367861", IncomeCents: 2500000,
		Street: "Av. Rolf Wiest", Number: "277", Complement: "Sala 502", District: "Bom Retiro", PostalCode: "89223005",
		Site: "https://motopecas.encomendo.com.br", WebhookURL: "https://api.encomendo.com.br/api/v1/webhooks/asaas/ref",
		WebhookToken: charge.NewSecret(hookTok), WebhookEmail: "ops@encomendo.com.br",
	}
}

func TestCreateAccount_ReadsTheKeyFromEitherPlace(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		atRoot  bool
		wantKey string
	}{
		"accessToken.apiKey": {false, "$aact_hmlg_nestedkey000001"},
		"root apiKey":        {true, "$aact_hmlg_rootkey0000002"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newFixtureServer(t)
			f.keyAtRoot = tt.atRoot
			acc, err := f.client(t).CreateAccount(t.Context(), accountInput())
			if err != nil {
				t.Fatal(err)
			}
			if acc.APIKey.Reveal() != tt.wantKey || acc.WalletID != "c0c1688f-636b-42c0-b6ee-7339182276b7" || acc.ProviderAccountID != "4f468235-cec3-482f-b3d0-348af4c7194" {
				t.Errorf("account = %+v (key %s)", acc, acc.APIKey.Reveal())
			}
		})
	}
}

func TestCreateAccount_AnswerWithoutAKeyIsAnErrorThatKeepsTheIds(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		write(w, 200, fixture(t, "account_created_nokey.json"))
	}))
	defer srv.Close()
	c, _ := asaas.New(asaas.Config{BaseURL: srv.URL + "/v3", ParentKey: charge.NewSecret(parentKey)})
	acc, err := c.CreateAccount(t.Context(), accountInput())
	if err == nil || acc.ProviderAccountID == "" || !acc.APIKey.IsZero() {
		t.Errorf("CreateAccount = %+v, %v; want an error and the ids", acc, err)
	}
}

func TestCreateAccount_SendsTheWebhookTheSiteAndTheParentKey(t *testing.T) {
	t.Parallel()
	f := newFixtureServer(t)
	if _, err := f.client(t).CreateAccount(t.Context(), accountInput()); err != nil {
		t.Fatal(err)
	}
	req := f.last("POST", "/v3/accounts")
	if req.Header.Get("access_token") != parentKey || req.Header.Get("User-Agent") != "Encomendo/1.0" || req.Header.Get("Content-Type") != "application/json" {
		t.Errorf("headers = %v", req.Header)
	}
	body := req.json(t)
	if body["site"] != "https://motopecas.encomendo.com.br" || body["incomeValue"] != 25000.0 || body["cpfCnpj"] != storeCPF {
		t.Errorf("body = %v", body)
	}
	hooks := body["webhooks"].([]any)
	if len(hooks) != 1 {
		t.Fatalf("webhooks = %v", hooks)
	}
	h := hooks[0].(map[string]any)
	events := h["events"].([]any)
	if h["url"] != "https://api.encomendo.com.br/api/v1/webhooks/asaas/ref" || h["authToken"] != hookTok || h["sendType"] != "SEQUENTIALLY" ||
		h["enabled"] != true || h["interrupted"] != false || len(events) != len(asaas.HandledEvents()) {
		t.Errorf("webhook = %v", h)
	}
}

func TestAccountStatus_Mapping(t *testing.T) {
	t.Parallel()
	tests := map[string]charge.AccountState{
		"approved":          charge.AccountApproved,
		"rejected":          charge.AccountRejected,
		"awaiting_approval": charge.AccountUnderReview,
		"pending_documents": charge.AccountAwaitingDocuments,
		"pending_in_review": charge.AccountUnderReview,
		"pending_all":       charge.AccountAwaitingDocuments,
	}
	for file, want := range tests {
		t.Run(file, func(t *testing.T) {
			t.Parallel()
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("access_token") != storeKey {
					t.Errorf("access_token = %q, want the store's key", r.Header.Get("access_token"))
				}
				write(w, 200, fixture(t, "account_status_"+file+".json"))
			}))
			defer srv.Close()
			c, _ := asaas.New(asaas.Config{BaseURL: srv.URL + "/v3"})
			got, err := c.AccountStatus(t.Context(), charge.NewSecret(storeKey))
			if err != nil || got.State != want {
				t.Errorf("AccountStatus = %+v, %v; want %s", got, err, want)
			}
		})
	}
}

func TestAccountFees(t *testing.T) {
	t.Parallel()
	serve := func(status int, body string) *asaas.Client {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { write(w, status, []byte(body)) }))
		t.Cleanup(srv.Close)
		c, _ := asaas.New(asaas.Config{BaseURL: srv.URL + "/v3", Now: func() time.Time { return testNow }})
		return c
	}
	key := charge.NewSecret(storeKey)

	// Present: the public rates, the expired discount ignored.
	got, err := serve(200, string(fixture(t, "fees.json"))).AccountFees(t.Context(), key)
	if want := (charge.Fees{CardFixedCents: 49, CardOneBP: 299, CardUpToSixBP: 349, CardUpToTwelveBP: 399, AnticipationOneBP: 249, AnticipationInstallmentBP: 200}); err != nil || got != want {
		t.Errorf("fees = %+v, %v; want %+v", got, err, want)
	}
	// A discount that has not expired is the rate in force.
	got, _ = serve(200, string(fixture(t, "fees_discounted.json"))).AccountFees(t.Context(), key)
	if want := (charge.Fees{CardFixedCents: 49, CardOneBP: 199, CardUpToSixBP: 249, CardUpToTwelveBP: 299}); got != want {
		t.Errorf("discounted fees = %+v, want %+v", got, want)
	}
	// Absent: no card section, a 404 and a 403 are all "unsupported".
	for name, c := range map[string]*asaas.Client{
		"no card section": serve(200, string(fixture(t, "fees_no_card.json"))),
		"404":             serve(404, `{}`),
		"403":             serve(403, `{}`),
	} {
		if _, err := c.AccountFees(t.Context(), key); !errors.Is(err, charge.ErrUnsupported) {
			t.Errorf("%s: AccountFees error = %v, want ErrUnsupported", name, err)
		}
	}
	if _, err := serve(500, `{}`).AccountFees(t.Context(), key); !errors.Is(err, charge.ErrProviderUnavailable) {
		t.Errorf("500: AccountFees error = %v, want ErrProviderUnavailable", err)
	}
}

func card(n int, cents, fee int64) charge.PaymentInput {
	return charge.PaymentInput{
		CustomerID: "cus_000005219613", Method: charge.MethodCard, AmountCents: cents, Installments: n,
		Description: "Pedido P-0231", ExternalReference: "order:3f2a",
		Split:      charge.Split{WalletID: encomendoWallet, FeeCents: fee, Description: "Taxa do Encomendo"},
		SuccessURL: "https://motopecas.encomendo.com.br/minhas-encomendas/P-0231",
	}
}

func TestCreatePayment_RequestShape(t *testing.T) {
	t.Parallel()
	tests := map[string]struct {
		in         charge.PaymentInput
		wantBilled string
		wantFields map[string]any // what the body must say
		absent     []string       // what it must not carry
		splitField string
		splitValue any
	}{
		"pix": {
			in: func() charge.PaymentInput { p := card(1, 18990, 190); p.Method = charge.MethodPix; return p }(), wantBilled: "PIX",
			wantFields: map[string]any{"value": 189.9, "dueDate": "2026-12-02", "externalReference": "order:3f2a"},
			absent:     []string{"installmentCount", "totalValue"}, splitField: "fixedValue", splitValue: 1.9,
		},
		"card in full": {
			in: card(1, 18990, 190), wantBilled: "CREDIT_CARD",
			wantFields: map[string]any{"value": 189.9}, absent: []string{"installmentCount", "totalValue"},
			splitField: "fixedValue", splitValue: 1.9,
		},
		"card in 12x": {
			in: card(12, 20000, 200), wantBilled: "CREDIT_CARD",
			wantFields: map[string]any{"installmentCount": 12.0, "totalValue": 200.0}, absent: []string{"value"},
			splitField: "totalFixedValue", splitValue: 2.0,
		},
		"card in 2x": {
			in: card(2, 10001, 100), wantBilled: "CREDIT_CARD",
			wantFields: map[string]any{"installmentCount": 2.0, "totalValue": 100.01}, absent: []string{"value"},
			splitField: "totalFixedValue", splitValue: 1.0,
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newFixtureServer(t)
			if _, err := f.client(t).CreatePayment(t.Context(), charge.NewSecret(storeKey), tt.in); err != nil {
				t.Fatal(err)
			}
			req := f.last("POST", "/v3/payments")
			if req.Header.Get("access_token") != storeKey {
				t.Errorf("access_token = %q, want the store's key", req.Header.Get("access_token"))
			}
			body := req.json(t)
			if body["billingType"] != tt.wantBilled || body["customer"] != "cus_000005219613" {
				t.Errorf("body = %v", body)
			}
			for k, v := range tt.wantFields {
				if body[k] != v {
					t.Errorf("%s = %v, want %v", k, body[k], v)
				}
			}
			for _, k := range tt.absent {
				if _, ok := body[k]; ok {
					t.Errorf("body carries %q: %v", k, body)
				}
			}
			split := body["split"].([]any)[0].(map[string]any)
			other := map[string]string{"fixedValue": "totalFixedValue", "totalFixedValue": "fixedValue"}[tt.splitField]
			if split[tt.splitField] != tt.splitValue || split["walletId"] != encomendoWallet {
				t.Errorf("split = %v, want %s %v", split, tt.splitField, tt.splitValue)
			}
			if _, ok := split[other]; ok {
				t.Errorf("split carries %s too: %v", other, split)
			}
			cb := body["callback"].(map[string]any)
			if cb["successUrl"] != tt.in.SuccessURL || cb["autoRedirect"] != true {
				t.Errorf("callback = %v", cb)
			}
			if !strings.Contains(string(req.Body), `"value":189.90`) && tt.wantBilled == "PIX" {
				t.Errorf("the value was not written with two decimals: %s", req.Body)
			}
		})
	}
}

func TestCreatePayment_DueDate(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		due  time.Time
		want string
	}{
		"not given":     {time.Time{}, "2026-12-02"},
		"in the past":   {time.Date(2026, 11, 20, 0, 0, 0, 0, zone), "2026-12-02"},
		"today late":    {time.Date(2026, 12, 2, 23, 0, 0, 0, zone), "2026-12-02"},
		"in three days": {time.Date(2026, 12, 5, 0, 0, 0, 0, zone), "2026-12-05"},
		"utc evening":   {time.Date(2026, 12, 3, 1, 0, 0, 0, time.UTC), "2026-12-02"}, // 22:00 in Brasília
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newFixtureServer(t)
			in := card(1, 18990, 190)
			in.DueDate = tt.due
			if _, err := f.client(t).CreatePayment(t.Context(), charge.NewSecret(storeKey), in); err != nil {
				t.Fatal(err)
			}
			if got := f.last("POST", "/v3/payments").json(t)["dueDate"]; got != tt.want {
				t.Errorf("dueDate = %v, want %s", got, tt.want)
			}
		})
	}
}

func TestCreatePayment_RetriesWithoutTheReturnURLWhenAsaasRefusesIt(t *testing.T) {
	t.Parallel()
	var calls atomic.Int32
	var bodies []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		b := new(strings.Builder)
		_, _ = fmt.Fprint(b, readAll(r))
		bodies = append(bodies, b.String())
		if strings.Contains(b.String(), "successUrl") {
			write(w, 400, fixture(t, "error_callback.json"))
			return
		}
		write(w, 200, fixture(t, "payment_card1x_pending.json"))
	}))
	defer srv.Close()
	c, _ := asaas.New(asaas.Config{BaseURL: srv.URL + "/v3", Now: func() time.Time { return testNow }})
	p, err := c.CreatePayment(t.Context(), charge.NewSecret(storeKey), card(1, 18990, 190))
	if err != nil || !p.ReturnDropped || p.InvoiceURL == "" || calls.Load() != 2 {
		t.Fatalf("CreatePayment = %+v, %v after %d calls; want the second try to succeed with ReturnDropped", p, err, calls.Load())
	}
	if strings.Contains(bodies[1], "callback") {
		t.Errorf("the second try still carries the callback: %s", bodies[1])
	}
}

func TestCreatePayment_OtherRefusalsAreNotRetried(t *testing.T) {
	t.Parallel()
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		write(w, 400, fixture(t, "error_split_disabled.json"))
	}))
	defer srv.Close()
	c, _ := asaas.New(asaas.Config{BaseURL: srv.URL + "/v3", Now: func() time.Time { return testNow }})
	_, err := c.CreatePayment(t.Context(), charge.NewSecret(storeKey), card(1, 18990, 190))
	var refused *charge.RefusedError
	if !errors.As(err, &refused) || calls.Load() != 1 || refused.Codes[0] != "invalid_action" {
		t.Fatalf("error = %v after %d calls", err, calls.Load())
	}
	if !strings.Contains(refused.Message(), "Split de pagamento está desabilitada") {
		t.Errorf("Message() = %q", refused.Message())
	}
}

func TestRefundPayment_RequestShape(t *testing.T) {
	t.Parallel()
	f := newFixtureServer(t)
	key := charge.NewSecret(storeKey)
	f.pay("pay_080225913252")
	_, err := f.client(t).RefundPayment(t.Context(), key, "pay_080225913252", charge.RefundInput{
		AmountCents: 9495, Description: "Valor a mais",
		SplitRefunds: []charge.SplitRefund{{SplitID: "fd41396a-7453-47d0-9411-c8543522591d", AmountCents: 95}},
	})
	if err != nil {
		t.Fatal(err)
	}
	body := f.last("POST", "/v3/payments/pay_080225913252/refund").json(t)
	sr := body["splitRefunds"].([]any)[0].(map[string]any)
	if body["value"] != 94.95 || body["description"] != "Valor a mais" || sr["id"] != "fd41396a-7453-47d0-9411-c8543522591d" || sr["value"] != 0.95 {
		t.Errorf("body = %v", body)
	}
	// A full refund sends no value and no splitRefunds.
	if _, err := f.client(t).RefundPayment(t.Context(), key, "pay_080225913252", charge.RefundInput{}); err != nil {
		t.Fatal(err)
	}
	full := f.last("POST", "/v3/payments/pay_080225913252/refund").json(t)
	if _, ok := full["value"]; ok || full["splitRefunds"] != nil {
		t.Errorf("a full refund sends %v", full)
	}
}

func TestListInstallmentPayments_PagesThrough(t *testing.T) {
	t.Parallel()
	var offsets []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		offsets = append(offsets, r.URL.Query().Get("offset")+"/"+r.URL.Query().Get("limit"))
		if r.URL.Query().Get("offset") == "0" {
			write(w, 200, []byte(`{"hasMore":true,"data":[{"id":"pay_b","installmentNumber":"2","value":10},{"id":"pay_a","installmentNumber":1,"value":10}]}`))
			return
		}
		write(w, 200, []byte(`{"hasMore":false,"data":[{"id":"pay_c","installmentNumber":3,"value":10.5}]}`))
	}))
	defer srv.Close()
	c, _ := asaas.New(asaas.Config{BaseURL: srv.URL + "/v3"})
	got, err := c.ListInstallmentPayments(t.Context(), charge.NewSecret(storeKey), "inst-1")
	if err != nil || len(got) != 3 || got[0].ID != "pay_a" || got[1].ID != "pay_b" || got[2].AmountCents != 1050 {
		t.Fatalf("list = %+v, %v", got, err)
	}
	if strings.Join(offsets, ",") != "0/100,100/100" {
		t.Errorf("pages asked = %v", offsets)
	}
}

func TestErrors_MapToSentinels(t *testing.T) {
	t.Parallel()
	tests := map[string]struct {
		status int
		body   string
		want   error
	}{
		"400":                    {400, `{"errors":[{"code":"invalid_value","description":"Valor inválido"}]}`, charge.ErrProviderRefused},
		"400, no body":           {400, `<html>`, charge.ErrProviderRefused},
		"401":                    {401, `{"errors":[{"code":"invalid_access_token","description":"x"}]}`, charge.ErrProviderUnauthorized},
		"403":                    {403, `{}`, charge.ErrProviderUnauthorized},
		"404":                    {404, `{}`, charge.ErrNotFound},
		"429":                    {429, `{}`, charge.ErrProviderUnavailable},
		"500":                    {500, `oops`, charge.ErrProviderUnavailable},
		"502":                    {502, ``, charge.ErrProviderUnavailable},
		"a 200 that is not JSON": {200, `<html>maintenance</html>`, charge.ErrProviderUnavailable},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { write(w, tt.status, []byte(tt.body)) }))
			defer srv.Close()
			c, _ := asaas.New(asaas.Config{BaseURL: srv.URL + "/v3", RetryDelay: func(int) time.Duration { return 0 }})
			key := charge.NewSecret(storeKey)
			_, err := c.GetPayment(t.Context(), key, "pay_1")
			if !errors.Is(err, tt.want) {
				t.Errorf("GetPayment error = %v, want %v", err, tt.want)
			}
			if errors.Is(err, charge.ErrProviderRefused) && !strings.Contains(err.Error(), "refused") {
				t.Errorf("error text = %v", err)
			}
			if errors.Is(err, charge.ErrNotFound) && !errors.Is(err, errNotFoundShared) {
				t.Errorf("a 404 should match shared.ErrNotFound: %v", err)
			}
		})
	}
}

func TestReads_AreRetriedAndWritesAreNot(t *testing.T) {
	t.Parallel()
	var gets, posts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			if gets.Add(1) < 3 {
				write(w, 503, []byte(`{}`))
				return
			}
			write(w, 200, fixture(t, "payment_pix_pending.json"))
			return
		}
		posts.Add(1)
		write(w, 500, []byte(`{}`))
	}))
	defer srv.Close()
	c, _ := asaas.New(asaas.Config{BaseURL: srv.URL + "/v3", RetryDelay: func(int) time.Duration { return 0 }, Now: func() time.Time { return testNow }})
	key := charge.NewSecret(storeKey)
	if p, err := c.GetPayment(t.Context(), key, "pay_080225913252"); err != nil || p.ID == "" || gets.Load() != 3 {
		t.Fatalf("GetPayment after two 503s = %+v, %v after %d tries", p, err, gets.Load())
	}
	if _, err := c.CreatePayment(t.Context(), key, card(1, 18990, 190)); !errors.Is(err, charge.ErrProviderUnavailable) || posts.Load() != 1 {
		t.Errorf("CreatePayment on a 500 = %v after %d tries; want one try and ErrProviderUnavailable", err, posts.Load())
	}
	// A bounded number of tries on a read that keeps failing.
	gets.Store(-100)
	if _, err := c.GetPayment(t.Context(), key, "x"); !errors.Is(err, charge.ErrProviderUnavailable) {
		t.Errorf("error = %v", err)
	}
	if n := gets.Load() + 100; n != asaas.DefaultReadAttempts {
		t.Errorf("a failing read was sent %d times, want %d", n, asaas.DefaultReadAttempts)
	}
}

func TestRateLimit_IsNotRetried(t *testing.T) {
	t.Parallel()
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { calls.Add(1); write(w, 429, []byte(`{}`)) }))
	defer srv.Close()
	c, _ := asaas.New(asaas.Config{BaseURL: srv.URL + "/v3", RetryDelay: func(int) time.Duration { return 0 }})
	if _, err := c.GetPayment(t.Context(), charge.NewSecret(storeKey), "p"); !errors.Is(err, charge.ErrProviderUnavailable) || calls.Load() != 1 {
		t.Errorf("429 = %v after %d calls, want ErrProviderUnavailable after one", err, calls.Load())
	}
}

func TestTimeouts_AreUnavailable(t *testing.T) {
	t.Parallel()
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()
	defer close(release)
	c, _ := asaas.New(asaas.Config{
		BaseURL: srv.URL + "/v3", ReadTimeout: 30 * time.Millisecond, WriteTimeout: 30 * time.Millisecond, ReadAttempts: 2,
		RetryDelay: func(int) time.Duration { return 0 }, Now: func() time.Time { return testNow },
	})
	key := charge.NewSecret(storeKey)
	start := time.Now()
	_, err := c.GetPayment(t.Context(), key, "p")
	if !errors.Is(err, charge.ErrProviderUnavailable) || !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("read timeout = %v, want ErrProviderUnavailable wrapping the deadline", err)
	}
	if _, err := c.CreatePayment(t.Context(), key, card(1, 18990, 190)); !errors.Is(err, charge.ErrProviderUnavailable) {
		t.Errorf("write timeout = %v", err)
	}
	if time.Since(start) > 3*time.Second {
		t.Error("the timeouts did not bound the calls")
	}
	// A refused connection is an outage too.
	dead := httptest.NewServer(http.NotFoundHandler())
	dead.Close()
	c2, _ := asaas.New(asaas.Config{BaseURL: dead.URL + "/v3", ReadAttempts: 1})
	if _, err := c2.GetPayment(t.Context(), key, "p"); !errors.Is(err, charge.ErrProviderUnavailable) {
		t.Errorf("connection refused = %v", err)
	}
}

func TestRequests_HaveNoBodyOnGetAndAUserAgent(t *testing.T) {
	t.Parallel()
	f := newFixtureServer(t)
	c := f.client(t)
	key := charge.NewSecret(storeKey)
	if _, err := c.GetPayment(t.Context(), key, "pay_080225913252"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.AccountStatus(t.Context(), key); err != nil {
		t.Fatal(err)
	}
	for _, r := range f.requests {
		if r.Method == "GET" && len(r.Body) != 0 {
			t.Errorf("GET %s carries a body", r.Path)
		}
		if r.Header.Get("User-Agent") != asaas.UserAgent || strings.ContainsAny(asaas.UserAgent, "@ ") {
			t.Errorf("User-Agent = %q", r.Header.Get("User-Agent"))
		}
	}
}

func TestOpaqueIDsAreEscapedAndKept(t *testing.T) {
	t.Parallel()
	var path string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.EscapedPath()
		write(w, 200, []byte(`{"id":"pay_1_a1B2c3D4e5F6g7","installment":"evt&1/2","value":1}`))
	}))
	defer srv.Close()
	c, _ := asaas.New(asaas.Config{BaseURL: srv.URL + "/v3"})
	p, err := c.GetPayment(t.Context(), charge.NewSecret(storeKey), "pay_1_a1B2c3D4e5F6g7/../x")
	if err != nil || p.ID != "pay_1_a1B2c3D4e5F6g7" || p.InstallmentID != "evt&1/2" {
		t.Fatalf("payment = %+v, %v", p, err)
	}
	if strings.Contains(path, "/../") {
		t.Errorf("an id escaped its path segment: %s", path)
	}
}

func TestNoSecretReachesAnErrorString(t *testing.T) {
	t.Parallel()
	// A server that echoes everything it was sent back in a refusal, then
	// goes down, covers the paths a secret could leak through.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/v3/customers") {
			write(w, 400, fixture(t, "error_echoes_document.json"))
			return
		}
		desc := fmt.Sprintf("recusado: %s %s", r.Header.Get("access_token"), readAll(r))
		echo, _ := json.Marshal(map[string]any{"errors": []map[string]string{{"code": "invalid_x", "description": desc}}})
		write(w, 400, echo)
	}))
	defer srv.Close()
	c, _ := asaas.New(asaas.Config{BaseURL: srv.URL + "/v3", ParentKey: charge.NewSecret(parentKey), Now: func() time.Time { return testNow }})
	key := charge.NewSecret(storeKey)
	ctx := t.Context()
	var errs []error
	_, err := c.CreateAccount(ctx, accountInput())
	errs = append(errs, err)
	_, err = c.CreateCustomer(ctx, key, charge.CustomerInput{Name: "Marcelo", CPFCNPJ: charge.NewSecret(payerCPF)})
	errs = append(errs, err)
	_, err = c.CreatePayment(ctx, key, card(1, 18990, 190))
	errs = append(errs, err)
	_, err = c.AccountStatus(ctx, key)
	errs = append(errs, err)
	_, err = c.RefundPayment(ctx, key, "pay_1", charge.RefundInput{AmountCents: 1})
	errs = append(errs, err)
	for i, err := range errs {
		if !errors.Is(err, charge.ErrProviderRefused) {
			t.Errorf("call %d: error = %v, want a refusal", i, err)
			continue
		}
		shown := err.Error()
		var refused *charge.RefusedError
		if errors.As(err, &refused) {
			shown += " " + refused.Message()
		}
		for _, s := range secrets {
			if strings.Contains(shown, s) {
				t.Errorf("call %d: the error shows %q: %s", i, s, shown)
			}
		}
	}
	// And the same for an outage, whose cause is a transport error.
	srv.Close()
	_, err = c.CreateAccount(ctx, accountInput())
	for _, s := range secrets {
		if err != nil && strings.Contains(err.Error(), s) {
			t.Errorf("the outage error shows %q: %v", s, err)
		}
	}
}

func TestLogsNameNoSecret(t *testing.T) {
	t.Parallel()
	f := newFixtureServer(t)
	var out strings.Builder
	log := newTextLogger(&out)
	c := f.client(t, func(cfg *asaas.Config) { cfg.Log = log })
	if _, err := c.CreateAccount(t.Context(), accountInput()); err != nil {
		t.Fatal(err)
	}
	if _, err := c.CreateCustomer(t.Context(), charge.NewSecret(storeKey), charge.CustomerInput{Name: "M", CPFCNPJ: charge.NewSecret(payerCPF)}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "/accounts") {
		t.Fatalf("expected a log line, got %q", out.String())
	}
	for _, s := range secrets {
		if strings.Contains(out.String(), s) {
			t.Errorf("the log shows %q", s)
		}
	}
}

func TestNew_RejectsABadBaseURL(t *testing.T) {
	t.Parallel()
	for _, u := range []string{"", "api.asaas.com/v3", "ftp://x", "http://"} {
		if _, err := asaas.New(asaas.Config{BaseURL: u}); err == nil {
			t.Errorf("New accepted %q", u)
		}
	}
}

func TestCreateCustomer_NeedsADocument(t *testing.T) {
	t.Parallel()
	f := newFixtureServer(t)
	_, err := f.client(t).CreateCustomer(t.Context(), charge.NewSecret(storeKey), charge.CustomerInput{Name: "Sem documento"})
	if !errors.Is(err, charge.ErrProviderRefused) || f.count("POST", "/v3/customers") != 0 {
		t.Errorf("error = %v with %d calls; want a local refusal", err, f.count("POST", "/v3/customers"))
	}
}

func TestHandledEvents(t *testing.T) {
	t.Parallel()
	want := []string{
		"PAYMENT_CONFIRMED", "PAYMENT_RECEIVED", "PAYMENT_OVERDUE", "PAYMENT_DELETED", "PAYMENT_REFUNDED",
		"PAYMENT_PARTIALLY_REFUNDED", "PAYMENT_REFUND_IN_PROGRESS", "PAYMENT_CHARGEBACK_REQUESTED",
		"PAYMENT_CHARGEBACK_DISPUTE", "PAYMENT_AWAITING_CHARGEBACK_REVERSAL", "ACCOUNT_STATUS_GENERAL_APPROVAL_APPROVED",
	}
	for _, e := range want {
		if !asaas.IsHandledEvent(e) {
			t.Errorf("%s is not handled (plan: webhook events handled)", e)
		}
	}
}
