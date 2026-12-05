package postgres

import (
	"context"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// WithLeadEventsToApply returns the active stores whose Meta connection is
// connected and whose webhook inbox holds a pending leadgen event, in id
// order (ADR 0043, phase 3). The WhatsApp events of the same inbox are
// WithWhatsAppEventsToApply's. A store that must reconnect keeps its events
// for later. The platform role reads only the inbox's store and state and
// the connection's (0035, 0037): never an id at Meta or a token.
func (p *PlatformStores) WithLeadEventsToApply(ctx context.Context) ([]shared.TenantID, error) {
	var ids []string
	err := p.db.gorm.WithContext(ctx).Raw(`SELECT DISTINCT e.tenant_id
		FROM meta_events e
		JOIN tenants t ON t.id = e.tenant_id AND t.status = 'active'
		JOIN meta_connections c ON c.tenant_id = e.tenant_id AND c.state = 'connected'
		WHERE e.state = 'pending' AND e.kind = 'leadgen'
		ORDER BY e.tenant_id`).Scan(&ids).Error
	if err != nil {
		return nil, wrap("list the stores with lead events to apply", err)
	}
	return tenantIDs(ids)
}
