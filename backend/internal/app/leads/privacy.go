package leads

import (
	"context"
	"fmt"
	"time"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/leads"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// RetentionMonths is the "{12 meses}" of the privacy notice: the same
// constant the daily job erases by, so the text and the job never disagree.
const RetentionMonths = leads.RetentionMonths

// PrivacyUpdatedOn is the "{data}" of the privacy notice: the date of the
// approved text's version (docs/product/privacy-notice.md), not of the
// store's data. A new text needs a new legal review and a new date here.
func PrivacyUpdatedOn() shared.CivilDate {
	return shared.DateOf(time.Date(2026, time.December, 4, 12, 0, 0, 0, time.UTC), time.UTC)
}

// privacyTTL is how long the notice's data are cached. They are never
// dropped early: a change of the WhatsApp, the footer e-mail or the
// "Endereço de envio" shows within this time (getStorePrivacy).
const privacyTTL = 5 * time.Minute

// PrivacyView is what the store's privacy notice fills in.
type PrivacyView struct {
	StoreName       string
	CNPJ            string
	WhatsApp        string
	WhatsAppURL     string
	Email           string
	UpdatedOn       shared.CivilDate
	RetentionMonths int
}

// Privacy reads the privacy notice's data for the store page's own store
// (getStorePrivacy), published or not. Only the store page reads it. The
// CNPJ is the "Endereço de envio" document only when it is one; a CPF is
// never read here (store_privacy). Nothing internal of the store, no Meta
// connection and no Interessado is ever part of it (rule 7).
func (s *Service) Privacy(ctx context.Context) (PrivacyView, error) {
	caller, err := authz.RequireStore(ctx)
	if err != nil {
		return PrivacyView{}, err
	}
	if s.d.Privacy == nil {
		return PrivacyView{}, fmt.Errorf("leads: no privacy source: %w", shared.ErrNotFound)
	}
	key, err := appshared.TenantKey(caller.Tenant, "privacy")
	if err != nil {
		return PrivacyView{}, err
	}
	var f PrivacyFacts
	if hit, _ := s.d.Cache.Get(ctx, key, &f); !hit {
		// A cache error only costs the read below (backend/CLAUDE.md, Redis).
		if err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
			f, err = s.d.Privacy.Privacy(ctx)
			return err
		}); err != nil {
			return PrivacyView{}, fmt.Errorf("read the privacy notice's data: %w", err)
		}
		_ = s.d.Cache.Set(ctx, key, f, privacyTTL) // best effort: the next read asks the database again
	}
	out := PrivacyView{
		StoreName: f.StoreName, CNPJ: f.CNPJ, Email: f.Email, UpdatedOn: PrivacyUpdatedOn(), RetentionMonths: RetentionMonths,
	}
	if shared.ValidWhatsAppPhone(f.WhatsApp) {
		if out.WhatsAppURL, err = s.d.WhatsApp.Link(f.WhatsApp, ""); err != nil {
			return PrivacyView{}, fmt.Errorf("the store's WhatsApp link: %w", err)
		}
		out.WhatsApp = f.WhatsApp
	}
	return out, nil
}
