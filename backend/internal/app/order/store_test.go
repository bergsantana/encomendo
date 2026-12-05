package order_test

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	"github.com/bergsantana/encomendo/backend/internal/app/order/fake"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/catalog"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/portal"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/workflow"
	"github.com/bergsantana/encomendo/backend/internal/testkit"
)

var _ apporder.ForStorefront = (*apporder.Storefront)(nil)

// storeHarness is the harness with the banco published on the store page
// and the store's name for the client views.
func storeHarness(t *testing.T) *harness {
	t.Helper()
	h := newHarness(t)
	h.catalog.PublishItem(h.banco)
	h.repo.SetStore(h.store, apporder.ClientStore{
		Name: "Alta RPM", Slug: "altarpm", LogoKey: "t/" + h.store.String() + "/portal/logo/1", PickupAddress: "Av. Djalma Batista, 100",
	})
	// A store page takes orders only while its Asaas account is approved
	// (ADR 0048 choice I).
	h.approval = fake.NewOnline()
	h.approval.Set(h.store, true)
	h.rebuild(t, func(d *apporder.Deps) { d.Online = h.approval })
	return h
}

// rebuild makes h's service again with change applied to its ports.
func (h *harness) rebuild(t *testing.T, change func(*apporder.Deps)) {
	t.Helper()
	change(&h.deps)
	svc, err := apporder.NewService(h.deps)
	if err != nil {
		t.Fatal(err)
	}
	h.svc = svc
}

// page is a store page request of h's store, with no one logged in.
func (h *harness) page() context.Context {
	return appshared.WithScope(context.Background(), appshared.Scope{TenantID: h.store, Store: true})
}

// pageAs is a store page request of h's store with account logged in.
func (h *harness) pageAs(t *testing.T, account shared.ClientAccountID) context.Context {
	t.Helper()
	return authz.WithPrincipal(h.page(), clientPrincipal(t, account))
}

// clientArea is a client area request of account (Minhas encomendas).
func clientArea(t *testing.T, account shared.ClientAccountID) context.Context {
	t.Helper()
	return authz.WithPrincipal(context.Background(), clientPrincipal(t, account))
}

