package auth_test

import (
	"context"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/bergsantana/encomendo/backend/internal/adapter/auth"
	"github.com/bergsantana/encomendo/backend/internal/adapter/auth/googletest"
	sharedfake "github.com/bergsantana/encomendo/backend/internal/app/shared/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

const (
	googleClient = "1234-app.apps.googleusercontent.com"
	googleNonce  = "nonce-of-this-sign-in"
)

type googleEnv struct {
	fake     *googletest.FakeJWKS
	clock    *sharedfake.Clock
	verifier *auth.GoogleVerifier
}

func newGoogleOn(t *testing.T, url string) googleEnv {
	t.Helper()
	clock := sharedfake.NewClock(time.Now().UTC().Truncate(time.Second))
	jwks, err := auth.NewHTTPJWKS(url, &http.Client{Timeout: 2 * time.Second}, clock)
	if err != nil {
		t.Fatal(err)
	}
	v, err := auth.NewGoogleVerifier(googleClient, jwks, clock)
	if err != nil {
		t.Fatal(err)
	}
	return googleEnv{clock: clock, verifier: v}
}

func newGoogle(t *testing.T) googleEnv {
	t.Helper()
	fake := googletest.NewFakeJWKS(t)
	env := newGoogleOn(t, fake.URL)
	env.fake = fake
	return env
}

func (e googleEnv) claims() jwt.MapClaims {
	return googletest.Claims(googleClient, googleNonce, e.clock.Now())
}

func (e googleEnv) sign(t *testing.T, edit func(jwt.MapClaims)) string {
	t.Helper()
	c := e.claims()
	if edit != nil {
		edit(c)
	}
	return e.fake.Sign(t, e.fake.KID, c)
}

func (e googleEnv) verify(token string) (identity.GoogleClaims, error) {
	return e.verifier.Verify(context.Background(), token, googleNonce)
}

// refused checks that err is a refusal, never the unverified-email one,
// and that it does not quote the token.
func refused(t *testing.T, token string, err error) {
	t.Helper()
	if !errors.Is(err, identity.ErrGoogleTokenInvalid) || errors.Is(err, identity.ErrGoogleEmailUnverified) || errors.Is(err, shared.ErrUnavailable) {
		t.Fatalf("err = %v, want ErrGoogleTokenInvalid alone", err)
	}
	if parts := strings.Split(token, "."); len(parts) == 3 && parts[2] != "" && strings.Contains(err.Error(), parts[2]) {
		t.Errorf("the refusal quotes the token: %v", err)
	}
}

func TestGoogle_ValidTokenMapsItsClaims(t *testing.T) {
	t.Parallel()
	e := newGoogle(t)
	for name, edit := range map[string]func(jwt.MapClaims){
		"as Google sends it":            nil,
		"the short issuer":              func(c jwt.MapClaims) { c["iss"] = "accounts.google.com" },
		"no azp":                        func(c jwt.MapClaims) { delete(c, "azp") },
		"email_verified as a string":    func(c jwt.MapClaims) { c["email_verified"] = "true" },
		"a Workspace domain":            func(c jwt.MapClaims) { c["hd"] = "empresa.com.br"; c["email"] = "ana@empresa.com.br" },
		"exp just past, within leeway":  func(c jwt.MapClaims) { c["exp"] = e.clock.Now().Add(-20 * time.Second).Unix() },
		"iat just ahead, within leeway": func(c jwt.MapClaims) { c["iat"] = e.clock.Now().Add(20 * time.Second).Unix() },
	} {
		got, err := e.verify(e.sign(t, edit))
		if err != nil || got.Sub != "110169484474386276334" || !got.EmailVerified || got.Email.IsZero() {
			t.Errorf("%s: %+v, %v", name, got, err)
		}
	}
	got, _ := e.verify(e.sign(t, func(c jwt.MapClaims) { c["hd"] = "empresa.com.br"; c["email"] = "ana@empresa.com.br" }))
	if got.HostedDomain != "empresa.com.br" || got.Email.String() != "ana@empresa.com.br" {
		t.Errorf("hd and email = %q, %q", got.HostedDomain, got.Email)
	}
}

func TestGoogle_WrongAudience(t *testing.T) {
	t.Parallel()
	e := newGoogle(t)
	for name, edit := range map[string]func(jwt.MapClaims){
		"another client":         func(c jwt.MapClaims) { c["aud"] = "other.apps.googleusercontent.com"; delete(c, "azp") },
		"ours among others":      func(c jwt.MapClaims) { c["aud"] = []string{googleClient, "other.apps.googleusercontent.com"} },
		"no audience":            func(c jwt.MapClaims) { delete(c, "aud") },
		"ours with another case": func(c jwt.MapClaims) { c["aud"] = strings.ToUpper(googleClient) },
	} {
		token := e.sign(t, edit)
		_, err := e.verify(token)
		t.Run(name, func(t *testing.T) { refused(t, token, err) })
	}
}

func TestGoogle_WrongIssuer(t *testing.T) {
	t.Parallel()
	e := newGoogle(t)
	for _, iss := range []string{"https://evil.example", "http://accounts.google.com", "https://accounts.google.com/", ""} {
		token := e.sign(t, func(c jwt.MapClaims) { c["iss"] = iss })
		_, err := e.verify(token)
		t.Run(iss, func(t *testing.T) { refused(t, token, err) })
	}
}

func TestGoogle_Expired(t *testing.T) {
	t.Parallel()
	e := newGoogle(t)
	now := e.clock.Now()
	for name, edit := range map[string]func(jwt.MapClaims){
		"expired past the leeway":  func(c jwt.MapClaims) { c["exp"] = now.Add(-time.Minute).Unix() },
		"no exp":                   func(c jwt.MapClaims) { delete(c, "exp") },
		"no iat":                   func(c jwt.MapClaims) { delete(c, "iat") },
		"issued in the future":     func(c jwt.MapClaims) { c["iat"] = now.Add(time.Minute).Unix() },
		"not valid before a while": func(c jwt.MapClaims) { c["nbf"] = now.Add(time.Minute).Unix() },
	} {
		token := e.sign(t, edit)
		_, err := e.verify(token)
		t.Run(name, func(t *testing.T) { refused(t, token, err) })
	}
	token := e.sign(t, nil)
	e.clock.Advance(time.Hour + time.Minute)
	_, err := e.verify(token)
	refused(t, token, err)
}

func TestGoogle_AlgNone(t *testing.T) {
	t.Parallel()
	e := newGoogle(t)
	tok := jwt.NewWithClaims(jwt.SigningMethodNone, e.claims())
	tok.Header["kid"] = e.fake.KID
	token, err := tok.SignedString(jwt.UnsafeAllowNoneSignatureType)
	if err != nil {
		t.Fatal(err)
	}
	_, err = e.verify(token)
	refused(t, token, err)
	if e.fake.Fetches() != 0 {
		t.Error("alg none fetched Google's keys: the algorithm must be refused first")
	}
}

// TestGoogle_HS256WithPublicKey: the classic confusion, an HMAC keyed with
// the RSA public key everyone can read, is refused by algorithm.
func TestGoogle_HS256WithPublicKey(t *testing.T) {
	t.Parallel()
	e := newGoogle(t)
	der, err := x509.MarshalPKIXPublicKey(e.fake.Public(t, e.fake.KID))
	if err != nil {
		t.Fatal(err)
	}
	for name, secret := range map[string][]byte{
		"DER": der,
		"PEM": pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}),
	} {
		tok := jwt.NewWithClaims(jwt.SigningMethodHS256, e.claims())
		tok.Header["kid"] = e.fake.KID
		token, err := tok.SignedString(secret)
		if err != nil {
			t.Fatal(err)
		}
		_, err = e.verify(token)
		t.Run(name, func(t *testing.T) { refused(t, token, err) })
	}
}

