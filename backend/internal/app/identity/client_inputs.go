package identity

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// EmailCodeInput asks for a sign-in code ("Receber código", POST
// /auth/client/email-code).
type EmailCodeInput struct {
	Email string
}

// VerifyCodeInput signs in with the emailed code ("Entrar", POST
// /auth/client/email-code/verify).
type VerifyCodeInput struct {
	Email string
	Code  string
	// GoogleLink is the opaque token of a google_needs_email_code answer,
	// or "" for none. With it, the right code also links that Google
	// account (ADR 0033).
	GoogleLink string
	// ClientIP is the pseudonym of the caller's IP address
	// (ratelimit.Pseudonyms.IP), never the address: the wrong-code budget
	// is counted per email and IP (ADR 0033). It is required.
	ClientIP string
}

// GoogleInput signs in with a Google ID token ("Continuar com o Google",
// POST /auth/client/google).
type GoogleInput struct {
	IDToken string
	// Nonce is the one GoogleNonce issued for this sign-in.
	Nonce string
}

// ClientProfileView is a client account as its owner sees it (the
// ClientProfile schema). It holds nothing any store knows about the client.
type ClientProfileView struct {
	ID   shared.ClientAccountID
	Name string // "" for none
	// Emails are the account's sign-in emails, sorted; empty, never nil,
	// for none.
	Emails []string
	// Google reports whether a Google account signs in to it.
	Google  bool
	Version int
}

// ClientSession is a new client session: the access token (aud client, no
// store), the refresh token for the client cookie, and the account. The
// handler sends the refresh token only as the cookie (ADR 0033); it is never
// logged, and Refresh prints redacted.
type ClientSession struct {
	AccessToken      string
	AccessExpiresAt  time.Time
	Refresh          shared.Secret
	RefreshExpiresAt time.Time
	Account          ClientProfileView
}

// String hides both tokens, so a log line of the session never carries a
// working one (backend/CLAUDE.md, Logging).
func (s ClientSession) String() string {
	return fmt.Sprintf("ClientSession{Account:%v AccessToken:%s Refresh:%s}", s.Account.ID, shared.Redacted, shared.Redacted)
}

// GoString hides the tokens from %#v too.
func (s ClientSession) GoString() string { return s.String() }

// MarshalJSON hides the tokens from encoding/json and slog's JSON handler,
// which would otherwise print the access token and the refresh secret's
// bytes. The handler builds its response from the fields, never from this.
func (s ClientSession) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		Account      shared.ClientAccountID `json:"account"`
		AccessToken  string                 `json:"accessToken"`
		RefreshToken string                 `json:"refreshToken"`
	}{s.Account.ID, shared.Redacted, shared.Redacted})
}

// GoogleNeedsEmailCodeError answers a Google sign-in whose email Google does
// not vouch for (identity.GoogleClaims.EmailTrusted), whether or not it has
// an account: a code was sent to Email, and VerifyEmailCode with that code,
// Email and Link signs in, creating the account if needed, and links the
// Google account (ADR 0033). Link is single use and lasts
// identity.LoginCodeLifetime. It matches shared.ErrConflict: 409
// google_needs_email_code, with email and googleLink.
type GoogleNeedsEmailCodeError struct {
	Email identity.Email
	Link  shared.Secret
}

// Error implements error; it never carries Link.
func (e GoogleNeedsEmailCodeError) Error() string {
	return "identity: this Google email needs an emailed code before it links"
}

// Unwrap makes the error match shared.ErrConflict.
func (GoogleNeedsEmailCodeError) Unwrap() error { return shared.ErrConflict }
