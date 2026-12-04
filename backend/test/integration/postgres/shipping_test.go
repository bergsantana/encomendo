//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	appcatalog "github.com/bergsantana/encomendo/backend/internal/app/catalog"

	"github.com/bergsantana/encomendo/backend/internal/adapter/postgres"
	"github.com/bergsantana/encomendo/backend/internal/adapter/system"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	appshipping "github.com/bergsantana/encomendo/backend/internal/app/shipping"
	"github.com/bergsantana/encomendo/backend/internal/domain/catalog"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/purchasing"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
	"github.com/bergsantana/encomendo/backend/internal/domain/workflow"
	"github.com/bergsantana/encomendo/backend/internal/testkit"
	"github.com/bergsantana/encomendo/backend/test/contract/shippingports"
	"github.com/bergsantana/encomendo/backend/test/integration/pgtest"
)

// dbNow is the time the harness stamps rows with: the wall clock cut to the
// microseconds Postgres keeps, so a value written and read back is equal.
func dbNow() time.Time { return time.Now().UTC().Truncate(time.Microsecond) }

// The shipping repositories' contract, the same suite the in-memory fakes
// pass (test/contract/shippingports). It runs as encomendo_app against real
// rows, real RLS, the column grants and the functions of 0030.
func TestShippingRepositories_Contract(t *testing.T) {
	w := newOrderWorld(t)
	ids := system.NewIDs()
	shippingports.Run(t, func(*testing.T) shippingports.Harness {
		return shippingports.Harness{
			Settings: postgres.NewShippingSettings(), Connections: postgres.NewShippingConnections(),
			Shipments: postgres.NewShippingShipments(ids), Events: postgres.NewShippingEvents(ids),
			StoreSource: postgres.NewShippingStoreSource(), StoreRules: postgres.NewShippingStoreRules(),
			ClientReads: postgres.NewShippingClientReads(), Inbox: postgres.NewShippingWebhooks(w.tx),
			Tx: w.tx, NewID: orderedID, Now: dbNow,
			Expire: func(t *testing.T, s shippingports.Store) {
				t.Helper()
				// Past RLS: the token's expiry moves back, as time moving on would.
				_, err := w.seed.DB().ExecContext(t.Context(),
					`UPDATE shipping_connections SET access_expires_at = now() - interval '1 minute' WHERE tenant_id = $1`, s.Tenant.String())
				if err != nil {
					t.Fatal(err)
				}
			},
			NewStore: func(t *testing.T) shippingports.Store {
				tenant, user := w.store(t)
				return shippingports.Store{Tenant: tenant, User: user}
			},
			NewOrder: func(t *testing.T, tenant shared.TenantID) shared.OrderID {
				id, _ := w.order(t, tenant, catalog.ModeToOrder, 1)
				return id
			},
			LinkClient: func(t *testing.T, tenant shared.TenantID, o shared.OrderID) shared.ClientAccountID {
				account := w.seed.ClientAccount()
				w.seed.LinkOrder(tenant, o.String(), account)
				return account
			},
			Freights: postgres.NewShippingFreights(),
			ChooseMelhorEnvio: func(t *testing.T, tenant shared.TenantID, o shared.OrderID, freightCents int64, feeCents *int64) {
				t.Helper()
				// Past RLS: the order becomes a delivery with a whole Melhor
				// Envio choice (orders_shipping_whole), as a quote would make it.
				_, err := w.seed.DB().ExecContext(t.Context(), `UPDATE orders SET handover = 'delivery',
					delivery_address_id = gen_random_uuid(), delivery_address = '{"cep": "69057000"}', freight_cents = $3,
					shipping_source = 'melhor_envio', shipping_service = '2', shipping_carrier = 'correios',
					shipping_carrier_name = 'Correios', shipping_service_name = 'SEDEX', shipping_price_cents = $3,
					shipping_days = 3, shipping_postal_code = '69057000', shipping_quoted_at = now(),
					shipping_lines_key = repeat('a', 64), shipping_fee_cents = $4
					WHERE tenant_id = $1 AND id = $2`, tenant.String(), o.String(), freightCents, feeCents)
				if err != nil {
					t.Fatal(err)
				}
			},
		}
	})
}

// shippingWorld is an order world with the shipping repositories on it.
type shippingWorld struct {
	*orderWorld
	tenant    shared.TenantID
	user      shared.UserID
	order     shared.OrderID
	shipments *postgres.ShippingShipments
	events    *postgres.ShippingEvents
}

func newShippingWorld(t *testing.T) *shippingWorld {
	t.Helper()
	w := newOrderWorld(t)
	tenant, user := w.store(t)
	id, _ := w.order(t, tenant, catalog.ModeToOrder, 1)
	ids := system.NewIDs()
	return &shippingWorld{
		orderWorld: w, tenant: tenant, user: user, order: id,
		shipments: postgres.NewShippingShipments(ids), events: postgres.NewShippingEvents(ids),
	}
}

