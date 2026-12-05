//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/bergsantana/encomendo/backend/internal/adapter/postgres"
	"github.com/bergsantana/encomendo/backend/internal/adapter/system"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/tenancy"
	"github.com/bergsantana/encomendo/backend/internal/testkit"
	"github.com/bergsantana/encomendo/backend/test/integration/pgtest"
)

// storeWorld is a store, its staff user and customer, and the repository,
// over a TxManager whose GORM statements a test may record.
type storeWorld struct {
	seed     *pgtest.Seeder
	tx       appshared.TxManager
	gorm     *gorm.DB
	orders   *postgres.Orders
	tenant   shared.TenantID
	user     shared.UserID
	customer shared.CustomerID
}

func newStoreWorld(t *testing.T) *storeWorld {
	t.Helper()
	db := openApp(t)
	s := env.Seeder(t)
	user := seedNamedUser(t, s, "Ana Souza")
	tenant := s.Tenant(user)
	return &storeWorld{
		seed: s, tx: postgres.NewTxManager(db), gorm: db.Gorm(), orders: postgres.NewOrders(system.NewIDs(), pgtest.DocumentBox(t)),
		tenant: tenant, user: user, customer: seedCustomer(t, s, tenant, "Cliente de teste"),
	}
}

func (w *storeWorld) in(t *testing.T, s appshared.Scope, fn func(ctx context.Context) error) {
	t.Helper()
	if err := w.tx.WithinTx(appshared.WithScope(context.Background(), s), fn); err != nil {
		t.Fatal(err)
	}
}

func (w *storeWorld) staff() appshared.Scope {
	return appshared.Scope{TenantID: w.tenant, UserID: w.user}
}
func (w *storeWorld) page() appshared.Scope { return appshared.Scope{TenantID: w.tenant, Store: true} }

// place stores a store page order of two to_order items as Place does, and
// returns it with its token.
func (w *storeWorld) place(t *testing.T) (*order.Order, shared.Secret) {
	t.Helper()
	return w.placeWith(t, nil)
}

// placeWith is place with the order's spec changed by change first. The
// store gets an approved Asaas account first: the store page places an
// order, under its checkout term, only then (0043, ADR 0048).
func (w *storeWorld) placeWith(t *testing.T, change func(*order.NewSpec)) (*order.Order, shared.Secret) {
	t.Helper()
	approveAccount(t, w.seed.DB(), w.tenant)
	var tok shared.Secret
	copy(tok[:], pgtest.RandomHash())
	var o *order.Order
	w.in(t, w.page(), func(ctx context.Context) error {
		spec, err := w.storeSpec(ctx, t, tok, change)
		if err != nil {
			return err
		}
		if o, err = order.New(spec); err != nil {
			return err
		}
		return w.orders.InsertFromStore(ctx, o)
	})
	return o, tok
}

// placeBeforeTheTerm stores a store page order as one placed before ADR
// 0048: no checkout term (choice B), and no Asaas account needed. The store
// page can't place one any more, so it goes in through the staff insert,
// without its pending history.
func (w *storeWorld) placeBeforeTheTerm(t *testing.T, change func(*order.NewSpec)) (*order.Order, shared.Secret) {
	t.Helper()
	var tok shared.Secret
	copy(tok[:], pgtest.RandomHash())
	var o *order.Order
	w.in(t, w.staff(), func(ctx context.Context) error {
		spec, err := w.storeSpec(ctx, t, tok, change)
		if err != nil {
			return err
		}
		placed, err := order.New(spec)
		if err != nil {
			return err
		}
		r := placed.Record()
		r.Checkout = nil
		if o, err = order.Restore(r, spec.Workflow); err != nil {
			return err
		}
		return w.orders.Insert(ctx, o)
	})
	return o, tok
}

