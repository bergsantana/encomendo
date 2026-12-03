//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/postgres"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
)

// Two runs that apply one store's tracking events, in different processes,
// record one at a time: the second waits on the store's advisory lock until
// the first commits (review of M11, the in-process lock reaches no other
// worker).
func TestShippingEvents_LockApplyMakesAnotherRunOfTheStoreWait(t *testing.T) {
	t.Parallel()
	w := newShippingWorld(t)
	lock := func(ctx context.Context) error { return w.events.LockApply(ctx) }

	blockedBy(t, w.system(), "shipping_apply", lock, lock)
}

// Another store's run does not wait: the lock is per store.
func TestShippingEvents_LockApplyLeavesOtherStoresFree(t *testing.T) {
	t.Parallel()
	w := newShippingWorld(t)
	other, _ := w.store(t)
	tx := postgres.NewTxManager(openApp(t))
	held, release, holdErr := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	go func() {
		holdErr <- tx.WithinTx(appshared.WithScope(context.Background(), w.system()), func(ctx context.Context) error {
			if err := w.events.LockApply(ctx); err != nil {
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
		t.Fatalf("the first store's transaction ended early: %v", err)
	}

	ctx, cancel := context.WithTimeout(appshared.WithScope(context.Background(), appshared.Scope{TenantID: other, System: true}), 5*time.Second)
	defer cancel()
	err := tx.WithinTx(ctx, func(ctx context.Context) error { return w.events.LockApply(ctx) })
	close(release)
	if err != nil {
		t.Fatalf("another store's lock: %v, want it taken at once", err)
	}
	if err := <-holdErr; err != nil {
		t.Fatal(err)
	}
}

// The lock needs a store scope inside a transaction, like every shipping
// repository: the store page and a scope with no tenant are refused.
func TestShippingEvents_LockApplyNeedsAStoreScope(t *testing.T) {
	t.Parallel()
	w := newShippingWorld(t)
	if err := w.events.LockApply(context.Background()); err == nil {
		t.Error("LockApply outside a transaction succeeded")
	}
	err := w.in(appshared.Scope{TenantID: w.tenant, Store: true}, func(ctx context.Context) error { return w.events.LockApply(ctx) })
	if err == nil || errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("LockApply in a store page scope = %v, want refused", err)
	}
}
