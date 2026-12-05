package handler_test

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/handler"
	"github.com/bergsantana/encomendo/backend/internal/adapter/http/handler/dto"
	"github.com/bergsantana/encomendo/backend/internal/adapter/http/ratelimit"
	"github.com/bergsantana/encomendo/backend/internal/app/clientarea"
	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	orderfake "github.com/bergsantana/encomendo/backend/internal/app/order/fake"
	apportal "github.com/bergsantana/encomendo/backend/internal/app/portal"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	sharedfake "github.com/bergsantana/encomendo/backend/internal/app/shared/fake"
	"github.com/bergsantana/encomendo/backend/internal/app/storefront"
	storefake "github.com/bergsantana/encomendo/backend/internal/app/storefront/fake"
	apptenancy "github.com/bergsantana/encomendo/backend/internal/app/tenancy"
	"github.com/bergsantana/encomendo/backend/internal/domain/catalog"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/portal"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/testkit"
)

// surface is the real store page, order and Minhas encomendas use cases over
// fakes, behind the real handlers: what a visitor, a tracking page and a
// client account get, with a supplier and a cost in the data underneath.
type surface struct {
	t      *testing.T
	tenant shared.TenantID
	item   shared.ItemID
	clock  *sharedfake.Clock
	ids    *sharedfake.IDs
	orders *apporder.Service
	// system records the Asaas payments, as the worker does.
	system *apporder.System
	mux    *http.ServeMux
	// seen is every byte the visitor was answered, headers included.
	seen     strings.Builder
	expected []string
}

const (
	surfaceSupplier = "Couros Paulista"
	surfaceBackup   = "Couros Rio"
)

func newSurface(t *testing.T) *surface {
	t.Helper()
	clock := sharedfake.NewClock(time.Date(2026, 12, 1, 15, 0, 0, 0, time.UTC))
	ids := sharedfake.NewIDs(clock)
	s := &surface{t: t, tenant: shared.TenantID(ids.NewID()), clock: clock, ids: ids}
	loc, err := time.LoadLocation("America/Sao_Paulo")
	if err != nil {
		t.Fatal(err)
	}
	repo, items := orderfake.NewOrders(), orderfake.NewCatalog()
	customers := orderfake.NewCustomers(ids.NewID)
	workflows := orderfake.NewWorkflows(testkit.Preset(t, testkit.PresetEncomendaMontagem))
	facts := orderfake.NewStore(apporder.StoreFacts{
		Name: "Alta RPM", Slug: "altarpm", WhatsApp: "5592991234567", Currency: "BRL",
		AsksDeposit: true, DepositPercent: 50, AssemblyDays: 3, SafetyMarginDays: 2, Location: loc,
	})
	stock, measures, tx, events := orderfake.NewStockReserver(), orderfake.NewMeasurements(), sharedfake.NewTxManager(), sharedfake.NewEvents()
	// The store's Asaas account is approved, so its page takes orders (ADR
	// 0048 choice I).
	online := orderfake.NewOnline()
	online.Set(s.tenant, true)
	s.orders, err = apporder.NewService(apporder.Deps{
		Stock: stock, Repo: repo, Measurements: measures, Catalog: items, Customers: customers, Workflows: workflows, Store: facts,
		Tracking: orderfake.Tracking{}, WhatsApp: orderfake.WhatsApp{}, Idempotency: sharedfake.NewIdempotency(clock),
		Secrets: sharedfake.NewSecrets(), Tx: tx, Events: events, Clock: clock, IDs: ids, Online: online,
	})
	if err != nil {
		t.Fatal(err)
	}
	s.system, err = apporder.NewSystem(apporder.SystemDeps{
		Repo: repo, Measurements: measures, Catalog: items, Stock: stock, Workflows: workflows, Store: facts,
		Tx: tx, Events: events, Clock: clock, IDs: ids,
	})
	if err != nil {
		t.Fatal(err)
	}
	repo.Link(workflows, customers)
	repo.LinkStore(facts)
	repo.SetStore(s.tenant, apporder.ClientStore{
		Name: "Alta RPM", Slug: "altarpm", PickupAddress: "Av. Djalma Batista, 100", WhatsApp: "5592991234567",
	})
	cost, backupCost := testkit.BRL(t, 40_000), testkit.BRL(t, 45_000)
	s.item = shared.ItemID(ids.NewID())
	items.AddItem(orderfake.CatalogItem{
		ID: s.item, Name: "Banco de couro", Mode: catalog.ModeToOrder, Price: testkit.BRL(t, 100_000), LeadDays: 15,
		Sourcing: order.Sourcing{
			Supplier: shared.SupplierID(ids.NewID()), SupplierName: surfaceSupplier, Cost: &cost,
			Backup: &order.BackupSource{Supplier: shared.SupplierID(ids.NewID()), Name: surfaceBackup, LeadDays: 6, Cost: &backupCost},
		},
	})
	items.PublishItem(s.item)
	s.mux = s.routes(t)
	return s
}