func clientPrincipal(t *testing.T, account shared.ClientAccountID) shared.Principal {
	t.Helper()
	p, err := shared.NewClientPrincipal(account)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func (h *harness) account() shared.ClientAccountID { return shared.ClientAccountID(h.ids.NewID()) }

func (h *harness) cart(qty int) []apporder.LineRequest {
	return []apporder.LineRequest{{Item: h.banco, Quantity: qty}}
}

// quote asks the store page what the cart costs and when it is ready.
func (h *harness) quote(ctx context.Context, t *testing.T, lines []apporder.LineRequest) apporder.StoreQuoteView {
	t.Helper()
	q, err := h.svc.Storefront().Quote(ctx, apporder.StoreQuoteInput{Lines: lines, Handover: order.HandoverPickup})
	if err != nil {
		t.Fatalf("store Quote: %v", err)
	}
	return q
}

// placeIn is the checkout of lines as the quote showed them, by Maria.
func (h *harness) placeIn(ctx context.Context, t *testing.T, lines []apporder.LineRequest, edit func(*apporder.StorePlaceInput)) apporder.StorePlaceInput {
	t.Helper()
	q := h.quote(ctx, t, lines)
	in := apporder.StorePlaceInput{
		Lines: lines, Handover: order.HandoverPickup,
		Contact:  apporder.ContactInput{Document: typedCPF, Name: "Maria Souza", Phone: "5592999990000", Email: "maria@example.com", Note: "Sem pressa"},
		Expected: apporder.ExpectedQuote{TotalCents: q.Total.Cents(), ReadyBy: q.ReadyBy}, Idempotency: h.key(),
	}
	if edit != nil {
		edit(&in)
	}
	return in
}

// place places the banco cart on the store page and returns the answer and
// the stored order's id.
func (h *harness) place(ctx context.Context, t *testing.T, edit func(*apporder.StorePlaceInput)) (apporder.StorePlacedView, shared.OrderID) {
	t.Helper()
	v, err := h.svc.Storefront().Place(ctx, h.placeIn(ctx, t, h.cart(1), edit))
	if err != nil {
		t.Fatalf("Place: %v", err)
	}
	return v, h.orderNumbered(t, v.Number)
}

// placeBeforeTheTerm is place for a store page order as one placed before
// ADR 0048 is stored: without its checkout term (choice B), so it waits for
// its sinal, or for the worker's release with none due, as it did then.
func (h *harness) placeBeforeTheTerm(ctx context.Context, t *testing.T, edit func(*apporder.StorePlaceInput)) (apporder.StorePlacedView, shared.OrderID) {
	t.Helper()
	v, id := h.place(ctx, t, edit)
	h.repo.DropCheckout(h.store, id)
	return v, id
}

func (h *harness) orderNumbered(t *testing.T, number string) shared.OrderID {
	t.Helper()
	list, err := h.svc.List(h.owner(t), apporder.ListFilter{Scope: apporder.ScopeAll, Query: number}, shared.PageRequest{})
	if err != nil || len(list.Items) != 1 {
		t.Fatalf("order %s: %v %+v", number, err, list.Items)
	}
	return list.Items[0].ID
}

func tokenOf(t *testing.T, url string) shared.Secret {
	t.Helper()
	i := strings.LastIndex(url, "/p/")
	if i < 0 {
		t.Fatalf("no token in %q", url)
	}
	s, err := shared.ParseSecret(url[i+3:])
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestPlace_StoreScopeOnly(t *testing.T) {
	t.Parallel()
	h := storeHarness(t)
	placed, id := h.place(h.page(), t, nil)
	token := tokenOf(t, placed.TrackingURL)
	in := h.placeIn(h.page(), t, h.cart(1), nil)
	system, err := shared.NewSystemPrincipal(h.store)
	if err != nil {
		t.Fatal(err)
	}
	sf := h.svc.Storefront()
	for name, ctx := range map[string]context.Context{
		"staff":           h.owner(t),
		"system":          authz.WithPrincipal(context.Background(), system),
		"tenant no store": appshared.WithScope(context.Background(), appshared.Scope{TenantID: h.store}),
		"client area":     clientArea(t, h.account()),
		"nobody":          context.Background(),
	} {
		if _, err := sf.Place(ctx, in); !errors.Is(err, authz.ErrNotStore) {
			t.Errorf("%s: Place error = %v, want ErrNotStore", name, err)
		}
		if _, err := sf.Quote(ctx, apporder.StoreQuoteInput{Lines: h.cart(1), Handover: order.HandoverPickup}); !errors.Is(err, authz.ErrNotStore) {
			t.Errorf("%s: Quote error = %v, want ErrNotStore", name, err)
		}
		if _, err := sf.Track(ctx, token); !errors.Is(err, authz.ErrNotStore) {
			t.Errorf("%s: Track error = %v, want ErrNotStore", name, err)
		}
		if _, err := sf.Claim(ctx, token); !errors.Is(err, authz.ErrNotStore) {
			t.Errorf("%s: Claim error = %v, want ErrNotStore", name, err)
		}
	}
	if len(h.events.Names()) != 1 || h.customers.Count() != 2 {
		t.Error("a refused call wrote something")
	}
	if rec, _ := h.repo.Stored(h.store, id); !rec.ClientAccount.IsZero() {
		t.Error("a refused claim linked the order")
	}
}

// A store page key is namespaced: the same Idempotency-Key from staff is
// another key, so neither replays the other's order.
func TestPlace_KeyNamespacedFromStaff(t *testing.T) {
	t.Parallel()
	h := storeHarness(t)
	in := h.placeIn(h.page(), t, h.cart(1), nil)
	if _, err := h.svc.Storefront().Place(h.page(), in); err != nil {
		t.Fatal(err)
	}
	staff := h.create(h.staff(t), t, func(c *apporder.CreateInput) { c.Idempotency = in.Idempotency })
	if staff.TrackingURL == "" || staff.Order.Number != "P-0002" {
		t.Errorf("staff order with the same key = %+v, want a new order", staff.Order.Number)
	}
}

func TestTrack_CancelledShowsOneStepAndNoDate(t *testing.T) {
	t.Parallel()
	h := storeHarness(t)
	ana := h.account()
	placed, id := h.place(h.pageAs(t, ana), t, nil)
	v, err := h.svc.Get(h.staff(t), id)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.svc.Cancel(h.admin(t), apporder.CancelInput{Order: id, Reason: "Desistiu", Version: v.Version}); err != nil {
		t.Fatal(err)
	}
	tv, err := h.svc.Storefront().Track(h.page(), tokenOf(t, placed.TrackingURL))
	if err != nil {
		t.Fatal(err)
	}
	if !tv.Cancelled || len(tv.Steps) != 1 || tv.Steps[0].Label != "Pedido cancelado" || tv.DeliveryDate != nil || tv.Items[0].State != "" {
		t.Errorf("cancelled tracking = %+v", tv)
	}
	mine, err := h.svc.MyOrders(clientArea(t, ana), shared.PageRequest{})
	if err != nil || len(mine.Items) != 1 || !mine.Items[0].Cancelled || mine.Items[0].Step != "Pedido cancelado" || mine.Items[0].DeliveryDate != nil {
		t.Errorf("cancelled card = %+v (%v)", mine.Items, err)
	}
}

func TestNewClientOrderView_RefusesABrokenRecord(t *testing.T) {
	t.Parallel()
	h := storeHarness(t)
	_, id := h.place(h.page(), t, nil)
	rec, _ := h.repo.Stored(h.store, id)
	wf := testkit.Preset(t, testkit.PresetEncomendaMontagem)
	cr, err := fake.ClientRecordOf(rec, wf, apporder.ClientStore{})
	if err != nil {
		t.Fatal(err)
	}
	other := testkit.Preset(t, testkit.PresetProntaEntrega)
	if _, err := apporder.NewClientOrderView(cr, other); !errors.Is(err, order.ErrInvalidRecord) {
		t.Errorf("another workflow: %v, want ErrInvalidRecord", err)
	}
	cr.StatusKey = "nowhere"
	if _, err := apporder.NewClientOrderView(cr, wf); !errors.Is(err, order.ErrInvalidRecord) {
		t.Errorf("unknown status: %v, want ErrInvalidRecord", err)
	}
}

func TestPlace_StartsAwaitingDepositEvenWithBeforeDeposit(t *testing.T) {
	t.Parallel()
	h := storeHarness(t)
	h.facts.SetPurchaseBeforeDeposit(true)
	placed, id := h.place(h.page(), t, nil)
	rec, _ := h.repo.Stored(h.store, id)
	wf := testkit.Preset(t, testkit.PresetEncomendaMontagem)
	o, err := order.Restore(rec, wf)
	if err != nil {
		t.Fatal(err)
	}
	if o.Phase() != workflow.PhaseAwaitingDeposit || o.Origin() != order.OriginStore || o.Purchasable(true) {
		t.Errorf("placed at %s (%s), purchasable %v; want awaiting_deposit, not purchasable", o.Status().Key, o.Origin(), o.Purchasable(true))
	}
	if !o.HasPendingSourcing() || !rec.CreatedBy.IsZero() || !rec.Terms.Freight.IsZero() || rec.Terms.DepositPercent != 50 {
		t.Errorf("stored %+v, want pending sourcing, no author, no freight, the store's 50%%", rec)
	}
	hist := h.repo.Written(h.store, id)
	if len(hist) != 1 || hist[0].Kind != order.HistoryCreated || hist[0].Origin != order.OriginStore || !hist[0].By.IsZero() {
		t.Errorf("history = %+v, want one created entry of origin store", hist)
	}
	if names := h.events.Names(); len(names) != 1 || names[0] != "order.created" {
		t.Errorf("events = %v, want order.created only", names)
	}
	if placed.Number != "P-0001" || placed.TrackingURL == "" || placed.Replayed || placed.ContactEmail != "maria@example.com" {
		t.Errorf("placed = %+v", placed)
	}
	if len(h.repo.Messages()) != 0 {
		t.Error("the store page recorded a staff message")
	}
}

func TestPlace_UnpublishedItemRefused(t *testing.T) {
	t.Parallel()
	h := storeHarness(t)
	hidden := shared.ItemID(h.ids.NewID())
	h.catalog.AddItem(fake.CatalogItem{ID: hidden, Name: "Escapamento", Mode: catalog.ModeToOrder, Price: brl(t, 80_000), LeadDays: 5})
	lines := []apporder.LineRequest{{Item: hidden, Quantity: 1}}
	if _, err := h.svc.Storefront().Quote(h.page(), apporder.StoreQuoteInput{Lines: lines, Handover: order.HandoverPickup}); !errors.Is(err, fake.ErrNotOnStore) {
		t.Errorf("Quote error = %v, want not on the store page", err)
	}
	in := apporder.StorePlaceInput{
		Lines: lines, Handover: order.HandoverPickup, Contact: apporder.ContactInput{Document: typedCPF, Name: "Ana", Phone: "5592988887777"},
		Expected: apporder.ExpectedQuote{TotalCents: 80_000, ReadyBy: testkit.Date(t, "2026-12-11")}, Idempotency: h.key(),
	}
	if _, err := h.svc.Storefront().Place(h.page(), in); !errors.Is(err, fake.ErrNotOnStore) {
		t.Errorf("Place error = %v, want not on the store page", err)
	}
	if h.customers.Count() != 1 || len(h.events.Names()) != 0 {
		t.Error("a refused order left a customer or an event")
	}
	// The counter rolled back: the next order is still P-0001.
	if placed, _ := h.place(h.page(), t, nil); placed.Number != "P-0001" {
		t.Errorf("next order %s, want P-0001", placed.Number)
	}
}

func TestPlace_QuoteChanged(t *testing.T) {
	t.Parallel()
	h := storeHarness(t)
	for name, edit := range map[string]func(*apporder.StorePlaceInput){
		"total": func(in *apporder.StorePlaceInput) { in.Expected.TotalCents-- },
		"date":  func(in *apporder.StorePlaceInput) { in.Expected.ReadyBy = in.Expected.ReadyBy.AddDays(-1) },
	} {
		in := h.placeIn(h.page(), t, h.cart(2), edit)
		_, err := h.svc.Storefront().Place(h.page(), in)
		var changed *apporder.QuoteChangedError
		if !errors.As(err, &changed) || !errors.Is(err, apporder.ErrQuoteChanged) || !errors.Is(err, shared.ErrConflict) {
			t.Fatalf("%s: error = %v, want a QuoteChangedError", name, err)
		}
		// 2 × R$ 1.000,00; 15 + 3 + 2 days.
		if changed.Quote.Total.Cents() != 200_000 || changed.Quote.ReadyBy != testkit.Date(t, "2026-12-21") || changed.Quote.Deposit.Cents() != 100_000 {
			t.Errorf("%s: new quote = %+v", name, changed.Quote)
		}
	}
	if h.customers.Count() != 1 || len(h.events.Names()) != 0 {
		t.Error("a changed quote saved something")
	}
}

func TestPlace_ExistingPhoneKeepsCustomerName(t *testing.T) {
	t.Parallel()
	h := storeHarness(t)
	placed, id := h.place(h.page(), t, func(in *apporder.StorePlaceInput) { in.Contact.Phone = h.joao.Phone })
	if h.customers.Count() != 1 {
		t.Errorf("%d customers, want João's only", h.customers.Count())
	}
	if c, _ := h.customers.Get(context.Background(), h.joao.ID); c.Name != "João Pereira" {
		t.Errorf("stored name now %q, want it kept", c.Name)
	}
	track, err := h.svc.Storefront().Track(h.page(), tokenOf(t, placed.TrackingURL))
	if err != nil {
		t.Fatal(err)
	}
	// Product rule: no client output uses the stored customer (ADR 0033).
	for what, v := range map[string]any{"placed": placed, "tracking": track} {
		b, _ := json.Marshal(v)
		for _, leak := range []string{"João", "Pereira", h.joao.ID.String(), "Casa", "Rua A", "portal/logo", h.store.String()} {
			if strings.Contains(string(b), leak) {
				t.Errorf("%s answer holds %q: %s", what, leak, b)
			}
		}
	}
	staff, err := h.svc.Get(h.staff(t), id)
	if err != nil {
		t.Fatal(err)
	}
	if staff.Customer.ID != h.joao.ID || staff.Contact == nil || staff.Contact.Name != "Maria Souza" || !staff.Contact.DiffersFromCustomer ||
		staff.Contact.Note != "Sem pressa" || staff.Origin != order.OriginStore || !staff.SourcingPending {
		t.Errorf("staff view = %+v / %+v", staff.Customer, staff.Contact)
	}
}

func TestPlace_SameNameDoesNotDiffer(t *testing.T) {
	t.Parallel()
	h := storeHarness(t)
	_, id := h.place(h.page(), t, func(in *apporder.StorePlaceInput) {
		in.Contact.Phone, in.Contact.Name = h.joao.Phone, " joão pereira "
	})
	staff, err := h.svc.Get(h.staff(t), id)
	if err != nil || staff.Contact == nil || staff.Contact.DiffersFromCustomer {
		t.Errorf("staff contact = %+v (%v), want the same name", staff.Contact, err)
	}
}

func TestPlace_ReplayHasNoTrackingURL(t *testing.T) {
	t.Parallel()
	h := storeHarness(t)
	in := h.placeIn(h.page(), t, h.cart(1), nil)
	first, err := h.svc.Storefront().Place(h.page(), in)
	if err != nil {
		t.Fatal(err)
	}
	again, err := h.svc.Storefront().Place(h.page(), in)
	if err != nil {
		t.Fatal(err)
	}
	if !again.Replayed || again.TrackingURL != "" || again.ContactEmail != "" || again.Number != first.Number ||
		again.Total != first.Total || again.Deposit != first.Deposit || again.ReadyBy != first.ReadyBy || again.Lines != nil {
		t.Errorf("replay = %+v, want the same order without its link or lines (first %+v)", again, first)
	}
	// The first answer carries the cart as the quote priced it, for the
	// confirmation email (no second quote).
	q := h.quote(h.page(), t, h.cart(1))
	if !reflect.DeepEqual(first.Lines, q.Lines) {
		t.Errorf("placed lines = %+v, want the quote's %+v", first.Lines, q.Lines)
	}
	if names := h.events.Names(); len(names) != 1 {
		t.Errorf("events = %v, want one order", names)
	}
	// The same key from a logged-in client is another request.
	if _, err := h.svc.Storefront().Place(h.pageAs(t, h.account()), in); !errors.Is(err, appshared.ErrIdempotencyKeyReused) {
		t.Errorf("replay by an account: %v, want ErrIdempotencyKeyReused", err)
	}
	in.Idempotency = appshared.IdempotencyKey{}
	if _, err := h.svc.Storefront().Place(h.page(), in); !errors.Is(err, apporder.ErrIdempotencyKeyRequired) {
		t.Errorf("no key: %v", err)
	}
}

func TestPlace_LoggedInClaims(t *testing.T) {
	t.Parallel()
	h := storeHarness(t)
	ana := h.account()
	_, id := h.place(h.pageAs(t, ana), t, nil)
	rec, _ := h.repo.Stored(h.store, id)
	if rec.ClientAccount != ana {
		t.Errorf("stored account %v, want the logged-in client's", rec.ClientAccount)
	}
	hist := h.repo.Written(h.store, id)
	if len(hist) != 2 || hist[0].Kind != order.HistoryCreated || hist[1].Kind != order.HistoryClientLinked || !hist[1].By.IsZero() {
		t.Errorf("history = %+v, want created then client_linked", hist)
	}
	mine, err := h.svc.MyOrders(clientArea(t, ana), shared.PageRequest{})
	if err != nil || len(mine.Items) != 1 || mine.Items[0].ID != id || mine.Items[0].Store.Name != "Alta RPM" || !mine.Items[0].AwaitingPayment {
		t.Errorf("Minhas encomendas = %+v (%v)", mine.Items, err)
	}
	staff, err := h.svc.Get(h.staff(t), id)
	if err != nil || !staff.ClientLinked {
		t.Errorf("staff view linked = %v (%v)", staff.ClientLinked, err)
	}
}

func TestPlace_KitScramblerDate(t *testing.T) {
	t.Parallel()
	h := storeHarness(t)
	kit := shared.KitID(h.ids.NewID())
	h.catalog.AddKit(fake.CatalogKit{ID: kit, Name: "Kit Scrambler", Price: brl(t, 250_000),
		Items: map[shared.ItemID]int{h.banco: 1}, Order: []shared.ItemID{h.banco}, Published: true})
	lines := []apporder.LineRequest{{Kit: kit}}
	v, err := h.svc.Storefront().Place(h.page(), h.placeIn(h.page(), t, lines, nil))
	if err != nil {
		t.Fatal(err)
	}
	// Placed Tuesday 12-01: 15 days for the banco + 3 assembly + 2 margin =
	// day 20 (docs/product, Kit Scrambler).
	if v.ReadyBy != testkit.Date(t, "2026-12-21") || v.Total.Cents() != 250_000 || v.Deposit.Cents() != 125_000 {
		t.Errorf("placed = %+v", v)
	}
	rec, _ := h.repo.Stored(h.store, h.orderNumbered(t, v.Number))
	if rec.Promise != v.ReadyBy {
		t.Errorf("stored promise %v, want the ready-by %v", rec.Promise, v.ReadyBy)
	}
}

// TestPlace_KitDaysAsForStaff: a kit's own assembly days count on the
// store page as on a staff order (0022), and the order keeps them, so the
// promise the client saw is the one the team plans with.
func TestPlace_KitDaysAsForStaff(t *testing.T) {
	t.Parallel()
	h := storeHarness(t)
	kit, days := shared.KitID(h.ids.NewID()), 6
	h.catalog.AddKit(fake.CatalogKit{ID: kit, Name: "Kit Scrambler", Price: brl(t, 250_000),
		Items: map[shared.ItemID]int{h.banco: 1}, Order: []shared.ItemID{h.banco}, Assembly: &days, Published: true})
	lines := []apporder.LineRequest{{Kit: kit}}
	staff, err := h.svc.Quote(h.owner(t), apporder.QuoteInput{Lines: lines, Terms: apporder.TermsInput{Handover: order.HandoverPickup}})
	if err != nil {
		t.Fatal(err)
	}
	q := h.quote(h.page(), t, lines)
	// 15 days for the banco + the kit's 6 assembly days + 2 margin.
	if q.ReadyBy != testkit.Date(t, "2026-12-24") || q.ReadyBy != staff.DeliveryDate {
		t.Errorf("store quote ready by %v, staff quote %v; want both 2026-12-24", q.ReadyBy, staff.DeliveryDate)
	}
	v, err := h.svc.Storefront().Place(h.page(), h.placeIn(h.page(), t, lines, nil))
	if err != nil {
		t.Fatal(err)
	}
	rec, _ := h.repo.Stored(h.store, h.orderNumbered(t, v.Number))
	if rec.Terms.AssemblyDays != days || rec.Promise != q.ReadyBy {
		t.Errorf("stored assembly %d and promise %v, want the kit's %d and %v", rec.Terms.AssemblyDays, rec.Promise, days, q.ReadyBy)
	}
}

func TestPlace_DeliveryAddressAndContactChecks(t *testing.T) {
	t.Parallel()
	h := storeHarness(t)
	in := h.placeIn(h.page(), t, h.cart(1), func(in *apporder.StorePlaceInput) {
		in.Handover = order.HandoverDelivery
		in.Contact = apporder.ContactInput{Document: typedCPF, Name: " ", Phone: "123", Email: "nope"}
		in.Address = &order.DeliveryAddress{CEP: "1", Street: "Rua B", City: "Manaus", State: "AM"}
	})
	_, err := h.svc.Storefront().Place(h.page(), in)
	var ve *shared.ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("error = %v, want field errors", err)
	}
	fields := map[string]bool{}
	for _, f := range ve.Fields {
		fields[f.Field] = true
	}
	for _, want := range []string{"contact.name", "contact.phone", "contact.email", "address.cep"} {
		if !fields[want] {
			t.Errorf("no error on %s: %+v", want, ve.Fields)
		}
	}
	delivery := h.placeIn(h.page(), t, h.cart(1), func(in *apporder.StorePlaceInput) {
		in.Handover = order.HandoverDelivery
		in.Address = &order.DeliveryAddress{CEP: "69057000", Street: "Rua B", Number: "12", City: "Manaus", State: "AM"}
	})
	v, err := h.svc.Storefront().Place(h.page(), delivery)
	if err != nil {
		t.Fatal(err)
	}
	staff, err := h.svc.Get(h.staff(t), h.orderNumbered(t, v.Number))
	if err != nil || staff.Terms.Address == nil || staff.Terms.Address.Street != "Rua B" || !staff.Freight.IsZero() {
		t.Errorf("delivery order = %+v (%v), want its own address and freight a combinar", staff.Terms, err)
	}
	if c, _ := h.customers.Get(context.Background(), staff.Customer.ID); len(c.Addresses) != 0 {
		t.Error("the store page added the address to the customer")
	}
	pickup := h.placeIn(h.page(), t, h.cart(1), func(in *apporder.StorePlaceInput) { in.Address = delivery.Address })
	if _, err := h.svc.Storefront().Place(h.page(), pickup); !errors.As(err, &ve) || ve.Fields[0].Field != "address" {
		t.Errorf("pickup with an address: %v", err)
	}
}

func TestQuote_StockReadyNowOnlyWhenAvailable(t *testing.T) {
	t.Parallel()
	h, id := stockHarness(t, 1)
	h.catalog.PublishItem(id)
	one := h.quote(h.page(), t, []apporder.LineRequest{{Item: id, Quantity: 1}})
	// On the shelf: 0 days + 3 assembly + 2 margin.
	if !one.Lines[0].Items[0].ReadyNow || one.ReadyBy != testkit.Date(t, "2026-12-06") {
		t.Errorf("one unit: %+v", one)
	}
	two := h.quote(h.page(), t, []apporder.LineRequest{{Item: id, Quantity: 2}})
	if two.Lines[0].Items[0].ReadyNow || two.ReadyBy != testkit.Date(t, "2026-12-16") {
		t.Errorf("two units, one on the shelf: %+v", two)
	}
	// Two lines of the last unit never both read "Pronta entrega".
	split := h.quote(h.page(), t, []apporder.LineRequest{{Item: id, Quantity: 1}, {Item: id, Quantity: 1}})
	if !split.Lines[0].Items[0].ReadyNow || split.Lines[1].Items[0].ReadyNow {
		t.Errorf("two lines of one unit: %+v", split.Lines)
	}
	h.stock.HideFromStore(id)
	if q := h.quote(h.page(), t, []apporder.LineRequest{{Item: id, Quantity: 1}}); q.Lines[0].Items[0].ReadyNow {
		t.Error("an item the store page may not stock-check reads Pronta entrega")
	}
	h.facts.Edit(func(f *apporder.StoreFacts) { f.StockEnabled = false })
	asked := h.stock.StoreAsks()
	if q := h.quote(h.page(), t, []apporder.LineRequest{{Item: id, Quantity: 1}}); q.Lines[0].Items[0].ReadyNow || h.stock.StoreAsks() != asked {
		t.Error("with Estoque off the store page asked the stock")
	}
	if _, held := h.stock.Held(shared.OrderItemID{}); held {
		t.Error("a quote held stock")
	}
}

func TestQuote_UsesStartedUnits(t *testing.T) {
	t.Parallel()
	h, id := madeHarness(t, 1)
	h.catalog.PublishItem(id)
	before := h.quote(h.page(), t, []apporder.LineRequest{{Item: id, Quantity: 1}})
	// Nothing started this week: today + 4 production days + 3 + 2.
	if before.ReadyBy != testDay(t, "2026-12-10") {
		t.Errorf("before: ready by %v, want 2026-12-10", before.ReadyBy)
	}
	paid := h.paidMade(t, id, 1)
	if err := h.svc.MoveMade(h.staff(t), []apporder.MadeMoveInput{
		{Order: paid.ID, Move: order.MadeMove{Item: paid.Items[0].ID, To: order.ItemInProduction, Stage: "Corte"}},
	}); err != nil {
		t.Fatal(err)
	}
	// The week's one unit is spent: next Monday 12-07 + 4 + 3 + 2.
	if after := h.quote(h.page(), t, []apporder.LineRequest{{Item: id, Quantity: 1}}); after.ReadyBy != testDay(t, "2026-12-16") {
		t.Errorf("after a start: ready by %v, want 2026-12-16", after.ReadyBy)
	}
}

// The store page cannot read "Na fila" (orders are fenced from it), so a
// released order still waiting does not push its quote back; the promise
// is set again at the sinal. This pins that residue.
func TestQuote_StorePlansWithoutTheQueue(t *testing.T) {
	t.Parallel()
	h, id := madeHarness(t, 1)
	h.catalog.PublishItem(id)
	h.paidMade(t, id, 1)
	if q := h.quote(h.page(), t, []apporder.LineRequest{{Item: id, Quantity: 1}}); q.ReadyBy != testDay(t, "2026-12-10") {
		t.Errorf("ready by %v, want 2026-12-10 (the queue is not read)", q.ReadyBy)
	}
}

func TestQuote_NoAssemblyOrMarginInView(t *testing.T) {
	t.Parallel()
	refused := []string{"assembly", "margin", "safety", "cost", "supplier", "expected", "lead", "alert", "days", "sourcing", "arrival",
		"labelcost", "provider", "protocol", "package", "packed", "missing", "document", "origin"}
	// The carrier's days are the one kind of days a client sees: "chega em
	// até {n} dias úteis depois de enviado" (ADR 0038 answer 8), unlike the
	// assembly days that stay internal.
	allowed := map[string]bool{"StoreQuoteView.Shipping.Days": true, "StorePlacedView.Shipping.Days": true}
	var walk func(reflect.Type, string)
	walk = func(rt reflect.Type, path string) {
		switch rt.Kind() {
		case reflect.Pointer, reflect.Slice:
			walk(rt.Elem(), path)
		case reflect.Struct:
			if rt.PkgPath() == "github.com/bergsantana/encomendo/backend/internal/domain/shared" {
				return
			}
			for i := range rt.NumField() {
				f := rt.Field(i)
				for _, r := range refused {
					if strings.Contains(strings.ToLower(f.Name), r) && !allowed[path+"."+f.Name] {
						t.Errorf("%s.%s is internal (%s)", path, f.Name, r)
					}
				}
				walk(f.Type, path+"."+f.Name)
			}
		}
	}
	walk(reflect.TypeFor[apporder.StoreQuoteView](), "StoreQuoteView")
	walk(reflect.TypeFor[apporder.StorePlacedView](), "StorePlacedView")

	h := storeHarness(t)
	q := h.quote(h.page(), t, []apporder.LineRequest{{Item: h.banco, Quantity: 1, Options: []apporder.OptionChoice{h.red}}})
	b, _ := json.Marshal(q)
	for _, leak := range []string{"Couros", "40000", "45000"} {
		if strings.Contains(string(b), leak) {
			t.Errorf("quote holds %q: %s", leak, b)
		}
	}
	if q.Lines[0].Items[0].Options[0] != "Cor da costura: Vermelha" || q.FreightToAgree || q.DepositPercent != 50 {
		t.Errorf("quote = %+v", q)
	}
	d, err := h.svc.Storefront().Quote(h.page(), apporder.StoreQuoteInput{Lines: h.cart(1), Handover: order.HandoverDelivery})
	if err != nil || !d.FreightToAgree || d.Total.Cents() != 100_000 {
		t.Errorf("delivery quote = %+v (%v), want frete a combinar and out of the total", d, err)
	}
}

func TestTrack_OtherTenantNotFound(t *testing.T) {
	t.Parallel()
	h := storeHarness(t)
	placed, _ := h.place(h.page(), t, nil)
	token := tokenOf(t, placed.TrackingURL)
	other := appshared.WithScope(context.Background(), appshared.Scope{TenantID: shared.TenantID(h.ids.NewID()), Store: true})
	if _, err := h.svc.Storefront().Track(other, token); !errors.Is(err, apporder.ErrTrackingNotFound) {
		t.Errorf("another store: %v, want ErrTrackingNotFound", err)
	}
	unknown, err := shared.ParseSecret(strings.Repeat("A", 43))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.svc.Storefront().Track(h.page(), unknown); !errors.Is(err, apporder.ErrTrackingNotFound) {
		t.Errorf("unknown token: %v, want ErrTrackingNotFound", err)
	}
	if _, err := h.svc.Storefront().Track(h.owner(t), token); !errors.Is(err, authz.ErrNotStore) {
		t.Errorf("staff tracking: %v, want ErrNotStore", err)
	}
}

func TestTrack_AwaitingDepositHasNoDate(t *testing.T) {
	t.Parallel()
	h := storeHarness(t)
	// A store page order placed before ADR 0048 waits for its sinal.
	placed, id := h.placeBeforeTheTerm(h.page(), t, nil)
	token := tokenOf(t, placed.TrackingURL)
	v, err := h.svc.Storefront().Track(h.page(), token)
	if err != nil {
		t.Fatal(err)
	}
	if !v.Store.HasLogo || !v.AwaitingDeposit || v.DeliveryDate != nil || !v.ID.IsZero() || v.Linked || v.Items[0].State != "" ||
		v.DepositDue.Cents() != 50_000 || v.PickupAddress != "Av. Djalma Batista, 100" {
		t.Errorf("before the sinal = %+v", v)
	}
	if v.Steps[1].State != apporder.StepCurrent || v.Steps[0].State != apporder.StepDone || v.Steps[2].State != apporder.StepUpcoming {
		t.Errorf("steps = %+v, want the awaiting status current", v.Steps)
	}
	paid := h.payOnline(t, id, order.PaymentDeposit, 50_000)
	v, err = h.svc.Storefront().Track(h.page(), token)
	if err != nil {
		t.Fatal(err)
	}
	// The sinal fixes the date at once and moves the order past the sinal's
	// status (ADR 0034), so the items get their word (order.ClientStateOf)
	// without the team moving it.
	if v.AwaitingDeposit || v.DeliveryDate == nil || *v.DeliveryDate != placed.ReadyBy ||
		v.Paid.Cents() != 50_000 || v.BalanceDue.Cents() != 50_000 || !v.DepositDue.IsZero() {
		t.Errorf("after the sinal = %+v", v)
	}
	if v.Items[0].State != order.ClientWaiting || v.Steps[1].State != apporder.StepDone || v.Steps[2].State != apporder.StepCurrent {
		t.Errorf("after the sinal: items %+v steps %+v, want the next status current", v.Items, v.Steps)
	}
	if paid.Status.Key != "purchasing" {
		t.Errorf("staff view after the sinal: status %q, want purchasing", paid.Status.Key)
	}
}

func TestClaim_FirstWins(t *testing.T) {
	t.Parallel()
	h := storeHarness(t)
	placed, id := h.place(h.page(), t, nil)
	token := tokenOf(t, placed.TrackingURL)
	ana, bia := h.account(), h.account()
	if _, err := h.svc.Storefront().Claim(h.page(), token); !errors.Is(err, shared.ErrUnauthenticated) {
		t.Errorf("anonymous claim: %v", err)
	}
	if r, err := h.svc.Storefront().Claim(h.pageAs(t, ana), token); err != nil || r.Outcome != apporder.ClaimClaimed {
		t.Errorf("first claim: %+v %v", r, err)
	}
	if r, err := h.svc.Storefront().Claim(h.pageAs(t, ana), token); err != nil || r.Outcome != apporder.ClaimAlreadyYours {
		t.Errorf("claim again: %+v %v", r, err)
	}
	if _, err := h.svc.Storefront().Claim(h.pageAs(t, bia), token); !errors.Is(err, order.ErrClaimedByOther) {
		t.Errorf("second account: %v, want ErrClaimedByOther", err)
	}
	unknown, _ := shared.ParseSecret(strings.Repeat("B", 43))
	if _, err := h.svc.Storefront().Claim(h.pageAs(t, bia), unknown); !errors.Is(err, apporder.ErrTrackingNotFound) {
		t.Errorf("unknown token: %v", err)
	}
	linked := 0
	for _, e := range h.repo.Written(h.store, id) {
		if e.Kind == order.HistoryClientLinked {
			linked++
		}
	}
	if rec, _ := h.repo.Stored(h.store, id); rec.ClientAccount != ana || linked != 1 {
		t.Errorf("account %v, %d client_linked entries; want ana's, one", rec.ClientAccount, linked)
	}
	if v, err := h.svc.Storefront().Track(h.page(), token); err != nil || !v.Linked {
		t.Errorf("tracking linked = %v (%v)", v.Linked, err)
	}
}

func TestMyOrders_OnlyOwn(t *testing.T) {
	t.Parallel()
	h := storeHarness(t)
	ana, bia := h.account(), h.account()
	_, anas := h.place(h.pageAs(t, ana), t, nil)
	_, bias := h.place(h.pageAs(t, bia), t, nil)
	h.place(h.page(), t, nil)
	mine, err := h.svc.MyOrders(clientArea(t, ana), shared.PageRequest{})
	if err != nil || len(mine.Items) != 1 || mine.Items[0].ID != anas || mine.Items[0].Step != "Aguardando o sinal" {
		t.Errorf("ana's orders = %+v (%v)", mine.Items, err)
	}
	if v, err := h.svc.MyOrder(clientArea(t, ana), anas); err != nil || v.ID != anas || !v.Linked {
		t.Errorf("ana's order = %+v (%v)", v, err)
	}
	if _, err := h.svc.MyOrder(clientArea(t, ana), bias); !errors.Is(err, shared.ErrNotFound) {
		t.Errorf("bia's order as ana: %v, want not found", err)
	}
	if _, err := h.svc.MyOrders(h.owner(t), shared.PageRequest{}); !errors.Is(err, shared.ErrForbidden) {
		t.Errorf("staff: %v, want forbidden", err)
	}
	// A client request that picked up the store page scope is refused, so
	// it never reads the whole store through the views.
	if _, err := h.svc.MyOrders(h.pageAs(t, ana), shared.PageRequest{}); !errors.Is(err, authz.ErrScopeMismatch) {
		t.Errorf("client on a store page scope: %v, want ErrScopeMismatch", err)
	}
}

// TestMyOrder_StoreReachOnlyInTheClientArea: Minhas encomendas shows the
// store's PIX key while the sinal is due and its WhatsApp number, as the
// tracking page does, and the logo by photo id; the tracking answer leaves
// the key and the number to the store page, which reads them itself.
func TestMyOrder_StoreReachOnlyInTheClientArea(t *testing.T) {
	t.Parallel()
	h := storeHarness(t)
	logo := shared.PhotoID(h.ids.NewID())
	pix := portal.PixKey{Kind: portal.PixEmail, Value: "loja@altarpm.com.br", Receiver: "Alta RPM"}
	h.repo.SetStore(h.store, apporder.ClientStore{
		Name: "Alta RPM", Slug: "altarpm", LogoKey: portal.PortalPhotoKey(h.store, portal.SlotLogo, logo),
		Pix: pix, WhatsApp: "5592988887777",
	})
	ana := h.account()
	// The PIX key shows only on an order placed before ADR 0048 (it goes
	// with PR 9 of docs/plans/asaas-only.md).
	placed, id := h.placeBeforeTheTerm(h.pageAs(t, ana), t, nil)
	v, err := h.svc.MyOrder(clientArea(t, ana), id)
	if err != nil {
		t.Fatal(err)
	}
	if v.Pix == nil || *v.Pix != (apporder.ClientPix{Kind: portal.PixEmail, Value: pix.Value, Receiver: pix.Receiver}) ||
		v.WhatsApp != "5592988887777" || v.Store.Logo == nil || *v.Store.Logo != logo {
		t.Errorf("client area = pix %+v, whatsapp %q, logo %v", v.Pix, v.WhatsApp, v.Store.Logo)
	}
	tracked, err := h.svc.Storefront().Track(h.page(), tokenOf(t, placed.TrackingURL))
	if err != nil {
		t.Fatal(err)
	}
	if tracked.Pix != nil || tracked.WhatsApp != "" || tracked.Store.Logo == nil {
		t.Errorf("tracking = pix %+v, whatsapp %q, logo %v; want the logo only", tracked.Pix, tracked.WhatsApp, tracked.Store.Logo)
	}
	h.payOnline(t, id, order.PaymentDeposit, 50_000)
	if v, err = h.svc.MyOrder(clientArea(t, ana), id); err != nil || v.Pix != nil || v.WhatsApp == "" {
		t.Errorf("after the sinal: pix %+v, whatsapp %q (%v); want no key, the number", v.Pix, v.WhatsApp, err)
	}
}

// Once the store's Asaas account is approved Minhas encomendas has no PIX
// key: it says to pay on the order's link (PayViaLink). Below Asaas's
// minimum the key stays, and a store with no approved account is as before
// (ADR 0039 sections 1 and 13).
func TestMyOrder_PayViaLinkInPlaceOfThePixKeyOfAnApprovedStore(t *testing.T) {
	t.Parallel()
	pix := portal.PixKey{Kind: portal.PixEmail, Value: "loja@altarpm.com.br", Receiver: "Alta RPM"}
	for name, tc := range map[string]struct {
		paysOnline bool
		cancel     bool
		wantLink   bool
		wantPix    bool
	}{
		"approved":               {paysOnline: true, wantLink: true},
		"not approved":           {wantPix: true},
		"approved but cancelled": {paysOnline: true, cancel: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := storeHarness(t)
			h.repo.SetStore(h.store, apporder.ClientStore{
				Name: "Alta RPM", Slug: "altarpm", Pix: pix, WhatsApp: "5592988887777", PaysOnline: tc.paysOnline,
			})
			ana := h.account()
			// The PIX key and PayViaLink of an order placed before ADR 0048.
			_, id := h.placeBeforeTheTerm(h.pageAs(t, ana), t, nil)
			if tc.cancel {
				v, err := h.svc.Get(h.owner(t), id)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := h.svc.Cancel(h.owner(t), apporder.CancelInput{Order: id, Reason: "Desistiu", Version: v.Version}); err != nil {
					t.Fatal(err)
				}
			}
			v, err := h.svc.MyOrder(clientArea(t, ana), id)
			if err != nil {
				t.Fatal(err)
			}
			if v.PayViaLink != tc.wantLink || (v.Pix != nil) != tc.wantPix {
				t.Errorf("client area = payViaLink %v, pix %+v; want payViaLink %v, key %v", v.PayViaLink, v.Pix, tc.wantLink, tc.wantPix)
			}
		})
	}
}

