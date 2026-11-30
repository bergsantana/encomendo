// Package relayports holds the contract suite of relay.Store (ADR 0034),
// run against the fake in make test and against Postgres in make
// test-integration.
package relayports

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/app/relay"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Seeded is one event the harness stores directly, bypassing the port.
type Seeded struct {
	Name                     string
	PublishedAt, NextAttempt *time.Time
	FailedAt                 *time.Time
}

// Harness is a relay.Store with the TxManager it runs in, two stores, and a
// way to put events in them.
type Harness struct {
	Store relay.Store
	Tx    appshared.TxManager
	A, B  shared.TenantID
	// Seed stores e in tenant and returns its id.
	Seed func(t *testing.T, tenant shared.TenantID, e Seeded) int64
	Now  time.Time
}

func system(t *testing.T, tenant shared.TenantID) context.Context {
	t.Helper()
	p, err := shared.NewSystemPrincipal(tenant)
	if err != nil {
		t.Fatal(err)
	}
	return authz.WithPrincipal(context.Background(), p)
}

func ptr(t time.Time) *time.Time { return &t }

// RunContract checks relay.Store: which events are due and in what order,
// the marks, the purge, the store boundary, and the system scope.
func RunContract(t *testing.T, newHarness func(t *testing.T) Harness) {
	t.Run("claims only the store's due events, oldest first, up to the limit", func(t *testing.T) { claimDue(t, newHarness(t)) })
	t.Run("marks change only the scope's own events", func(t *testing.T) { marks(t, newHarness(t)) })
	t.Run("purges only old published events of the store", func(t *testing.T) { purge(t, newHarness(t)) })
	t.Run("refuses any scope but a store's system scope", func(t *testing.T) { scopes(t, newHarness(t)) })
}

func in(t *testing.T, h Harness, tenant shared.TenantID, fn func(ctx context.Context) error) {
	t.Helper()
	if err := h.Tx.WithinTx(system(t, tenant), fn); err != nil {
		t.Fatal(err)
	}
}

func claimDue(t *testing.T, h Harness) {
	first := h.Seed(t, h.A, Seeded{Name: "order.created"})
	second := h.Seed(t, h.A, Seeded{Name: "order.advanced", NextAttempt: ptr(h.Now.Add(-time.Minute))})
	h.Seed(t, h.A, Seeded{Name: "later", NextAttempt: ptr(h.Now.Add(time.Hour))})
	h.Seed(t, h.A, Seeded{Name: "done", PublishedAt: ptr(h.Now.Add(-time.Hour))})
	h.Seed(t, h.A, Seeded{Name: "gave up", FailedAt: ptr(h.Now.Add(-time.Hour))})
	third := h.Seed(t, h.A, Seeded{Name: "order.created"})
	h.Seed(t, h.B, Seeded{Name: "order.created"})
	lease := h.Now.Add(relay.Lease)
	in(t, h, h.A, func(ctx context.Context) error {
		got, err := h.Store.ClaimDue(ctx, h.Now, 2, lease)
		if err != nil {
			return err
		}
		if len(got) != 2 || got[0].ID != first || got[1].ID != second || got[0].Name != "order.created" {
			t.Errorf("claimed %+v, want events %d and %d", got, first, second)
		}
		// The claim counts the attempt, so an event that kills the worker
		// still runs out of attempts.
		if len(got) == 2 && (got[0].Attempts != 1 || got[1].Attempts != 1) {
			t.Errorf("claimed %+v, want each claim counted as an attempt", got)
		}
		// The two are leased now: a second claim gets only the third.
		rest, err := h.Store.ClaimDue(ctx, h.Now, 10, lease)
		if err != nil {
			return err
		}
		if len(rest) != 1 || rest[0].ID != third {
			t.Errorf("claimed %+v, want only event %d, the others being leased", rest, third)
		}
		return nil
	})
	// Once the lease ends, an event no one marked is due again.
	in(t, h, h.A, func(ctx context.Context) error {
		again, err := h.Store.ClaimDue(ctx, lease, 10, lease.Add(relay.Lease))
		if err != nil {
			return err
		}
		if len(again) != 3 || again[0].Attempts != 2 {
			t.Errorf("after the lease, claimed %+v, want the three unmarked events back, the first on its second attempt", again)
		}
		return nil
	})
}