// routes builds the store page and Minhas encomendas handlers over the real
// use cases: the store page's own data (name, photos) is a fake.
func (s *surface) routes(t *testing.T) *http.ServeMux {
	t.Helper()
	pages := storefake.NewPages()
	pages.Facts = apportal.PageFacts{
		Published: true, Name: "Alta RPM", Words: portal.GenericWords(), Colour: portal.Grafite, WhatsAppPhone: "5592991234567",
		Info: &portal.Info{Description: "Bancos de couro sob medida."},
	}
	uc := storefront.NewService(storefront.Deps{
		Pages: pages, Catalog: storefake.NewCatalog(), Orders: s.orders.Storefront(),
		Store:         &storefake.Store{Defaults: apptenancy.StoreDefaultsView{Slug: "altarpm", StoreName: "Alta RPM"}},
		Confirmations: &storefake.Confirmations{}, Links: storefake.Links{}, Limiter: storefake.NewLimiter(3), BaseDomain: "encomendo.com.br",
	})
	p, err := ratelimit.NewPseudonyms([]byte(strings.Repeat("k", ratelimit.MinKeyLength)))
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.DiscardHandler)
	store, err := handler.NewStore(handler.StoreDeps{UseCases: uc, Limiter: &spLimiter{}, Pseudonyms: p, Photos: &photoSigner{}, Log: log})
	if err != nil {
		t.Fatal(err)
	}
	mine, err := handler.NewClientOrders(handler.ClientOrdersDeps{
		UseCases: clientarea.NewService(s.orders), Links: ptLinks{}, Origins: dto.StoreOrigins{Template: "https://{slug}.encomendo.com.br"}, Log: log,
	})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	for pattern, fn := range map[string]http.HandlerFunc{
		"POST /api/v1/store/quote":               store.Quote,
		"POST /api/v1/store/orders":              store.Place,
		"GET /api/v1/store/track/{token}":        store.Track,
		"POST /api/v1/store/track/{token}/claim": store.Claim,
		"GET /api/v1/store/page":                 store.Page,
		"GET /api/v1/store/head":                 store.Head,
		"GET /api/v1/me/orders":                  mine.List,
		"GET /api/v1/me/orders/{orderId}":        mine.Get,
	} {
		mux.HandleFunc(pattern, fn)
	}
	return mux
}

// as is an actor of the store: nobody (a visitor), a client account in the
// store page scope, or the same account in the client area's own scope.
type actor int

const (
	visitor actor = iota
	clientOnStore
	clientArea
)

