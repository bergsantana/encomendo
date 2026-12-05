package campaigns

import (
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// ConsentSource is where a person said yes to news from the store.
type ConsentSource string

// The sources of an aceite de novidades (ADR 0043).
const (
	// ConsentFinalizar is the box "Quero receber novidades da loja pelo
	// WhatsApp" at the store page's Finalizar; the consent names the order.
	ConsentFinalizar ConsentSource = "finalizar"
	// ConsentStaff is a member who marked it because the person asked.
	ConsentStaff ConsentSource = "staff"
	// ConsentLeadForm is the opt-in question of a Meta form; the consent
	// names the Interessado.
	ConsentLeadForm ConsentSource = "lead_form"
)

// Valid reports whether s is a known source.
func (s ConsentSource) Valid() bool {
	return s == ConsentFinalizar || s == ConsentStaff || s == ConsentLeadForm
}

// CloseSource is how an aceite ended.
type CloseSource string

// The ends of an aceite (ADR 0043, phase 5).
const (
	// CloseReplyStop is the person's "Parar" reply to a message.
	CloseReplyStop CloseSource = "reply_stop"
	// CloseStaff is a member who stopped it because the person asked.
	CloseStaff CloseSource = "staff"
	// CloseWhatsAppStop is Meta refusing a message because the person
	// turned off the store's offers in WhatsApp itself.
	CloseWhatsAppStop CloseSource = "whatsapp_stop"
	// CloseErased is the erasure of an Interessado's data ("Apagar dados",
	// or 12 months without an order): the contact is gone.
	CloseErased CloseSource = "erased"
)

// Valid reports whether s is a known end.
func (s CloseSource) Valid() bool {
	switch s {
	case CloseReplyStop, CloseStaff, CloseWhatsAppStop, CloseErased:
		return true
	}
	return false
}

// ConsentSpec is a new aceite. GivenBy is set for ConsentStaff only, Order
// for ConsentFinalizar only and Lead for ConsentLeadForm only.
type ConsentSpec struct {
	TenantID shared.TenantID
	ID       shared.ID
	Phone    string
	Source   ConsentSource
	GivenAt  time.Time
	GivenBy  shared.UserID
	Order    shared.OrderID
	Lead     shared.ID
}

// Consent is one aceite de novidades: a person's yes to campaigns from one
// store, kept per WhatsApp number, from the yes to its end. It is
// append-only: Close sets the end once and nothing else ever changes, and a
// new yes after a stop is a new Consent (ADR 0043).
type Consent struct {
	tenantID shared.TenantID
	id       shared.ID
	phone    string
	source   ConsentSource
	givenAt  time.Time
	givenBy  shared.UserID
	order    shared.OrderID
	lead     shared.ID

	closedAt    time.Time
	closeSource CloseSource
	closedBy    shared.UserID
}

// NewConsent opens an aceite. It returns ErrInvalidPhone for a number that is
// not 55 + DDD + number, ErrInvalidSource for an unknown source, and a
// ValidationError for a missing store, id or time, or a giver, order or lead
// that does not match the source.
func NewConsent(spec ConsentSpec) (*Consent, error) {
	switch {
	case spec.TenantID.IsZero() || spec.ID.IsZero() || spec.GivenAt.IsZero():
		return nil, fieldError("consent", "O aceite não tem loja, identificador ou data.")
	case !validPhone(spec.Phone):
		return nil, ErrInvalidPhone
	case !spec.Source.Valid():
		return nil, ErrInvalidSource
	case (spec.Source == ConsentStaff) != !spec.GivenBy.IsZero(),
		(spec.Source == ConsentFinalizar) != !spec.Order.IsZero(),
		(spec.Source == ConsentLeadForm) != !spec.Lead.IsZero():
		return nil, fieldError("source", "O aceite não diz quem o deu.")
	}
	return &Consent{
		tenantID: spec.TenantID, id: spec.ID, phone: spec.Phone, source: spec.Source, givenAt: spec.GivenAt,
		givenBy: spec.GivenBy, order: spec.Order, lead: spec.Lead,
	}, nil
}

// Close ends the aceite at at, by source; by is the member for CloseStaff
// (required) and for an erasure staff asked for (optional), and zero
// otherwise. A closed aceite stays closed: a second Close is
// ErrConsentClosed and changes nothing. It returns ErrInvalidSource for an
// unknown end and a ValidationError for an end before the yes, or a member
// where the end has none.
func (c *Consent) Close(source CloseSource, by shared.UserID, at time.Time) error {
	switch {
	case !c.closedAt.IsZero():
		return ErrConsentClosed
	case !source.Valid():
		return ErrInvalidSource
	case at.Before(c.givenAt):
		return fieldError("closedAt", "O fim do aceite não pode ser antes do aceite.")
	case source == CloseStaff && by.IsZero(),
		(source == CloseReplyStop || source == CloseWhatsAppStop) && !by.IsZero():
		return fieldError("closedBy", "O fim do aceite não diz quem o pediu.")
	}
	c.closedAt, c.closeSource, c.closedBy = at, source, by
	return nil
}

// IsOpen reports whether campaigns may reach the number now.
func (c *Consent) IsOpen() bool { return c.closedAt.IsZero() }

// OpenAt reports whether the aceite was open at t: given at or before t,
// and not closed at or before t.
func (c *Consent) OpenAt(t time.Time) bool {
	return !t.Before(c.givenAt) && (c.closedAt.IsZero() || t.Before(c.closedAt))
}

// TenantID returns the store.
func (c *Consent) TenantID() shared.TenantID { return c.tenantID }

// ID returns the aceite's id.
func (c *Consent) ID() shared.ID { return c.id }

// Phone returns the WhatsApp number, 55 + DDD + number.
func (c *Consent) Phone() string { return c.phone }

// Source returns where the yes was given.
func (c *Consent) Source() ConsentSource { return c.source }

// GivenAt returns when.
func (c *Consent) GivenAt() time.Time { return c.givenAt }

// GivenBy returns the member, for ConsentStaff.
func (c *Consent) GivenBy() shared.UserID { return c.givenBy }

// Order returns the store page order, for ConsentFinalizar.
func (c *Consent) Order() shared.OrderID { return c.order }

// Lead returns the Interessado, for ConsentLeadForm.
func (c *Consent) Lead() shared.ID { return c.lead }

// ClosedAt returns when it ended; zero while open.
func (c *Consent) ClosedAt() time.Time { return c.closedAt }

// CloseSource returns how it ended; "" while open.
func (c *Consent) CloseSource() CloseSource { return c.closeSource }

// ClosedBy returns the member who ended it, when one did.
func (c *Consent) ClosedBy() shared.UserID { return c.closedBy }

// ConsentRecord is the stored form of a Consent.
type ConsentRecord struct {
	ConsentSpec
	ClosedAt    time.Time
	CloseSource CloseSource
	ClosedBy    shared.UserID
}

// Record returns the stored form.
func (c *Consent) Record() ConsentRecord {
	return ConsentRecord{
		ConsentSpec: ConsentSpec{
			TenantID: c.tenantID, ID: c.id, Phone: c.phone, Source: c.source, GivenAt: c.givenAt,
			GivenBy: c.givenBy, Order: c.order, Lead: c.lead,
		},
		ClosedAt: c.closedAt, CloseSource: c.closeSource, ClosedBy: c.closedBy,
	}
}

// RestoreConsent rebuilds a stored aceite. A record NewConsent would refuse,
// or one whose end is half set, is ErrInvalidRecord.
func RestoreConsent(r ConsentRecord) (*Consent, error) {
	c, err := NewConsent(r.ConsentSpec)
	if err != nil {
		return nil, ErrInvalidRecord
	}
	if r.ClosedAt.IsZero() != (r.CloseSource == "") || (r.ClosedAt.IsZero() && !r.ClosedBy.IsZero()) {
		return nil, ErrInvalidRecord
	}
	c.closedAt, c.closeSource, c.closedBy = r.ClosedAt, r.CloseSource, r.ClosedBy
	if !r.ClosedAt.IsZero() && (!r.CloseSource.Valid() || r.ClosedAt.Before(r.GivenAt)) {
		return nil, ErrInvalidRecord
	}
	return c, nil
}

func validPhone(p string) bool { return shared.ValidWhatsAppPhone(p) }
