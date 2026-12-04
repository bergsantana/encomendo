package inproc

import (
	"context"

	appleads "github.com/bergsantana/encomendo/backend/internal/app/leads"
	apptenancy "github.com/bergsantana/encomendo/backend/internal/app/tenancy"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
)

// TenancyLeadNotices is what LeadRecipients needs of app/tenancy:
// *apptenancy.Notices.
type TenancyLeadNotices interface {
	NewLeadAudience(ctx context.Context) (apptenancy.Audience, error)
}

// LeadRecipients implements appleads.StaffRecipients over app/tenancy, so
// leads never imports tenancy. It maps types and nothing more: tenancy
// answers only in a system scope and only with the members whose "Avisar
// quando chegar um novo interessado" is on (ADR 0043).
type LeadRecipients struct{ notices TenancyLeadNotices }

var _ appleads.StaffRecipients = (*LeadRecipients)(nil)

// NewLeadRecipients returns the adapter over notices.
func NewLeadRecipients(notices TenancyLeadNotices) *LeadRecipients {
	return &LeadRecipients{notices: notices}
}

// NewLeadAudience implements appleads.StaffRecipients.
func (a *LeadRecipients) NewLeadAudience(ctx context.Context) (appleads.Audience, error) {
	aud, err := a.notices.NewLeadAudience(ctx)
	if err != nil {
		return appleads.Audience{}, err
	}
	out := appleads.Audience{StoreName: aud.StoreName, Recipients: make([]identity.Email, len(aud.Recipients))}
	for i, r := range aud.Recipients {
		out.Recipients[i] = r.Email
	}
	return out, nil
}