// call sends a request as who, checks it against the contract, and keeps
// every byte of the answer for the leak scan.
func (s *surface) call(who actor, method, path, body string, headers map[string]string) *httptest.ResponseRecorder {
	s.t.Helper()
	var r *http.Request
	if body == "" {
		r = httptest.NewRequest(method, path, nil)
	} else {
		r = httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		r.Header.Set(k, v)
	}
	ctx := r.Context()
	if who != clientArea {
		ctx = appshared.WithScope(ctx, appshared.Scope{TenantID: s.tenant, Store: true})
	}
	if who != visitor {
		p, err := shared.NewClientPrincipal(clientID)
		if err != nil {
			s.t.Fatal(err)
		}
		ctx = authz.WithPrincipal(ctx, p)
	}
	r = r.WithContext(ctx)
	rec := httptest.NewRecorder()
	s.mux.ServeHTTP(rec, r)
	checkContract(s.t, r, rec)
	s.seen.WriteString(path + "\n")
	for k, v := range rec.Header() {
		s.seen.WriteString(k + ": " + strings.Join(v, ",") + "\n")
	}
	s.seen.Write(rec.Body.Bytes())
	s.seen.WriteString("\n")
	return rec
}

func (s *surface) json(rec *httptest.ResponseRecorder) map[string]any {
	s.t.Helper()
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		s.t.Fatalf("not JSON: %s", rec.Body.String())
	}
	return out
}

func (s *surface) staff(role shared.Role) context.Context {
	s.t.Helper()
	p, err := shared.NewBackofficePrincipal(shared.UserID(s.ids.NewID()), s.tenant, role)
	if err != nil {
		s.t.Fatal(err)
	}
	return authz.WithPrincipal(context.Background(), p)
}

var trackingToken = regexp.MustCompile(`/p/([A-Za-z0-9_-]{43})`)