func TestGoogle_BadSignatureHeaderOrShape(t *testing.T) {
	t.Parallel()
	e := newGoogle(t)
	impostor := googletest.NewKey(t)
	noKid := jwt.NewWithClaims(jwt.SigningMethodRS256, e.claims())
	noKidToken, err := noKid.SignedString(impostor)
	if err != nil {
		t.Fatal(err)
	}
	good := e.sign(t, nil)
	for name, token := range map[string]string{
		"signed by another key under Google's kid": googletest.SignWith(t, e.fake.KID, impostor, e.claims()),
		"no kid":                    noKidToken,
		"not a JWT":                 "not-a-token",
		"a line break in the token": good[:20] + "\n" + good[20:],
		"a tampered body":           strings.Replace(good, ".", ".e", 1),
		"far too long":              strings.Repeat("a", 9000),
		"empty":                     "",
	} {
		_, err := e.verify(token)
		t.Run(name, func(t *testing.T) { refused(t, token, err) })
	}
}

func TestGoogle_UnknownKidRefetchesOnce(t *testing.T) {
	t.Parallel()
	e := newGoogle(t)
	if _, err := e.verify(e.sign(t, nil)); err != nil || e.fake.Fetches() != 1 {
		t.Fatalf("first token: %v after %d fetches", err, e.fake.Fetches())
	}
	// Google rotates: a new key appears, and a token signed with it comes
	// before the cached set expires, a while after the last fetch.
	e.fake.AddKey(t, "test-key-2", googletest.NewKey(t))
	e.clock.Advance(10 * time.Minute)
	rotated := e.fake.Sign(t, "test-key-2", e.claims())
	if _, err := e.verify(rotated); err != nil || e.fake.Fetches() != 2 {
		t.Fatalf("a token of the new key: %v after %d fetches; want one refetch", err, e.fake.Fetches())
	}
	// Made-up kids within the minute refetch nothing.
	for _, kid := range []string{"made-up-1", "made-up-2", "made-up-3"} {
		token := googletest.SignWith(t, kid, googletest.NewKey(t), e.claims())
		_, err := e.verify(token)
		refused(t, token, err)
	}
	if e.fake.Fetches() != 2 {
		t.Errorf("%d fetches after unknown kids within a minute; want 2", e.fake.Fetches())
	}
	e.clock.Advance(time.Minute)
	token := googletest.SignWith(t, "made-up-4", googletest.NewKey(t), e.claims())
	_, err := e.verify(token)
	refused(t, token, err)
	if e.fake.Fetches() != 3 {
		t.Errorf("%d fetches after a minute; want one more", e.fake.Fetches())
	}
	if _, err := e.verify(e.sign(t, nil)); err != nil || e.fake.Fetches() != 3 {
		t.Errorf("a known kid: %v after %d fetches; want the cache", err, e.fake.Fetches())
	}
}

