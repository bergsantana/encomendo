//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/postgres"
	appads "github.com/bergsantana/encomendo/backend/internal/app/ads"
	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/catalog"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/testkit"
	"github.com/bergsantana/encomendo/backend/test/contract/adsports"
	"github.com/bergsantana/encomendo/backend/test/contract/orderports"
	"github.com/bergsantana/encomendo/backend/test/integration/pgtest"
)

// measureAd writes, as the superuser, a draft page ad of tenant named name.
func measureAd(t *testing.T, s *pgtest.Seeder, tenant shared.TenantID, name string) shared.ID {
	t.Helper()
	id := orderedID()
	if _, err := s.DB().ExecContext(t.Context(), `INSERT INTO ads (tenant_id, id, kind, name, text, target_kind, photo_source,
		status, daily_budget_cents, area_city_key, area_city_name, area_radius_km, starts_on, created_by)
		VALUES ($1, $2, 'traffic', $3, 'T', 'page', 'store_cover', 'draft', 2000, '1', 'Campinas', 10, current_date,
		gen_random_uuid())`, tenant.String(), id.String(), name); err != nil {
		t.Fatal(err)
	}
	return id
}

// placeMeasured places a store page order with "Aceitar" as Place does, in
// one store page transaction: the order, its source naming ad (zero: none)
// and its Purchase. It returns the order and its source.
func placeMeasured(t *testing.T, w *storeWorld, ad shared.ID) (*order.Order, order.AdSource) {
	t.Helper()
	approveAccount(t, w.seed.DB(), w.tenant) // the page takes orders (ADR 0048)
	var tok shared.Secret
	copy(tok[:], pgtest.RandomHash())
	m := postgres.NewMeasurements()
	var (
		o   *order.Order
		src order.AdSource
	)
	w.in(t, w.page(), func(ctx context.Context) error {
		n, err := w.orders.NextNumber(ctx, w.tenant)
		if err != nil {
			return err
		}
		spec := testkit.NewOrder().FromStore().WithItems(1).Spec(t)
		spec.Tenant, spec.Customer, spec.Number, spec.Tracking = w.tenant, w.customer, n, tok.Hash()
		spec.Workflow = defaultWorkflow(t, w.tx)
		if o, err = order.New(spec); err != nil {
			return err
		}
		if err := w.orders.InsertFromStore(ctx, o); err != nil {
			return err
		}
		now := dbNow()
		src, _ = order.NewStorePageSource(o.ID(), order.Arrival{FBClid: "IwAR0AbC", LandedAt: now.Add(-time.Hour)}, "92999990000", now)
		src.Ad = ad
		if err := m.AddSource(ctx, src); err != nil {
			return err
		}
		c, ok := order.NewPurchase(order.PurchaseSpec{
			ID: orderedID(), Source: src, Value: testkit.BRL(t, 100_000), SourceURL: "https://loja.encomendo.com.br/",
			UserAgent: "Mozilla/5.0", IP: "203.0.113.7", At: now,
		})
		if !ok {
			t.Fatal("no Purchase")
		}
		added, err := m.Enqueue(ctx, c)
		if err == nil && !added {
			t.Error("a new order's Purchase was not queued")
		}
		return err
	})
	// Every store page order waits for its payment at checkout (ADR 0048),
	// and its Purchase goes once it is paid (ADR 0046): the client pays,
	// written as the superuser.
	if _, err := w.seed.DB().ExecContext(t.Context(), `UPDATE orders SET checkout_state = 'paid' WHERE id = $1`,
		o.ID().String()); err != nil {
		t.Fatal(err)
	}
	return o, src
}

// conversionRow reads, past RLS, an order's conversion of kind.
func conversionRow(t *testing.T, s *pgtest.Seeder, id shared.OrderID, kind string) (sent, dropped, browser bool) {
	t.Helper()
	if err := s.DB().QueryRowContext(t.Context(), `SELECT sent_at IS NOT NULL, dropped_at IS NOT NULL,
		user_agent IS NOT NULL OR client_ip IS NOT NULL FROM ad_conversions WHERE order_id = $1 AND kind = $2`,
		id.String(), kind).Scan(&sent, &dropped, &browser); err != nil {
		t.Fatal(err)
	}
	return sent, dropped, browser
}