// A logo key that is not the store's own logo gives no photo id.
func TestClientStoreView_LogoOnlyFromTheStoresOwnKey(t *testing.T) {
	t.Parallel()
	h := storeHarness(t)
	other := shared.TenantID(h.ids.NewID())
	h.repo.SetStore(h.store, apporder.ClientStore{
		Name: "Alta RPM", Slug: "altarpm", LogoKey: portal.PortalPhotoKey(other, portal.SlotLogo, shared.PhotoID(h.ids.NewID())),
	})
	ana := h.account()
	_, id := h.place(h.pageAs(t, ana), t, nil)
	v, err := h.svc.MyOrder(clientArea(t, ana), id)
	if err != nil || !v.Store.HasLogo || v.Store.Logo != nil {
		t.Errorf("store = %+v (%v), want a logo with no photo id", v.Store, err)
	}
}

func TestEnsureSourcing_OnDeposit(t *testing.T) {
	t.Parallel()
	h := storeHarness(t)
	_, id := h.place(h.page(), t, nil)
	before, err := h.svc.Get(h.owner(t), id)
	if err != nil {
		t.Fatal(err)
	}
	if !before.SourcingPending || before.Items[0].Supplier != nil || before.Items[0].Cost != nil || h.catalog.SourcingCalls() != 0 {
		t.Fatalf("before the first save: %+v", before.Items[0])
	}
	// The store commits at the sinal, so the order takes the cost of then.
	// The sinal comes through Asaas, the only way a store page order is
	// paid (ADR 0048), and the system's write fills the sourcing as staff's.
	h.catalog.SetCost(h.banco, brl(t, 42_000))
	paid := h.payOnline(t, id, order.PaymentDeposit, 50_000)
	if paid.SourcingPending || paid.Items[0].Supplier == nil || paid.Items[0].Supplier.Name != "Couros Paulista" {
		t.Errorf("after the sinal: %+v", paid.Items[0])
	}
	rec, _ := h.repo.Stored(h.store, id)
	it := rec.Lines[0].Items[0]
	if it.SourcingPending || it.Sourcing.Cost == nil || it.Sourcing.Cost.Cents() != 42_000 || it.Sourcing.Backup == nil {
		t.Errorf("stored item = %+v, want the sourcing of the sinal's day", it)
	}
	if rec.ReleaseDate.IsZero() || rec.DepositConfirmedCents == nil {
		t.Error("the sinal did not release the order")
	}
}