// storeSpec is a store page order's spec of two to_order items with the
// store's next number and tok, changed by change.
func (w *storeWorld) storeSpec(ctx context.Context, t *testing.T, tok shared.Secret, change func(*order.NewSpec)) (order.NewSpec, error) {
	t.Helper()
	n, err := w.orders.NextNumber(ctx, w.tenant)
	if err != nil {
		return order.NewSpec{}, err
	}
	spec := testkit.NewOrder().FromStore().WithItems(2).Spec(t)
	spec.Tenant, spec.Customer, spec.Number, spec.Tracking = w.tenant, w.customer, n, tok.Hash()
	spec.Workflow = defaultWorkflow(t, w.tx)
	if change != nil {
		change(&spec)
	}
	return spec, nil
}

// rowsOf counts, past RLS, the rows of table that belong to order id.
func (w *storeWorld) rowsOf(t *testing.T, table, id string) int {
	t.Helper()
	q := `SELECT count(*) FROM ` + table + ` WHERE tenant_id = $1 AND order_id = $2`
	if table == "order_item_sourcing" || table == "order_item_progress" {
		q = `SELECT count(*) FROM ` + table + ` x JOIN order_items i ON i.tenant_id = x.tenant_id AND i.id = x.order_item_id
			WHERE x.tenant_id = $1 AND i.order_id = $2`
	}
	var n int
	if err := w.seed.DB().QueryRowContext(t.Context(), q, w.tenant.String(), id).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// TestOrders_StoreInsertWritesNoStaffTable: a store page order is its
// order, lines, items and created entry, and nothing staff-only: no
// sourcing (pending until the team's first save), progress, payment or
// message.
func TestOrders_StoreInsertWritesNoStaffTable(t *testing.T) {
	t.Parallel()
	w := newStoreWorld(t)
	o, _ := w.place(t)
	id := o.ID().String()
	for table, want := range map[string]int{
		"order_lines": 2, "order_items": 2, "order_status_history": 1,
		"order_item_sourcing": 0, "order_item_progress": 0, "payments": 0, "order_messages": 0,
	} {
		if got := w.rowsOf(t, table, id); got != want {
			t.Errorf("%s: %d rows, want %d", table, got, want)
		}
	}
	var origin, contact string
	var createdBy *string
	if err := w.seed.DB().QueryRowContext(t.Context(), `SELECT origin, placed_contact ->> 'name', created_by::text FROM orders
		WHERE tenant_id = $1 AND id = $2`, w.tenant.String(), id).Scan(&origin, &contact, &createdBy); err != nil {
		t.Fatal(err)
	}
	if origin != "store" || contact != "Ana Cliente" || createdBy != nil {
		t.Errorf("stored order: origin %q, contact %q, created by %v", origin, contact, createdBy)
	}
}

// TestOrders_FirstStaffSaveFillsSourcing: the team's first save writes a
// sourcing row for every item that stopped being pending, an empty fill
// included, so the order never takes the catalog's sourcing again; a later
// read finds nothing pending.
func TestOrders_FirstStaffSaveFillsSourcing(t *testing.T) {
	t.Parallel()
	w := newStoreWorld(t)
	o, _ := w.place(t)
	var loaded *order.Order
	w.in(t, w.staff(), func(ctx context.Context) error {
		rec, err := w.orders.ByID(ctx, w.tenant, o.ID())
		if err != nil {
			return err
		}
		if !rec.Lines[0].Items[0].SourcingPending || !rec.Lines[1].Items[0].SourcingPending {
			t.Error("a store page order read by staff before its first save has nothing pending")
		}
		loaded, err = order.Restore(rec, defaultWorkflow(t, w.tx))
		return err
	})
	cost := testkit.BRL(t, 42_000)
	items := loaded.Items()
	if err := loaded.FillSourcing(map[shared.OrderItemID]order.Sourcing{
		items[0].ID(): {SupplierName: "Couros Paulista", Cost: &cost},
		items[1].ID(): {}, // the catalog had neither supplier nor cost
	}); err != nil {
		t.Fatal(err)
	}
	w.in(t, w.staff(), func(ctx context.Context) error { return w.orders.Update(ctx, loaded) })
	if got := w.rowsOf(t, "order_item_sourcing", o.ID().String()); got != 2 {
		t.Errorf("sourcing rows after the first save = %d, want 2 (the empty fill too)", got)
	}
	w.in(t, w.staff(), func(ctx context.Context) error {
		rec, err := w.orders.ByID(ctx, w.tenant, o.ID())
		if err != nil {
			return err
		}
		first, second := rec.Lines[0].Items[0], rec.Lines[1].Items[0]
		if first.SourcingPending || second.SourcingPending || first.Sourcing.Cost == nil || first.Sourcing.Cost.Cents() != 42_000 {
			t.Errorf("after the first save: %+v and %+v", first, second)
		}
		return nil
	})
}

// recorder keeps the SQL of every statement GORM runs on one pool.
type recorder struct {
	mu   sync.Mutex
	sqls []string
	on   bool
}

func record(t *testing.T, db *gorm.DB) *recorder {
	t.Helper()
	r := &recorder{}
	keep := func(tx *gorm.DB) {
		r.mu.Lock()
		defer r.mu.Unlock()
		if r.on {
			r.sqls = append(r.sqls, tx.Statement.SQL.String())
		}
	}
	cb := db.Callback()
	for name, err := range map[string]error{
		"query":  cb.Query().After("gorm:query").Register("test:record_query", keep),
		"row":    cb.Row().After("gorm:row").Register("test:record_row", keep),
		"raw":    cb.Raw().After("gorm:raw").Register("test:record_raw", keep),
		"update": cb.Update().After("gorm:update").Register("test:record_update", keep),
		"create": cb.Create().After("gorm:create").Register("test:record_create", keep),
	} {
		if err != nil {
			t.Fatalf("register the %s callback: %v", name, err)
		}
	}
	return r
}

func (r *recorder) during(fn func()) []string {
	r.mu.Lock()
	r.on, r.sqls = true, nil
	r.mu.Unlock()
	fn()
	r.mu.Lock()
	defer r.mu.Unlock()
	r.on = false
	return slices.Clone(r.sqls)
}

// TestOrders_UpdateNeverWritesClientAccount: no staff save names
// orders.client_account_id (0021's trigger would refuse it), and a claim
// made after the order was read survives the save.
func TestOrders_UpdateNeverWritesClientAccount(t *testing.T) {
	t.Parallel()
	w := newStoreWorld(t)
	rec := record(t, w.gorm)
	o, tok := w.place(t)
	stale := loadOrder(t, w, o.ID())
	account := w.seed.ClientAccount()
	w.in(t, w.page(), func(ctx context.Context) error {
		_, err := w.orders.Claim(ctx, tok, account, time.Now())
		return err
	})
	by, err := shared.NewBackofficePrincipal(w.user, w.tenant, shared.RoleOwner)
	if err != nil {
		t.Fatal(err)
	}
	if err := stale.Cancel("Desistiu", by, time.Now()); err != nil {
		t.Fatal(err)
	}
	sqls := rec.during(func() {
		w.in(t, w.staff(), func(ctx context.Context) error { return w.orders.Update(ctx, stale) })
	})
	var updates int
	for _, q := range sqls {
		if strings.HasPrefix(q, `UPDATE "orders"`) {
			updates++
			if strings.Contains(q, "client_account_id") {
				t.Errorf("Update names client_account_id: %s", q)
			}
		}
	}
	if updates != 1 {
		t.Errorf("%d updates of orders recorded, want 1: %v", updates, sqls)
	}
	var stored *string
	if err := w.seed.DB().QueryRowContext(t.Context(), `SELECT client_account_id::text FROM orders WHERE tenant_id = $1 AND id = $2`,
		w.tenant.String(), o.ID().String()).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored == nil || *stored != account.String() {
		t.Errorf("client account after a stale staff save = %v, want the claim's", stored)
	}
}

func loadOrder(t *testing.T, w *storeWorld, id shared.OrderID) *order.Order {
	t.Helper()
	var o *order.Order
	w.in(t, w.staff(), func(ctx context.Context) error {
		rec, err := w.orders.ByID(ctx, w.tenant, id)
		if err != nil {
			return err
		}
		o, err = order.Restore(rec, defaultWorkflow(t, w.tx))
		return err
	})
	return o
}

// clientViewColumns are the columns of the client views the reads may
// select (0021, 0022; the store's PIX key left with 0044): nothing internal.
var clientViewColumns = []string{
	"id", "tenant_id", "number", "origin", "workflow_id", "workflow_version", "status_key", "cancelled",
	"delivery_date", "handover", "currency", "subtotal_cents", "freight_cents", "discount_cents", "deposit_percent",
	"deposit_confirmed_cents", "linked", "created_at", "store_name", "store_slug", "store_logo_key",
	"store_pickup_address", "store_whatsapp_phone", "store_pays_online",
	"shipping_carrier_name", "shipping_service_name", "shipping_days", "ships_by_carrier",
	"checkout_state", "checkout_expires_at", "checkout_late_payment", // the checkout term (0040, ADR 0046)
	"order_id", "line_id", "line_position", "kit_name", "position", "name", "quantity", "options", "client_state",
	"kind", "amount_cents",
}

var (
	fromTables = regexp.MustCompile(`(?i)\b(?:FROM|JOIN)\s+"?([a-z_]+)"?`)
	selectList = regexp.MustCompile(`(?is)^SELECT\s+(.*?)\s+FROM\s`)
	identifier = regexp.MustCompile(`^"?([a-z_]+)"?$`)
)

// TestClientReads_SelectNoInternalColumn reads the SQL of every statement
// the client reads send, through GORM's callbacks: each reads only the
// three client views (or the store_order_by_token function), and selects
// only their allowed columns.
func TestClientReads_SelectNoInternalColumn(t *testing.T) {
	t.Parallel()
	w := newStoreWorld(t)
	rec := record(t, w.gorm)
	o, tok := w.place(t)
	account := w.seed.ClientAccount()
	w.in(t, w.page(), func(ctx context.Context) error {
		_, err := w.orders.Claim(ctx, tok, account, time.Now())
		return err
	})
	client := appshared.Scope{ClientAccountID: account}
	sqls := rec.during(func() {
		w.in(t, w.page(), func(ctx context.Context) error {
			_, err := w.orders.ClientByToken(ctx, tok)
			return err
		})
		w.in(t, client, func(ctx context.Context) error {
			if _, err := w.orders.ClientOrder(ctx, o.ID()); err != nil {
				return err
			}
			p, err := shared.NewPageRequest("", 1)
			if err != nil {
				return err
			}
			_, err = w.orders.ClientOrders(ctx, p)
			return err
		})
	})
	if len(sqls) < 7 {
		t.Fatalf("recorded %d statements, want the token lookup and three reads per client read: %v", len(sqls), sqls)
	}
	views := []string{"client_orders", "client_order_items", "client_order_payments"}
	for _, q := range sqls {
		checkClientRead(t, q, views)
	}
}

func checkClientRead(t *testing.T, q string, views []string) {
	t.Helper()
	if strings.HasPrefix(q, "SELECT set_config(") {
		return // the TxManager's scope, before any read
	}
	// ClientByToken asks whether the order keeps a document, never which
	// (store_order_document, ADR 0042): only a boolean leaves the database.
	if strings.HasPrefix(q, "SELECT EXISTS (SELECT 1 FROM store_order_document(") {
		return
	}
	tables := fromTables.FindAllStringSubmatch(q, -1)
	if len(tables) == 0 && !strings.HasPrefix(q, "SELECT store_order_by_token(") {
		t.Errorf("a client read with neither a view nor the token function: %s", q)
	}
	for _, m := range tables {
		if !slices.Contains(views, m[1]) {
			t.Errorf("a client read of %s: %s", m[1], q)
		}
	}
	list := selectList.FindStringSubmatch(q)
	if list == nil {
		return
	}
	for _, col := range strings.Split(list[1], ",") {
		col = strings.TrimSpace(col)
		m := identifier.FindStringSubmatch(col)
		if m == nil || !slices.Contains(clientViewColumns, m[1]) {
			t.Errorf("a client read selects %q: %s", col, q)
		}
	}
}

// TestStoreTenant_EmptyScopeOnly: the store page's host lookup finds a
// store by its exact slug, with its status, in a scope with nothing set,
// and refuses every other scope.
func TestStoreTenant_EmptyScopeOnly(t *testing.T) {
	t.Parallel()
	w := newStoreWorld(t)
	tenants := postgres.NewTenants()
	var slug string
	if err := w.seed.DB().QueryRowContext(t.Context(), `SELECT slug FROM tenants WHERE id = $1`, w.tenant.String()).Scan(&slug); err != nil {
		t.Fatal(err)
	}
	lookup := func(s appshared.Scope, slug string) (postgres.StoreTenant, error) {
		var out postgres.StoreTenant
		err := w.tx.WithinTx(appshared.WithScope(context.Background(), s), func(ctx context.Context) error {
			var err error
			out, err = tenants.TenantBySlugForStore(ctx, slug)
			return err
		})
		return out, err
	}
	got, err := lookup(appshared.Scope{}, slug)
	if err != nil || got.ID != w.tenant || got.Status != "active" {
		t.Errorf("lookup = %+v (%v), want the store, active", got, err)
	}
	for _, other := range []string{strings.ToUpper(slug), slug + "x", "nao-existe"} {
		if _, err := lookup(appshared.Scope{}, other); !errors.Is(err, shared.ErrNotFound) {
			t.Errorf("slug %q: %v, want not found", other, err)
		}
	}
	if _, err := w.seed.DB().ExecContext(t.Context(), `UPDATE tenants SET status = 'suspended' WHERE id = $1`, w.tenant.String()); err != nil {
		t.Fatal(err)
	}
	if got, err := lookup(appshared.Scope{}, slug); err != nil || got.Status != "suspended" {
		t.Errorf("a suspended store = %+v (%v), want it with its status", got, err)
	}
	// An unpaid store is found too: its page stays published (ADR 0049 C5).
	if _, err := w.seed.DB().ExecContext(t.Context(), `UPDATE tenants SET status = 'unpaid' WHERE id = $1`, w.tenant.String()); err != nil {
		t.Fatal(err)
	}
	if got, err := lookup(appshared.Scope{}, slug); err != nil || got.ID != w.tenant || got.Status != "unpaid" {
		t.Errorf("an unpaid store = %+v (%v), want it with its status", got, err)
	}
	for name, s := range map[string]appshared.Scope{
		"staff": w.staff(), "the store page": w.page(), "an invitation": {TenantID: w.tenant},
		"the system": {TenantID: w.tenant, System: true}, "a client": {ClientAccountID: w.seed.ClientAccount()},
		"a user alone": {UserID: w.user},
	} {
		if _, err := lookup(s, slug); err == nil {
			t.Errorf("the lookup in %s's scope succeeded", name)
		}
	}
}

// TestStoreResolver_FindsTheHostsStoreInNoScope: the adapter the store page
// middleware uses finds a store by slug through the empty-scope lookup, with
// its suspension, an unpaid one served, and an unknown slug is not found.
func TestStoreResolver_FindsTheHostsStoreInNoScope(t *testing.T) {
	t.Parallel()
	w := newStoreWorld(t)
	var raw string
	if err := w.seed.DB().QueryRowContext(t.Context(), `SELECT slug FROM tenants WHERE id = $1`, w.tenant.String()).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	policy := tenancy.NewSlugPolicy()
	slug, err := policy.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	resolver := postgres.NewStoreResolver(w.tx, postgres.NewTenants())
	if ref, err := resolver.Resolve(t.Context(), slug); err != nil || ref.Tenant != w.tenant || ref.Suspended {
		t.Errorf("Resolve = %+v (%v), want the store, not suspended", ref, err)
	}
	// An unpaid store is served, as published as before (ADR 0049 C5).
	if _, err := w.seed.DB().ExecContext(t.Context(), `UPDATE tenants SET status = 'unpaid' WHERE id = $1`, w.tenant.String()); err != nil {
		t.Fatal(err)
	}
	if ref, err := resolver.Resolve(t.Context(), slug); err != nil || ref.Tenant != w.tenant || ref.Suspended {
		t.Errorf("an unpaid store = %+v (%v), want the store, not flagged suspended", ref, err)
	}
	if _, err := w.seed.DB().ExecContext(t.Context(), `UPDATE tenants SET status = 'suspended' WHERE id = $1`, w.tenant.String()); err != nil {
		t.Fatal(err)
	}
	if ref, err := resolver.Resolve(t.Context(), slug); err != nil || !ref.Suspended {
		t.Errorf("a suspended store = %+v (%v), want it flagged", ref, err)
	}
	nobody, err := policy.Parse("nao-existe-mesmo")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := resolver.Resolve(t.Context(), nobody); !errors.Is(err, shared.ErrNotFound) {
		t.Errorf("an unknown slug = %v, want not found", err)
	}
}

// TestOutbox_StorePagePublishesTheReleaseOfItsOrderWithNoSinal: a store page
// order with no sinal due goes in with order.created and
// order.placed_without_deposit, which the worker turns into the release (ADR
// 0039 section 9). Bug found by the step 10.11 end to end: the outbox refused
// the second event in the store page scope, and the order failed with a 500.
//
// Since ADR 0048 a new store page order waits for its payment at checkout
// instead, and Place no longer publishes the second event; the store page
// scope's right to publish it stays pinned here.
func TestOutbox_StorePagePublishesTheReleaseOfItsOrderWithNoSinal(t *testing.T) {
	t.Parallel()
	w := newStoreWorld(t)
	approveAccount(t, w.seed.DB(), w.tenant)
	if _, err := w.seed.DB().ExecContext(t.Context(), `UPDATE tenant_settings SET asks_deposit = false WHERE tenant_id = $1`,
		w.tenant.String()); err != nil {
		t.Fatal(err)
	}
	outbox := postgres.NewOutbox()
	var tok shared.Secret
	copy(tok[:], pgtest.RandomHash())
	var placed *order.Order
	w.in(t, w.page(), func(ctx context.Context) error {
		n, err := w.orders.NextNumber(ctx, w.tenant)
		if err != nil {
			return err
		}
		spec := testkit.NewOrder().FromStore().WithItems(1).Spec(t)
		spec.Tenant, spec.Customer, spec.Number, spec.Tracking = w.tenant, w.customer, n, tok.Hash()
		spec.Workflow, spec.Terms.DepositPercent = defaultWorkflow(t, w.tx), 0
		if placed, err = order.New(spec); err != nil {
			return err
		}
		if err := w.orders.InsertFromStore(ctx, placed); err != nil {
			return err
		}
		if err := outbox.Publish(ctx, order.Created{Order: placed.ID()}); err != nil {
			return err
		}
		return outbox.Publish(ctx, order.PlacedWithoutDeposit{Order: placed.ID()})
	})
	var names []string
	rows, err := w.seed.DB().QueryContext(t.Context(), `SELECT name FROM outbox_events WHERE tenant_id = $1
		AND payload ->> 'order' = $2 ORDER BY name`, w.tenant.String(), placed.ID().String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		names = append(names, name)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if strings.Join(names, ",") != "order.created,order.placed_without_deposit" {
		t.Errorf("events of the store page order = %v, want order.created and order.placed_without_deposit", names)
	}
}