// TestMeasurements_PlaceReadAndStop: the store page keeps the consent, the
// ad and the Purchase of its own order; staff read the source with the
// ad's name; a Pagamento is queued once; "Parar a medição" forgets the
// click id and the ad, drops what was not sent and erases its browser,
// once.
func TestMeasurements_PlaceReadAndStop(t *testing.T) {
	w := newStoreWorld(t)
	m := postgres.NewMeasurements()
	ad := measureAd(t, w.seed, w.tenant, "Banco — Manaus")
	o, placed := placeMeasured(t, w, ad)

	w.in(t, w.staff(), func(ctx context.Context) error {
		got, ok, err := m.Source(ctx, o.ID())
		if err != nil || !ok {
			return errors.Join(err, errors.New("no source"))
		}
		if got.AdName != "Banco — Manaus" || got.Ad != ad || got.FBC != placed.FBC || got.Via != order.AdViaStorePage ||
			!got.ConsentAt.Equal(placed.ConsentAt) || !got.MatchExpiresAt.Equal(placed.MatchExpiresAt) {
			t.Errorf("source = %+v, want %+v named", got, placed)
		}
		if again, err := m.Enqueue(ctx, mustPurchase(t, placed)); err != nil || again {
			t.Errorf("a second Purchase: added %v, %v; want ignored", again, err)
		}
		pay, ok := order.NewPayment(orderedID(), got.AdSource, testkit.BRL(t, 100_000), dbNow())
		if !ok {
			t.Fatal("no Pagamento")
		}
		if added, err := m.Enqueue(ctx, pay); err != nil || !added {
			t.Errorf("the Pagamento: added %v, %v", added, err)
		}
		src := got.AdSource
		if !src.Stop(w.user, dbNow()) {
			t.Fatal("not stoppable")
		}
		if err := m.Stop(ctx, src); err != nil {
			return err
		}
		if err := m.Stop(ctx, src); !errors.Is(err, shared.ErrVersionConflict) {
			t.Errorf("a second stop: %v, want a version conflict", err)
		}
		stopped, _, err := m.Source(ctx, o.ID())
		if err == nil && (stopped.StoppedAt.IsZero() || stopped.StoppedBy != w.user || !stopped.Ad.IsZero() ||
			stopped.FBC != "" || stopped.AdName != "" || stopped.ConsentAt.IsZero()) {
			t.Errorf("stopped source = %+v", stopped)
		}
		return err
	})
	for _, kind := range []string{"purchase", "payment"} {
		if sent, dropped, browser := conversionRow(t, w.seed, o.ID(), kind); sent || !dropped || browser {
			t.Errorf("%s after the stop: sent %v dropped %v browser kept %v", kind, sent, dropped, browser)
		}
	}
}

func mustPurchase(t *testing.T, src order.AdSource) order.Conversion {
	t.Helper()
	c, ok := order.NewPurchase(order.PurchaseSpec{
		ID: orderedID(), Source: src, Value: testkit.BRL(t, 1), SourceURL: "https://loja.encomendo.com.br/", UserAgent: "UA", At: dbNow(),
	})
	if !ok {
		t.Fatal("no Purchase")
	}
	return c
}

// TestMeasurements_ScopesAndNoAd: an order with no source reads none, a
// source with no ad has no name, a lead form source goes in from staff, and
// the store page reads nothing.
func TestMeasurements_ScopesAndNoAd(t *testing.T) {
	w := newStoreWorld(t)
	m := postgres.NewMeasurements()
	o, _ := placeMeasured(t, w, shared.ID{})
	other, _ := w.place(t)
	ad := measureAd(t, w.seed, w.tenant, "Formulário")
	w.in(t, w.staff(), func(ctx context.Context) error {
		if got, ok, err := m.Source(ctx, o.ID()); err != nil || !ok || got.AdName != "" || !got.Ad.IsZero() {
			t.Errorf("source with no ad = %+v, %v, %v", got, ok, err)
		}
		if err := m.AddSource(ctx, order.NewLeadFormSource(other.ID(), ad)); err != nil {
			return err
		}
		got, ok, err := m.Source(ctx, other.ID())
		if err == nil && (!ok || got.Via != order.AdViaLeadForm || got.AdName != "Formulário" || got.Measured()) {
			t.Errorf("lead form source = %+v, %v", got, ok)
		}
		return err
	})
	err := w.tx.WithinTx(appshared.WithScope(context.Background(), w.page()), func(ctx context.Context) error {
		_, _, err := m.Source(ctx, o.ID())
		return err
	})
	if err == nil {
		t.Error("the store page read an order's source")
	}
}