func TestGoogle_UnverifiedEmail(t *testing.T) {
	t.Parallel()
	e := newGoogle(t)
	for name, value := range map[string]any{"false": false, "the string false": "false", "missing": nil, "a number": 1} {
		token := e.sign(t, func(c jwt.MapClaims) {
			if value == nil {
				delete(c, "email_verified")
				return
			}
			c["email_verified"] = value
		})
		if _, err := e.verify(token); !errors.Is(err, identity.ErrGoogleEmailUnverified) {
			t.Errorf("%s: %v, want ErrGoogleEmailUnverified", name, err)
		}
	}
	// Unverified is told only on an otherwise valid token.
	token := e.sign(t, func(c jwt.MapClaims) { c["email_verified"] = false; c["aud"] = "other" })
	_, err := e.verify(token)
	refused(t, token, err)
}

func TestGoogle_WrongNonce(t *testing.T) {
	t.Parallel()
	e := newGoogle(t)
	for name, edit := range map[string]func(jwt.MapClaims){
		"another nonce": func(c jwt.MapClaims) { c["nonce"] = "another-sign-in" },
		"no nonce":      func(c jwt.MapClaims) { delete(c, "nonce") },
	} {
		token := e.sign(t, edit)
		_, err := e.verify(token)
		t.Run(name, func(t *testing.T) { refused(t, token, err) })
	}
	token := e.sign(t, func(c jwt.MapClaims) { c["nonce"] = "" })
	_, err := e.verifier.Verify(context.Background(), token, "")
	refused(t, token, err)
}

