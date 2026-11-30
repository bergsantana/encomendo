package audit_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	appaudit "github.com/bergsantana/encomendo/backend/internal/app/audit"
	"github.com/bergsantana/encomendo/backend/internal/app/audit/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/audit"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/testkit"
)

// A row written before 0023 has no transaction: it is its own entry, and
// three of them at one instant still page one at a time.
func TestList_RowsWithoutATransactionPageOneByOne(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	for i := int64(1); i <= 3; i++ {
		h.rows.Add(audit.Row{
			Tenant: h.tenant, ID: i, Xact: 0, At: at(1), Table: "items", Action: audit.RowUpdate, Actor: h.ana, ActorKind: audit.ActorMember,
			Old: data(t, "id", h.itemID, "name", "Banco", "currency", "BRL"),
			New: data(t, "id", h.itemID, "name", fmt.Sprintf("Banco %d", i), "currency", "BRL"),
		})
	}
	owner := h.as(t, shared.RoleOwner)
	seen, cursor := map[string]bool{}, ""
	for pages := 0; pages < 4; pages++ {
		got := mustList(owner, t, h, appaudit.Filter{}, page(t, cursor, 1))
		for _, e := range got.Items {
			seen[e.ID] = true
		}
		if cursor = got.NextCursor; cursor == "" {
			break
		}
	}
	if len(seen) != 3 {
		t.Errorf("%d distinct entries across the pages, want 3", len(seen))
	}
}

var errBoom = errors.New("boom")

type failingRows struct{ *fake.Rows }

func (failingRows) Page(context.Context, appaudit.RowFilter, *appaudit.Position, int) (appaudit.RowPage, error) {
	return appaudit.RowPage{}, errBoom
}

func (failingRows) Purge(context.Context, shared.TenantID, time.Time) (int64, error) {
	return 0, errBoom
}

type failingNames struct{ *fake.Names }

func (failingNames) Members(context.Context, []shared.UserID) (map[shared.UserID]string, error) {
	return nil, errBoom
}

type failingLabels struct{}

func (failingLabels) Labels(context.Context, []audit.Subject) (map[audit.Subject]string, error) {
	return nil, errBoom
}

type failingZone struct{}

func (failingZone) Location(context.Context) (*time.Location, error) { return nil, errBoom }

func TestList_APortFailureFailsTheCall(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.itemRename(t, 1, at(1), "Banco de couro")
	h.rows.Add(audit.Row{ // a subject with no label in its row is what asks the Labels port
		Tenant: h.tenant, ID: 900, Xact: xactBase + 90, At: at(3), Table: "stock_items", Action: audit.RowUpdate,
		Actor: h.ana, ActorKind: audit.ActorMember,
		Old: data(t, "id", "s1", "min_quantity", 1), New: data(t, "id", "s1", "min_quantity", 2),
	})
	day := ptr(testkit.Date(t, "2026-12-01"))
	utc := fake.NewZone(time.UTC)
	for name, tc := range map[string]struct {
		rows   appaudit.Rows
		names  appaudit.Names
		labels appaudit.Labels
		zone   appaudit.StoreZone
		filter appaudit.Filter
	}{
		"rows":    {failingRows{h.rows}, h.names, h.labels, utc, appaudit.Filter{}},
		"names":   {h.rows, failingNames{h.names}, h.labels, utc, appaudit.Filter{}},
		"labels":  {h.rows, h.names, failingLabels{}, utc, appaudit.Filter{}},
		"zone":    {h.rows, h.names, h.labels, failingZone{}, appaudit.Filter{From: day}},
		"zone to": {h.rows, h.names, h.labels, failingZone{}, appaudit.Filter{To: day}},
	} {
		svc, err := appaudit.NewService(tc.rows, tc.names, tc.labels, tc.zone, h.tx, h.clock, key)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := svc.List(h.as(t, shared.RoleOwner), tc.filter, page(t, "", 0)); !errors.Is(err, errBoom) {
			t.Errorf("%s failing: err = %v", name, err)
		}
	}
}

func TestPurge_APortFailureFailsTheCall(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	svc, err := appaudit.NewService(failingRows{h.rows}, h.names, h.labels, fake.NewZone(time.UTC), h.tx, h.clock, key)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Purge(h.system(t, h.tenant)); !errors.Is(err, errBoom) {
		t.Errorf("err = %v", err)
	}
}
