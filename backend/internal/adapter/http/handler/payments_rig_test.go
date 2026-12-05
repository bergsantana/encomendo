package handler_test

import (
	"context"
	"crypto/sha256"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/handler"
	appcharge "github.com/bergsantana/encomendo/backend/internal/app/charge"
	"github.com/bergsantana/encomendo/backend/internal/app/charge/fake"
	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	sharedfake "github.com/bergsantana/encomendo/backend/internal/app/shared/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// The CPFs of the payments tests: valid check digits, and never in an answer
// or a log line.
const (
	payOwnerCPF = "529.982.247-25"
	payPayerCPF = "249.715.637-92"
)

// payFixture is the online payment handlers over the real charge use cases
// and their fakes, so a role gets the use case's own 403 and an Asaas
// failure the use case's own problem. The store is the tenant of the other
// handler tests, and each test has a store of its own.
type payFixture struct {
	t        *testing.T
	clock    *sharedfake.Clock
	ids      *sharedfake.IDs
	svc      *appcharge.Service
	provider *fake.Provider
	ledger   *fake.Ledger
	orders   *fake.Orders
	admin    *handler.Payments
	store    *handler.StorePayments
	logs     *strings.Builder
	links    *chargeLinks
}

// chargeLinks is the ChargeLinks of the fixture: it keeps what each call
// asked for.
type chargeLinks struct {
	asks []apporder.ChargeAsk
	err  error
}

func (l *chargeLinks) SendChargeLink(_ context.Context, id shared.OrderID, ask apporder.ChargeAsk) (apporder.LinkView, error) {
	l.asks = append(l.asks, ask)
	return apporder.LinkView{TrackingURL: "https://altarpm.encomendo.test/p/new", WhatsAppURL: "https://wa.me/5592981234567?text=Pague"}, l.err
}

func newPayFixture(t *testing.T) *payFixture {
	t.Helper()
	clock := sharedfake.NewClock(time.Date(2026, 12, 2, 15, 0, 0, 0, time.UTC))
	ids := sharedfake.NewIDs(clock)
	f := &payFixture{
		t: t, clock: clock, ids: ids, provider: fake.NewProvider(clock), ledger: fake.NewLedger().WithClock(clock),
		orders: fake.NewOrders(ids), logs: &strings.Builder{}, links: &chargeLinks{},
	}
	rates, err := charge.NewRates([]charge.RateBand{{UpTo: 1, BasisPoints: 299}, {UpTo: 6, BasisPoints: 349}, {UpTo: 12, BasisPoints: 399}}, 49)
	if err != nil {
		t.Fatal(err)
	}
	anticipation, err := charge.NewAnticipationTable(200, 249)
	if err != nil {
		t.Fatal(err)
	}
	f.svc, err = appcharge.NewService(appcharge.Deps{
		Provider: f.provider, Vault: fake.Vault{}, Accounts: f.ledger.Accounts(), Charges: f.ledger.Charges(),
		StoreCharges: f.ledger.StoreCharges(), Reports: f.ledger.Reports(), Orders: f.orders,
		Store:   fake.Store{Value: appcharge.StoreFacts{Slug: "altarpm", Zone: time.FixedZone("BRT", -3*3600)}},
		Secrets: sharedfake.NewSecrets(), Idempotency: sharedfake.NewIdempotency(clock), Tx: sharedfake.NewTxManager(), Clock: clock, IDs: ids,
		Events: sharedfake.NewEvents(), Cache: sharedfake.NewCache(clock), Limiter: fake.NewLimiter(2), FallbackRates: rates, FallbackAnticipation: anticipation,
		WebhookBaseURL: "https://api.encomendo.test", StoreOrigin: func(slug string) string { return "https://" + slug + ".encomendo.test" },
		FeeWalletID: "wallet-encomendo",
	})
	if err != nil {
		t.Fatal(err)
	}
	// Every line the handlers log lands in f.logs, so a test can look for a CPF.
	log := slog.New(slog.NewJSONHandler(f.logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	if f.admin, err = handler.NewPayments(handler.PaymentsDeps{UseCases: f.svc, Links: f.links, Log: log}); err != nil {
		t.Fatal(err)
	}
	if f.store, err = handler.NewStorePayments(handler.StorePaymentsDeps{UseCases: f.svc.Storefront(), Log: log}); err != nil {
		t.Fatal(err)
	}
	return f
}

// adminRoutes are the admin payment routes, as the router mounts them.
func (f *payFixture) adminRoutes() map[string]http.HandlerFunc {
	const account = "/api/v1/admin/payments/account"
	const charges = "/api/v1/admin/orders/{orderId}/charges"
	p := f.admin
	return map[string]http.HandlerFunc{
		"GET " + account: p.GetAccount, "POST " + account: p.OpenAccount, "DELETE " + account: p.UnlinkAccount,
		"POST " + account + "/refresh":     p.RefreshAccount,
		"PUT " + account + "/anticipation": p.SetAnticipation, "PUT " + account + "/installment-cost": p.SetInstallmentCost,
		"PUT " + account + "/anticipation-payer": p.SetAnticipationPayer,
		"POST " + account + "/terms":             p.AcceptTerms, "GET /api/v1/admin/payments/fees": p.Fees,
		"GET /api/v1/admin/payments/attention": p.Attention,
		"GET " + charges:                       p.ListCharges, "POST " + charges: p.CreateCharge,
		"POST " + charges + "/{chargeId}/cancel": p.CancelCharge, "POST " + charges + "/{chargeId}/refund": p.RefundCharge,
		"POST " + charges + "/{chargeId}/tracking-link": p.SendChargeLink,
	}
}

// as sends a request as a member of the store with role, and checks the
// answer against the contract.
func (f *payFixture) as(role shared.Role, method, path, body string, headers ...string) *httptest.ResponseRecorder {
	f.t.Helper()
	h := map[string]string{}
	for i := 0; i+1 < len(headers); i += 2 {
		h[headers[i]] = headers[i+1]
	}
	return serveWith(f.t, f.adminRoutes(), puRequest{caller: staffIn(f.t, role), method: method, path: path, body: body, headers: h})
}

// asOwner sends a request as the store's owner.
func (f *payFixture) asOwner(method, path, body string, headers ...string) *httptest.ResponseRecorder {
	f.t.Helper()
	return f.as(shared.RoleOwner, method, path, body, headers...)
}

// systemCtx is the store's system, as the worker runs.
func (f *payFixture) systemCtx() context.Context {
	p, err := shared.NewSystemPrincipal(tenantID)
	if err != nil {
		f.t.Fatal(err)
	}
	return authz.WithPrincipal(context.Background(), p)
}

// pageCtx is a store page request of the store.
func (f *payFixture) pageCtx() context.Context {
	return appshared.WithScope(context.Background(), appshared.Scope{TenantID: tenantID, Store: true})
}

const payOpenBody = `{"terms":1,"name":"Moto Peças Ltda","email":"dono@motopecas.example","cpfCnpj":"529.982.247-25",` +
	`"birthDate":"1985-03-04","phone":"9232345678","mobilePhone":"92981234567","incomeCents":500000,` +
	`"street":"Rua das Flores","number":"123","district":"Centro","postalCode":"69000-000"}`

// approvedStore opens the store's account through the API and has Asaas
// approve it.
func (f *payFixture) approvedStore() {
	f.t.Helper()
	if rec := f.asOwner("POST", "/api/v1/admin/payments/account", payOpenBody); rec.Code != http.StatusCreated {
		f.t.Fatalf("open the account: %d %s", rec.Code, rec.Body.String())
	}
	if rec := f.asOwner("POST", "/api/v1/admin/payments/account/refresh", `{}`); rec.Code != http.StatusOK {
		f.t.Fatalf("approve the account: %d %s", rec.Code, rec.Body.String())
	}
}

// order is an order of the store, owing total with deposit of it owed, that
// the store page knows by token.
type payOrder struct {
	ID    shared.OrderID
	Token shared.Secret
}

func (f *payFixture) order(total, deposit int64) payOrder {
	f.t.Helper()
	id := shared.OrderID(f.ids.NewID())
	seed := f.ids.NewID()
	token := shared.Secret(sha256.Sum256(seed[:]))
	f.orders.SetDue(appcharge.OrderDue{
		Order: id, Number: "P-0231", CustomerName: "Maria Souza", Currency: "BRL", DepositOwed: payMoney(deposit), BalanceDue: payMoney(total), Total: payMoney(total),
		AwaitingDeposit: deposit > 0,
	})
	f.ledger.AddOrder(tenantID, id, token, total)
	return payOrder{ID: id, Token: token}
}

func payMoney(cents int64) shared.Money { return ctMoney(cents) }

func (o payOrder) chargesPath() string { return "/api/v1/admin/orders/" + o.ID.String() + "/charges" }

func (o payOrder) pagePath(tail string) string {
	return "/api/v1/store/track/" + o.Token.Reveal() + "/payment" + tail
}

// onPage sends a request to a store page payment route, from the store
// page's scope, and checks the answer against the contract.
func (f *payFixture) onPage(method, path, body string) *httptest.ResponseRecorder {
	f.t.Helper()
	mux := http.NewServeMux()
	const base = "/api/v1/store/track/{token}/payment"
	mux.HandleFunc("GET "+base, f.store.Get)
	mux.HandleFunc("POST "+base+"/pix", f.store.Pix)
	mux.HandleFunc("POST "+base+"/card", f.store.Card)
	mux.HandleFunc("POST "+base+"/check", f.store.Check)
	var r *http.Request
	if body == "" {
		r = httptest.NewRequest(method, path, nil)
	} else {
		r = httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
	}
	r = r.WithContext(f.pageCtx())
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, r)
	checkContract(f.t, r, rec)
	return rec
}

// payerBody is a valid payer for the Pix or card request, with extra JSON
// fields after it.
func payerBody(extra string) string {
	return `{"name":"Maria Souza","cpf":"` + payPayerCPF + `","email":"maria@example.com"` + extra + `}`
}

// firstProviderPayment returns the Asaas payment id of the newest attempt of
// any order, which the tests made by Pix (PixCode names the payment).
func (f *payFixture) firstProviderPayment() string {
	f.t.Helper()
	var id string
	for _, c := range f.provider.Calls() {
		if c.Method == "PixCode" {
			id = c.Arg
		}
	}
	if id == "" {
		f.t.Fatal("no Pix payment was made at Asaas")
	}
	return id
}
