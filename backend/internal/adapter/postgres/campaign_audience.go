package postgres

import (
	"context"
	"strings"
	"time"

	appcampaigns "github.com/bergsantana/encomendo/backend/internal/app/campaigns"
	"github.com/bergsantana/encomendo/backend/internal/domain/campaigns"
)

// CampaignAudience implements appcampaigns.AudienceReader: the one audience
// query the preview and the send share (ADR 0043, phase 5). It reads the
// store's customers, orders and Interessados as well as its aceites, so it
// serves a staff scope only (customers are staff-only, 0021); the worker
// never counts an audience.
type CampaignAudience struct{}

var _ appcampaigns.AudienceReader = (*CampaignAudience)(nil)

// NewCampaignAudience returns the reader.
func NewCampaignAudience() *CampaignAudience { return &CampaignAudience{} }

// audienceBase is every open aceite of the store, one row per number (the
// open index makes it so), with the names Encomendo knows for the number
// and whether Meta accepted a message of a campaign of the store to it at or
// after the rest's start. customers.whatsapp_phone is unique per store, and
// so is leads.phone among Interessados not erased (0012, 0037).
const audienceBase = `SELECT o.phone,
		(SELECT cu.name FROM customers cu WHERE cu.tenant_id = o.tenant_id AND cu.whatsapp_phone = o.phone) AS customer_name,
		(SELECT l.name FROM leads l WHERE l.tenant_id = o.tenant_id AND l.phone = o.phone AND l.anonymized_at IS NULL) AS lead_name,
		EXISTS (SELECT 1 FROM campaign_recipients r WHERE r.tenant_id = o.tenant_id AND r.phone IN (o.phone, ` + ninthDigitTwin + `)
			AND r.sent_at >= ? AND r.state IN ('sent', 'delivered', 'read')) AS recent
	FROM consents o
	WHERE o.tenant_id = ? AND o.closed_at IS NULL`

// ninthDigitTwin is o.phone's other form, as campaigns.PhoneVariants makes
// it: a message to either form of a mobile rests the person for 7 days.
const ninthDigitTwin = `CASE
		WHEN char_length(o.phone) = 12 AND substr(o.phone, 5, 1) >= '6' THEN substr(o.phone, 1, 4) || '9' || substr(o.phone, 5)
		WHEN char_length(o.phone) = 13 AND substr(o.phone, 5, 1) = '9' AND substr(o.phone, 6, 1) >= '6'
			THEN substr(o.phone, 1, 4) || substr(o.phone, 6)
		ELSE o.phone END`

// recentCustomer keeps the numbers of a customer with an order placed at or
// after a time, not cancelled.
const recentCustomer = ` AND EXISTS (SELECT 1 FROM customers cu
		JOIN orders od ON od.tenant_id = cu.tenant_id AND od.customer_id = cu.id
		WHERE cu.tenant_id = o.tenant_id AND cu.whatsapp_phone = o.phone
			AND od.cancelled_at IS NULL AND od.created_at >= ?)`

// leadInStatus keeps the numbers of an Interessado not erased in a status.
const leadInStatus = ` AND EXISTS (SELECT 1 FROM leads l WHERE l.tenant_id = o.tenant_id AND l.phone = o.phone
		AND l.anonymized_at IS NULL AND l.status = ?)`

// People implements appcampaigns.AudienceReader, ordered by number.
func (*CampaignAudience) People(ctx context.Context, a campaigns.Audience, now, restSince time.Time) ([]campaigns.Person, error) {
	db, tenant, err := metaScope(ctx)
	if err != nil {
		return nil, err
	}
	if err := a.Validate(); err != nil {
		return nil, err
	}
	var q strings.Builder
	q.WriteString(audienceBase)
	args := []any{restSince.UTC(), tenant.String()}
	switch a.Kind {
	case campaigns.AudienceRecentCustomers:
		q.WriteString(recentCustomer)
		args = append(args, now.AddDate(0, 0, -a.Days).UTC())
	case campaigns.AudienceLeads:
		q.WriteString(leadInStatus)
		args = append(args, string(a.LeadStatus))
	}
	q.WriteString(" ORDER BY o.phone")
	var rows []struct {
		Phone        string  `gorm:"column:phone"`
		CustomerName *string `gorm:"column:customer_name"`
		LeadName     *string `gorm:"column:lead_name"`
		Recent       bool    `gorm:"column:recent"`
	}
	if err := db.Raw(q.String(), args...).Scan(&rows).Error; err != nil {
		return nil, wrap("read the audience", err)
	}
	out := make([]campaigns.Person, 0, len(rows))
	for _, r := range rows {
		out = append(out, campaigns.Person{
			Phone: r.Phone, CustomerName: deref(r.CustomerName), LeadName: deref(r.LeadName), Recent: r.Recent,
		})
	}
	return out, nil
}
