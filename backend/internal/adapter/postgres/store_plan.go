package postgres

import (
	"context"
	"errors"

	appads "github.com/bergsantana/encomendo/backend/internal/app/ads"
	appcampaigns "github.com/bergsantana/encomendo/backend/internal/app/campaigns"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/billing"
)

// errPlanScope is a read of the store's plan outside a store page scope:
// store_plan refuses it too.
var errPlanScope = errors.New("postgres: store_plan runs in a store page scope")

// StorePlan implements appads.StorePlan and appcampaigns.StorePlan over
// store_plan() (0046), owned by encomendo_store_fn: the store page scope
// reads no subscription, and the function gives it the plan's features in
// effect and nothing of the bill (ADR 0049 sections 8 and 9). It always
// reads the database: BILLING_ENABLED off is the caller's concern, and
// cmd/api wires inproc.BillingOff in its place then.
type StorePlan struct{}

var (
	_ appads.StorePlan       = (*StorePlan)(nil)
	_ appcampaigns.StorePlan = (*StorePlan)(nil)
)

// NewStorePlan returns the read.
func NewStorePlan() *StorePlan { return &StorePlan{} }

// StoreIncludes reports whether the store page's own store has f in its
// plan now, in the caller's transaction. A store with no subscription yet
// includes every feature: it is on its trial (ADR 0049 C26), as
// app/billing's Service.Features answers. A suspended or cancelled store
// includes none (store_plan returns no features for it). Outside a store
// page scope it returns an error.
func (*StorePlan) StoreIncludes(ctx context.Context, f billing.Feature) (bool, error) {
	if s := appshared.ScopeFrom(ctx); !s.Store || s.TenantID.IsZero() {
		return false, errPlanScope
	}
	db, err := conn(ctx)
	if err != nil {
		return false, err
	}
	var rows []struct {
		Included bool `gorm:"column:included"`
	}
	if err := db.Raw(`SELECT ? = ANY (features) AS included FROM store_plan()`, string(f)).Scan(&rows).Error; err != nil {
		return false, wrap("read the store's plan", err)
	}
	if len(rows) == 0 {
		return true, nil
	}
	return rows[0].Included, nil
}
