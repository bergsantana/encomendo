package postgres

import (
	"context"
	"time"

	appads "github.com/bergsantana/encomendo/backend/internal/app/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// WithAdsToPoll returns the active stores whose Meta connection is
// connected and that have an ad the worker reads at now: in review, active
// or paused, or ended less than appads.PollEndedFor ago (0035, as
// encomendo_platform: the status and end time of ads and the connection's
// state, nothing else). appads.Ads.ToPoll then picks the ads in the store's
// own scope.
func (p *PlatformStores) WithAdsToPoll(ctx context.Context, now time.Time) ([]shared.TenantID, error) {
	var ids []string
	err := p.db.gorm.WithContext(ctx).Raw(`SELECT DISTINCT a.tenant_id
		FROM ads a
		JOIN tenants t ON t.id = a.tenant_id AND t.status = 'active'
		JOIN meta_connections c ON c.tenant_id = a.tenant_id AND c.state = 'connected'
		WHERE a.status IN ('in_review', 'active', 'paused') OR (a.status = 'ended' AND a.ended_at > ?)
		ORDER BY a.tenant_id`, now.UTC().Add(-appads.PollEndedFor)).Scan(&ids).Error
	if err != nil {
		return nil, wrap("list the stores with ads to read", err)
	}
	return tenantIDs(ids)
}
