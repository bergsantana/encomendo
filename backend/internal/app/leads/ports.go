package leads

import (
	"context"
	"log/slog"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Secret is a text that must never be printed or logged: the store's Meta
// access token. It is the same shape as ads.Secret; contexts do not import
// each other's app packages (backend/CLAUDE.md), and phase 1 may move both to
// app/shared.
type Secret struct{ text string }

// NewSecret wraps text as a Secret.
func NewSecret(text string) Secret { return Secret{text: text} }

// Reveal returns the secret text. Call it only where it is sent to Meta.
func (s Secret) Reveal() string { return s.text }

// String hides the secret from %s and %v.
func (Secret) String() string { return shared.Redacted }

// GoString hides the secret from %#v.
func (Secret) GoString() string { return "leads.Secret(" + shared.Redacted + ")" }

// LogValue hides the secret from slog.
func (Secret) LogValue() slog.Value { return slog.StringValue(shared.Redacted) }

// MarshalText hides the secret from encoding/json and every text encoder.
func (Secret) MarshalText() ([]byte, error) { return []byte(shared.Redacted), nil }

// Change is the leadgen change of Meta's webhook: only ids, no personal data.
type Change struct {
	LeadgenID string
	PageID    string
	FormID    string
	MetaAdID  string
	CreatedAt time.Time
}

// Field is one answer of a lead form as Meta returns it (field_data): Name is
// the question's key and Values the answers, usually one.
type Field struct {
	Name   string
	Values []string
}

// FormLead is a lead as Meta holds it.
type FormLead struct {
	LeadgenID string
	FormID    string
	MetaAdID  string
	CreatedAt time.Time
	Fields    []Field
}

// Meta reads a lead back from Meta's Graph API (GET /{leadgen_id}). Errors
// match the ones app/ads documents: unavailable, busy, unauthorized or
// refused; a lead Meta no longer holds is shared.ErrNotFound.
type Meta interface {
	// FetchLead returns the lead with its answers.
	FetchLead(ctx context.Context, access Secret, leadgenID string) (FormLead, error)
}