// TestConversionQueue_SendsAndSweeps: in the store's system scope the queue
// hands out its pending conversions oldest first with the order's contact
// and click id, never a stopped order's; marking erases the browser; stale
// ones are dropped; click ids go at their expiry, with a cancelled order or
// a sent Pagamento, and a live one stays. A staff scope reaches none of it.
func TestConversionQueue_SendsAndSweeps(t *testing.T) {
	w := newStoreWorld(t)
	q, m := postgres.NewConversionQueue(), postgres.NewMeasurements()
	first, _ := placeMeasured(t, w, shared.ID{})
	second, _ := placeMeasured(t, w, shared.ID{})
	_, stopSrc := placeMeasured(t, w, shared.ID{})
	db := w.seed.DB()
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.ExecContext(t.Context(), query, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`UPDATE ad_conversions SET event_at = now() - interval '1 hour' WHERE order_id = $1`, first.ID().String())
	w.in(t, w.staff(), func(ctx context.Context) error {
		stopSrc.Stop(w.user, dbNow())
		return m.Stop(ctx, stopSrc)
	})
	system := appshared.Scope{TenantID: w.tenant, System: true}
	w.in(t, system, func(ctx context.Context) error {
		got, err := q.Pending(ctx, 10)
		if err != nil {
			return err
		}
		if len(got) != 2 || got[0].Order != first.ID() || got[1].Order != second.ID() {
			t.Fatalf("pending = %+v, want first then second, not the stopped order", got)
		}
		p := got[0]
		// The WhatsApp is the source's own copy: the system scope reads no
		// customer (customers is staff_only, 0021).
		if p.Email != "ana@example.com" || p.FBC == "" || p.Phone != "92999990000" || p.UserAgent != "Mozilla/5.0" ||
			p.IP != "203.0.113.7" || p.Kind != order.ConversionPurchase || p.Value.Cents() != 100_000 || p.SourceURL == "" {
			t.Errorf("pending[0] = %+v", p)
		}
		if err := q.MarkSent(ctx, []shared.ID{got[0].ID}, dbNow()); err != nil {
			return err
		}
		return q.Drop(ctx, []shared.ID{got[1].ID}, dbNow())
	})
	if sent, _, browser := conversionRow(t, w.seed, first.ID(), "purchase"); !sent || browser {
		t.Errorf("sent: %v, browser kept %v", sent, browser)
	}
	if _, dropped, browser := conversionRow(t, w.seed, second.ID(), "purchase"); !dropped || browser {
		t.Errorf("dropped: %v, browser kept %v", dropped, browser)
	}

	stale, _ := placeMeasured(t, w, shared.ID{})
	exec(`UPDATE ad_conversions SET event_at = now() - interval '8 days' WHERE order_id = $1`, stale.ID().String())
	w.in(t, system, func(ctx context.Context) error {
		n, err := q.DropBefore(ctx, dbNow().Add(-order.MeasurementWindow), dbNow())
		if err == nil && n != 1 {
			t.Errorf("DropBefore dropped %d, want 1", n)
		}
		return err
	})
	if _, dropped, browser := conversionRow(t, w.seed, stale.ID(), "purchase"); !dropped || browser {
		t.Errorf("stale: dropped %v, browser kept %v", dropped, browser)
	}
	sweepClickIDs(t, w, q, exec)
	checkQueueRefusesStaff(t, w, q)
}

