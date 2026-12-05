//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/inproc"
	"github.com/bergsantana/encomendo/backend/internal/adapter/postgres"
	"github.com/bergsantana/encomendo/backend/internal/adapter/system"
	appcatalog "github.com/bergsantana/encomendo/backend/internal/app/catalog"
	appinventory "github.com/bergsantana/encomendo/backend/internal/app/inventory"
	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	sharedfake "github.com/bergsantana/encomendo/backend/internal/app/shared/fake"
	appsupplier "github.com/bergsantana/encomendo/backend/internal/app/supplier"
	apptenancy "github.com/bergsantana/encomendo/backend/internal/app/tenancy"
	appworkflow "github.com/bergsantana/encomendo/backend/internal/app/workflow"
	"github.com/bergsantana/encomendo/backend/internal/domain/catalog"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/testkit"
	"github.com/bergsantana/encomendo/backend/test/integration/pgtest"
)

// The worker's order writes (app/order's System, ADR 0039) through the
// whole chain the worker will wire: the catalog's sourcing and supplier
// names, the stock, the store's settings and workflows, the order
// repository and the outbox, all on Postgres as encomendo_app in the
// store's system scope, which RLS opens for exactly this path (0029).

// systemOrders wires the System as cmd/worker will, over w's database.
func systemOrders(t *testing.T, w *storeWorld) *apporder.System {
	t.Helper()
	clock, ids := system.NewClock(), system.NewIDs()
	cache := sharedfake.NewCache(clock)
	defaults := apptenancy.NewDefaults(postgres.NewTenants(), w.tx)
	workflows := appworkflow.NewService(postgres.NewWorkflows(), w.tx, cache)
	suppliers := appsupplier.NewService(appsupplier.Deps{Suppliers: postgres.NewSuppliers(), Tx: w.tx, IDs: ids})
	cat := appcatalog.NewService(appcatalog.Deps{
		Categories: postgres.NewCategories(), Attributes: postgres.NewAttributes(), Items: postgres.NewItems(),
		Kits: postgres.NewKits(), Photos: postgres.NewPhotos(), Suppliers: inproc.NewCatalogSuppliers(suppliers),
		Defaults: inproc.NewCatalogDefaults(defaults), Cache: cache, Tx: w.tx, IDs: ids,
	})
	stock, err := appinventory.NewService(appinventory.Deps{
		Repo: postgres.NewInventory(), Catalog: inproc.NewInventoryCatalog(cat),
		Store: inproc.NewInventoryStore(defaults, clock), Idempotency: postgres.NewIdempotency(),
		Tx: w.tx, Clock: clock, IDs: ids,
	})
	if err != nil {
		t.Fatal(err)
	}
	y, err := apporder.NewSystem(apporder.SystemDeps{
		Repo: postgres.NewOrders(ids, pgtest.DocumentBox(t)), Measurements: postgres.NewMeasurements(), Catalog: inproc.NewOrderCatalog(cat), Stock: inproc.NewStockReserver(stock),
		Workflows: inproc.NewOrderWorkflows(defaults, workflows), Store: inproc.NewOrderStore(defaults),
		Tx: w.tx, Events: postgres.NewOutbox(), Clock: clock, IDs: ids,
	})
	if err != nil {
		t.Fatal(err)
	}
	return y
}

