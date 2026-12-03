//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/bergsantana/encomendo/backend/internal/adapter/postgres"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/catalog"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/workflow"
	"github.com/bergsantana/encomendo/backend/internal/testkit"
)

// system is the worker's scope in the world's store (ADR 0032, ADR 0039).
func (w *storeWorld) system() appshared.Scope {
	return appshared.Scope{TenantID: w.tenant, System: true}
}

// systemLoad reads o in the system scope as the worker does, and checks
// the system reads the store page order's sourcing as pending: without the
// sourcing read, a save would write it back empty.
func systemLoad(ctx context.Context, t *testing.T, w *storeWorld, id shared.OrderID) *order.Order {
	t.Helper()
	rec, err := w.orders.ByID(ctx, w.tenant, id)
	if err != nil {
		t.Fatalf("read the order as the system: %v", err)
	}
	o, err := order.Restore(rec, defaultWorkflow(t, w.tx))
	if err != nil {
		t.Fatalf("restore: %v", err)
	}
	if !o.HasPendingSourcing() {
		t.Fatal("the system reads a store page order before its first save with nothing pending")
	}
	cost := testkit.BRL(t, 42_000)
	items := o.Items()
	if err := o.FillSourcing(map[shared.OrderItemID]order.Sourcing{
		items[0].ID(): {SupplierName: "Couros Paulista", Cost: &cost},
		items[1].ID(): {},
	}); err != nil {
		t.Fatal(err)
	}
	return o
}

// onlineAttempt writes, as the superuser, a Cobrança of amount on the
// order with one confirmed Pix attempt, and returns the attempt's id.
func onlineAttempt(t *testing.T, w *storeWorld, id shared.OrderID, amount int64) string {
	t.Helper()
	var attempt string
	err := w.seed.DB().QueryRowContext(t.Context(), `WITH c AS (INSERT INTO charges (tenant_id, id, order_id, kind,
			amount_cents, currency, origin) VALUES ($1, gen_random_uuid(), $2, 'deposit', $3, 'BRL', 'store_page') RETURNING id)
		INSERT INTO charge_attempts (tenant_id, id, charge_id, provider_payment_id, method, amount_cents, currency, fee_cents,
			state) SELECT $1, gen_random_uuid(), id, 'pay_' || md5(random()::text), 'pix', $3, 'BRL', $3 / 100, 'received' FROM c
		RETURNING id`, w.tenant.String(), id.String(), amount).Scan(&attempt)
	if err != nil {
		t.Fatal(err)
	}
	return attempt
}

