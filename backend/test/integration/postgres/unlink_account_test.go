//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/bergsantana/encomendo/backend/internal/adapter/postgres"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/catalog"
	"github.com/bergsantana/encomendo/backend/internal/domain/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/testkit"
	"github.com/bergsantana/encomendo/backend/test/contract/chargeports"
	"github.com/bergsantana/encomendo/backend/test/integration/pgtest"
)

// unlinkWorld is a store with an approved Asaas account.
func unlinkWorld(t *testing.T) (*orderWorld, chargeports.Store) {
	t.Helper()
	w := newOrderWorld(t)
	tenant, user := w.store(t)
	s := chargeports.Store{Tenant: tenant, User: user}
	h := chargeports.ReposHarness{Accounts: postgres.NewPaymentAccounts(), Tx: w.tx, NewID: orderedID}
	h.NewStore = func(*testing.T) chargeports.Store { return s }
	chargeports.NewAccountForTest(t, h, s)
	return w, s
}

// deleteAccount is the unlink's write: the exclusive lock, the read and the
// delete.
func deleteAccount(ctx context.Context, tenant shared.TenantID) error {
	accounts := postgres.NewPaymentAccounts()
	if err := accounts.LockExclusive(ctx, tenant); err != nil {
		return err
	}
	a, _, err := accounts.ByTenant(ctx, tenant)
	if err != nil {
		return err
	}
	return accounts.Delete(ctx, a)
}

// ADR 0047, choice D: a store page Cobrança asked while an unlink holds the
// store's lock waits for it, then finds no account and opens nothing.
func TestUnlink_AStorePageChargeWaitsForTheUnlinkThenIsRefused(t *testing.T) {
	t.Parallel()
	w, s := unlinkWorld(t)
	o := placeStoreOrder(t, w, s.Tenant)
	held, release, holdErr := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	go func() {
		holdErr <- w.tx.WithinTx(appshared.WithScope(context.Background(), s.Staff()), func(ctx context.Context) error {
			if err := deleteAccount(ctx, s.Tenant); err != nil {
				return err
			}
			close(held)
			<-release
			return nil
		})
	}()
	select {
	case <-held:
	case err := <-holdErr:
		t.Fatalf("the unlink ended early: %v", err)
	}
	type answer struct {
		opened bool
		err    error
	}
	opened := make(chan answer, 1)
	go func() {
		var a answer
		a.err = w.tx.WithinTx(appshared.WithScope(context.Background(), s.Page()), func(ctx context.Context) error {
			amount, err := shared.NewMoney(1000, "BRL")
			if err != nil {
				return err
			}
			a.opened, err = postgres.NewStoreCharges().OpenCharge(ctx, o.Token, shared.ChargeID(orderedID()), order.PaymentDeposit, amount)
			return err
		})
		opened <- a
	}()
	waitForLockWaiter(t, w.seed, "store_open_charge")
	close(release)
	if err := <-holdErr; err != nil {
		t.Fatalf("unlink: %v", err)
	}
	if a := <-opened; a.err != nil || a.opened {
		t.Errorf("store_open_charge after the unlink = %v, %v; want false", a.opened, a.err)
	}
}

// ADR 0048 choice I with ADR 0047: a store page order committed while an
// unlink holds the store's lock waits for it at commit, then finds no
// approved account, and the database refuses it (0043), so an unlink never
// misses an order awaiting its checkout payment.
func TestUnlink_AStorePageOrderWaitsForTheUnlinkThenIsRefused(t *testing.T) {
	t.Parallel()
	w, s := unlinkWorld(t)
	held, release, holdErr := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	go func() {
		holdErr <- w.tx.WithinTx(appshared.WithScope(context.Background(), s.Staff()), func(ctx context.Context) error {
			if err := deleteAccount(ctx, s.Tenant); err != nil {
				return err
			}
			close(held)
			<-release
			return nil
		})
	}()
	select {
	case <-held:
	case err := <-holdErr:
		t.Fatalf("the unlink ended early: %v", err)
	}
	placed := make(chan error, 1)
	go func() {
		placed <- w.tx.WithinTx(appshared.WithScope(context.Background(), s.Page()), func(ctx context.Context) error {
			n, err := w.orders.NextNumber(ctx, s.Tenant)
			if err != nil {
				return err
			}
			w.mu.Lock()
			customer := w.customers[s.Tenant]
			w.mu.Unlock()
			spec := testkit.NewOrder().FromStore().WithItems(1).Spec(t)
			spec.Tenant, spec.Customer, spec.Number, spec.Workflow = s.Tenant, customer, n, w.wf
			spec.Tracking = shared.SecretHash(pgtest.RandomHash())
			o, err := order.New(spec)
			if err != nil {
				return err
			}
			return w.orders.InsertFromStore(ctx, o)
		})
	}()
	waitForLockWaiter(t, w.seed, "COMMIT")
	close(release)
	if err := <-holdErr; err != nil {
		t.Fatalf("unlink: %v", err)
	}
	var pgErr *pgconn.PgError
	if err := <-placed; !errors.As(err, &pgErr) || pgErr.Code != "23514" {
		t.Errorf("the store page order after the unlink = %v, want 23514 at commit", err)
	}
}

