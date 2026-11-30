package inproc

import (
	"context"

	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	apptenancy "github.com/bergsantana/encomendo/backend/internal/app/tenancy"
)

// TenancyNotices is what StaffRecipients needs of app/tenancy:
// *apptenancy.Notices.
type TenancyNotices interface {
	StoreOrderAudience(ctx context.Context) (apptenancy.Audience, error)
}

// StaffRecipients implements apporder.StaffRecipients over app/tenancy, so
// order never imports tenancy. It maps types and nothing more: tenancy
// answers only in a system scope and only with the members whose "Avisos por
// e-mail" is on (ADR 0034).
type StaffRecipients struct{ notices TenancyNotices }

var _ apporder.StaffRecipients = (*StaffRecipients)(nil)

// NewStaffRecipients returns the adapter over notices.
func NewStaffRecipients(notices TenancyNotices) *StaffRecipients {
	return &StaffRecipients{notices: notices}
}

// StoreOrderAudience implements apporder.StaffRecipients.
func (a *StaffRecipients) StoreOrderAudience(ctx context.Context) (apporder.Audience, error) {
	aud, err := a.notices.StoreOrderAudience(ctx)
	if err != nil {
		return apporder.Audience{}, err
	}
	out := apporder.Audience{StoreName: aud.StoreName, Recipients: make([]apporder.Recipient, len(aud.Recipients))}
	for i, r := range aud.Recipients {
		out.Recipients[i] = apporder.Recipient{User: r.User, Name: r.Name, Email: r.Email}
	}
	return out, nil
}
