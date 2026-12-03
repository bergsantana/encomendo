package shipping

import (
	"log/slog"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Secret is a text that must never be printed or logged: a Melhor Envio
// access or refresh token. Every format verb, slog and encoders show
// "[redacted]"; Reveal returns the text for the one call that needs it.
// domain/shared.Secret is a fixed 32-byte token, so it cannot hold these.
type Secret struct{ text string }

// NewSecret wraps text as a Secret.
func NewSecret(text string) Secret { return Secret{text: text} }

// Reveal returns the secret text. Call it only where it is sent to Melhor
// Envio or sealed by a Vault.
func (s Secret) Reveal() string { return s.text }

// IsZero reports whether the secret is empty.
func (s Secret) IsZero() bool { return s.text == "" }

// String hides the secret from %s and %v.
func (Secret) String() string { return shared.Redacted }

// GoString hides the secret from %#v.
func (Secret) GoString() string { return "shipping.Secret(" + shared.Redacted + ")" }

// LogValue hides the secret from slog.
func (Secret) LogValue() slog.Value { return slog.StringValue(shared.Redacted) }

// MarshalText hides the secret from encoding/json and every text encoder, so
// a secret that slips into a logged struct never reaches the output.
func (Secret) MarshalText() ([]byte, error) { return []byte(shared.Redacted), nil }

// TokenSlot names which token of a connection a ciphertext holds. It is part
// of the Vault's bind, so a ciphertext copied into the other slot, or to
// another store, never opens.
type TokenSlot string

// The two token slots.
const (
	SlotAccess  TokenSlot = "melhor-envio-access"
	SlotRefresh TokenSlot = "melhor-envio-refresh"
)

// TokenBind returns the bind a Vault seals and opens a store's token with:
// the tenant id bytes, then the slot name.
func TokenBind(tenant shared.TenantID, slot TokenSlot) []byte {
	return append(append([]byte{}, tenant[:]...), slot...)
}