// A store page order is paid only through Asaas (ADR 0048 answers 2 and 3):
// "Registrar pagamento" is refused and saves nothing.
func TestRecordPayment_StorePageOrderIsPaidOnlyOnline(t *testing.T) {
	t.Parallel()
	h := storeHarness(t)
	// One placed before ADR 0048, with no checkout term to wait for first
	// (choice B and answer 3).
	_, id := h.placeBeforeTheTerm(h.page(), t, nil)
	before, err := h.svc.Get(h.owner(t), id)
	if err != nil {
		t.Fatal(err)
	}
	events := len(h.events.Names())
	_, err = h.svc.RecordPayment(h.owner(t), apporder.PaymentInput{
		Order: id, Kind: order.PaymentDeposit, AmountCents: 50_000, Method: order.MethodCash, Version: before.Version, Idempotency: h.key(),
	})
	if !errors.Is(err, order.ErrOnlineOnly) {
		t.Fatalf("RecordPayment = %v, want order.ErrOnlineOnly", err)
	}
	after, err := h.svc.Get(h.owner(t), id)
	if err != nil {
		t.Fatal(err)
	}
	if after.Version != before.Version || len(after.Payments) != 0 || len(h.events.Names()) != events {
		t.Errorf("a refused payment saved version %d, payments %d, events %v", after.Version, len(after.Payments), h.newEvents(events))
	}
}