// sweepClickIDs: ClearClickIDs erases an expired click id, a cancelled
// order's and one whose Pagamento was sent, and keeps a live one.
func sweepClickIDs(t *testing.T, w *storeWorld, q *postgres.ConversionQueue, exec func(string, ...any)) {
	t.Helper()
	expired, _ := placeMeasured(t, w, shared.ID{})
	cancelled, _ := placeMeasured(t, w, shared.ID{})
	paid, _ := placeMeasured(t, w, shared.ID{})
	live, _ := placeMeasured(t, w, shared.ID{})
	exec(`UPDATE order_ad_sources SET match_expires_at = now() - interval '1 minute' WHERE order_id = $1`, expired.ID().String())
	exec(`UPDATE orders SET cancelled_at = now(), cancel_reason = 'Desistiu' WHERE id = $1`, cancelled.ID().String())
	exec(`INSERT INTO ad_conversions (tenant_id, id, order_id, kind, event_at, value_cents, currency, sent_at)
		VALUES ($1, gen_random_uuid(), $2, 'payment', now(), 1, 'BRL', now())`, w.tenant.String(), paid.ID().String())
	w.in(t, appshared.Scope{TenantID: w.tenant, System: true}, func(ctx context.Context) error {
		_, err := q.ClearClickIDs(ctx, dbNow())
		return err
	})
	for o, want := range map[*order.Order]bool{expired: false, cancelled: false, paid: false, live: true} {
		var kept bool
		if err := w.seed.DB().QueryRowContext(t.Context(), `SELECT fbc IS NOT NULL AND contact_phone IS NOT NULL
			AND match_expires_at IS NOT NULL FROM order_ad_sources WHERE order_id = $1`, o.ID().String()).Scan(&kept); err != nil {
			t.Fatal(err)
		}
		if kept != want {
			t.Errorf("order %s click id kept = %v, want %v", o.Number(), kept, want)
		}
	}
}

// checkQueueRefusesStaff: the queue serves the system scope only.
func checkQueueRefusesStaff(t *testing.T, w *storeWorld, q *postgres.ConversionQueue) {
	t.Helper()
	err := w.tx.WithinTx(appshared.WithScope(context.Background(), w.staff()), func(ctx context.Context) error {
		_, err := q.Pending(ctx, 1)
		return err
	})
	if err == nil {
		t.Error("a staff scope read the queue")
	}
}

// TestMeasuringReads_StoreFunctions: the store page learns whether its own
// store measures and whether an id is one of its ads, and nothing else.
func TestMeasuringReads_StoreFunctions(t *testing.T) {
	w := newOrderWorld(t)
	r := postgres.NewMeasuringReads()
	measuring, _ := w.store(t)
	connectMeta(t, w, measuring, "needs_reconnect")
	silent, _ := w.store(t)
	ad := measureAd(t, w.seed, measuring, "A")
	read := func(tenant shared.TenantID) (bool, bool) {
		t.Helper()
		var on, known bool
		err := w.tx.WithinTx(appshared.WithScope(context.Background(), appshared.Scope{TenantID: tenant, Store: true}),
			func(ctx context.Context) error {
				var err error
				if on, err = r.StoreMeasures(ctx); err != nil {
					return err
				}
				known, err = r.StoreAdExists(ctx, ad)
				return err
			})
		if err != nil {
			t.Fatal(err)
		}
		return on, known
	}
	if on, known := read(measuring); !on || !known {
		t.Errorf("measuring store: measures %v, knows its ad %v", on, known)
	}
	if on, known := read(silent); on || known {
		t.Errorf("another store: measures %v, knows the ad %v", on, known)
	}
	staff := appshared.Scope{TenantID: measuring, UserID: w.staff[measuring]}
	err := w.tx.WithinTx(appshared.WithScope(context.Background(), staff), func(ctx context.Context) error {
		_, err := r.StoreMeasures(ctx)
		return err
	})
	if err == nil {
		t.Error("a staff scope called the store function")
	}
}

