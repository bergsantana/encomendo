package portalports

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/app/portal/fake"
	sharedfake "github.com/bergsantana/encomendo/backend/internal/app/shared/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/portal"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// seededTemplates reads the four templates 0020 seeds from the domain's
// testdata, which an integration test keeps equal to the seed rows.
func seededTemplates(t *testing.T) []portal.Template {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("locate the test file")
	}
	dir := filepath.Join(filepath.Dir(file), "../../../internal/domain/portal/testdata")
	var out []portal.Template
	for _, s := range []struct{ key, name string }{
		{"generico", "Genérico"}, {"motos", "Motos"}, {"solar", "Energia solar"}, {"moveis", "Móveis planejados"},
	} {
		data, err := os.ReadFile(filepath.Join(dir, s.key+".json"))
		if err != nil {
			t.Fatal(err)
		}
		tpl, err := portal.ParseTemplate(s.key, s.name, data)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, tpl)
	}
	return out
}

func TestFakeRepository_Contract(t *testing.T) {
	templates := seededTemplates(t)
	RunRepositoryContract(t, func(*testing.T) RepositoryHarness {
		ids := sharedfake.NewIDs(sharedfake.NewClock(time.Date(2026, 12, 1, 15, 0, 0, 0, time.UTC)))
		repo := fake.NewRepo()
		for _, tpl := range templates {
			repo.AddTemplate(tpl)
		}
		return RepositoryHarness{
			Repo: repo, Tx: sharedfake.NewTxManager(), NewID: ids.NewID,
			NewStore: func(*testing.T) Store {
				return Store{Tenant: shared.TenantID(ids.NewID()), User: shared.UserID(ids.NewID())}
			},
			NewField: func(*testing.T, shared.TenantID) shared.AttributeID { return shared.AttributeID(ids.NewID()) },
			NewClient: func(_ *testing.T, tenants ...shared.TenantID) shared.ClientAccountID {
				account := shared.ClientAccountID(ids.NewID())
				for _, tenant := range tenants {
					repo.LinkClient(account, tenant)
				}
				return account
			},
		}
	})
}

func TestFakePhotoStore_Contract(t *testing.T) {
	RunPhotoStoreContract(t, func(*testing.T) PhotoStoreHarness {
		clock := sharedfake.NewClock(time.Date(2026, 12, 1, 15, 0, 0, 0, time.UTC))
		store := fake.NewStorage(clock)
		return PhotoStoreHarness{
			Store: store,
			Upload: func(_ *testing.T, key, contentType string, data []byte) {
				store.Upload(key, contentType, data)
			},
			Read:  func(_ *testing.T, key string) ([]byte, string, bool) { return store.Promoted(key) },
			NewID: sharedfake.NewIDs(clock).NewID,
		}
	})
}
