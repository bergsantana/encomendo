package fake

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"sync"

	appcampaigns "github.com/bergsantana/encomendo/backend/internal/app/campaigns"
	sharedfake "github.com/bergsantana/encomendo/backend/internal/app/shared/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/campaigns"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

type consentKey struct {
	tenant shared.TenantID
	id     shared.ID
}

type storedConsent struct {
	rec         campaigns.ConsentRecord
	orderNumber int
}

// Consents is appcampaigns.Consents in memory: append-only, at most one open
// aceite per number. A store page scope may only insert an open finalizar
// aceite, and reads nothing.
type Consents struct {
	mu   sync.Mutex
	rows map[consentKey]storedConsent
}

var _ appcampaigns.Consents = (*Consents)(nil)

// NewConsents returns an empty store.
func NewConsents() *Consents { return &Consents{rows: map[consentKey]storedConsent{}} }

// Open implements appcampaigns.Consents.
func (r *Consents) Open(ctx context.Context, phones []string) (*campaigns.Consent, bool, error) {
	t, err := tenant(ctx)
	if err != nil {
		return nil, false, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for k, s := range r.rows {
		if k.tenant == t && s.rec.ClosedAt.IsZero() && hasPhone(phones, s.rec.Phone) {
			c, err := campaigns.RestoreConsent(s.rec)
			return c, err == nil, err
		}
	}
	return nil, false, nil
}

// History implements appcampaigns.Consents: newest first.
func (r *Consents) History(ctx context.Context, phones []string, limit int) ([]appcampaigns.ConsentLine, error) {
	t, err := tenant(ctx)
	if err != nil {
		return nil, err
	}
	r.mu.Lock()
	var found []storedConsent
	for k, s := range r.rows {
		if k.tenant == t && hasPhone(phones, s.rec.Phone) {
			found = append(found, s)
		}
	}
	r.mu.Unlock()
	slices.SortFunc(found, func(a, b storedConsent) int {
		return cmp.Or(b.rec.GivenAt.Compare(a.rec.GivenAt), strings.Compare(b.rec.ID.String(), a.rec.ID.String()))
	})
	out := make([]appcampaigns.ConsentLine, 0, min(limit, len(found)))
	for _, s := range found[:min(limit, len(found))] {
		c, err := campaigns.RestoreConsent(s.rec)
		if err != nil {
			return nil, err
		}
		out = append(out, appcampaigns.ConsentLine{Consent: c, OrderNumber: s.orderNumber})
	}
	return out, nil
}

// Insert implements appcampaigns.Consents.
func (r *Consents) Insert(ctx context.Context, c *campaigns.Consent, orderNumber int) error {
	t, err := tenant(ctx)
	if err != nil {
		var storeErr error
		if t, storeErr = storeTenant(ctx); storeErr != nil {
			return err
		}
		if c.Source() != campaigns.ConsentFinalizar || !c.IsOpen() {
			return ErrWrongScope
		}
	}
	if c.TenantID() != t {
		return ErrWrongScope
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	k := consentKey{t, c.ID()}
	if _, ok := r.rows[k]; ok {
		return shared.ErrConflict
	}
	for k2, s := range r.rows {
		if k2.tenant == t && s.rec.ClosedAt.IsZero() && c.IsOpen() && s.rec.Phone == c.Phone() {
			return appcampaigns.ErrConsentOpen
		}
	}
	sharedfake.KeepOnRollback(ctx, &r.mu, r.rows, k)
	r.rows[k] = storedConsent{rec: c.Record(), orderNumber: orderNumber}
	return nil
}

// Close implements appcampaigns.Consents.
func (r *Consents) Close(ctx context.Context, c *campaigns.Consent) error {
	t, err := tenant(ctx)
	if err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	k := consentKey{t, c.ID()}
	s, ok := r.rows[k]
	switch {
	case !ok:
		return shared.ErrNotFound
	case !s.rec.ClosedAt.IsZero():
		return campaigns.ErrConsentClosed
	case c.IsOpen():
		return nil
	}
	sharedfake.KeepOnRollback(ctx, &r.mu, r.rows, k)
	rec := c.Record()
	s.rec.ClosedAt, s.rec.CloseSource, s.rec.ClosedBy = rec.ClosedAt, rec.CloseSource, rec.ClosedBy
	r.rows[k] = s
	return nil
}

// openPhones returns the store's numbers with an open aceite.
func (r *Consents) openPhones(t shared.TenantID) []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []string
	for k, s := range r.rows {
		if k.tenant == t && s.rec.ClosedAt.IsZero() {
			out = append(out, s.rec.Phone)
		}
	}
	slices.Sort(out)
	return out
}