// TestAds_OrdersCountsFromOurOrders: "Pedidos" and "Valor dos pedidos" per
// ad, from the orders that came from it, cancelled ones left out, each
// order's total now, within a window by the order's creation.
func TestAds_OrdersCountsFromOurOrders(t *testing.T) {
	w := newStoreWorld(t)
	ad, other := measureAd(t, w.seed, w.tenant, "A"), measureAd(t, w.seed, w.tenant, "B")
	a1, _ := placeMeasured(t, w, ad)
	a2, _ := placeMeasured(t, w, ad)
	cancelled, _ := placeMeasured(t, w, ad)
	old, _ := placeMeasured(t, w, ad)
	db := w.seed.DB()
	for q, id := range map[string]shared.OrderID{
		`UPDATE orders SET discount_cents = 500 WHERE id = $1`:                             a2.ID(),
		`UPDATE orders SET cancelled_at = now(), cancel_reason = 'Desistiu' WHERE id = $1`: cancelled.ID(),
		`UPDATE orders SET created_at = now() - interval '40 days' WHERE id = $1`:          old.ID(),
	} {
		if _, err := db.ExecContext(t.Context(), q, id.String()); err != nil {
			t.Fatal(err)
		}
	}
	var sub int64
	if err := db.QueryRowContext(t.Context(), `SELECT subtotal_cents FROM orders WHERE id = $1`, a1.ID().String()).Scan(&sub); err != nil {
		t.Fatal(err)
	}
	repo := postgres.NewAds()
	w.in(t, w.staff(), func(ctx context.Context) error {
		life, err := repo.Orders(ctx, []shared.ID{ad, other}, appads.Window{})
		if err != nil {
			return err
		}
		if got := life[ad]; got.Count != 3 || got.Value.Cents() != 3*sub-500 {
			t.Errorf("whole life = %+v, want 3 orders worth %d", got, 3*sub-500)
		}
		if _, ok := life[other]; ok {
			t.Error("an ad with no orders is listed")
		}
		now := dbNow()
		month, err := repo.Orders(ctx, []shared.ID{ad}, appads.Window{From: now.AddDate(0, 0, -30), To: now.Add(time.Hour)})
		if err == nil && (month[ad].Count != 2 || month[ad].Value.Cents() != 2*sub-500) {
			t.Errorf("last 30 days = %+v, want 2 orders", month[ad])
		}
		return err
	})
}