func TestGoogle_AzpMismatch(t *testing.T) {
	t.Parallel()
	e := newGoogle(t)
	token := e.sign(t, func(c jwt.MapClaims) { c["azp"] = "other.apps.googleusercontent.com" })
	_, err := e.verify(token)
	refused(t, token, err)
}

func TestGoogle_NoSubOrEmail(t *testing.T) {
	t.Parallel()
	e := newGoogle(t)
	for name, edit := range map[string]func(jwt.MapClaims){
		"no sub":            func(c jwt.MapClaims) { delete(c, "sub") },
		"no email":          func(c jwt.MapClaims) { delete(c, "email") },
		"not an email":      func(c jwt.MapClaims) { c["email"] = "não é e-mail" },
		"non-ASCII email":   func(c jwt.MapClaims) { c["email"] = "fábio@gmail.com" },
		"kelvin look-alike": func(c jwt.MapClaims) { c["email"] = "bob@\u212Ait.com" },
		"email not a text":  func(c jwt.MapClaims) { c["email"] = 42 },
	} {
		token := e.sign(t, edit)
		_, err := e.verify(token)
		t.Run(name, func(t *testing.T) { refused(t, token, err) })
	}
}

// TestGoogle_KeysUnreachableIsUnavailable: when Google's keys can't be
// fetched the check did not run, so the answer is a 503, never a refusal;
// and the outage costs one fetch a minute, not one per sign-in.
func TestGoogle_KeysUnreachableIsUnavailable(t *testing.T) {
	t.Parallel()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	url := "http://" + l.Addr().String()
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	e := newGoogleOn(t, url)
	signer := googletest.NewFakeJWKS(t)
	token := signer.Sign(t, signer.KID, googletest.Claims(googleClient, googleNonce, e.clock.Now()))
	for range 2 {
		_, err := e.verify(token)
		if !errors.Is(err, shared.ErrUnavailable) || errors.Is(err, identity.ErrGoogleTokenInvalid) {
			t.Fatalf("err = %v, want ErrUnavailable alone", err)
		}
	}
}

// TestHTTPJWKS_AHungUpRequestDoesNotFailTheNext: the fetch is the cache's,
// not the request's, so a caller that breaks off mid-fetch leaves no
// failure behind for every other sign-in (security review of 7.10).
func TestHTTPJWKS_AHungUpRequestDoesNotFailTheNext(t *testing.T) {
	t.Parallel()
	e := newGoogle(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := e.verifier.Verify(ctx, e.sign(t, nil), googleNonce); err != nil {
		t.Fatalf("a request already gone: %v; the fetch must not take its context", err)
	}
	if _, err := e.verify(e.sign(t, nil)); err != nil || e.fake.Fetches() != 1 {
		t.Errorf("the next request: %v after %d fetches", err, e.fake.Fetches())
	}
}

// TestHTTPJWKS_ServesTheStaleSetWhileGoogleIsDown: a failed refetch keeps
// the kids already known for staleGrace, so an outage at the hourly expiry
// does not stop Google sign-in; a kid never seen is still unavailable.
func TestHTTPJWKS_ServesTheStaleSetWhileGoogleIsDown(t *testing.T) {
	t.Parallel()
	e := newGoogle(t)
	if _, err := e.verify(e.sign(t, nil)); err != nil {
		t.Fatal(err)
	}
	e.fake.FailWith(http.StatusServiceUnavailable)
	e.clock.Advance(2 * time.Hour) // stale
	if _, err := e.verify(e.sign(t, nil)); err != nil || e.fake.Fetches() != 2 {
		t.Errorf("a known kid with Google down: %v after %d fetches; want the stale key", err, e.fake.Fetches())
	}
	unknown := googletest.SignWith(t, "never-seen", googletest.NewKey(t), e.claims())
	if _, err := e.verify(unknown); !errors.Is(err, shared.ErrUnavailable) {
		t.Errorf("an unknown kid with Google down: %v, want ErrUnavailable", err)
	}
	e.clock.Advance(7 * time.Hour) // past the grace
	if _, err := e.verify(e.sign(t, nil)); !errors.Is(err, shared.ErrUnavailable) {
		t.Errorf("a known kid long past the grace: %v, want ErrUnavailable", err)
	}
	e.fake.FailWith(0)
	e.clock.Advance(time.Minute)
	if _, err := e.verify(e.sign(t, nil)); err != nil {
		t.Errorf("after Google is back: %v", err)
	}
}

// TestHTTPJWKS_ConcurrentColdCallsFetchOnce: callers that all need the set
// wait for one fetch.
func TestHTTPJWKS_ConcurrentColdCallsFetchOnce(t *testing.T) {
	t.Parallel()
	e := newGoogle(t)
	token := e.sign(t, nil)
	var wg sync.WaitGroup
	for range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := e.verify(token); err != nil {
				t.Errorf("Verify: %v", err)
			}
		}()
	}
	wg.Wait()
	if n := e.fake.Fetches(); n != 1 {
		t.Errorf("%d fetches for 20 cold calls; want 1", n)
	}
}