// placeCatalogOrder places a store page order of three catalog items the
// store has, seeded as the superuser: an in-house item with its cost, one
// bought from a supplier, and a stock item of that supplier with nothing on
// the shelf, with the store's Estoque on. asks sets every item's "Pede sinal", and the
// order's percent follows it as the store page's quote would. The order is
// one placed before ADR 0048, with no checkout term: its sinal is paid
// through Asaas, or the worker releases it with none due, and the store
// needs no Asaas account to hold it.
func placeCatalogOrder(t *testing.T, w *storeWorld, asks bool) *order.Order {
	t.Helper()
	var made, bought, stocked string
	err := w.seed.DB().QueryRowContext(t.Context(), `WITH
		s AS (INSERT INTO suppliers (tenant_id, id, name, whatsapp_phone) VALUES ($1, gen_random_uuid(), 'Couros Paulista',
			'5511987654321') RETURNING id),
		m AS (INSERT INTO items (tenant_id, id, name, sourcing_mode, price_cents, currency, production_days, ready_days, asks_deposit)
			VALUES ($1, gen_random_uuid(), 'Banco', 'in_house', 90000, 'BRL', 5, 5, $2) RETURNING id),
		mc AS (INSERT INTO item_costs (tenant_id, item_id, cost_cents, currency) SELECT $1, id, 30000, 'BRL' FROM m),
		b AS (INSERT INTO items (tenant_id, id, name, sourcing_mode, price_cents, currency, ready_days, asks_deposit)
			VALUES ($1, gen_random_uuid(), 'Guidão', 'to_order', 40000, 'BRL', 7, $2) RETURNING id),
		bl AS (INSERT INTO supplier_items (tenant_id, item_id, supplier_id, role, lead_days, cost_cents, currency)
			SELECT $1, b.id, s.id, 'main', 7, 15000, 'BRL' FROM b, s),
		k AS (INSERT INTO items (tenant_id, id, name, sourcing_mode, price_cents, currency, ready_days, asks_deposit)
			VALUES ($1, gen_random_uuid(), 'Dobradiça', 'stock', 5000, 'BRL', 0, $2) RETURNING id),
		kl AS (INSERT INTO supplier_items (tenant_id, item_id, supplier_id, role, lead_days, cost_cents, currency)
			SELECT $1, k.id, s.id, 'main', 10, 2000, 'BRL' FROM k, s),
		e AS (UPDATE tenant_settings SET stock_enabled = true WHERE tenant_id = $1)
		SELECT m.id::text, b.id::text, k.id::text FROM m, b, k`, w.tenant.String(), asks).Scan(&made, &bought, &stocked)
	if err != nil {
		t.Fatalf("seed the catalog: %v", err)
	}
	percent := 0
	if asks {
		percent = 50
	}
	o, _ := w.placeBeforeTheTerm(t, func(s *order.NewSpec) {
		s.Lines = nil
		for _, item := range []struct {
			id   string
			mode catalog.SourcingMode
		}{{made, catalog.ModeInHouse}, {bought, catalog.ModeToOrder}, {stocked, catalog.ModeStock}} {
			spec := testkit.NewOrder().FromStore().WithItem(testkit.ItemOpts{Mode: item.mode, LeadDays: 5}).Spec(t)
			id, err := shared.ParseItemID(item.id)
			if err != nil {
				t.Fatal(err)
			}
			spec.Lines[0].Items[0].Snapshot.CatalogItem = id
			s.Lines = append(s.Lines, spec.Lines[0])
		}
		s.Terms.DepositPercent = percent
	})
	return o
}

// outboxOf returns the names of the outbox events of the order, oldest
// first, read as the superuser. The suite's store page orders are inserted
// through the repository, so order.created is not among them.
func outboxOf(t *testing.T, w *storeWorld, id shared.OrderID) []string {
	t.Helper()
	rows, err := w.seed.DB().QueryContext(t.Context(), `SELECT name FROM outbox_events WHERE tenant_id = $1
		AND payload ->> 'order' = $2 ORDER BY id`, w.tenant.String(), id.String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }() // read-only; a close error changes nothing
	var out []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			t.Fatal(err)
		}
		out = append(out, n)
	}
	return out
}