func (w *shippingWorld) staff() appshared.Scope {
	return appshared.Scope{TenantID: w.tenant, UserID: w.user}
}
func (w *shippingWorld) system() appshared.Scope {
	return appshared.Scope{TenantID: w.tenant, System: true}
}

func (w *shippingWorld) in(scope appshared.Scope, fn func(ctx context.Context) error) error {
	return w.tx.WithinTx(appshared.WithScope(context.Background(), scope), fn)
}

// generatedLabel stores a Correios label of the order, generated, and returns
// it with its Melhor Envio order id.
func (w *shippingWorld) generatedLabel(t *testing.T) (*shipping.Shipment, string) {
	t.Helper()
	pkg, err := shipping.RestorePackage(800, 10, 20, 30)
	if err != nil {
		t.Fatal(err)
	}
	opt := shipping.Option{
		ID: shipping.MelhorEnvioOptionID("1"), Source: shipping.SourceMelhorEnvio, Service: "1", Carrier: shipping.CarrierCorreios,
		CarrierName: "Correios", ServiceName: "PAC", Days: 6,
		Packed: []shipping.Volume{{Package: pkg, Products: []shipping.VolumeProduct{{Ref: "item:1", Quantity: 1}}}},
	}
	sh, err := shipping.NewLabel(w.tenant, shared.ShipmentID(orderedID()), w.order, opt, shipping.LabelPlan{Volume: 1, Volumes: opt.Packed}, w.user, dbNow())
	if err != nil {
		t.Fatal(err)
	}
	providerID := "ME-" + orderedID().String()
	cost, _ := shared.NewMoney(1500, "BRL")
	if err := w.in(w.staff(), func(ctx context.Context) error { return w.shipments.Insert(ctx, sh) }); err != nil {
		t.Fatal(err)
	}
	err = w.in(w.staff(), func(ctx context.Context) error {
		got, err := w.shipments.ByID(ctx, sh.ID())
		if err != nil {
			return err
		}
		if err := got.InCart(providerID, "ORD-1", cost); err != nil {
			return err
		}
		if err := got.Paid(); err != nil {
			return err
		}
		if err := got.Generated(); err != nil {
			return err
		}
		sh = got
		return w.shipments.Update(ctx, got)
	})
	if err != nil {
		t.Fatal(err)
	}
	return sh, providerID
}

// TestShipments_OnlyTheSystemStoresEvents: a staff save of a shipment whose
// events the table already has writes none and succeeds; one that brings a
// new event is refused by the table's policy, since only the worker records
// an event (0030). The system's save stores it as applied.
func TestShipments_OnlyTheSystemStoresEvents(t *testing.T) {
	t.Parallel()
	w := newShippingWorld(t)
	sh, _ := w.generatedLabel(t)
	posted, err := shipping.NewTrackingEvent(shipping.EventPosted, dbNow(), shipping.SourcePoll, "AA123456789BR")
	if err != nil {
		t.Fatal(err)
	}
	apply := func(scope appshared.Scope) error {
		return w.in(scope, func(ctx context.Context) error {
			got, err := w.shipments.ByID(ctx, sh.ID())
			if err != nil {
				return err
			}
			if _, err := got.ApplyEvent(posted); err != nil {
				return err
			}
			return w.shipments.Update(ctx, got)
		})
	}
	if err := apply(w.staff()); err == nil || !refusedWithNoSentinel(err) {
		t.Errorf("a staff scope stored a tracking event: %v", err)
	}
	if err := apply(w.system()); err != nil {
		t.Fatalf("the system's save: %v", err)
	}
	var applied int
	err = w.seed.DB().QueryRowContext(t.Context(), `SELECT count(*) FROM shipment_events WHERE shipment_id = $1 AND applied_at IS NOT NULL AND source = 'poll'`,
		sh.ID().String()).Scan(&applied)
	if err != nil || applied != 1 {
		t.Errorf("applied events = %d, %v, want 1", applied, err)
	}
	// Staff may save the shipment again: its one event is stored already.
	err = w.in(w.staff(), func(ctx context.Context) error {
		got, err := w.shipments.ByID(ctx, sh.ID())
		if err != nil {
			return err
		}
		if len(got.Events()) != 1 {
			t.Errorf("the shipment reads %d events, want 1", len(got.Events()))
		}
		got.Release()
		return w.shipments.Update(ctx, got)
	})
	if err != nil {
		t.Errorf("a staff save with its events stored: %v", err)
	}
}