// TestPlatformStores_WithMeasuringWork: the worker's list names a store
// with a conversion to send and one with a click id past its time, never
// one with nothing to do.
func TestPlatformStores_WithMeasuringWork(t *testing.T) {
	pending, expired, idle := newStoreWorld(t), newStoreWorld(t), newStoreWorld(t)
	placeMeasured(t, pending, shared.ID{})
	e, _ := placeMeasured(t, expired, shared.ID{})
	i, _ := placeMeasured(t, idle, shared.ID{})
	db := pending.seed.DB()
	for _, q := range []struct {
		sql string
		id  shared.OrderID
	}{
		{`UPDATE ad_conversions SET sent_at = now(), user_agent = NULL, client_ip = NULL WHERE order_id = $1`, e.ID()},
		{`UPDATE order_ad_sources SET match_expires_at = now() - interval '1 minute' WHERE order_id = $1`, e.ID()},
		{`UPDATE ad_conversions SET sent_at = now(), user_agent = NULL, client_ip = NULL WHERE order_id = $1`, i.ID()},
	} {
		if _, err := db.ExecContext(t.Context(), q.sql, q.id.String()); err != nil {
			t.Fatal(err)
		}
	}
	suspended := newStoreWorld(t)
	placeMeasured(t, suspended, shared.ID{})
	if _, err := db.ExecContext(t.Context(), `UPDATE tenants SET status = 'suspended' WHERE id = $1`, suspended.tenant.String()); err != nil {
		t.Fatal(err)
	}
	got, err := postgres.NewPlatformStores(openPlatform(t)).WithMeasuringWork(t.Context(), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	listed := func(tenant shared.TenantID) bool {
		return slices.ContainsFunc(got, func(s postgres.MeasuringStore) bool { return s.Tenant == tenant && s.Active })
	}
	for tenant, want := range map[shared.TenantID]bool{pending.tenant: true, expired.tenant: true, idle.tenant: false} {
		if listed(tenant) != want {
			t.Errorf("store %s listed = %v, want %v", tenant, !want, want)
		}
	}
	// A suspended store is listed, not to send, but so its week is swept.
	if !slices.ContainsFunc(got, func(s postgres.MeasuringStore) bool { return s.Tenant == suspended.tenant && !s.Active }) {
		t.Errorf("the suspended store is not listed as suspended: %+v", got)
	}
}

var _ apporder.Measurements = (*postgres.Measurements)(nil)

// The Measurements repository's contract (0038), the same suite the
// in-memory fake passes (test/contract/orderports), in a staff scope.
func TestMeasurements_Contract(t *testing.T) {
	w := newOrderWorld(t)
	orderports.RunMeasurements(t, func(*testing.T) orderports.MeasurementsHarness {
		return orderports.MeasurementsHarness{
			Measurements: postgres.NewMeasurements(), Tx: w.tx, NewID: orderedID, Now: dbNow,
			NewStore: func(t *testing.T) orderports.MeasureStore {
				tenant, user := w.store(t)
				return orderports.MeasureStore{Tenant: tenant, User: user}
			},
			NewOrder: func(t *testing.T, s orderports.MeasureStore) shared.OrderID {
				id, _ := w.order(t, s.Tenant, catalog.ModeToOrder, 1)
				return id
			},
			NewAd: func(t *testing.T, s orderports.MeasureStore, name string) shared.ID {
				return measureAd(t, w.seed, s.Tenant, name)
			},
		}
	})
}

// The ConversionQueue's contract (0038), the same suite the in-memory fake
// passes (test/contract/adsports), in the store's system scope; each store
// is a store page that placed measured orders.
func TestConversionQueue_Contract(t *testing.T) {
	tx := postgres.NewTxManager(openApp(t))
	adsports.RunConversionQueue(t, func(*testing.T) adsports.QueueHarness {
		var mu sync.Mutex
		worlds := map[shared.TenantID]*storeWorld{}
		return adsports.QueueHarness{
			Queue: postgres.NewConversionQueue(), Tx: tx, Now: dbNow, Email: "ana@example.com",
			NewStore: func(t *testing.T) adsports.Store {
				w := newStoreWorld(t)
				mu.Lock()
				defer mu.Unlock()
				worlds[w.tenant] = w
				return adsports.Store{Tenant: w.tenant, User: w.user}
			},
			Seed: func(t *testing.T, s adsports.Store, spec adsports.SeedSpec) (shared.OrderID, shared.ID) {
				mu.Lock()
				w := worlds[s.Tenant]
				mu.Unlock()
				return seedQueued(t, w, spec)
			},
		}
	})
}

// seedQueued places a measured order in w and shapes it as spec says, past
// RLS.
func seedQueued(t *testing.T, w *storeWorld, spec adsports.SeedSpec) (shared.OrderID, shared.ID) {
	t.Helper()
	o, _ := placeMeasured(t, w, shared.ID{})
	db, id := w.seed.DB(), o.ID().String()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.ExecContext(t.Context(), q, args...); err != nil {
			t.Fatal(err)
		}
	}
	expires := spec.MatchExpires
	if expires.IsZero() {
		expires = spec.At.Add(order.MeasurementWindow)
	}
	exec(`UPDATE ad_conversions SET event_at = $2 WHERE order_id = $1`, id, spec.At)
	exec(`UPDATE order_ad_sources SET match_expires_at = least($2, consent_at + interval '7 days') WHERE order_id = $1`, id, expires)
	if spec.Stopped {
		exec(`UPDATE order_ad_sources SET fbc = NULL, contact_phone = NULL, match_expires_at = NULL, ad_id = NULL,
			stopped_at = now(), stopped_by = $2 WHERE order_id = $1`, id, w.user.String())
	}
	if spec.Cancelled {
		exec(`UPDATE orders SET cancelled_at = now(), cancel_reason = 'Desistiu' WHERE id = $1`, id)
	}
	if spec.PaymentSent {
		exec(`INSERT INTO ad_conversions (tenant_id, id, order_id, kind, event_at, value_cents, currency, sent_at)
			VALUES ($1, gen_random_uuid(), $2, 'payment', $3, 1, 'BRL', $3)`, w.tenant.String(), id, spec.At)
	}
	var conv string
	if err := db.QueryRowContext(t.Context(), `SELECT id FROM ad_conversions WHERE order_id = $1 AND kind = 'purchase'`, id).
		Scan(&conv); err != nil {
		t.Fatal(err)
	}
	cid, err := shared.ParseID(conv)
	if err != nil {
		t.Fatal(err)
	}
	return o.ID(), cid
}