func TestEnsureSourcing_OnRelease(t *testing.T) {
	t.Parallel()
	h := storeHarness(t)
	_, id := h.place(h.page(), t, nil)
	v, err := h.svc.Get(h.owner(t), id)
	if err != nil {
		t.Fatal(err)
	}
	released, err := h.svc.Release(h.owner(t), apporder.VersionInput{Order: id, Version: v.Version})
	if err != nil {
		t.Fatalf("Release: %v", err)
	}
	if released.SourcingPending || !released.Released || released.Items[0].Supplier == nil {
		t.Errorf("released = %+v", released.Items[0])
	}
	if rec, _ := h.repo.Stored(h.store, id); rec.Lines[0].Items[0].SourcingPending {
		t.Error("the release stored the item without its sourcing")
	}
}

func TestEnsureSourcing_OnChange(t *testing.T) {
	t.Parallel()
	h := storeHarness(t)
	// An order awaiting its checkout payment can't be changed (ADR 0046):
	// one placed before ADR 0048 can.
	_, id := h.placeBeforeTheTerm(h.page(), t, nil)
	v, err := h.svc.Get(h.owner(t), id)
	if err != nil {
		t.Fatal(err)
	}
	// The kept line keeps its item: the change must not store it without a
	// sourcing, which order.Change would take from the old item.
	got, err := h.svc.Change(h.owner(t), apporder.ChangeInput{Order: id, Version: v.Version, CustomerApproved: true,
		Lines: h.cart(1), Terms: apporder.TermsInput{Handover: order.HandoverPickup}})
	if err != nil {
		t.Fatal(err)
	}
	if got.Order.SourcingPending || got.Order.Items[0].Supplier == nil || got.Order.Items[0].Cost == nil {
		t.Errorf("changed = %+v", got.Order.Items[0])
	}
}

