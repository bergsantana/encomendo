package inproc

import (
	"context"

	appbilling "github.com/bergsantana/encomendo/backend/internal/app/billing"
	apptenancy "github.com/bergsantana/encomendo/backend/internal/app/tenancy"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
)

// TenancyOwners is what OwnerRecipients needs of app/tenancy:
// *apptenancy.Notices.
type TenancyOwners interface {
	OwnerAudience(ctx context.Context) (apptenancy.Audience, error)
}

// OwnerRecipients implements appbilling.OwnerRecipients over app/tenancy, so
// billing never imports tenancy. It maps types and nothing more: tenancy
// answers only in a system scope and only with the store's Donos (ADR 0049).
type OwnerRecipients struct{ owners TenancyOwners }

var _ appbilling.OwnerRecipients = (*OwnerRecipients)(nil)

// NewOwnerRecipients returns the adapter over owners.
func NewOwnerRecipients(owners TenancyOwners) *OwnerRecipients {
	return &OwnerRecipients{owners: owners}
}

// OwnerAudience implements appbilling.OwnerRecipients.
func (a *OwnerRecipients) OwnerAudience(ctx context.Context) (appbilling.Audience, error) {
	aud, err := a.owners.OwnerAudience(ctx)
	if err != nil {
		return appbilling.Audience{}, err
	}
	out := appbilling.Audience{StoreName: aud.StoreName, Recipients: make([]identity.Email, len(aud.Recipients))}
	for i, r := range aud.Recipients {
		out.Recipients[i] = r.Email
	}
	return out, nil
}