func marks(t *testing.T, h Harness) {
	id := h.Seed(t, h.A, Seeded{Name: "order.created"})
	retry := h.Seed(t, h.A, Seeded{Name: "order.created"})
	fail := h.Seed(t, h.A, Seeded{Name: "order.created"})
	theirs := h.Seed(t, h.B, Seeded{Name: "order.created"})
	in(t, h, h.A, func(ctx context.Context) error {
		if err := h.Store.MarkPublished(ctx, id, h.Now); err != nil {
			return err
		}
		if err := h.Store.MarkRetry(ctx, retry, 1, h.Now.Add(time.Minute), "the handler failed"); err != nil {
			return err
		}
		if err := h.Store.MarkFailed(ctx, fail, relay.MaxAttempts, h.Now, "the handler failed"); err != nil {
			return err
		}
		if err := h.Store.MarkPublished(ctx, theirs, h.Now); !errors.Is(err, shared.ErrNotFound) {
			t.Errorf("marking another store's event: %v, want ErrNotFound", err)
		}
		due, err := h.Store.ClaimDue(ctx, h.Now, 10, h.Now.Add(relay.Lease))
		if err != nil {
			return err
		}
		if len(due) != 0 {
			t.Errorf("due after the marks = %+v, want none", due)
		}
		later, err := h.Store.ClaimDue(ctx, h.Now.Add(time.Minute), 10, h.Now.Add(relay.Lease))
		if err != nil {
			return err
		}
		if len(later) != 1 || later[0].ID != retry || later[0].Attempts != 2 {
			t.Errorf("due a minute later = %+v, want the retried event on its second attempt", later)
		}
		return nil
	})
	in(t, h, h.B, func(ctx context.Context) error {
		due, err := h.Store.ClaimDue(ctx, h.Now, 10, h.Now.Add(relay.Lease))
		if err != nil || len(due) != 1 || due[0].ID != theirs {
			t.Errorf("store B's due = %+v (err %v), want its event untouched", due, err)
		}
		return nil
	})
}

func purge(t *testing.T, h Harness) {
	h.Seed(t, h.A, Seeded{Name: "old", PublishedAt: ptr(h.Now.Add(-relay.Retention - time.Hour))})
	recent := h.Seed(t, h.A, Seeded{Name: "recent", PublishedAt: ptr(h.Now.Add(-relay.Retention + time.Hour))})
	pending := h.Seed(t, h.A, Seeded{Name: "pending"})
	h.Seed(t, h.B, Seeded{Name: "theirs", PublishedAt: ptr(h.Now.Add(-relay.Retention - time.Hour))})
	in(t, h, h.A, func(ctx context.Context) error {
		n, err := h.Store.Purge(ctx, h.Now.Add(-relay.Retention))
		if err != nil {
			return err
		}
		if n != 1 {
			t.Errorf("purged %d, want only store A's old published event", n)
		}
		due, err := h.Store.ClaimDue(ctx, h.Now, 10, h.Now.Add(relay.Lease))
		if err != nil || len(due) != 1 || due[0].ID != pending {
			t.Errorf("after the purge, due = %+v (err %v), want the pending one kept", due, err)
		}
		if err := h.Store.MarkFailed(ctx, recent, 1, h.Now, "x"); err != nil {
			t.Errorf("the recent published event is gone: %v", err)
		}
		return nil
	})
}

func scopes(t *testing.T, h Harness) {
	staff, err := shared.NewBackofficePrincipal(shared.UserID(shared.NewV7(h.Now.UnixMilli(), [10]byte{9})), h.A, shared.RoleOwner)
	if err != nil {
		t.Fatal(err)
	}
	err = h.Tx.WithinTx(authz.WithPrincipal(context.Background(), staff), func(ctx context.Context) error {
		_, err := h.Store.ClaimDue(ctx, h.Now, 10, h.Now.Add(relay.Lease))
		return err
	})
	if !errors.Is(err, shared.ErrForbidden) {
		t.Errorf("a staff scope claiming: %v, want ErrForbidden", err)
	}
	if _, err := h.Store.ClaimDue(system(t, h.A), h.Now, 10, h.Now.Add(relay.Lease)); !errors.Is(err, appshared.ErrNoTransaction) {
		t.Errorf("outside a transaction: %v, want ErrNoTransaction", err)
	}
}
