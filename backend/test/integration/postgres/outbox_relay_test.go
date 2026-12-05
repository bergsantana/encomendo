//go:build integration

package postgres_test

import (
	"context"
	"log/slog"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/postgres"
	"github.com/bergsantana/encomendo/backend/internal/app/relay"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/platform/config"
	"github.com/bergsantana/encomendo/backend/test/contract/relayports"
	"github.com/bergsantana/encomendo/backend/test/integration/pgtest"
)

func relayHarness(t *testing.T) relayports.Harness {
	t.Helper()
	db := openApp(t)
	seeder := env.Seeder(t)
	return relayports.Harness{
		Store: postgres.NewOutboxRelay(), Tx: postgres.NewTxManager(db), Now: time.Now().UTC().Truncate(time.Microsecond),
		A: seeder.Tenant(seeder.User()), B: seeder.Tenant(seeder.User()),
		Seed: func(t *testing.T, tenant shared.TenantID, e relayports.Seeded) int64 {
			t.Helper()
			var id int64
			if err := seeder.DB().QueryRowContext(t.Context(), `INSERT INTO outbox_events
				(tenant_id, name, payload, published_at, next_attempt_at, failed_at) VALUES ($1, $2, '{}', $3, $4, $5) RETURNING id`,
				tenant.String(), e.Name, e.PublishedAt, e.NextAttempt, e.FailedAt).Scan(&id); err != nil {
				t.Fatal(err)
			}
			return id
		},
	}
}

func TestOutboxRelay_Contract(t *testing.T) {
	relayports.RunContract(t, relayHarness)
}

// TestOutboxRelay_TwoWorkersClaimDisjointBatches: SKIP LOCKED hands each
// event to one transaction only.
func TestOutboxRelay_TwoWorkersClaimDisjointBatches(t *testing.T) {
	h := relayHarness(t)
	for range 10 {
		h.Seed(t, h.A, relayports.Seeded{Name: "order.created"})
	}
	p, err := shared.NewSystemPrincipal(h.A)
	if err != nil {
		t.Fatal(err)
	}
	ctx := authz.WithPrincipal(context.Background(), p)
	firstClaimed, release := make(chan []int64), make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		_ = h.Tx.WithinTx(ctx, func(ctx context.Context) error {
			got, err := h.Store.ClaimDue(ctx, h.Now, 6, h.Now.Add(relay.Lease))
			if err != nil {
				t.Error(err)
			}
			ids := make([]int64, 0, len(got))
			for _, e := range got {
				ids = append(ids, e.ID)
			}
			firstClaimed <- ids
			<-release
			return nil
		})
	}()
	first := <-firstClaimed
	var second []int64
	if err := h.Tx.WithinTx(ctx, func(ctx context.Context) error {
		got, err := h.Store.ClaimDue(ctx, h.Now, 10, h.Now.Add(relay.Lease))
		for _, e := range got {
			second = append(second, e.ID)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	close(release)
	wg.Wait()
	if len(first) != 6 || len(second) != 4 {
		t.Fatalf("claimed %d and %d, want 6 and the other 4", len(first), len(second))
	}
	seen := map[int64]bool{}
	for _, id := range append(first, second...) {
		if seen[id] {
			t.Errorf("event %d claimed twice", id)
		}
		seen[id] = true
	}
}

// TestPlatformStores_WithPendingEvents lists the active and unpaid stores
// with a due event (ADR 0049 C19), never a suspended one; the stores' daily
// loop (Active) still skips the unpaid store.
func TestPlatformStores_WithPendingEvents(t *testing.T) {
	h := relayHarness(t)
	seeder := env.Seeder(t)
	suspended, unpaid := seeder.Tenant(seeder.User()), seeder.Tenant(seeder.User())
	h.Seed(t, h.A, relayports.Seeded{Name: "order.created"})
	later := h.Now.Add(time.Hour)
	h.Seed(t, h.B, relayports.Seeded{Name: "order.created", NextAttempt: &later})
	h.Seed(t, suspended, relayports.Seeded{Name: "order.created"})
	h.Seed(t, unpaid, relayports.Seeded{Name: "billing.store_suspended"})
	if _, err := seeder.DB().ExecContext(t.Context(), `UPDATE tenants SET status = CASE id WHEN $1::uuid THEN 'suspended'
		ELSE 'unpaid' END WHERE id IN ($1::uuid, $2::uuid)`, suspended.String(), unpaid.String()); err != nil {
		t.Fatal(err)
	}
	db, err := postgres.Open(t.Context(), config.Database{
		URL: env.DSN(pgtest.Platform), MaxOpenConns: 2, MaxIdleConns: 1, ConnMaxLifetime: time.Minute,
		StatementTimeout: 5 * time.Second, SlowQueryThreshold: time.Second,
	}, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	stores := postgres.NewPlatformStores(db)
	got, err := stores.WithPendingEvents(t.Context(), h.Now)
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(got, h.B) || slices.Contains(got, suspended) {
		t.Errorf("listed %v: store B has no due event and %v is suspended", got, suspended)
	}
	if !slices.Contains(got, h.A) || !slices.Contains(got, unpaid) {
		t.Errorf("listed %v: want store A and the unpaid store %v, each with a due event", got, unpaid)
	}
	active, err := stores.Active(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range active {
		if s.Tenant == unpaid || s.Tenant == suspended {
			t.Errorf("the stores' daily loop lists %v, which is unpaid or suspended", s.Tenant)
		}
	}
}
