//go:build integration

package postgres_test

import (
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/adapter/postgres"
	"github.com/bergsantana/encomendo/backend/internal/domain/catalog"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/test/contract/portalports"
	"github.com/bergsantana/encomendo/backend/test/integration/pgtest"
)

// seedField inserts, as the superuser, an item field of the store, which
// the page's filter points at.
func seedField(t *testing.T, s *pgtest.Seeder, tenant shared.TenantID) shared.AttributeID {
	t.Helper()
	id := pgtest.NewID()
	if _, err := s.DB().ExecContext(t.Context(), `INSERT INTO attributes (tenant_id, id, name, position) VALUES ($1, $2, $3, 0)`,
		tenant.String(), id.String(), "Moto "+id.String()[:8]); err != nil {
		t.Fatalf("seed field: %v", err)
	}
	return shared.AttributeID(id)
}

// The portal repository contract, the same suite the fake passes in
// test/contract: as encomendo_app, with real RLS, the column grants, the
// seeded templates and the client view for a client's logos.
func TestPortalRepository_Contract(t *testing.T) {
	w := newOrderWorld(t)
	repo := postgres.NewStorefronts()
	portalports.RunRepositoryContract(t, func(*testing.T) portalports.RepositoryHarness {
		return portalports.RepositoryHarness{
			Repo: repo, Tx: w.tx, NewID: pgtest.NewID,
			NewStore: func(t *testing.T) portalports.Store {
				tenant, user := w.store(t)
				return portalports.Store{Tenant: tenant, User: user}
			},
			NewField: func(t *testing.T, tenant shared.TenantID) shared.AttributeID { return seedField(t, w.seed, tenant) },
			NewClient: func(t *testing.T, tenants ...shared.TenantID) shared.ClientAccountID {
				account := w.seed.ClientAccount()
				for _, tenant := range tenants {
					id, _ := w.order(t, tenant, catalog.ModeToOrder, 1)
					w.seed.LinkOrder(tenant, id.String(), account)
				}
				return account
			},
		}
	})
}
