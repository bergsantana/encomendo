package auth

import (
	"context"
	"crypto/rsa"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"

	appidentity "github.com/bergsantana/encomendo/backend/internal/app/identity"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// The two spellings of Google's issuer (ADR 0033; Google's "Verify the ID
// token" guide).
const (
	googleIssuer      = "https://accounts.google.com"
	googleIssuerShort = "accounts.google.com"
)

// GoogleLeeway is how far a Google ID token's exp and iat may be off this
// server's clock, as both clocks drift.
const GoogleLeeway = 30 * time.Second

// maxGoogleTokenLength is the longest ID token Verify reads. Google's are
// about 1.2 KB; the cap keeps a forged one from costing a large decode.
const maxGoogleTokenLength = 8192

// ErrUnknownKID is what a JWKSSource returns for a kid that is not in
// Google's set even after the refetch it allows. Verify turns it into
// identity.ErrGoogleTokenInvalid: a token signed by no key of Google's.
var ErrUnknownKID = errors.New("auth: no Google key with this kid")

// JWKSSource gives the RSA public keys Google signs ID tokens with
// (HTTPJWKS; a fake set in tests and development, ADR 0023).
type JWKSSource interface {
	// Key returns the key named kid. It returns ErrUnknownKID when the set
	// has none, and any other error only when the set could not be read.
	Key(ctx context.Context, kid string) (*rsa.PublicKey, error)
}

// GoogleVerifier checks Google ID tokens for "Continuar com o Google" (ADR
// 0033). It implements appidentity.GoogleVerifier, and is safe for
// concurrent use.
type GoogleVerifier struct {
	clientID string
	jwks     JWKSSource
	parser   *jwt.Parser
}

var _ appidentity.GoogleVerifier = (*GoogleVerifier)(nil)

// GoogleOff is the GoogleVerifier of a local stack without GOOGLE_CLIENT_ID:
// it refuses every token with identity.ErrGoogleTokenInvalid. The router
// does not serve the Google routes there at all, so nothing should reach
// it; it exists so client sign-in by email code still wires, and so a
// wiring mistake refuses instead of signing anyone in.
type GoogleOff struct{}

var _ appidentity.GoogleVerifier = GoogleOff{}

// Verify refuses idToken: Google sign-in is off.
func (GoogleOff) Verify(context.Context, string, string) (identity.GoogleClaims, error) {
	return identity.GoogleClaims{}, fmt.Errorf("auth: Google sign-in is off on this server: %w", identity.ErrGoogleTokenInvalid)
}

// NewGoogleVerifier returns the verifier of ID tokens issued to clientID,
// this app's OAuth client id (GOOGLE_CLIENT_ID), with keys from jwks and
// the time from clock. It returns an error for a blank client id, a nil
// source or a nil clock.
func NewGoogleVerifier(clientID string, jwks JWKSSource, clock appshared.Clock) (*GoogleVerifier, error) {
	if strings.TrimSpace(clientID) == "" || jwks == nil || clock == nil {
		return nil, errors.New("auth: the Google verifier needs a client id, a key source and a clock")
	}
	return &GoogleVerifier{
		clientID: clientID, jwks: jwks,
		parser: jwt.NewParser(
			// Only RS256: alg none, HS256 keyed with the public key and every
			// other algorithm are refused before any key is looked up.
			jwt.WithValidMethods([]string{jwt.SigningMethodRS256.Alg()}),
			jwt.WithAudience(clientID),
			jwt.WithExpirationRequired(),
			jwt.WithIssuedAt(),
			jwt.WithLeeway(GoogleLeeway),
			jwt.WithTimeFunc(clock.Now),
		),
	}, nil
}

// Verify checks idToken and returns what it says about its person. It
// returns identity.ErrGoogleTokenInvalid, with a reason that never quotes
// the token, for a token that is too long or malformed; not RS256; without
// a kid or with one Google's set lacks; badly signed; whose iss is neither
// Google form; whose aud is not exactly this client id; whose azp, when
// present, is another client; that is expired, issued in the future (each
// with GoogleLeeway) or without exp or iat; whose nonce is not nonce; or
// without a sub or a well-formed email. A valid token whose email Google
// has not verified is identity.ErrGoogleEmailUnverified. When Google's keys
// can't be read, it returns an error matching shared.ErrUnavailable, never a
// refusal.
func (g *GoogleVerifier) Verify(ctx context.Context, idToken, nonce string) (identity.GoogleClaims, error) {
	if len(idToken) > maxGoogleTokenLength || !tokenText(idToken) {
		return identity.GoogleClaims{}, googleRefusal(errors.New("not a JWT"))
	}
	var keyErr error
	var body googleClaims
	_, err := g.parser.ParseWithClaims(idToken, &body, func(t *jwt.Token) (any, error) {
		key, err := g.key(ctx, t)
		keyErr = err
		return key, err
	})
	if keyErr != nil && !errors.Is(keyErr, ErrUnknownKID) && !errors.Is(keyErr, errBadHeader) {
		return identity.GoogleClaims{}, fmt.Errorf("read Google's keys: %w: %w", shared.ErrUnavailable, keyErr)
	}
	if err != nil {
		return identity.GoogleClaims{}, googleRefusal(err)
	}
	return g.claims(body, nonce)
}

// errBadHeader marks a header refused before any key is read.
var errBadHeader = errors.New("bad header")

func (g *GoogleVerifier) key(ctx context.Context, t *jwt.Token) (*rsa.PublicKey, error) {
	// RFC 7515 4.1.11: a crit extension this verifier does not know must be
	// refused, and it knows none.
	if _, ok := t.Header["crit"]; ok {
		return nil, fmt.Errorf("%w: crit", errBadHeader)
	}
	kid, ok := t.Header["kid"].(string)
	if !ok || kid == "" {
		return nil, fmt.Errorf("%w: no kid", errBadHeader)
	}
	return g.jwks.Key(ctx, kid)
}

// claims checks what the parser does not: issuer, a single audience, azp,
// nonce, sub and email, then email_verified last, so an unverified email
// is told apart only on an otherwise valid token.
func (g *GoogleVerifier) claims(c googleClaims, nonce string) (identity.GoogleClaims, error) {
	// The parser checks iat only when it is there; Google always sends it,
	// so a token without one is not Google's.
	if c.IssuedAt == nil {
		return identity.GoogleClaims{}, googleRefusal(errors.New("no iat"))
	}
	if c.Issuer != googleIssuer && c.Issuer != googleIssuerShort {
		return identity.GoogleClaims{}, googleRefusal(errors.New("issuer is not Google"))
	}
	// One audience only: a token issued to several clients is another
	// app's as much as ours.
	if len(c.Audience) != 1 || c.Audience[0] != g.clientID {
		return identity.GoogleClaims{}, googleRefusal(errors.New("audience is not this client alone"))
	}
	if c.AuthorizedParty != "" && c.AuthorizedParty != g.clientID {
		return identity.GoogleClaims{}, googleRefusal(errors.New("azp is another client"))
	}
	if nonce == "" || subtle.ConstantTimeCompare([]byte(c.Nonce), []byte(nonce)) != 1 {
		return identity.GoogleClaims{}, googleRefusal(errors.New("nonce is not this sign-in's"))
	}
	email, err := identity.ParseEmail(c.Email)
	if err != nil || c.Subject == "" {
		return identity.GoogleClaims{}, googleRefusal(errors.New("no sub or no usable email"))
	}
	if !c.EmailVerified {
		return identity.GoogleClaims{}, identity.ErrGoogleEmailUnverified
	}
	return identity.GoogleClaims{Sub: c.Subject, Email: email, EmailVerified: true, HostedDomain: c.HostedDomain}, nil
}

// googleRefusal is identity.ErrGoogleTokenInvalid with err's text, capped,
// as refusal does for access tokens.
func googleRefusal(err error) error {
	reason := err.Error()
	if len(reason) > maxReason {
		reason = strings.ToValidUTF8(reason[:maxReason], "") + "…"
	}
	return fmt.Errorf("%w: %s", identity.ErrGoogleTokenInvalid, reason)
}

// googleClaims is the body of a Google ID token, the fields this app reads.
type googleClaims struct {
	Issuer          string           `json:"iss"`
	Subject         string           `json:"sub"`
	Audience        jwt.ClaimStrings `json:"aud"`
	AuthorizedParty string           `json:"azp"`
	IssuedAt        *jwt.NumericDate `json:"iat"`
	ExpiresAt       *jwt.NumericDate `json:"exp"`
	NotBefore       *jwt.NumericDate `json:"nbf,omitempty"`
	Nonce           string           `json:"nonce"`
	Email           string           `json:"email"`
	EmailVerified   googleBool       `json:"email_verified"`
	HostedDomain    string           `json:"hd"`
}

// GetExpirationTime implements jwt.Claims.
func (c *googleClaims) GetExpirationTime() (*jwt.NumericDate, error) { return c.ExpiresAt, nil }

// GetIssuedAt implements jwt.Claims.
func (c *googleClaims) GetIssuedAt() (*jwt.NumericDate, error) { return c.IssuedAt, nil }

// GetNotBefore implements jwt.Claims.
func (c *googleClaims) GetNotBefore() (*jwt.NumericDate, error) { return c.NotBefore, nil }

// GetIssuer implements jwt.Claims.
func (c *googleClaims) GetIssuer() (string, error) { return c.Issuer, nil }

// GetSubject implements jwt.Claims.
func (c *googleClaims) GetSubject() (string, error) { return c.Subject, nil }

// GetAudience implements jwt.Claims.
func (c *googleClaims) GetAudience() (jwt.ClaimStrings, error) { return c.Audience, nil }

// googleBool reads email_verified, which Google has sent both as a JSON
// boolean and as the string "true". Anything else is false.
type googleBool bool

// UnmarshalJSON implements json.Unmarshaler.
func (b *googleBool) UnmarshalJSON(data []byte) error {
	var v any
	if err := json.Unmarshal(data, &v); err != nil {
		return err
	}
	switch x := v.(type) {
	case bool:
		*b = googleBool(x)
	case string:
		*b = googleBool(x == "true")
	default:
		*b = false
	}
	return nil
}