// TestOrders_SystemRecordsAnOnlineSinal runs the worker's write of a paid
// Asaas sinal through the repository on Postgres, in the store's system
// scope: the store page order's sourcing is filled, the payment confirms
// the deposit, the order is released and moves on, and every row is the
// system's.
//
// The payment row carries its charge_attempt_id. Until the domain's
// Payment carries the attempt (step 10.3), the repository cannot map it,
// so the test commits the row, with the payment's id, just before the
// save: savePayments then finds it stored, as it will find the one it
// writes itself.
func TestOrders_SystemRecordsAnOnlineSinal(t *testing.T) {
	t.Parallel()
	w := newStoreWorld(t)
	placed, _ := w.place(t)
	deposit := placed.DepositDue()
	attempt := onlineAttempt(t, w, placed.ID(), deposit.Cents())
	sys, err := shared.NewSystemPrincipal(w.tenant)
	if err != nil {
		t.Fatal(err)
	}
	now := epochNow()
	payment := shared.PaymentID(shared.NewV7(now.UnixMilli(), [10]byte{9}))
	w.in(t, w.system(), func(ctx context.Context) error {
		o := systemLoad(ctx, t, w, placed.ID())
		confirmed, err := o.RecordPayment(order.PaymentSpec{
			ID: payment, Kind: order.PaymentDeposit, Amount: deposit, Method: order.MethodPix, By: sys, At: now,
			Today: shared.DateOf(now, nil),
		})
		if err != nil || !confirmed {
			t.Fatalf("record the Asaas sinal: confirmed %v, err %v", confirmed, err)
		}
		if _, err := w.seed.DB().ExecContext(t.Context(), `INSERT INTO payments (tenant_id, id, order_id, kind,
			amount_cents, currency, method, recorded_at, charge_attempt_id) VALUES ($1, $2, $3, 'deposit', $4, 'BRL', 'pix',
			$5, $6)`, w.tenant.String(), payment.String(), placed.ID().String(), deposit.Cents(), now, attempt); err != nil {
			t.Fatal(err)
		}
		return w.orders.Update(ctx, o)
	})

	var release, status string
	var confirmedCents int64
	var version int
	if err := w.seed.DB().QueryRowContext(t.Context(), `SELECT release_date::text, status_key, deposit_confirmed_cents, version
		FROM orders WHERE id = $1`, placed.ID().String()).Scan(&release, &status, &confirmedCents, &version); err != nil {
		t.Fatal(err)
	}
	if release == "" || status == "awaiting_deposit" || confirmedCents != deposit.Cents() || version != 2 {
		t.Errorf("after the Asaas sinal: release %q, status %q, confirmed %d, version %d", release, status, confirmedCents, version)
	}
	if got := w.rowsOf(t, "order_item_sourcing", placed.ID().String()); got != 2 {
		t.Errorf("sourcing rows = %d, want 2", got)
	}
	var authored, systemAudit int
	if err := w.seed.DB().QueryRowContext(t.Context(), `SELECT
		(SELECT count(*) FROM order_status_history WHERE order_id = $1 AND kind <> 'created' AND by_user IS NOT NULL),
		(SELECT count(*) FROM audit_log WHERE tenant_id = $2 AND table_name = 'orders' AND action = 'update'
			AND new_row ->> 'id' = $1::text AND actor_kind = 'system')`, placed.ID().String(), w.tenant.String()).
		Scan(&authored, &systemAudit); err != nil {
		t.Fatal(err)
	}
	if authored != 0 || systemAudit != 1 {
		t.Errorf("history entries with an author = %d, system audit rows of the order = %d; want 0 and 1", authored, systemAudit)
	}
}

// TestOrders_SystemReleasesAStoreOrder saves a release of a store page
// order in the system scope: the sourcing is filled, the order is dated
// and moves on. The domain's ReleaseWithoutDeposit (step 10.2) makes the
// system's release; until it lands, the release is made in memory with the
// owner's Release, which writes the same rows but released_by.
func TestOrders_SystemReleasesAStoreOrder(t *testing.T) {
	t.Parallel()
	w := newStoreWorld(t)
	placed, _ := w.place(t)
	owner, err := shared.NewBackofficePrincipal(w.user, w.tenant, shared.RoleOwner)
	if err != nil {
		t.Fatal(err)
	}
	now := epochNow()
	w.in(t, w.system(), func(ctx context.Context) error {
		o := systemLoad(ctx, t, w, placed.ID())
		if err := o.Release(owner, shared.DateOf(now, nil), now); err != nil {
			t.Fatalf("release: %v", err)
		}
		if o.Phase() == workflow.PhaseAwaitingDeposit {
			t.Fatal("the release did not move the order on")
		}
		return w.orders.Update(ctx, o)
	})
	var released bool
	if err := w.seed.DB().QueryRowContext(t.Context(), `SELECT release_date IS NOT NULL FROM orders WHERE id = $1`,
		placed.ID().String()).Scan(&released); err != nil || !released {
		t.Errorf("released = %v (err %v), want true", released, err)
	}
	if got := w.rowsOf(t, "order_item_sourcing", placed.ID().String()); got != 2 {
		t.Errorf("sourcing rows = %d, want 2", got)
	}
}

