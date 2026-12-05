package postgres

import (
	"context"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// WithWhatsAppEventsToApply returns the stores whose webhook inbox holds a
// pending WhatsApp event, in id order (ADR 0043, phase 5). Suspended and
// disconnected stores are listed too: a "Parar" must close the aceite
// whatever the store's state. The platform role reads only the inbox's
// store, kind and state (0037, 0039).
func (p *PlatformStores) WithWhatsAppEventsToApply(ctx context.Context) ([]shared.TenantID, error) {
	var ids []string
	err := p.db.gorm.WithContext(ctx).Raw(`SELECT DISTINCT e.tenant_id FROM meta_events e
		WHERE e.state = 'pending' AND e.kind <> 'leadgen'
		ORDER BY e.tenant_id`).Scan(&ids).Error
	if err != nil {
		return nil, wrap("list the stores with WhatsApp events to apply", err)
	}
	return tenantIDs(ids)
}

// WithCampaignsToSend returns the active stores with a campaign in sending
// whose next window has come (next_send_at null or at or before now), in id
// order. The platform role reads only the campaign's store, status and
// next window (0039).
func (p *PlatformStores) WithCampaignsToSend(ctx context.Context, now time.Time) ([]shared.TenantID, error) {
	var ids []string
	err := p.db.gorm.WithContext(ctx).Raw(`SELECT DISTINCT c.tenant_id FROM campaigns c
		JOIN tenants t ON t.id = c.tenant_id AND t.status = 'active'
		WHERE c.status = 'sending' AND (c.next_send_at IS NULL OR c.next_send_at <= ?)
		ORDER BY c.tenant_id`, now.UTC()).Scan(&ids).Error
	if err != nil {
		return nil, wrap("list the stores with campaigns to send", err)
	}
	return tenantIDs(ids)
}

// WithWhatsAppAccounts returns the active stores with a WhatsApp account,
// for the worker's daily read of it, in id order.
func (p *PlatformStores) WithWhatsAppAccounts(ctx context.Context) ([]shared.TenantID, error) {
	var ids []string
	err := p.db.gorm.WithContext(ctx).Raw(`SELECT a.tenant_id FROM whatsapp_accounts a
		JOIN tenants t ON t.id = a.tenant_id AND t.status = 'active'
		ORDER BY a.tenant_id`).Scan(&ids).Error
	if err != nil {
		return nil, wrap("list the stores with a WhatsApp account", err)
	}
	return tenantIDs(ids)
}

// WithRecipientsToErase returns the stores, suspended or not, with
// recipients not erased of a campaign finished before before, in id order:
// the 30-day erasure runs whatever the store's state.
func (p *PlatformStores) WithRecipientsToErase(ctx context.Context, before time.Time) ([]shared.TenantID, error) {
	var ids []string
	err := p.db.gorm.WithContext(ctx).Raw(`SELECT DISTINCT c.tenant_id FROM campaigns c
		JOIN campaign_recipients r ON r.tenant_id = c.tenant_id AND r.campaign_id = c.id AND r.erased_at IS NULL
		WHERE c.finished_at < ?
		ORDER BY c.tenant_id`, before.UTC()).Scan(&ids).Error
	if err != nil {
		return nil, wrap("list the stores with campaign recipients to erase", err)
	}
	return tenantIDs(ids)
}

// WithCampaignsToCancel returns the stores, suspended or not, with a sending
// campaign that started before before, in id order. It is a coarse list: a
// campaign sent to since its start is not stalled, and the app decides. The
// platform role reads the start next to the status (0039).
func (p *PlatformStores) WithCampaignsToCancel(ctx context.Context, before time.Time) ([]shared.TenantID, error) {
	var ids []string
	err := p.db.gorm.WithContext(ctx).Raw(`SELECT DISTINCT c.tenant_id FROM campaigns c
		WHERE c.status = 'sending' AND c.started_at < ?
		ORDER BY c.tenant_id`, before.UTC()).Scan(&ids).Error
	if err != nil {
		return nil, wrap("list the stores with stalled campaigns", err)
	}
	return tenantIDs(ids)
}
