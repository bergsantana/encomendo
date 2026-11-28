package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"fmt"

	appidentity "github.com/bergsantana/encomendo/backend/internal/app/identity"
)

// loginCodeLabel separates the sign-in code key from the reset code key it
// is derived from, and from the rate-limit pseudonym key derived from the
// same one (ratelimit.DerivePseudonymKey uses its own label).
const loginCodeLabel = "encomendo client login code v1"

// DeriveLoginCodeKey returns the key client sign-in codes are stored under
// (appidentity.ClientDeps.LoginCodeKey): HMAC-SHA256(resetCodeKey, label),
// an HKDF-style expansion with no secret of its own (ADR 0033). It is 32
// bytes and never equal to resetCodeKey, so a reset code and a sign-in code
// for the same digits never share a hash. It returns an error for a reset
// code key shorter than appidentity.MinResetCodeKeyLength: a weak key would
// make the derived one weak too.
func DeriveLoginCodeKey(resetCodeKey []byte) ([]byte, error) {
	if len(resetCodeKey) < appidentity.MinResetCodeKeyLength {
		return nil, fmt.Errorf("auth: the reset code key has %d bytes, want at least %d", len(resetCodeKey), appidentity.MinResetCodeKeyLength)
	}
	m := hmac.New(sha256.New, resetCodeKey)
	m.Write([]byte(loginCodeLabel))
	return m.Sum(nil), nil
}