// A Cobrança being made holds the lock shared: an unlink waits for it, so it
// counts what that Cobrança commits.
func TestUnlink_WaitsForACobrancaBeingMade(t *testing.T) {
	t.Parallel()
	_, s := unlinkWorld(t)
	accounts := postgres.NewPaymentAccounts()
	blockedBy(t, s.Staff(), "pg_advisory_xact_lock(",
		func(ctx context.Context) error { return accounts.LockShared(ctx, s.Tenant) },
		func(ctx context.Context) error { return accounts.LockExclusive(ctx, s.Tenant) })
}

// Orders awaiting their checkout payment (ADR 0046) keep the account in use
// and are named by number; the unlink is audited without a secret.
func TestUnlink_CheckoutOrdersAndTheAuditEntry(t *testing.T) {
	t.Parallel()
	w, s := unlinkWorld(t)
	seedCheckoutOrder(t, w.seed, s.Tenant, 77, time.Now().Add(time.Hour))
	accounts := postgres.NewPaymentAccounts()
	err := w.tx.WithinTx(appshared.WithScope(context.Background(), s.Staff()), func(ctx context.Context) error {
		got, err := accounts.InUse(ctx, s.Tenant, time.Now().Add(-time.Hour), 20)
		if err != nil {
			return err
		}
		if got.Items.Checkouts != 1 || len(got.Orders) != 1 || got.Orders[0].Number != 77 {
			t.Errorf("in use = %+v", got)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := w.tx.WithinTx(appshared.WithScope(context.Background(), s.Staff()), func(ctx context.Context) error {
		return deleteAccount(ctx, s.Tenant)
	}); err != nil {
		t.Fatal(err)
	}
	var deletes, secrets int
	err = w.seed.DB().QueryRowContext(t.Context(), `SELECT count(*) FILTER (WHERE action = 'delete'),
		count(*) FILTER (WHERE old_row ? 'account_ref' OR old_row ? 'provider_account_id' OR old_row ? 'wallet_id'
			OR old_row::text LIKE '%ciphertext%' OR old_row::text LIKE '%webhook_token%')
		FROM audit_log WHERE tenant_id = $1 AND table_name = 'payment_accounts'`, s.Tenant.String()).Scan(&deletes, &secrets)
	if err != nil || deletes != 1 || secrets != 0 {
		t.Errorf("audit: %d deletes, %d with secrets, %v", deletes, secrets, err)
	}
}

// Store page orders with a saldo keep the account in use, named by number
// (ADR 0048 choice J): one owing, one whose payment was voided and one
// partly paid count; a cancelled one, one handed over, one paid in
// full, a staff order and an order awaiting its checkout payment (counted
// as that) do not.
func TestUnlink_StorePageOrdersWithASaldo(t *testing.T) {
	t.Parallel()
	w, s := unlinkWorld(t)
	db := w.seed.DB()
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.ExecContext(t.Context(), query, args...); err != nil {
			t.Fatal(err)
		}
	}
	pay := func(o chargeports.StoreOrder, cents int64, extra string) {
		exec(`INSERT INTO payments (tenant_id, id, order_id, kind, amount_cents, currency, method, recorded_at, recorded_by`+extra,
			s.Tenant.String(), o.ID.String(), cents)
	}
	const values = `) VALUES ($1, gen_random_uuid(), $2, 'balance', $3, 'BRL', 'pix', now(), gen_random_uuid()`
	owing := placeStoreOrder(t, w, s.Tenant)
	voided := placeStoreOrder(t, w, s.Tenant)
	pay(voided, voided.Owed, `, voided_at, void_reason`+values+`, now(), 'Errado')`)
	partly := placeStoreOrder(t, w, s.Tenant)
	pay(partly, partly.Owed-100, values+`)`)
	paid := placeStoreOrder(t, w, s.Tenant)
	pay(paid, paid.Owed, values+`)`)
	cancelled := placeStoreOrder(t, w, s.Tenant)
	exec(`UPDATE orders SET cancelled_at = now(), cancel_reason = 'Desistiu' WHERE id = $1`, cancelled.ID.String())
	handed := placeStoreOrder(t, w, s.Tenant)
	exec(`UPDATE orders SET handed_over_at = now(), handed_over_as = 'pickup' WHERE id = $1`, handed.ID.String())
	w.order(t, s.Tenant, catalog.ModeToOrder, 1) // a staff order owing all of it
	seedCheckoutOrder(t, w.seed, s.Tenant, 900, time.Now().Add(time.Hour))

	err := w.tx.WithinTx(appshared.WithScope(context.Background(), s.Staff()), func(ctx context.Context) error {
		got, err := postgres.NewPaymentAccounts().InUse(ctx, s.Tenant, time.Now().Add(-time.Hour), 20)
		if err != nil {
			return err
		}
		if want := (charge.OpenItems{Checkouts: 1, StoreBalances: 3}); got.Items != want {
			t.Errorf("open = %+v, want %+v", got.Items, want)
		}
		named := map[shared.OrderID]bool{}
		for _, o := range got.Orders {
			named[o.ID] = true
		}
		for name, o := range map[string]chargeports.StoreOrder{"owing": owing, "voided": voided, "partly paid": partly} {
			if !named[o.ID] {
				t.Errorf("the %s order is not named: %+v", name, got.Orders)
			}
		}
		if len(got.Orders) != 4 || got.Orders[0].Number != 900 {
			t.Errorf("orders = %+v, want the checkout order first, then the three", got.Orders)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
