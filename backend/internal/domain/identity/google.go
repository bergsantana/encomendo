package identity

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Errors of Google sign-in a person can cause (ADR 0033).
var (
	// ErrGoogleTokenInvalid means the ID token is not valid for this app:
	// signature, issuer, audience, time or nonce. It matches
	// shared.ErrInvalid: 400 google_invalid.
	ErrGoogleTokenInvalid = fmt.Errorf("identity: Google ID token refused: %w", shared.ErrInvalid)
	// ErrGoogleEmailUnverified means Google has not verified the token's
	// email. It matches shared.ErrInvalid: 400 google_email_unverified.
	ErrGoogleEmailUnverified = fmt.Errorf("identity: Google email not verified: %w", shared.ErrInvalid)
)

// GoogleClaims is what a checked Google ID token says about its person. The
// adapter that checks the token builds it; the app never parses a token.
type GoogleClaims struct {
	Sub           string
	Email         Email
	EmailVerified bool
	// HostedDomain is the token's hd claim: a Google Workspace domain that
	// Google vouches for, or "" for none.
	HostedDomain string
}

// EmailTrusted reports whether Google vouches for the email enough to link
// it to an existing email-code account without a code: a verified Gmail
// address, or a verified address of a Workspace domain the token names. Any
// other address can be a Google account made on someone else's email, so it
// needs one emailed code first (security review of ADR 0033).
func (c GoogleClaims) EmailTrusted() bool {
	if !c.EmailVerified || c.Email.IsZero() {
		return false
	}
	domain := c.Email.Key()[strings.LastIndexByte(c.Email.Key(), '@')+1:]
	if domain == "gmail.com" {
		return true
	}
	// ASCII-only folding, like the email itself: trust never rests on
	// Unicode case folding of what Google sent (ADR 0034).
	return c.HostedDomain != "" && asciiLower(c.HostedDomain) == domain
}

// asciiLower lower-cases s when it is all ASCII, and returns "" otherwise,
// which never equals an email's domain.
func asciiLower(s string) string {
	for i := 0; i < len(s); i++ {
		if s[i] >= utf8.RuneSelf {
			return ""
		}
	}
	return strings.ToLower(s)
}
