package ads

import (
	"strings"
	"unicode/utf8"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Limits of the kind's own texts (ADR 0043, phase 2). They are Encomendo's,
// under Meta's; Meta's real limits are checked in phase 6.
const (
	maxHeadlineLength = 40
	maxWelcomeLength  = 300
	maxRegionLength   = 80
)

// PhotoSource is where an ad's photo comes from.
type PhotoSource string

// The two sources of a photo (docs/api/openapi.yaml, AdPhotoInput).
const (
	// PhotoCatalog is one of the target item's or kit's own photos.
	PhotoCatalog PhotoSource = "catalog"
	// PhotoStoreCover is the store page's cover photo, the only choice for
	// "Monte o seu" and the page.
	PhotoStoreCover PhotoSource = "store_cover"
)

// Photo is the photo an ad shows: a catalog photo by its id, or the store
// page's cover, which has none. Whether a catalog photo is the target's own
// is the use case's check, through the catalog.
type Photo struct {
	Source PhotoSource
	ID     shared.PhotoID
}

// check returns a ValidationError on "photo" unless the source is known, a
// catalog photo has an id and belongs to an item or kit target, and a cover
// has no id.
func (p Photo) check(t Target) error {
	switch p.Source {
	case PhotoCatalog:
		if !p.ID.IsZero() && (t.Kind == TargetItem || t.Kind == TargetKit) {
			return nil
		}
	case PhotoStoreCover:
		if p.ID.IsZero() {
			return nil
		}
	}
	return fieldError("photo", "Escolha uma foto.")
}

// LeadForm is what the Meta form of a lead form ad asks besides name and
// phone (ADR 0043): the email, and the opt-in question "Quero receber
// novidades da loja pelo WhatsApp", never pre-checked.
type LeadForm struct {
	AsksEmail bool
	AsksOptIn bool
}

// Issue is why Meta is not delivering an approved ad, read by the worker
// from the ad account.
type Issue string

// The issues. The zero value is none.
const (
	IssueNone Issue = ""
	// IssueBilling: the ad account's payment method failed.
	IssueBilling Issue = "billing"
	// IssueAccountDisabled: Meta disabled the ad account.
	IssueAccountDisabled Issue = "account_disabled"
)

// Valid reports whether i is none or one of the two issues.
func (i Issue) Valid() bool { return i == IssueNone || i == IssueBilling || i == IssueAccountDisabled }

// Creative is the kind's own part of an ad: the headline of a traffic ad,
// the welcome message of a WhatsApp ad, the form of a lead form ad.
type Creative struct {
	Headline       string
	WelcomeMessage string
	// LeadForm is set for a lead form ad only.
	LeadForm *LeadForm
}

// check returns the creative trimmed, or a ValidationError naming every
// field that breaks a rule of kind k (docs/api/openapi.yaml, createAd).
func (c Creative) check(k Kind) (Creative, error) {
	out := Creative{Headline: strings.TrimSpace(c.Headline), WelcomeMessage: strings.TrimSpace(c.WelcomeMessage)}
	var errs []error
	switch {
	case out.Headline == "":
	case k != KindTraffic:
		errs = append(errs, fieldError("headline", "O título é só para anúncios de visita."))
	case !cleanText(out.Headline, false) || utf8.RuneCountInString(out.Headline) > maxHeadlineLength:
		errs = append(errs, fieldError("headline", "Use um título de até 40 caracteres."))
	}
	switch {
	case k != KindWhatsApp && out.WelcomeMessage != "":
		errs = append(errs, fieldError("welcomeMessage", "A mensagem de boas-vindas é só para anúncios de WhatsApp."))
	case k != KindWhatsApp:
	case out.WelcomeMessage == "" || !cleanText(out.WelcomeMessage, true):
		errs = append(errs, fieldError("welcomeMessage", "Escreva a mensagem de boas-vindas."))
	case utf8.RuneCountInString(out.WelcomeMessage) > maxWelcomeLength:
		errs = append(errs, fieldError("welcomeMessage", "A mensagem de boas-vindas é longa demais."))
	}
	switch {
	case c.LeadForm != nil && k != KindLeadForm:
		errs = append(errs, fieldError("leadForm", "O formulário é só para anúncios de formulário."))
	case k == KindLeadForm:
		form := LeadForm{}
		if c.LeadForm != nil {
			form = *c.LeadForm
		}
		out.LeadForm = &form
	}
	if err := shared.MergeValidation(errs...); err != nil {
		return Creative{}, err
	}
	return out, nil
}

// cleanText reports whether s is valid UTF-8 with no control character, a
// line break allowed when lines is set.
func cleanText(s string, lines bool) bool {
	return utf8.ValidString(s) && !strings.ContainsFunc(s, func(r rune) bool {
		return isBadRune(r) || (!lines && r == '\n')
	})
}
