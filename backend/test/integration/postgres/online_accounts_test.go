//go:build integration

package postgres_test

import (
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/adapter/postgres"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/test/contract/onlineports"
)

// The OnlineAccount contract (ADR 0046) against store_takes_online, as
// encomendo_app in a staff, store page and system scope.
func TestOnlineAccounts_Contract(t *testing.T) {
	tx := postgres.NewTxManager(openApp(t))
	s := env.Seeder(t)
	onlineports.Run(t, func(*testing.T) onlineports.Harness {
		return onlineports.Harness{
			Online: postgres.NewOnlineAccounts(), Tx: tx,
			NewStore: func(t *testing.T, approved bool) (shared.TenantID, shared.UserID) {
				user := s.User()
				tenant := s.Tenant(user)
				if approved {
					approveAccount(t, s.DB(), tenant)
				}
				return tenant, user
			},
		}
	})
}
