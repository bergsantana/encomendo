package postgres

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"

	appcampaigns "github.com/bergsantana/encomendo/backend/internal/app/campaigns"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// CampaignPeople implements appcampaigns.People over customers and leads,
// in the caller's staff scope (both tables are staff-only, 0012 and 0037):
// the WhatsApp number of one customer or Interessado of the store. It reads
// the tables rather than app/leads, whose service needs the campaigns
// context's port: two services needing each other would be a cycle in
// cmd/api (backend/CLAUDE.md).
type CampaignPeople struct{}

var _ appcampaigns.People = (*CampaignPeople)(nil)

// NewCampaignPeople returns the reader.
func NewCampaignPeople() *CampaignPeople { return &CampaignPeople{} }

// CustomerPhone implements appcampaigns.People.
func (*CampaignPeople) CustomerPhone(ctx context.Context, id shared.CustomerID) (string, error) {
	db, tenant, err := metaScope(ctx)
	if err != nil {
		return "", err
	}
	var row struct {
		Phone string `gorm:"column:whatsapp_phone"`
	}
	err = db.Table("customers").Select("whatsapp_phone").Where("tenant_id = ? AND id = ?", tenant.String(), shared.ID(id).String()).
		Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", appcampaigns.ErrPersonNotFound
	}
	if err != nil {
		return "", wrap("read the customer's WhatsApp", err)
	}
	return row.Phone, nil
}

// Lead implements appcampaigns.People: an erased lead has no number.
func (*CampaignPeople) Lead(ctx context.Context, id shared.ID) (appcampaigns.LeadContact, error) {
	db, tenant, err := metaScope(ctx)
	if err != nil {
		return appcampaigns.LeadContact{}, err
	}
	var row struct {
		Phone        *string    `gorm:"column:phone"`
		AnonymizedAt *time.Time `gorm:"column:anonymized_at"`
	}
	err = db.Table("leads").Select("phone, anonymized_at").Where("tenant_id = ? AND id = ?", tenant.String(), id.String()).
		Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return appcampaigns.LeadContact{}, appcampaigns.ErrPersonNotFound
	}
	if err != nil {
		return appcampaigns.LeadContact{}, wrap("read the lead's WhatsApp", err)
	}
	if row.AnonymizedAt != nil || row.Phone == nil {
		return appcampaigns.LeadContact{Erased: true}, nil
	}
	return appcampaigns.LeadContact{Phone: *row.Phone}, nil
}