func TestHTTPJWKS_HonoursMaxAgeCappedAtAnHour(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		header string
		fresh  time.Duration // still cached just before this
	}{
		{"public, max-age=120, must-revalidate", 2 * time.Minute},
		{"public, max-age=86400", time.Hour},
		{"no-cache", time.Hour},
		{"max-age=0", time.Minute},
	} {
		t.Run(tc.header, func(t *testing.T) {
			t.Parallel()
			e := newGoogle(t)
			e.fake.SetCacheControl(tc.header)
			if _, err := e.verify(e.sign(t, nil)); err != nil {
				t.Fatal(err)
			}
			e.clock.Advance(tc.fresh - time.Second)
			if _, err := e.verify(e.sign(t, nil)); err != nil || e.fake.Fetches() != 1 {
				t.Fatalf("before max-age: %v after %d fetches; want the cache", err, e.fake.Fetches())
			}
			e.clock.Advance(time.Second)
			if _, err := e.verify(e.sign(t, nil)); err != nil || e.fake.Fetches() != 2 {
				t.Errorf("at max-age: %v after %d fetches; want a refetch", err, e.fake.Fetches())
			}
		})
	}
}

func TestNewGoogleVerifier_RefusesWhatItCannotUse(t *testing.T) {
	t.Parallel()
	clock := sharedfake.NewClock(time.Now())
	jwks, err := auth.NewHTTPJWKS(auth.GoogleCertsURL, &http.Client{Timeout: time.Second}, clock)
	if err != nil {
		t.Fatal(err)
	}
	if v, err := auth.NewGoogleVerifier(" ", jwks, clock); err == nil || v != nil {
		t.Error("a blank client id was accepted")
	}
	if v, err := auth.NewGoogleVerifier(googleClient, nil, clock); err == nil || v != nil {
		t.Error("no key source was accepted")
	}
	for name, build := range map[string]func() (*auth.HTTPJWKS, error){
		"not http":          func() (*auth.HTTPJWKS, error) { return auth.NewHTTPJWKS("file:///etc/keys", http.DefaultClient, clock) },
		"no client timeout": func() (*auth.HTTPJWKS, error) { return auth.NewHTTPJWKS(auth.GoogleCertsURL, &http.Client{}, clock) },
		"no clock": func() (*auth.HTTPJWKS, error) {
			return auth.NewHTTPJWKS(auth.GoogleCertsURL, &http.Client{Timeout: time.Second}, nil)
		},
	} {
		if j, err := build(); err == nil || j != nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
