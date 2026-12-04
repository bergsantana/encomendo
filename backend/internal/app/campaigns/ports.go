package campaigns

import (
	"context"
	"log/slog"

	"github.com/bergsantana/encomendo/backend/internal/domain/campaigns"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Secret is a text that must never be printed or logged: the store's
// WhatsApp business token. It has the same shape as ads.Secret; see the note
// on leads.Secret.
type Secret struct{ text string }

// NewSecret wraps text as a Secret.
func NewSecret(text string) Secret { return Secret{text: text} }

// Reveal returns the secret text. Call it only where it is sent to Meta.
func (s Secret) Reveal() string { return s.text }

// String hides the secret from %s and %v.
func (Secret) String() string { return shared.Redacted }

// GoString hides the secret from %#v.
func (Secret) GoString() string { return "campaigns.Secret(" + shared.Redacted + ")" }

// LogValue hides the secret from slog.
func (Secret) LogValue() slog.Value { return slog.StringValue(shared.Redacted) }

// MarshalText hides the secret from encoding/json and every text encoder.
func (Secret) MarshalText() ([]byte, error) { return []byte(shared.Redacted), nil }

// TemplateInput is a MARKETING template to create at Meta
// (POST /{waba_id}/message_templates), in pt_BR.
type TemplateInput struct {
	Name string
	Body string
	// ButtonLabel and ButtonURL describe an optional URL button to the store
	// page; both empty for none.
	ButtonLabel string
	ButtonURL   string
}

// TemplateRef is what Meta answers for a created template.
type TemplateRef struct {
	MetaID string
	Status campaigns.TemplateStatus
}

// MarketingMessage is one send of an approved template to one person.
type MarketingMessage struct {
	// To is the person's phone as digits with the country code.
	To           string
	TemplateName string
	// FirstName fills {{1}}; empty when the template does not use it.
	FirstName string
	// ButtonURL is the store page address of the template's button, if any.
	ButtonURL string
	// Key makes a retried send a no-op at our side: the worker derives it
	// from the campaign and the recipient.
	Key string
}

// WhatsApp is Meta's WhatsApp Business Platform for campaigns. Errors match
// the ones app/ads documents: unavailable, busy, unauthorized or refused.
type WhatsApp interface {
	// CreateTemplate submits a template for Meta's review and returns its
	// id and first status (normally pending).
	CreateTemplate(ctx context.Context, access Secret, wabaID string, in TemplateInput) (TemplateRef, error)
	// SendMarketing sends one marketing message through the Marketing
	// Messages API and returns Meta's message id, which the status webhook
	// uses to report delivered, read or failed.
	SendMarketing(ctx context.Context, access Secret, phoneNumberID string, in MarketingMessage) (string, error)
}