// TestOrders_SystemSaveLimits: the system records no payment by hand (RLS
// takes only a payment that carries an attempt), removes no line, and the
// repository refuses its save in another store, as it refuses the store
// page's and an invitation's.
func TestOrders_SystemSaveLimits(t *testing.T) {
	t.Parallel()
	w := newStoreWorld(t)
	placed, _ := w.place(t)
	sys, err := shared.NewSystemPrincipal(w.tenant)
	if err != nil {
		t.Fatal(err)
	}
	now := epochNow()
	save := func(scope appshared.Scope, change func(o *order.Order)) error {
		return w.tx.WithinTx(appshared.WithScope(context.Background(), scope), func(ctx context.Context) error {
			o := systemLoad(ctx, t, w, placed.ID())
			change(o)
			return w.orders.Update(ctx, o)
		})
	}
	err = save(w.system(), func(o *order.Order) {
		if _, err := o.RecordPayment(order.PaymentSpec{
			ID: shared.PaymentID(shared.NewV7(now.UnixMilli(), [10]byte{7})), Kind: order.PaymentDeposit,
			Amount: o.DepositDue(), Method: order.MethodPix, By: sys, At: now, Today: shared.DateOf(now, nil),
		}); err != nil {
			t.Fatal(err)
		}
	})
	if !refusedByRLS(err) {
		t.Errorf("a payment with no attempt, saved as the system: err = %v, want RLS to refuse it", err)
	}

	err = w.tx.WithinTx(appshared.WithScope(context.Background(), w.system()), func(ctx context.Context) error {
		rec, err := w.orders.ByID(ctx, w.tenant, placed.ID())
		if err != nil {
			return err
		}
		rec.Lines = rec.Lines[:1]
		o, err := order.Restore(rec, defaultWorkflow(t, w.tx))
		if err != nil {
			return err
		}
		return w.orders.Update(ctx, o)
	})
	if err == nil || !strings.Contains(err.Error(), "never removes") {
		t.Errorf("a system save without one of the order's lines: err = %v, want the repository to refuse it", err)
	}

	other := appshared.Scope{TenantID: shared.TenantID(shared.NewV7(1, [10]byte{1})), System: true}
	for name, scope := range map[string]appshared.Scope{
		"another store's system scope": other, "the store page": w.page(), "an invitation": {TenantID: w.tenant},
	} {
		err := w.tx.WithinTx(appshared.WithScope(context.Background(), scope), func(ctx context.Context) error {
			return w.orders.Update(ctx, placed)
		})
		if err == nil {
			t.Errorf("Update in %s: no error, want it refused", name)
		}
	}
}

// refusedByRLS reports whether err is Postgres refusing a row for RLS.
func refusedByRLS(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "42501"
}

// TestItems_ByIDInTheSystemScope: the catalog item a store page order's
// sourcing comes from, with its cost, is read in the store's own system
// scope only.
func TestItems_ByIDInTheSystemScope(t *testing.T) {
	t.Parallel()
	w := newStoreWorld(t)
	var item string
	if err := w.seed.DB().QueryRowContext(t.Context(), `WITH i AS (INSERT INTO items (tenant_id, id, name, sourcing_mode,
			price_cents, currency, production_days, ready_days) VALUES ($1, gen_random_uuid(), 'Banco', 'in_house', 90000, 'BRL', 5, 5)
			RETURNING tenant_id, id)
		INSERT INTO item_costs (tenant_id, item_id, cost_cents, currency) SELECT tenant_id, id, 30000, 'BRL' FROM i
		RETURNING item_id`, w.tenant.String()).Scan(&item); err != nil {
		t.Fatal(err)
	}
	id, err := shared.ParseItemID(item)
	if err != nil {
		t.Fatal(err)
	}
	items := postgres.NewItems()
	w.in(t, w.system(), func(ctx context.Context) error {
		it, err := items.ByID(ctx, w.tenant, id)
		if err != nil {
			return err
		}
		if c := it.Cost(); c == nil || c.Cents() != 30_000 {
			t.Errorf("cost as the system = %v, want 30000", c)
		}
		return nil
	})
	for name, scope := range map[string]appshared.Scope{"the store page": w.page(), "an invitation": {TenantID: w.tenant}} {
		w.in(t, scope, func(ctx context.Context) error {
			if _, err := items.ByID(ctx, w.tenant, id); !errors.Is(err, catalog.ErrItemNotFound) {
				t.Errorf("ByID in %s: err = %v, want ErrItemNotFound", name, err)
			}
			return nil
		})
	}
}