func TestUnlink_NeedsManageAndRotatesTheLink(t *testing.T) {
	t.Parallel()
	h := storeHarness(t)
	ana := h.account()
	placed, id := h.place(h.pageAs(t, ana), t, nil)
	old := tokenOf(t, placed.TrackingURL)
	v, err := h.svc.Get(h.staff(t), id)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.svc.UnlinkClient(h.staff(t), apporder.VersionInput{Order: id, Version: v.Version}); !errors.Is(err, shared.ErrForbidden) {
		t.Errorf("staff unlink: %v, want forbidden", err)
	}
	out, err := h.svc.UnlinkClient(h.admin(t), apporder.VersionInput{Order: id, Version: v.Version})
	if err != nil {
		t.Fatal(err)
	}
	if out.Order.ClientLinked || out.TrackingURL == "" || out.TrackingURL == placed.TrackingURL || !strings.Contains(out.WhatsAppURL, "wa.me") {
		t.Errorf("unlinked = %+v", out)
	}
	if rec, _ := h.repo.Stored(h.store, id); !rec.ClientAccount.IsZero() {
		t.Error("the order is still in the account")
	}
	if _, err := h.svc.Storefront().Track(h.page(), old); !errors.Is(err, apporder.ErrTrackingNotFound) {
		t.Errorf("the old link: %v, want it dead", err)
	}
	if _, err := h.svc.Storefront().Track(h.page(), tokenOf(t, out.TrackingURL)); err != nil {
		t.Errorf("the new link: %v", err)
	}
	if mine, _ := h.svc.MyOrders(clientArea(t, ana), shared.PageRequest{}); len(mine.Items) != 0 {
		t.Error("the order is still in Minhas encomendas")
	}
	msgs := h.repo.Messages()
	if len(msgs) != 1 || strings.Contains(msgs[0].Text, out.TrackingURL) {
		t.Errorf("messages = %+v, want one with the link replaced", msgs)
	}
	var unlinked bool
	for _, e := range h.repo.Written(h.store, id) {
		unlinked = unlinked || (e.Kind == order.HistoryClientUnlinked && !e.By.IsZero())
	}
	if !unlinked {
		t.Error("no client_unlinked entry naming who did it")
	}
	if _, err := h.svc.UnlinkClient(h.admin(t), apporder.VersionInput{Order: id, Version: out.Order.Version}); !errors.Is(err, order.ErrNotLinked) {
		t.Errorf("unlink again: %v, want ErrNotLinked", err)
	}
}

