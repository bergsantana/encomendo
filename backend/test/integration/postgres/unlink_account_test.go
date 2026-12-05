//go:build integration

package postgres_test

import (
	"context"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/postgres"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/test/contract/chargeports"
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
