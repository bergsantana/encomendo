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

// TestOrders_SystemRecordsAnOnlineSinal runs the worker's write of a paid
// Asaas sinal through the repository on Postgres, in the store's system
// scope: the store page order's sourcing is filled, the payment, which
// names its attempt, confirms the deposit, the order is released and moves
// on, and every row is the system's.
func TestOrders_SystemRecordsAnOnlineSinal(t *testing.T) {
	t.Parallel()
	w := newStoreWorld(t)
	placed, _ := w.place(t)
	deposit := placed.DepositDue()
	charge, attempt := seedChargeAttempt(t, w.seed.DB(), w.tenant, placed.ID(), "pix", 1)
	sys, err := shared.NewSystemPrincipal(w.tenant)
	if err != nil {
		t.Fatal(err)
	}
	now := epochNow()
	payment := shared.PaymentID(shared.NewV7(now.UnixMilli(), [10]byte{9}))
	w.in(t, w.system(), func(ctx context.Context) error {
		o := systemLoad(ctx, t, w, placed.ID())
		confirmed, err := o.RecordOnlinePayment(order.OnlinePaymentSpec{
			PaymentSpec: order.PaymentSpec{ID: payment, Kind: order.PaymentDeposit, Amount: deposit, Method: order.MethodPix,
				By: sys, At: now, Today: shared.DateOf(now, nil)},
			Charge: charge, Attempt: attempt,
		})
		if err != nil || !confirmed {
			t.Fatalf("record the Asaas sinal: confirmed %v, err %v", confirmed, err)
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
	var storedAttempt string
	if err := w.seed.DB().QueryRowContext(t.Context(), `SELECT
		(SELECT count(*) FROM order_status_history WHERE order_id = $1 AND kind <> 'created' AND by_user IS NOT NULL),
		(SELECT count(*) FROM audit_log WHERE tenant_id = $2 AND table_name = 'orders' AND action = 'update'
			AND new_row ->> 'id' = $1::text AND actor_kind = 'system'),
		(SELECT charge_attempt_id::text FROM payments WHERE order_id = $1 AND recorded_by IS NULL)`,
		placed.ID().String(), w.tenant.String()).Scan(&authored, &systemAudit, &storedAttempt); err != nil {
		t.Fatal(err)
	}
	if authored != 0 || systemAudit != 1 || storedAttempt != attempt.String() {
		t.Errorf("history entries with an author = %d, system audit rows of the order = %d, payment attempt %s; want 0, 1 and %s",
			authored, systemAudit, storedAttempt, attempt)
	}
	w.in(t, w.staff(), func(ctx context.Context) error {
		rec, err := w.orders.ByID(ctx, w.tenant, placed.ID())
		if err != nil {
			return err
		}
		if len(rec.Payments) != 1 || rec.Payments[0].Charge != charge || rec.Payments[0].Installments != 0 {
			t.Errorf("staff read the payments %+v, want the Pix with its charge and no installments", rec.Payments)
		}
		return nil
	})
}

// TestOrders_SystemReleasesAStoreOrder saves the system's release of a
// store page order placed with no sinal due ("Pedido sem sinal: liberado
// pelo sistema"; ADR 0039 section 9): the sourcing is filled, the order is
// dated with no one releasing it, moves on, and its history entry has no
// author.
func TestOrders_SystemReleasesAStoreOrder(t *testing.T) {
	t.Parallel()
	w := newStoreWorld(t)
	// The suite's items are not in the catalog, so they count as asking
	// (0029's deposit check): the store asks for no sinal instead.
	if _, err := w.seed.DB().ExecContext(t.Context(), `UPDATE tenant_settings SET asks_deposit = false WHERE tenant_id = $1`,
		w.tenant.String()); err != nil {
		t.Fatal(err)
	}
	// Placed before ADR 0048: a new one waits for its payment at checkout.
	placed, _ := w.placeBeforeTheTerm(t, func(s *order.NewSpec) { s.Terms.DepositPercent = 0 })
	if !placed.AwaitsSystemRelease() {
		t.Fatal("a store page order at 0% does not wait for the system's release")
	}
	now := epochNow()
	w.in(t, w.system(), func(ctx context.Context) error {
		o := systemLoad(ctx, t, w, placed.ID())
		if err := o.ReleaseWithoutDeposit(shared.DateOf(now, nil), now); err != nil {
			t.Fatalf("release: %v", err)
		}
		if o.Phase() == workflow.PhaseAwaitingDeposit {
			t.Fatal("the release did not move the order on")
		}
		return w.orders.Update(ctx, o)
	})
	var released, byNobody bool
	var entries int
	if err := w.seed.DB().QueryRowContext(t.Context(), `SELECT release_date IS NOT NULL, released_by IS NULL,
		(SELECT count(*) FROM order_status_history WHERE order_id = $1 AND kind = 'released_no_deposit' AND by_user IS NULL)
		FROM orders WHERE id = $1`, placed.ID().String()).Scan(&released, &byNobody, &entries); err != nil {
		t.Fatal(err)
	}
	if !released || !byNobody || entries != 1 {
		t.Errorf("released %v, by nobody %v, system entries %d; want true, true, 1", released, byNobody, entries)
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
	now := epochNow()
	// The domain refuses a payment by hand on a store page order (ADR 0048),
	// so the row is put on the order's record, as a stored one would read,
	// to prove RLS refuses it too.
	err := w.tx.WithinTx(appshared.WithScope(context.Background(), w.system()), func(ctx context.Context) error {
		o := systemLoad(ctx, t, w, placed.ID())
		r := o.Record()
		r.Payments = append(r.Payments, order.PaymentRecord{
			ID: shared.PaymentID(shared.NewV7(now.UnixMilli(), [10]byte{7})), Kind: order.PaymentDeposit,
			Amount: o.DepositDue(), Method: order.MethodPix, At: now,
		})
		withPayment, err := order.Restore(r, o.Workflow())
		if err != nil {
			t.Fatal(err)
		}
		return w.orders.Update(ctx, withPayment)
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