// TestSystem_RecordsAnOnlineSinalAndItsRefunds: an Asaas sinal on a store
// page order fills the order's sourcing from the catalog, confirms the
// deposit, releases the order and moves it on, settles its stock item with
// nothing on the shelf, and writes the events a sinal by hand writes; a
// redelivery records nothing; a partial and then a full refund are stored.
func TestSystem_RecordsAnOnlineSinalAndItsRefunds(t *testing.T) {
	t.Parallel()
	w := newStoreWorld(t)
	placed := placeCatalogOrder(t, w, true)
	y, ctx := systemOrders(t, w), systemContext(t, w.tenant)
	due, err := y.DueFor(ctx, w.tenant, placed.ID())
	if err != nil || !due.AwaitingDeposit || due.DepositOwed != placed.DepositDue() || due.DepositOwed.IsZero() {
		t.Fatalf("DueFor = %+v, %v; want the sinal owed", due, err)
	}
	charge, attempt := seedChargeAttempt(t, w.seed.DB(), w.tenant, placed.ID(), "pix", 1)
	in := apporder.OnlinePaymentInput{
		Tenant: w.tenant, Order: placed.ID(), Kind: order.PaymentDeposit, Amount: due.DepositOwed, Method: order.MethodPix,
		Charge: charge, Attempt: attempt,
	}
	got, err := y.RecordOnlinePayment(ctx, in)
	if err != nil || !got.DepositConfirmed {
		t.Fatalf("RecordOnlinePayment = %+v, %v", got, err)
	}
	var status string
	var released bool
	if err := w.seed.DB().QueryRowContext(t.Context(), `SELECT status_key, release_date IS NOT NULL FROM orders WHERE id = $1`,
		placed.ID().String()).Scan(&status, &released); err != nil {
		t.Fatal(err)
	}
	if status == "awaiting_deposit" || !released || w.rowsOf(t, "order_item_sourcing", placed.ID().String()) != 3 {
		t.Errorf("after the sinal: status %s, released %v, sourcing rows %d; want moved on, released and 3 rows",
			status, released, w.rowsOf(t, "order_item_sourcing", placed.ID().String()))
	}
	var shortOfStock int
	if err := w.seed.DB().QueryRowContext(t.Context(), `SELECT count(*) FROM order_status_history WHERE order_id = $1
		AND kind = 'out_of_stock'`, placed.ID().String()).Scan(&shortOfStock); err != nil || shortOfStock != 1 {
		t.Errorf("out_of_stock entries = %d (%v), want the stock item asked and found short", shortOfStock, err)
	}
	want := []string{"order.payment_recorded", "order.deposit_confirmed", "order.advanced"}
	if names := outboxOf(t, w, placed.ID()); !slices.Equal(names, want) {
		t.Errorf("outbox = %v, want %v", names, want)
	}
	if again, err := y.RecordOnlinePayment(ctx, in); err != nil || again.Payment != got.Payment || w.rowsOf(t, "payments", placed.ID().String()) != 1 {
		t.Errorf("redelivery = %+v, %v; want the same payment, still one row", again, err)
	}
	refund := func(cents int64) bool {
		t.Helper()
		voided, err := y.RefundOnlinePayment(ctx, apporder.OnlineRefundInput{
			Tenant: w.tenant, Order: placed.ID(), Payment: got.Payment, Amount: testkit.BRL(t, cents),
		})
		if err != nil {
			t.Fatalf("refund %d: %v", cents, err)
		}
		return voided
	}
	if refund(1_000) {
		t.Error("a partial refund voided the payment")
	}
	if !refund(due.DepositOwed.Cents() - 1_000) {
		t.Error("the full refund did not void the payment")
	}
	var refunded int64
	var reason string
	if err := w.seed.DB().QueryRowContext(t.Context(), `SELECT refunded_cents, void_reason FROM payments WHERE id = $1`,
		got.Payment.String()).Scan(&refunded, &reason); err != nil {
		t.Fatal(err)
	}
	if refunded != due.DepositOwed.Cents() || reason != order.RefundReason {
		t.Errorf("payment: refunded %d, reason %q; want everything and %q", refunded, reason, order.RefundReason)
	}
}