// TestShippingWebhooks_BadInput: an event dated more than a day ahead is the
// function's 22023, which matches shared.ErrInvalid; an id too long for a
// label is simply unknown; and the inbox leaves nothing behind either way.
func TestShippingWebhooks_BadInput(t *testing.T) {
	t.Parallel()
	w := newShippingWorld(t)
	_, providerID := w.generatedLabel(t)
	inbox := postgres.NewShippingWebhooks(w.tx)
	future, err := shipping.NewTrackingEvent(shipping.EventPosted, time.Now().Add(48*time.Hour), shipping.SourceWebhook, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := inbox.Store(t.Context(), shipping.WebhookEvent{ProviderOrderID: providerID, Event: future}); !errors.Is(err, shared.ErrInvalid) {
		t.Errorf("an event two days ahead = %v, want ErrInvalid", err)
	}
	ok, _ := shipping.NewTrackingEvent(shipping.EventPosted, dbNow(), shipping.SourceWebhook, "")
	long := shipping.WebhookEvent{ProviderOrderID: strings.Repeat("x", 101), Event: ok}
	if got, err := inbox.Store(t.Context(), long); err != nil || got != appshipping.WebhookUnknown {
		t.Errorf("an id of 101 characters = %q, %v, want unknown", got, err)
	}
	var n int
	if err := w.seed.DB().QueryRowContext(t.Context(), `SELECT count(*) FROM shipment_events WHERE tenant_id = $1`, w.tenant.String()).Scan(&n); err != nil || n != 0 {
		t.Errorf("stored events = %d, %v, want none", n, err)
	}
}

// TestPlatformStores_ShippingLists: the platform role lists the stores with a
// connection to refresh, labels to poll and events to apply, and leaves a
// suspended store out of each.
func TestPlatformStores_ShippingLists(t *testing.T) {
	t.Parallel()
	w := newShippingWorld(t)
	quiet := w.seed.Tenant(w.seed.User())
	stores := postgres.NewPlatformStores(openPlatform(t))
	contains := func(list []shared.TenantID, err error, tenant shared.TenantID) bool {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return slices.Contains(list, tenant)
	}
	ctx := t.Context()
	list, err := stores.WithConnectionsToRefresh(ctx, time.Now())
	if contains(list, err, w.tenant) {
		t.Error("a store with no connection is due for a refresh")
	}
	connect := func(life time.Duration, state string) {
		_, err := w.seed.DB().ExecContext(ctx, `INSERT INTO shipping_connections (tenant_id, state, access_token_ciphertext, refresh_token_ciphertext,
			token_key_id, access_expires_at, refresh_expires_at, connected_by, connected_at)
			VALUES ($1, $2, '\x01', '\x02', 'k1', now() + $3::interval, now() + interval '45 days', gen_random_uuid(), now())
			ON CONFLICT (tenant_id) DO UPDATE SET state = $2, access_expires_at = now() + $3::interval`,
			w.tenant.String(), state, life.String())
		if err != nil {
			t.Fatal(err)
		}
	}
	connect(30*24*time.Hour, "connected")
	list, err = stores.WithConnectionsToRefresh(ctx, time.Now())
	if contains(list, err, w.tenant) {
		t.Error("a link with 30 days left is due")
	}
	connect(3*24*time.Hour, "connected")
	list, err = stores.WithConnectionsToRefresh(ctx, time.Now())
	if !contains(list, err, w.tenant) || contains(list, nil, quiet) {
		t.Errorf("a link with 3 days left: due list %v", list)
	}
	connect(3*24*time.Hour, "needs_reconnect")
	list, err = stores.WithConnectionsToRefresh(ctx, time.Now())
	if contains(list, err, w.tenant) {
		t.Error("a link that needs reconnecting is due: it waits for its owner")
	}

	if list, err = stores.WithLabelsToPoll(ctx); contains(list, err, w.tenant) {
		t.Error("a store with no label is polled")
	}
	_, providerID := w.generatedLabel(t)
	if list, err = stores.WithLabelsToPoll(ctx); !contains(list, err, w.tenant) {
		t.Error("a store with a generated label is not polled")
	}
	if list, err = stores.WithTrackingEventsToApply(ctx); contains(list, err, w.tenant) {
		t.Error("a store with no event is listed")
	}
	e, _ := shipping.NewTrackingEvent(shipping.EventPosted, dbNow(), shipping.SourceWebhook, "")
	if got, err := postgres.NewShippingWebhooks(w.tx).Store(ctx, shipping.WebhookEvent{ProviderOrderID: providerID, Event: e}); err != nil || got != appshipping.WebhookStored {
		t.Fatalf("webhook = %q, %v", got, err)
	}
	if list, err = stores.WithTrackingEventsToApply(ctx); !contains(list, err, w.tenant) {
		t.Error("a store with a pending event is not listed")
	}
	if _, err := w.seed.DB().ExecContext(ctx, `UPDATE tenants SET status = 'suspended' WHERE id = $1`, w.tenant.String()); err != nil {
		t.Fatal(err)
	}
	for name, got := range map[string]func() ([]shared.TenantID, error){
		"connections": func() ([]shared.TenantID, error) { return stores.WithConnectionsToRefresh(ctx, time.Now()) },
		"labels":      func() ([]shared.TenantID, error) { return stores.WithLabelsToPoll(ctx) },
		"events":      func() ([]shared.TenantID, error) { return stores.WithTrackingEventsToApply(ctx) },
	} {
		list, err := got()
		if contains(list, err, w.tenant) {
			t.Errorf("%s: a suspended store is listed", name)
		}
	}
}

// TestShippingConnections_NoTokenInTheAuditLog: saving, refreshing and
// reconnecting a link leaves an audit entry for the first and the last only,
// and no entry holds a ciphertext or a key id.
func TestShippingConnections_NoTokenInTheAuditLog(t *testing.T) {
	t.Parallel()
	w := newShippingWorld(t)
	repo := postgres.NewShippingConnections()
	now := dbNow()
	sealed := func(tag string) shipping.Sealed {
		return shipping.Sealed{Ciphertext: []byte("sealed-" + tag + "-" + orderedID().String()), KeyID: "k1"}
	}
	c, err := shipping.Connect(shipping.ConnectSpec{
		Tenant: w.tenant, Access: sealed("a"), Refresh: sealed("r"), AccessExpires: now.Add(time.Hour), RefreshExpires: now.Add(shipping.RefreshTokenLife),
		AccountName: "Loja", AccountEmail: "loja@exemplo.com.br", By: w.user, Now: now,
	})
	if err != nil {
		t.Fatal(err)
	}
	step := func(scope appshared.Scope, change func(*shipping.Connection) error) {
		t.Helper()
		err := w.in(scope, func(ctx context.Context) error {
			cur, found, err := repo.Get(ctx)
			if err != nil {
				return err
			}
			if !found {
				cur = c
			} else if err := change(cur); err != nil {
				return err
			}
			return repo.Save(ctx, cur)
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	step(w.staff(), nil)
	step(w.system(), func(cur *shipping.Connection) error {
		return cur.Refreshed(sealed("a2"), sealed("r2"), now.Add(30*24*time.Hour), now)
	})
	step(w.staff(), func(cur *shipping.Connection) error {
		return cur.Reconnect(shipping.ConnectSpec{
			Tenant: w.tenant, Access: sealed("a3"), Refresh: sealed("r3"), AccessExpires: now.Add(time.Hour),
			RefreshExpires: now.Add(shipping.RefreshTokenLife), AccountName: "Outra loja", By: w.user, Now: now,
		})
	})
	var entries, leaks int
	row := w.seed.DB().QueryRowContext(t.Context(), `SELECT count(*), count(*) FILTER (WHERE new_row::text ~* 'sealed|ciphertext|key_id' OR old_row::text ~* 'sealed|ciphertext|key_id')
		FROM audit_log WHERE tenant_id = $1 AND table_name = 'shipping_connections'`, w.tenant.String())
	if err := row.Scan(&entries, &leaks); err != nil {
		t.Fatal(err)
	}
	if entries != 2 || leaks != 0 {
		t.Errorf("audit entries = %d, with tokens %d; want 2 (connect, reconnect: a refresh is none) and 0", entries, leaks)
	}
}

// meChoice is a Melhor Envio SEDEX choice for cep, over the lines whose key
// is linesKey.
func meChoice(t *testing.T, cents int64, cep, linesKey string) shipping.Choice {
	t.Helper()
	opt := shipping.Option{
		ID: shipping.MelhorEnvioOptionID("2"), Source: shipping.SourceMelhorEnvio, Service: "2", Carrier: shipping.CarrierCorreios,
		CarrierName: "Correios", ServiceName: "SEDEX", Price: testkit.BRL(t, cents), Days: 3,
	}
	c, err := shipping.NewChoice(opt, cep, time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC), linesKey)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// TestOrders_ShippingChoiceRoundTrips: the quoted option a staff order took
// is stored in the order's columns and read back whole, and the carrier's
// posting (carrier_posted_at, and the history entry with the carrier and
// code) survives an update.
func TestOrders_ShippingChoiceRoundTrips(t *testing.T) {
	e := newOrderEnv(t)
	var o *order.Order
	e.must(e.staff(), func(ctx context.Context) error {
		n, err := e.repo.NextNumber(ctx, e.tenant)
		if err != nil {
			return err
		}
		spec := testkit.NewOrder().WithItem(testkit.ItemOpts{LeadDays: 5, Cost: ptr(int64(6000))}).WithFreight(0).Spec(t)
		c := meChoice(t, 2890, spec.Terms.Address.CEP, order.LinesKey(spec.Lines))
		spec.Terms.Shipping, spec.Terms.Freight = &c, c.Option.Price
		spec.Tenant, spec.Customer, spec.Workflow, spec.Number = e.tenant, e.customer, e.wf, n
		spec.Tracking, spec.By = shared.SecretHash(pgtest.RandomHash()), e.principal()
		if o, err = order.New(spec); err != nil {
			return err
		}
		return e.repo.Insert(ctx, o)
	})
	want := o.Terms().Shipping
	got := e.byID(o.ID()).Terms
	if want == nil || got.Shipping == nil || !reflect.DeepEqual(got.Shipping, want) || got.Freight.Cents() != 2890 {
		t.Fatalf("stored choice = %+v (frete %v), want %+v", got.Shipping, got.Freight, want)
	}
	if n := e.count(`SELECT count(*) FROM orders WHERE id = $1 AND shipping_source = 'melhor_envio' AND shipping_service = '2'
		AND shipping_carrier = 'correios' AND shipping_carrier_name = 'Correios' AND shipping_service_name = 'SEDEX'
		AND shipping_price_cents = 2890 AND shipping_days = 3 AND shipping_postal_code = $2`, o.ID().String(), want.PostalCode); n != 1 {
		t.Errorf("rows with the choice in their columns = %d, want 1", n)
	}

	// The carrier posts the order before staff hand it over.
	loaded := e.load(o.ID())
	ref, err := shipping.NewTrackingRef("correios", "", "AA123456789BR")
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC)
	res, err := loaded.ShipByCarrier(ref, testkit.DateOf(at), at)
	if err != nil || !res.Noted {
		t.Fatalf("ShipByCarrier = %+v, %v, want the posting noted", res, err)
	}
	// And delivers it while its sinal is unpaid (ADR 0041, 0033).
	delivered := at.Add(48 * time.Hour)
	if res, err := loaded.DeliverByCarrier(ref, testkit.DateOf(delivered), delivered); err != nil || !res.Noted {
		t.Fatalf("DeliverByCarrier = %+v, %v, want the delivery noted", res, err)
	}
	e.save(loaded)
	back := e.byID(o.ID())
	if !back.CarrierPostedAt.Equal(at) || !back.CarrierDeliveredAt.Equal(delivered) || !reflect.DeepEqual(back.Terms.Shipping, want) {
		t.Errorf("after the posting: posted at %v, delivered at %v, choice %+v", back.CarrierPostedAt, back.CarrierDeliveredAt, back.Terms.Shipping)
	}
	var history []order.HistoryEntry
	e.must(e.staff(), func(ctx context.Context) error {
		p, err := shared.NewPageRequest("", 50)
		if err != nil {
			return err
		}
		page, err := e.repo.History(ctx, e.tenant, o.ID(), p)
		for _, row := range page.Items {
			history = append(history, row.Entry)
		}
		return err
	})
	var posted, deliveredNote bool
	for _, h := range history {
		switch h.Kind {
		case order.HistoryCarrierPosted:
			posted = h.Carrier == shipping.CarrierCorreios && h.TrackingCode == "AA123456789BR" && h.By.IsZero()
		case order.HistoryCarrierDelivered:
			deliveredNote = h.Carrier == shipping.CarrierCorreios && h.TrackingCode == "AA123456789BR" && h.By.IsZero()
		}
	}
	if !posted || !deliveredNote {
		t.Errorf("history has no carrier_posted and carrier_delivered entries with the carrier and code: %+v", history)
	}

	// An order with no choice leaves the columns null.
	plain := e.insert()
	if n := e.count(`SELECT count(*) FROM orders WHERE id = $1 AND shipping_source IS NULL AND shipping_carrier IS NULL
		AND shipping_price_cents IS NULL AND shipping_lines_key IS NULL AND carrier_posted_at IS NULL`, plain.ID().String()); n != 1 {
		t.Errorf("an order with no choice has shipping columns set")
	}
}

// TestOrders_StorePageOrderTakesATableChoice: a store page order may carry
// the store's own rule as its frete (the policy of 0030 checks the rule, its
// days and its price), reads back whole to the client's view with the
// carrier's name empty, and one with a price the rule does not charge is
// refused by RLS.
func TestOrders_StorePageOrderTakesATableChoice(t *testing.T) {
	t.Parallel()
	w := newStoreWorld(t)
	rules := shipping.NewSettings(w.tenant)
	if err := rules.ReplaceRules([]shipping.RuleInput{
		{Label: "Entrega local", Region: shipping.RegionAll, PriceCents: 1500, Days: 2},
	}, func() shared.ShippingRuleID { return shared.ShippingRuleID(orderedID()) }); err != nil {
		t.Fatal(err)
	}
	w.in(t, w.staff(), func(ctx context.Context) error { return postgres.NewShippingSettings().Save(ctx, rules) })
	rule := rules.Rules()[0]

	choose := func(cents int64) func(*order.NewSpec) {
		return func(spec *order.NewSpec) {
			spec.Terms.Handover = order.HandoverDelivery
			spec.Terms.Address = testkit.Address(testkit.SaoPauloCEP, testkit.SaoPauloUF)
			opt := shipping.Option{
				ID: shipping.RuleOptionID(rule.ID()), Source: shipping.SourceTable, Service: rule.ID().String(),
				ServiceName: "Entrega local", Price: testkit.BRL(t, cents), Days: 2,
			}
			c, err := shipping.NewChoice(opt, spec.Terms.Address.CEP, time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC), order.LinesKey(spec.Lines))
			if err != nil {
				t.Fatal(err)
			}
			spec.Terms.Shipping, spec.Terms.Freight = &c, c.Option.Price
		}
	}
	o, tok := w.placeWith(t, choose(1500))
	var stored string
	err := w.seed.DB().QueryRowContext(t.Context(), `SELECT shipping_service_name || ':' || freight_cents || ':' || shipping_days FROM orders
		WHERE tenant_id = $1 AND id = $2 AND shipping_source = 'table' AND shipping_carrier IS NULL`, w.tenant.String(), o.ID().String()).Scan(&stored)
	if err != nil || stored != "Entrega local:1500:2" {
		t.Fatalf("stored frete = %q, %v", stored, err)
	}
	w.in(t, w.page(), func(ctx context.Context) error {
		rec, err := w.orders.ClientByToken(ctx, tok)
		if err != nil {
			return err
		}
		if rec.ShippingServiceName != "Entrega local" || rec.ShippingCarrierName != "" || rec.ShippingDays == nil || *rec.ShippingDays != 2 || rec.Freight.Cents() != 1500 {
			t.Errorf("the client's record = %q %q %v frete %v", rec.ShippingCarrierName, rec.ShippingServiceName, rec.ShippingDays, rec.Freight)
		}
		return nil
	})

	var refused error
	func() {
		defer func() { _ = recover() }()
		refused = w.tx.WithinTx(appshared.WithScope(t.Context(), w.page()), func(ctx context.Context) error {
			n, err := w.orders.NextNumber(ctx, w.tenant)
			if err != nil {
				return err
			}
			spec := testkit.NewOrder().FromStore().WithItems(2).Spec(t)
			spec.Tenant, spec.Customer, spec.Number, spec.Tracking = w.tenant, w.customer, n, shared.SecretHash(pgtest.RandomHash())
			spec.Workflow = defaultWorkflow(t, w.tx)
			choose(1400)(&spec) // the rule charges 1500
			forged, err := order.New(spec)
			if err != nil {
				return err
			}
			return w.orders.InsertFromStore(ctx, forged)
		})
	}()
	if !refusedWithNoSentinel(refused) {
		t.Errorf("a frete the rule does not charge: %v, want a refusal by RLS", refused)
	}
}

// TestItemsAndKits_PackageRoundTrips: "Peso e medidas" is stored in four
// columns of the item and of the kit, written by insert and by update, and a
// cleared package is four nulls.
func TestItemsAndKits_PackageRoundTrips(t *testing.T) {
	e := newCatalogEnv(t)
	pkg, err := shipping.RestorePackage(1200, 15, 25, 35)
	if err != nil {
		t.Fatal(err)
	}
	it, err := catalog.NewItem(e.tenant, shared.ItemID(pgtest.NewID()), catalog.ItemInput{
		ItemDetails: catalog.ItemDetails{Name: "Banco", Price: brl(t, 10000), Package: &pkg},
		Sourcing:    catalog.SourcingInput{Mode: catalog.ModeInHouse, ProductionDays: 4, ProductionCost: catalog.SetCost(brl(t, 900))},
	})
	if err != nil {
		t.Fatal(err)
	}
	items, kits := postgres.NewItems(), postgres.NewKits()
	e.must(func(ctx context.Context) error { return items.Insert(ctx, it) })
	readItem := func() (shipping.Package, bool) {
		var got shipping.Package
		var ok bool
		e.must(func(ctx context.Context) error {
			item, err := items.ByID(ctx, e.tenant, it.ID())
			if err == nil {
				got, ok = item.Package()
			}
			return err
		})
		return got, ok
	}
	if got, ok := readItem(); !ok || got != pkg {
		t.Errorf("item package = %+v, %v, want %+v", got, ok, pkg)
	}
	// The facts the store page's quote reads carry it too, with no other
	// table of the item read (PublicFacts), and so do the staff's.
	e.must(func(ctx context.Context) error {
		for name, read := range map[string]func(context.Context, shared.TenantID, []shared.ItemID) ([]appcatalog.ItemFacts, error){
			"PublicFacts": items.PublicFacts, "ByIDs": items.ByIDs,
		} {
			facts, err := read(ctx, e.tenant, []shared.ItemID{it.ID()})
			if err != nil {
				return err
			}
			if len(facts) != 1 || facts[0].Facts.Package == nil || *facts[0].Facts.Package != pkg {
				t.Errorf("%s package = %+v, want %+v", name, facts, pkg)
			}
		}
		return nil
	})
	// Cleared by an update, and set again by another.
	in := catalog.ItemInput{
		ItemDetails: catalog.ItemDetails{Name: "Banco", Price: brl(t, 10000)},
		Sourcing:    catalog.SourcingInput{Mode: catalog.ModeInHouse, ProductionDays: 4, ProductionCost: catalog.SetCost(brl(t, 900))},
	}
	if err := it.Replace(in); err != nil {
		t.Fatal(err)
	}
	e.must(func(ctx context.Context) error { return items.Update(ctx, it) })
	reload := func() {
		e.must(func(ctx context.Context) error {
			var err error
			it, err = items.ByID(ctx, e.tenant, it.ID())
			return err
		})
	}
	reload()
	if _, ok := readItem(); ok {
		t.Error("an item whose package was cleared still has one")
	}
	if n := e.countRows(`SELECT count(*) FROM items WHERE id = $1 AND package_weight_g IS NULL AND package_height_cm IS NULL
		AND package_width_cm IS NULL AND package_length_cm IS NULL`, it.ID().String()); n != 1 {
		t.Error("a cleared package is not four nulls")
	}
	in.Package = &pkg
	if err := it.Replace(in); err != nil {
		t.Fatal(err)
	}
	e.must(func(ctx context.Context) error { return items.Update(ctx, it) })
	reload()
	if got, ok := readItem(); !ok || got != pkg {
		t.Errorf("item package after an update = %+v, %v", got, ok)
	}

	kitPkg, err := shipping.RestorePackage(3000, 20, 30, 40)
	if err != nil {
		t.Fatal(err)
	}
	kitInput := catalog.KitInput{
		Name: "Kit", Price: brl(t, 5000), Items: []catalog.KitItem{{Item: it.ID(), Quantity: 1}}, Package: &kitPkg,
	}
	lookup := catalog.ItemLookup{it.ID(): {Price: it.Price()}}
	kit, err := catalog.NewKit(e.tenant, shared.KitID(pgtest.NewID()), kitInput, lookup)
	if err != nil {
		t.Fatal(err)
	}
	e.must(func(ctx context.Context) error { return kits.Insert(ctx, kit) })
	readKit := func() (shipping.Package, bool) {
		var got shipping.Package
		var ok bool
		e.must(func(ctx context.Context) error {
			k, err := kits.ByID(ctx, e.tenant, kit.ID())
			if err == nil {
				got, ok = k.Package()
			}
			return err
		})
		return got, ok
	}
	if got, ok := readKit(); !ok || got != kitPkg {
		t.Errorf("kit package = %+v, %v, want %+v", got, ok, kitPkg)
	}
	kitInput.Package = nil
	if err := kit.Replace(kitInput, lookup); err != nil {
		t.Fatal(err)
	}
	e.must(func(ctx context.Context) error { return kits.Update(ctx, kit) })
	if _, ok := readKit(); ok {
		t.Error("a kit whose package was cleared still has one")
	}
}

// countRows counts rows past RLS.
func (e catalogEnv) countRows(query string, args ...any) int {
	e.t.Helper()
	var n int
	if err := e.seed.DB().QueryRowContext(e.t.Context(), query, args...).Scan(&n); err != nil {
		e.t.Fatalf("count: %v", err)
	}
	return n
}

// TestSupplierOrders_TrackingRoundTrips: the carrier and code the supplier
// gave are stored in the pedido de compra's columns (the typed name for
// "other" only), set and cleared by an update.
func TestSupplierOrders_TrackingRoundTrips(t *testing.T) {
	e := newOrderEnv(t)
	o := e.insert()
	so, repo := e.sendItem(o)
	read := func() purchasing.Record {
		var rec purchasing.Record
		e.must(e.staff(), func(ctx context.Context) error {
			var err error
			rec, err = repo.SupplierOrder(ctx, e.tenant, so.ID())
			return err
		})
		return rec
	}
	save := func() {
		e.must(e.staff(), func(ctx context.Context) error { return repo.UpdateSupplierOrder(ctx, so) })
	}
	if rec := read(); !rec.Tracking.IsZero() {
		t.Fatalf("a new pedido de compra has the tracking %+v", rec.Tracking)
	}
	other, err := shipping.NewTrackingRef("other", "Transportadora Sol", "SOL-1234")
	if err != nil {
		t.Fatal(err)
	}
	if err := so.SetTracking(other); err != nil {
		t.Fatal(err)
	}
	save()
	if rec := read(); rec.Tracking != other {
		t.Errorf("tracking = %+v, want %+v", rec.Tracking, other)
	}
	correios, err := shipping.NewTrackingRef("correios", "", "AA123456789BR")
	if err != nil {
		t.Fatal(err)
	}
	so = e.reloadSupplierOrder(repo, so.ID())
	if err := so.SetTracking(correios); err != nil {
		t.Fatal(err)
	}
	save()
	if n := e.count(`SELECT count(*) FROM supplier_orders WHERE id = $1 AND carrier = 'correios' AND carrier_name IS NULL AND tracking_code = 'AA123456789BR'`, so.ID().String()); n != 1 {
		t.Error("a Correios code is not stored as carrier and code with no name")
	}
	so = e.reloadSupplierOrder(repo, so.ID())
	if err := so.SetTracking(shipping.TrackingRef{}); err != nil {
		t.Fatal(err)
	}
	save()
	if rec := read(); !rec.Tracking.IsZero() {
		t.Errorf("a cleared tracking reads %+v", rec.Tracking)
	}
}

func (e *orderEnv) reloadSupplierOrder(repo *postgres.Purchasing, id shared.SupplierOrderID) *purchasing.SupplierOrder {
	e.t.Helper()
	var so *purchasing.SupplierOrder
	e.must(e.staff(), func(ctx context.Context) error {
		rec, err := repo.SupplierOrder(ctx, e.tenant, id)
		if err != nil {
			return err
		}
		so, err = purchasing.Restore(rec)
		return err
	})
	return so
}

// TestOrders_CarrierMovesRoundTripTheirEvent: the system's move to Enviado
// on a post, and to Entregue on a delivery, keep their carrier event in the
// history's detail (ADR 0041, 0033), and an owner's hand-over by hand keeps
// withoutTracking.
func TestOrders_CarrierMovesRoundTripTheirEvent(t *testing.T) {
	e := newOrderEnv(t)
	var o *order.Order
	e.must(e.staff(), func(ctx context.Context) error {
		n, err := e.repo.NextNumber(ctx, e.tenant)
		if err != nil {
			return err
		}
		spec := testkit.NewOrder().WithItem(testkit.ItemOpts{LeadDays: 5, Cost: ptr(int64(6000))}).WithFreight(0).Spec(t)
		c := meChoice(t, 2890, spec.Terms.Address.CEP, order.LinesKey(spec.Lines))
		spec.Terms.Shipping, spec.Terms.Freight, spec.Terms.DepositPercent = &c, c.Option.Price, 0
		spec.Tenant, spec.Customer, spec.Workflow, spec.Number = e.tenant, e.customer, e.wf, n
		spec.Tracking, spec.By = shared.SecretHash(pgtest.RandomHash()), e.principal()
		if o, err = order.New(spec); err != nil {
			return err
		}
		return e.repo.Insert(ctx, o)
	})
	// Ready, its item checked, released with no sinal due.
	rec := e.byID(o.ID())
	for _, st := range e.wf.Statuses() {
		if st.Phase == workflow.PhaseReady {
			rec.StatusKey = st.Key
		}
	}
	ok := order.CheckOK
	rec.Lines[0].Items[0].Status, rec.Lines[0].Items[0].Check = order.ItemReceived, &ok
	rec.ReleaseDate = testkit.DateOf(time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC))
	unpaid, err := order.Restore(rec, e.wf)
	if err != nil {
		t.Fatal(err)
	}
	rec.Payments = []order.PaymentRecord{{
		ID: shared.PaymentID(pgtest.NewID()), Kind: order.PaymentBalance, Amount: unpaid.BalanceDue(), Method: order.MethodPix,
		By: e.principal().UserID(), At: time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC),
	}}
	ready, err := order.Restore(rec, e.wf)
	if err != nil {
		t.Fatal(err)
	}
	e.save(ready)

	ref, err := shipping.NewTrackingRef("correios", "", "AA123456789BR")
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC)
	shippedOrder := e.load(o.ID())
	if res, err := shippedOrder.ShipByCarrier(ref, testkit.DateOf(at), at); err != nil || !res.Moved {
		t.Fatalf("ShipByCarrier = %+v, %v, want a move", res, err)
	}
	e.save(shippedOrder)
	shipped := e.load(o.ID())
	if shipped.Phase() != workflow.PhaseShipped {
		t.Fatalf("phase after the post = %s", shipped.Phase())
	}
	if res, err := shipped.DeliverByCarrier(ref, testkit.DateOf(at.Add(48*time.Hour)), at.Add(48*time.Hour)); err != nil || !res.Moved {
		t.Fatalf("DeliverByCarrier = %+v, %v, want a move (no balance is due)", res, err)
	}
	e.save(shipped)

	var events []order.CarrierEvent
	e.must(e.staff(), func(ctx context.Context) error {
		p, err := shared.NewPageRequest("", 50)
		if err != nil {
			return err
		}
		page, err := e.repo.History(ctx, e.tenant, o.ID(), p)
		for _, row := range page.Items {
			if row.Entry.Kind == order.HistoryStatus && row.Entry.Carrier != "" {
				events = append(events, row.Entry.CarrierEvent)
			}
		}
		return err
	})
	if !slices.Equal(events, []order.CarrierEvent{order.CarrierEventDelivered, order.CarrierEventPosted}) {
		t.Errorf("carrier events, newest first = %v, want delivered then posted", events)
	}
	if e.byID(o.ID()).HandedOverAs != order.HandoverDelivery {
		t.Error("the order was not handed over as a delivery")
	}
}
