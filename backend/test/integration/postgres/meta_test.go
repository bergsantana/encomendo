//go:build integration

package postgres_test

import (
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/adapter/postgres"
	"github.com/bergsantana/encomendo/backend/test/contract/adsports"
	"github.com/bergsantana/encomendo/backend/test/integration/pgtest"
)

// The Meta connection repository's contract, the same suite the in-memory
// fake passes (test/contract/adsports), as encomendo_app against real rows,
// RLS and the column grants of 0034.
func TestMetaConnections_Contract(t *testing.T) {
	w := newOrderWorld(t)
	adsports.RunConnections(t, func(*testing.T) adsports.ConnectionsHarness {
		return adsports.ConnectionsHarness{
			Connections: postgres.NewMetaConnections(), Tx: w.tx, Now: dbNow,
			NewStore: func(t *testing.T) adsports.Store {
				tenant, user := w.store(t)
				return adsports.Store{Tenant: tenant, User: user}
			},
		}
	})
}

// TestMigration0034_UpDownUp: 0034 makes meta_connections, goes down with a
// row in it, and comes up again, as CI runs it.
func TestMigration0034_UpDownUp(t *testing.T) {
	fresh := pgtest.StartForTest(t)
	provider := fresh.Provider(t)
	ctx := t.Context()
	if _, err := provider.UpTo(ctx, 34); err != nil {
		t.Fatalf("up to 34: %v", err)
	}
	db := fresh.Open(t, pgtest.Superuser)
	if _, err := db.ExecContext(ctx, `WITH t AS (INSERT INTO tenants (id, slug, name) VALUES (gen_random_uuid(), 'loja-meta', 'Loja')
		RETURNING id) INSERT INTO meta_connections (tenant_id, state, business_id, token_ciphertext, token_key_id, connected_by, connected_at)
		SELECT id, 'choosing', '4242', '\x01', 'k1', gen_random_uuid(), now() FROM t`); err != nil {
		t.Fatalf("write a connection at 34: %v", err)
	}
	if _, err := provider.DownTo(ctx, 33); err != nil {
		t.Fatalf("down to 33: %v", err)
	}
	var left int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM information_schema.tables WHERE table_name = 'meta_connections'`).Scan(&left); err != nil || left != 0 {
		t.Errorf("meta_connections after down = %d (err %v), want gone", left, err)
	}
	if _, err := provider.Up(ctx); err != nil {
		t.Fatalf("up again: %v", err)
	}
}
