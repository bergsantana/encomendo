//go:build integration

package postgres_test

import (
	"encoding/json"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/adapter/postgres"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/test/contract/sharedports"
	"github.com/bergsantana/encomendo/backend/test/integration/pgtest"
)

// The same suites run against the fakes in test/contract (ADR 0009).

func TestTxManager_Contract(t *testing.T) {
	db := openApp(t)
	sharedports.RunTxManagerContract(t, func(*testing.T) appshared.TxManager {
		return postgres.NewTxManager(db)
	})
}

func TestOutbox_Contract(t *testing.T) {
	db := openApp(t)
	seeder := env.Seeder(t)
	sharedports.RunEventPublisherContract(t, func(t *testing.T) sharedports.EventsHarness {
		tenant := seeder.Tenant(seeder.User())
		return sharedports.EventsHarness{
			Tx:        postgres.NewTxManager(db),
			Publisher: postgres.NewOutbox(),
			TenantID:  tenant,
			Committed: func(t *testing.T) []sharedports.StoredEvent {
				t.Helper()
				rows, err := seeder.DB().QueryContext(t.Context(),
					`SELECT name, payload FROM outbox_events WHERE tenant_id = $1 ORDER BY id`, tenant.String())
				if err != nil {
					t.Fatal(err)
				}
				defer func() { _ = rows.Close() }()
				var out []sharedports.StoredEvent
				for rows.Next() {
					var e sharedports.StoredEvent
					var payload []byte
					if err := rows.Scan(&e.Name, &payload); err != nil {
						t.Fatal(err)
					}
					e.Payload = json.RawMessage(payload)
					out = append(out, e)
				}
				if err := rows.Err(); err != nil {
					t.Fatal(err)
				}
				return out
			},
		}
	})
}

// TestOutbox_AppReadsNothingOutsideTheSystemScope: the API only appends
// events; since 0023 encomendo_app may read them, but only in a store's
// system scope, where the worker's relay runs (ADR 0034). With no scope at
// all it reads nothing.
func TestOutbox_AppReadsNothingOutsideTheSystemScope(t *testing.T) {
	t.Parallel()
	app := env.Open(t, pgtest.App)
	var n int
	if err := app.QueryRowContext(t.Context(), `SELECT count(*) FROM outbox_events`).Scan(&n); err != nil || n != 0 {
		t.Errorf("encomendo_app reading outbox_events with no scope: %d rows (err %v), want 0", n, err)
	}
}
