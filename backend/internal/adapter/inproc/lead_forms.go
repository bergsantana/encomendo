package inproc

import (
	"context"
	"errors"
	"fmt"

	appads "github.com/bergsantana/encomendo/backend/internal/app/ads"
	appleads "github.com/bergsantana/encomendo/backend/internal/app/leads"
	"github.com/bergsantana/encomendo/backend/internal/domain/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// AdsLeadReader is what LeadForms needs of app/ads: *appads.Service, which
// keeps the store's Meta token and reads the lead with it in the store's
// system scope.
type AdsLeadReader interface {
	FetchLead(ctx context.Context, leadgenID string) (appads.MetaLead, error)
}

// LeadForms implements appleads.Forms over app/ads (ADR 0043, phase 3): the
// leads context reads a form contact without ever holding a token. It maps
// types and the errors' meaning, nothing more.
type LeadForms struct{ ads AdsLeadReader }

var _ appleads.Forms = (*LeadForms)(nil)

// NewLeadForms returns the leads context's Forms port.
func NewLeadForms(a AdsLeadReader) *LeadForms { return &LeadForms{ads: a} }

// Fetch implements appleads.Forms. A connection that cannot be used now
// (none, still choosing, refused or expired) is appleads.ErrNotConnected,
// and so is any other refusal by Meta (a missing leads_retrieval permission,
// a Page role): a setting of the store that it can fix while Meta keeps the
// lead, so the event waits rather than losing the person. Meta down or busy
// is appleads.ErrFormsUnavailable; a lead Meta no longer holds is
// appleads.ErrFormGone.
func (f *LeadForms) Fetch(ctx context.Context, leadgenID string) (appleads.FormLead, error) {
	l, err := f.ads.FetchLead(ctx, leadgenID)
	if err != nil {
		return appleads.FormLead{}, leadFormError(err)
	}
	out := appleads.FormLead{LeadgenID: leadgenID, FormID: l.FormID, MetaAdID: l.MetaAdID, CreatedAt: l.CreatedAt, OptIn: l.OptIn}
	for _, field := range l.Fields {
		out.Fields = append(out.Fields, appleads.Field{Name: field.Name, Values: append([]string(nil), field.Values...)})
	}
	return out, nil
}

func leadFormError(err error) error {
	_, refused := appads.IsRefused(err)
	switch {
	case errors.Is(err, appads.ErrNotConnected), errors.Is(err, appads.ErrConnectionIncomplete),
		errors.Is(err, appads.ErrMetaUnauthorized), errors.Is(err, ads.ErrReconnectNeeded), refused:
		return fmt.Errorf("%w: %w", appleads.ErrNotConnected, err)
	case errors.Is(err, appads.ErrMetaUnavailable), errors.Is(err, appads.ErrMetaBusy):
		return fmt.Errorf("%w: %w", appleads.ErrFormsUnavailable, err)
	case errors.Is(err, shared.ErrNotFound) && !errors.Is(err, appads.ErrMetaOff):
		return fmt.Errorf("%w: %w", appleads.ErrFormGone, err)
	}
	return fmt.Errorf("read the lead from Meta: %w", err)
}
