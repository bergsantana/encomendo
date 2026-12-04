package campaigns

import (
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// ConsentSource is where a person said yes to news from the store.
type ConsentSource string

// The places a consent comes from. The strings are stored.
const (
	// ConsentFinalizar is the unchecked box at the store page's Finalizar.
	ConsentFinalizar ConsentSource = "finalizar"
	// ConsentStaff is staff marking it on the client's screen because the client asked.
	ConsentStaff ConsentSource = "staff"
	// ConsentLeadForm is the opt-in question of the Meta lead form.
	ConsentLeadForm ConsentSource = "lead_form"
)

// Valid reports whether s is one of the three sources.
func (s ConsentSource) Valid() bool {
	return s == ConsentFinalizar || s == ConsentStaff || s == ConsentLeadForm
}

// CloseSource is how a consent ended.
type CloseSource string

// The ways a consent ends. The strings are stored.
const (
	// CloseReplyStop is the person replying "Parar" on WhatsApp.
	CloseReplyStop CloseSource = "reply_stop"
	// CloseStaff is staff closing it on the client's screen.
	CloseStaff CloseSource = "staff"
)

// Valid reports whether s is one of the two close sources.
func (s CloseSource) Valid() bool { return s == CloseReplyStop || s == CloseStaff }

// Consent is one person's "yes" to WhatsApp news from one store. It is
// append-only in spirit: the fields given never change, and Close writes the
// end once.
type Consent struct {
	tenantID    shared.TenantID
	phone       string
	source      ConsentSource
	givenAt     time.Time
	closedAt    time.Time
	closeSource CloseSource
}

// NewConsent returns an open consent given at givenAt. phone must be digits
// with the country code, as shared.ValidWhatsAppPhone accepts. It returns
// ErrInvalidPhone, ErrInvalidSource, or an error that matches
// shared.ErrInvalid when the tenant or the time is missing.
func NewConsent(tenantID shared.TenantID, phone string, source ConsentSource, givenAt time.Time) (*Consent, error) {
	switch {
	case tenantID.IsZero() || givenAt.IsZero():
		return nil, fieldError("consent", "O aceite não tem loja ou data.")
	case !shared.ValidWhatsAppPhone(phone):
		return nil, ErrInvalidPhone
	case !source.Valid():
		return nil, ErrInvalidSource
	}
	return &Consent{tenantID: tenantID, phone: phone, source: source, givenAt: givenAt}, nil
}

// Close ends the consent at at, because of source. A closed consent stays
// closed: a second Close returns ErrConsentClosed and changes nothing, and a
// new "yes" is a new Consent. It returns ErrInvalidSource for an unknown
// source and a ValidationError on "closedAt" when at is before the consent
// was given.
func (c *Consent) Close(source CloseSource, at time.Time) error {
	switch {
	case !c.closedAt.IsZero():
		return ErrConsentClosed
	case !source.Valid():
		return ErrInvalidSource
	case at.Before(c.givenAt):
		return fieldError("closedAt", "O fim do aceite não pode ser antes do aceite.")
	}
	c.closedAt, c.closeSource = at, source
	return nil
}

// IsOpen reports whether the consent has not ended.
func (c *Consent) IsOpen() bool { return c.closedAt.IsZero() }

// OpenAt reports whether the person had said yes at t and not yet said stop:
// from the moment it was given up to, but not including, the moment it was
// closed.
func (c *Consent) OpenAt(t time.Time) bool {
	return !t.Before(c.givenAt) && (c.closedAt.IsZero() || t.Before(c.closedAt))
}

// TenantID returns the store.
func (c *Consent) TenantID() shared.TenantID { return c.tenantID }

// Phone returns the number as digits with the country code.
func (c *Consent) Phone() string { return c.phone }

// Source returns where the consent was given.
func (c *Consent) Source() ConsentSource { return c.source }

// GivenAt returns when the person said yes.
func (c *Consent) GivenAt() time.Time { return c.givenAt }

// ClosedAt returns when it ended, or the zero time while it is open.
func (c *Consent) ClosedAt() time.Time { return c.closedAt }

// CloseSource returns how it ended, or "" while it is open.
func (c *Consent) CloseSource() CloseSource { return c.closeSource }
