package postgres

import (
	"context"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
)

// The worker's lists of stores with shipping work, as encomendo_platform
// reads them (0030, as 0029's): which stores have a connection to refresh,
// labels to poll or tracking events to apply. The role reads only the
// columns those questions need, never a token, a code or an id of Melhor
// Envio. A suspended store is left out, as in every other list (ADR 0022).

// WithConnectionsToRefresh returns the active stores whose Melhor Envio link
// is connected and whose access token expires within shipping.RefreshWindow
// of now (one past it is refreshed too), in id order. A link that needs
// reconnecting waits for its owner.
func (p *PlatformStores) WithConnectionsToRefresh(ctx context.Context, now time.Time) ([]shared.TenantID, error) {
	var ids []string
	err := p.db.gorm.WithContext(ctx).Raw(`SELECT c.tenant_id
		FROM shipping_connections c
		JOIN tenants t ON t.id = c.tenant_id AND t.status = 'active'
		WHERE c.state = 'connected' AND c.access_expires_at < ?
		ORDER BY c.tenant_id`, now.UTC().Add(shipping.RefreshWindow)).Scan(&ids).Error
	if err != nil {
		return nil, wrap("list the stores with a connection to refresh", err)
	}
	return tenantIDs(ids)
}

// WithLabelsToPoll returns the active stores that have a label generated or
// posted, which the poll follows until its final event, in id order.
func (p *PlatformStores) WithLabelsToPoll(ctx context.Context) ([]shared.TenantID, error) {
	var ids []string
	err := p.db.gorm.WithContext(ctx).Raw(`SELECT DISTINCT s.tenant_id
		FROM shipments s
		JOIN tenants t ON t.id = s.tenant_id AND t.status = 'active'
		WHERE s.kind = 'label' AND s.state IN ('generated', 'posted')
		ORDER BY s.tenant_id`).Scan(&ids).Error
	if err != nil {
		return nil, wrap("list the stores with labels to poll", err)
	}
	return tenantIDs(ids)
}

// WithTrackingEventsToApply returns the active stores that have a stored
// tracking event the worker has not applied, in id order.
func (p *PlatformStores) WithTrackingEventsToApply(ctx context.Context) ([]shared.TenantID, error) {
	var ids []string
	err := p.db.gorm.WithContext(ctx).Raw(`SELECT DISTINCT e.tenant_id
		FROM shipment_events e
		JOIN tenants t ON t.id = e.tenant_id AND t.status = 'active'
		WHERE e.applied_at IS NULL
		ORDER BY e.tenant_id`).Scan(&ids).Error
	if err != nil {
		return nil, wrap("list the stores with tracking events to apply", err)
	}
	return tenantIDs(ids)
}