// What a visitor is answered holds none of what the store keeps for itself:
// the supplier's name (the main one and the backup), the cost, "Pode
// atrasar", an alert, or an item's expected date. The order is placed on the
// store page, paid and made late by the team, then read as tracking, as
// Minhas encomendas, and as the page's head (docs/product/design-document.md,
// System rules; backend/CLAUDE.md, Client visibility).
func TestStoreSurface_RealServicesWithFakes(t *testing.T) {
	t.Parallel()
	s := newSurface(t)

	quote := s.call(visitor, "POST", "/api/v1/store/quote", `{"lines":[{"itemId":"`+s.item.String()+`","quantity":1}],"handover":"pickup"}`, nil)
	if quote.Code != 200 {
		t.Fatalf("quote = %d %s", quote.Code, quote.Body.String())
	}
	q := s.json(quote)
	total := q["total"].(map[string]any)["cents"].(float64)
	body, err := json.Marshal(map[string]any{
		"lines": []any{map[string]any{"itemId": s.item.String(), "quantity": 1}}, "handover": "pickup",
		"contact": map[string]any{
			"name": "Maria Souza", "phone": "5592988887777", "email": "maria@example.com",
			"document": map[string]any{"kind": "cpf", "value": "529.982.247-25"},
		},
		"expected": map[string]any{"totalCents": total, "readyBy": q["readyBy"]},
	})
	if err != nil {
		t.Fatal(err)
	}
	placed := s.call(visitor, "POST", "/api/v1/store/orders", string(body), map[string]string{"Idempotency-Key": "surface-1"})
	if placed.Code != 201 {
		t.Fatalf("place = %d %s", placed.Code, placed.Body.String())
	}
	match := trackingToken.FindStringSubmatch(s.json(placed)["trackingUrl"].(string))
	if match == nil {
		t.Fatalf("no tracking link in %s", placed.Body.String())
	}
	token := match[1]
	number := s.json(placed)["number"].(string)

	// The sinal comes through Asaas, the only way a store page order is paid
	// (ADR 0048), and, a month and a half later, the supplier has not
	// delivered: the order is late.
	owner := s.staff(shared.RoleOwner)
	list, err := s.orders.List(owner, apporder.ListFilter{Scope: apporder.ScopeAll, Query: number}, shared.PageRequest{})
	if err != nil || len(list.Items) != 1 {
		t.Fatalf("staff list: %v %v", err, list)
	}
	staffView, err := s.orders.Get(owner, list.Items[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	sys, err := shared.NewSystemPrincipal(s.tenant)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.system.RecordOnlinePayment(authz.WithPrincipal(context.Background(), sys), apporder.OnlinePaymentInput{
		Tenant: s.tenant, Order: staffView.ID, Kind: order.PaymentDeposit, Amount: staffView.DepositOwed, Method: order.MethodPix,
		Charge: shared.ChargeID(s.ids.NewID()), Attempt: shared.ChargeAttemptID(s.ids.NewID()),
	}); err != nil {
		t.Fatalf("RecordOnlinePayment: %v", err)
	}
	s.clock.Advance(45 * 24 * time.Hour)
	late, err := s.orders.Get(owner, staffView.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !lateOrAtRisk(late) {
		t.Fatalf("the order is not late or at risk, so the scan proves nothing: %+v", late.Items)
	}
	s.secrets(late)

	track := s.call(visitor, "GET", "/api/v1/store/track/"+token, "", nil)
	if track.Code != 200 || !strings.Contains(track.Body.String(), number) {
		t.Fatalf("track = %d %s", track.Code, track.Body.String())
	}
	if c := s.call(clientOnStore, "POST", "/api/v1/store/track/"+token+"/claim", `{}`, nil); c.Code != 200 {
		t.Fatalf("claim = %d %s", c.Code, c.Body.String())
	}
	mine := s.call(clientArea, "GET", "/api/v1/me/orders", "", nil)
	if mine.Code != 200 || !strings.Contains(mine.Body.String(), number) {
		t.Fatalf("/me/orders = %d %s", mine.Code, mine.Body.String())
	}
	id := s.json(mine)["items"].([]any)[0].(map[string]any)["id"].(string)
	one := s.call(clientArea, "GET", "/api/v1/me/orders/"+id, "", nil)
	if one.Code != 200 || !strings.Contains(one.Body.String(), `"items":[{"name":"Banco de couro"`) {
		t.Fatalf("/me/orders/{id} = %d %s", one.Code, one.Body.String())
	}
	for _, path := range []string{"/api/v1/store/page", "/api/v1/store/head"} {
		if got := s.call(visitor, "GET", path, "", nil); got.Code != 200 {
			t.Fatalf("%s = %d", path, got.Code)
		}
	}
	s.scan()
}

// secretsOf is what the scan looks for: the suppliers' names, the costs, the
// words "Pode atrasar" and "Atrasada", every expected date, and anything of
// the store's own bill with Encomendo, which a client never learns (ADR
// 0049 section 8).
var secretWords = []string{
	surfaceSupplier, surfaceBackup, "Pode atrasar", "Atrasada", "at_risk", "atRisk", "alerts",
	"trialEndsAt", "graceEndsAt", "periodEnd", "cancelOn", "pendingChange", "feeBasisPoints", "tenant_unpaid",
	"plan_feature_unavailable", "assinatura", "fatura", "Pagamento pendente",
}

var (
	secretCosts = regexp.MustCompile(`(^|[^0-9])(40000|45000)([^0-9]|$)|400,00|450,00`)
)

// secrets records the staff view's expected dates, which no client answer
// may hold.
func (s *surface) secrets(v apporder.View) {
	s.t.Helper()
	s.expected = s.expected[:0]
	for _, it := range v.Items {
		s.expected = append(s.expected, it.Expected.String())
	}
	if len(s.expected) == 0 {
		s.t.Fatal("the staff view has no expected date to look for")
	}
}

func (s *surface) scan() {
	s.t.Helper()
	all := s.seen.String()
	if all == "" {
		s.t.Fatal("nothing was answered")
	}
	for _, w := range secretWords {
		if strings.Contains(strings.ToLower(all), strings.ToLower(w)) {
			s.t.Errorf("an answer holds %q", w)
		}
	}
	if m := secretCosts.FindString(all); m != "" {
		s.t.Errorf("an answer holds a cost: %q", m)
	}
	for _, d := range s.expected {
		if d != "" && strings.Contains(all, d) {
			s.t.Errorf("an answer holds the expected date %s", d)
		}
	}
}

func lateOrAtRisk(v apporder.View) bool {
	for _, it := range v.Items {
		if len(it.Alerts) > 0 {
			return true
		}
	}
	return false
}
