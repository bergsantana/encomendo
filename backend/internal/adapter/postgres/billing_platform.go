package postgres

import (
	"context"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// The worker's billing lists (ADR 0049 section 11), as encomendo_platform
// reads them (0045): a subscription's store, state and next action, and an
// inbox event's store and progress; never a plan, a date, the details, an
// Asaas id or an event's type or body. Unlike the other loops these keep
// unpaid stores (billing must still reach them, C19), and leave out only
// the stores the platform suspended (ADR 0022).

// WithBillingDue returns, in id order, the stores whose subscription has a
// step due by now (its next action passed) or that Advance never looked at
// (trialing with no next action). Advance gives a trial that cannot start
// yet the day it starts as its next action, so a store made before
// BILLING_LIVE_SINCE is not listed every round until then.
func (p *PlatformStores) WithBillingDue(ctx context.Context, now time.Time) ([]shared.TenantID, error) {
	var ids []string
	err := p.db.gorm.WithContext(ctx).Raw(`SELECT s.tenant_id
		FROM subscriptions s
		JOIN tenants t ON t.id = s.tenant_id AND t.status <> 'suspended'
		WHERE s.next_action_at <= ? OR (s.state = 'trialing' AND s.next_action_at IS NULL)
		ORDER BY s.tenant_id`, now.UTC()).Scan(&ids).Error
	if err != nil {
		return nil, wrap("list the stores with a billing step due", err)
	}
	return tenantIDs(ids)
}

// WithBillingReminders returns, in id order, the stores whose subscription
// may have a dated e-mail due (Remind): trialing or past due.
func (p *PlatformStores) WithBillingReminders(ctx context.Context) ([]shared.TenantID, error) {
	var ids []string
	err := p.db.gorm.WithContext(ctx).Raw(`SELECT s.tenant_id
		FROM subscriptions s
		JOIN tenants t ON t.id = s.tenant_id AND t.status <> 'suspended'
		WHERE s.state IN ('trialing', 'past_due')
		ORDER BY s.tenant_id`).Scan(&ids).Error
	if err != nil {
		return nil, wrap("list the stores to remind", err)
	}
	return tenantIDs(ids)
}

// WithDueBillingEvents returns, in id order, the stores whose billing
// webhook inbox has an event neither processed nor given up on that is due
// by now.
func (p *PlatformStores) WithDueBillingEvents(ctx context.Context, now time.Time) ([]shared.TenantID, error) {
	var ids []string
	err := p.db.gorm.WithContext(ctx).Raw(`SELECT DISTINCT e.tenant_id
		FROM billing_events e
		JOIN tenants t ON t.id = e.tenant_id AND t.status <> 'suspended'
		WHERE e.processed_at IS NULL AND e.failed_at IS NULL
		  AND (e.next_attempt_at IS NULL OR e.next_attempt_at <= ?)
		ORDER BY e.tenant_id`, now.UTC()).Scan(&ids).Error
	if err != nil {
		return nil, wrap("list the stores with billing events due", err)
	}
	return tenantIDs(ids)
}