func TestToday_StoreOrderNeed(t *testing.T) {
	t.Parallel()
	h := storeHarness(t)
	// Orders placed before ADR 0048: one awaiting its checkout payment is
	// not in Hoje (ADR 0046).
	_, first := h.placeBeforeTheTerm(h.page(), t, nil)
	h.clock.Advance(24 * time.Hour)
	_, second := h.placeBeforeTheTerm(h.page(), t, nil)
	// An admin order waiting for the sinal for a day needs nothing yet.
	h.create(h.staff(t), t, func(in *apporder.CreateInput) { in.SendToCustomer = true })
	today, err := h.svc.Today(h.viewer(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(today.NeedsYou) != 2 || today.NeedsYou[0].Kind != apporder.NeedStoreOrder || today.NeedsYou[0].Order.ID != second ||
		today.NeedsYou[1].Order.ID != first || today.NeedsYou[1].Days != 1 || today.NeedsYou[0].Order.Origin != order.OriginStore {
		t.Fatalf("needs = %+v, want the two store orders, newest first", today.NeedsYou)
	}
	h.clock.Advance(3 * 24 * time.Hour)
	today, err = h.svc.Today(h.viewer(t))
	if err != nil {
		t.Fatal(err)
	}
	kinds := map[shared.OrderID]apporder.NeedKind{}
	for _, n := range today.NeedsYou {
		kinds[n.Order.ID] = n.Kind
	}
	// Day 4: "Aguardando o sinal há 4 dias", as for any order.
	if kinds[first] != apporder.NeedAwaitingDeposit || kinds[second] != apporder.NeedStoreOrder {
		t.Errorf("needs = %+v", today.NeedsYou)
	}
}

func TestList_OriginFilter(t *testing.T) {
	t.Parallel()
	h := storeHarness(t)
	// One awaiting its checkout payment is left out of the lists (ADR
	// 0046); one placed before ADR 0048 is not.
	_, store := h.placeBeforeTheTerm(h.page(), t, nil)
	h.create(h.staff(t), t, nil)
	got, err := h.svc.List(h.staff(t), apporder.ListFilter{Origin: order.OriginStore}, shared.PageRequest{})
	if err != nil || len(got.Items) != 1 || got.Items[0].ID != store {
		t.Errorf("store orders = %+v (%v)", got.Items, err)
	}
	if got, err := h.svc.List(h.staff(t), apporder.ListFilter{Origin: order.OriginAdmin}, shared.PageRequest{}); err != nil || len(got.Items) != 1 {
		t.Errorf("admin orders = %+v (%v)", got.Items, err)
	}
	if _, err := h.svc.List(h.staff(t), apporder.ListFilter{Origin: "web"}, shared.PageRequest{}); !errors.Is(err, shared.ErrInvalid) {
		t.Errorf("unknown origin: %v", err)
	}
}

// The client view's amounts, computed from the views' parts, are the
// aggregate's: every percent rounding, freight and discount, voided
// payments, and a confirmed sinal above a total a change lowered.
func TestClientAmounts_MatchTheDomain(t *testing.T) {
	t.Parallel()
	type step func(h *harness, v apporder.View) apporder.View
	pay := func(kind order.PaymentKind, cents int64) step {
		return func(h *harness, v apporder.View) apporder.View { return h.pay(h.staff(t), t, v, kind, cents) }
	}
	paySinal := func(h *harness, v apporder.View) apporder.View {
		return h.pay(h.staff(t), t, v, order.PaymentDeposit, v.DepositOwed.Cents())
	}
	voidLast := func(h *harness, v apporder.View) apporder.View {
		out, err := h.svc.VoidPayment(h.owner(t), apporder.VoidPaymentInput{Order: v.ID, Payment: v.Payments[len(v.Payments)-1].ID, Reason: "Errado", Version: v.Version})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	shrink := func(h *harness, v apporder.View) apporder.View {
		out, err := h.svc.Change(h.owner(t), apporder.ChangeInput{Order: v.ID, Version: v.Version, CustomerApproved: true,
			Lines: h.cart(1), Terms: apporder.TermsInput{Handover: order.HandoverPickup}})
		if err != nil {
			t.Fatal(err)
		}
		return out.Order
	}
	tests := []struct {
		name    string
		qty     int
		terms   func(h *harness) apporder.TermsInput
		percent int
		steps   []step
	}{
		{name: "33% with a voided balance", qty: 3, percent: 33,
			steps: []step{paySinal, pay(order.PaymentBalance, 10_001), voidLast, pay(order.PaymentBalance, 7_777)}},
		{name: "freight and discount, unpaid", qty: 2, percent: 37, terms: func(h *harness) apporder.TermsInput {
			return apporder.TermsInput{Handover: order.HandoverDelivery, Address: h.joao.Addresses[0].ID, FreightCents: ptr[int64](3_333), DiscountCents: ptr[int64](1_111)}
		}},
		{name: "a sinal above the lowered total", qty: 3, percent: 50, steps: []step{paySinal, shrink}},
		{name: "no sinal", qty: 1, percent: 0, steps: []step{pay(order.PaymentBalance, 1)}},
		{name: "a voided sinal", qty: 1, percent: 99, steps: []step{paySinal, voidLast}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t)
			v := h.create(h.owner(t), t, func(in *apporder.CreateInput) {
				in.Lines = h.cart(tt.qty)
				if tt.terms != nil {
					in.Terms = tt.terms(h)
				}
				in.Terms.DepositPercent = ptr(tt.percent)
			}).Order
			for _, st := range tt.steps {
				v = st(h, v)
			}
			got := h.clientView(t, v.ID)
			if got.Total != v.Total || got.Paid != v.Paid || got.BalanceDue != v.BalanceDue || got.DepositDue != v.DepositOwed {
				t.Errorf("client %v/%v/%v/%v, staff %v/%v/%v/%v", got.Total, got.Paid, got.BalanceDue, got.DepositDue,
					v.Total, v.Paid, v.BalanceDue, v.DepositOwed)
			}
		})
	}
}

// The store page reads what an order owes by its id with the client read
// model, in a store page scope only, and a store never reads another's.
func TestStorefront_DueFor(t *testing.T) {
	t.Parallel()
	h := storeHarness(t)
	placed, id := h.place(h.page(), t, nil)
	_ = placed
	due, err := h.svc.Storefront().DueFor(h.page(), id)
	if err != nil {
		t.Fatal(err)
	}
	if due.Order != id || due.Number != "P-0001" || due.Total.Cents() != 100_000 || due.DepositOwed.Cents() != 50_000 ||
		due.BalanceDue.Cents() != 100_000 || !due.AwaitingDeposit || due.Closed {
		t.Errorf("before the sinal = %+v", due)
	}

	h.payOnline(t, id, order.PaymentDeposit, 50_000)
	if due, err = h.svc.Storefront().DueFor(h.page(), id); err != nil || !due.DepositOwed.IsZero() || due.BalanceDue.Cents() != 50_000 || due.AwaitingDeposit {
		t.Errorf("after the sinal = %+v, %v", due, err)
	}

	v, err := h.svc.Get(h.staff(t), id)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.svc.Cancel(h.admin(t), apporder.CancelInput{Order: id, Reason: "Desistiu", Version: v.Version}); err != nil {
		t.Fatal(err)
	}
	if due, err = h.svc.Storefront().DueFor(h.page(), id); err != nil || !due.Closed || due.AwaitingDeposit {
		t.Errorf("cancelled = %+v, %v", due, err)
	}

	if _, err := h.svc.Storefront().DueFor(h.owner(t), id); !errors.Is(err, authz.ErrNotStore) {
		t.Errorf("staff: %v, want ErrNotStore", err)
	}
	other := appshared.WithScope(context.Background(), appshared.Scope{TenantID: shared.TenantID(testkit.NextID()), Store: true})
	if _, err := h.svc.Storefront().DueFor(other, id); !errors.Is(err, shared.ErrNotFound) {
		t.Errorf("another store: %v, want not found", err)
	}
}