// TestSystem_ReleasesAStorePageOrderWithNoSinal: the worker's release of a
// 0% store page order, through the whole chain; a redelivery does nothing,
// and another store's system principal is refused.
func TestSystem_ReleasesAStorePageOrderWithNoSinal(t *testing.T) {
	t.Parallel()
	w := newStoreWorld(t)
	placed := placeCatalogOrder(t, w, false)
	y := systemOrders(t, w)
	other, err := shared.NewSystemPrincipal(shared.TenantID(pgtest.NewID()))
	if err != nil {
		t.Fatal(err)
	}
	if err := y.ReleaseWithoutDeposit(authz.WithPrincipal(context.Background(), other), w.tenant, placed.ID()); !errors.Is(err, authz.ErrScopeMismatch) {
		t.Errorf("another store's system: %v, want ErrScopeMismatch", err)
	}
	ctx := systemContext(t, w.tenant)
	for range 2 {
		if err := y.ReleaseWithoutDeposit(ctx, w.tenant, placed.ID()); err != nil {
			t.Fatal(err)
		}
	}
	var status string
	var byNobody bool
	var entries int
	if err := w.seed.DB().QueryRowContext(t.Context(), `SELECT status_key, release_date IS NOT NULL AND released_by IS NULL,
		(SELECT count(*) FROM order_status_history WHERE order_id = $1 AND kind = 'released_no_deposit')
		FROM orders WHERE id = $1`, placed.ID().String()).Scan(&status, &byNobody, &entries); err != nil {
		t.Fatal(err)
	}
	if status == "awaiting_deposit" || !byNobody || entries != 1 || w.rowsOf(t, "order_item_sourcing", placed.ID().String()) != 3 {
		t.Errorf("status %s, released by the system %v, entries %d; want moved on, released once, sourced", status, byNobody, entries)
	}
	want := []string{"order.released_no_deposit", "order.advanced"}
	if names := outboxOf(t, w, placed.ID()); !slices.Equal(names, want) {
		t.Errorf("outbox = %v, want %v", names, want)
	}
}

// TestOrdersPayments_FinanceReadsWhatOnlinePaymentsCount: the Financeiro
// read gives an online payment's attempt flag, what was refunded of it and
// its card cost, and a payment by hand has none of the three.
func TestOrdersPayments_FinanceReadsWhatOnlinePaymentsCount(t *testing.T) {
	t.Parallel()
	w := newStoreWorld(t)
	placed := placeCatalogOrder(t, w, true)
	y, ctx := systemOrders(t, w), systemContext(t, w.tenant)
	due, err := y.DueFor(ctx, w.tenant, placed.ID())
	if err != nil {
		t.Fatal(err)
	}
	charge, attempt := seedChargeAttempt(t, w.seed.DB(), w.tenant, placed.ID(), "card", 3)
	got, err := y.RecordOnlinePayment(ctx, apporder.OnlinePaymentInput{
		Tenant: w.tenant, Order: placed.ID(), Kind: order.PaymentDeposit, Amount: due.DepositOwed, CardCost: testkit.BRL(t, 1_250),
		Method: order.MethodCreditCard, Installments: 3, Charge: charge, Attempt: attempt,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := y.RefundOnlinePayment(ctx, apporder.OnlineRefundInput{Tenant: w.tenant, Order: placed.ID(), Payment: got.Payment, Amount: testkit.BRL(t, 1_000)}); err != nil {
		t.Fatal(err)
	}
	var rows []apporder.PaymentRow
	w.in(t, w.staff(), func(ctx context.Context) error {
		var err error
		rows, err = w.orders.Payments(ctx, w.tenant, time.Now().Add(-time.Hour), time.Now().Add(time.Hour))
		return err
	})
	if len(rows) != 1 {
		t.Fatalf("payments = %+v, want the one online payment", rows)
	}
	r := rows[0]
	if !r.Online || r.Voided || r.Amount != due.DepositOwed || r.Refunded.Cents() != 1_000 || r.CardCost.Cents() != 1_250 || r.Method != order.MethodCreditCard {
		t.Errorf("row = %+v, want online, not voided, refunded R$ 10,00, card cost R$ 12,50", r)
	}
}
