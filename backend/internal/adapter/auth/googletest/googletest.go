// Package googletest is a fake Google for tests: a JWK set served over
// HTTP, as Google serves its certs, and ID tokens signed with its keys
// (ADR 0023: dev and tests verify against a fake JWKS). The keys are drawn
// when the fake starts and never written anywhere, so no private key sits
// in the repository. Only tests import it.
package googletest

import (
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// Issuer is the iss of the tokens Token signs.
const Issuer = "https://accounts.google.com"

// FakeJWKS serves a JWK set at URL and signs tokens with its keys. Keys
// added with AddKey are served from the next fetch on, which is how a
// test rotates Google's keys.
type FakeJWKS struct {
	// URL is the set's address, for auth.NewHTTPJWKS.
	URL string
	// KID names the key Token signs with.
	KID string

	mu           sync.Mutex
	keys         map[string]*rsa.PrivateKey
	order        []string
	cacheControl string
	fetches      int
	failWith     int // an HTTP status to answer instead of the set, or 0
}

// FailWith makes the next fetches answer status instead of the set, as
// Google down would; 0 serves the set again.
func (f *FakeJWKS) FailWith(status int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.failWith = status
}

// NewFakeJWKS starts a fake with one 2048-bit key, named "test-key-1",
// served with "Cache-Control: public, max-age=3600". It stops when t ends.
func NewFakeJWKS(t testing.TB) *FakeJWKS {
	t.Helper()
	f := &FakeJWKS{KID: "test-key-1", keys: map[string]*rsa.PrivateKey{}, cacheControl: "public, max-age=3600"}
	f.AddKey(t, f.KID, NewKey(t))
	srv := httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(srv.Close)
	f.URL = srv.URL
	return f
}

// NewKey draws a fresh 2048-bit RSA key.
func NewKey(t testing.TB) *rsa.PrivateKey {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

// AddKey serves key under kid from the next fetch on.
func (f *FakeJWKS) AddKey(t testing.TB, kid string, key *rsa.PrivateKey) {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.keys[kid]; !ok {
		f.order = append(f.order, kid)
	}
	f.keys[kid] = key
}

// SetCacheControl changes the Cache-Control header of the next answers.
func (f *FakeJWKS) SetCacheControl(v string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cacheControl = v
}

// Fetches returns how many times the set was fetched.
func (f *FakeJWKS) Fetches() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.fetches
}

func (f *FakeJWKS) serve(w http.ResponseWriter, _ *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.fetches++
	if f.failWith != 0 {
		w.WriteHeader(f.failWith)
		return
	}
	keys := make([]map[string]string, 0, len(f.order))
	for _, kid := range f.order {
		pub := f.keys[kid].PublicKey
		keys = append(keys, map[string]string{
			"kty": "RSA", "kid": kid, "use": "sig", "alg": "RS256",
			"n": base64.RawURLEncoding.EncodeToString(pub.N.Bytes()),
			"e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(pub.E)).Bytes()),
		})
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", f.cacheControl)
	_ = json.NewEncoder(w).Encode(map[string]any{"keys": keys}) // a test server's write never matters
}

// Sign signs claims with the key named kid, under RS256, with that kid in
// the header.
func (f *FakeJWKS) Sign(t testing.TB, kid string, claims jwt.MapClaims) string {
	t.Helper()
	f.mu.Lock()
	key, ok := f.keys[kid]
	f.mu.Unlock()
	if !ok {
		t.Fatalf("googletest: no key %q", kid)
	}
	return SignWith(t, kid, key, claims)
}

// SignWith signs claims with key under RS256 and kid, whether the fake
// serves key or not.
func SignWith(t testing.TB, kid string, key *rsa.PrivateKey, claims jwt.MapClaims) string {
	t.Helper()
	tok := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
	tok.Header["kid"] = kid
	s, err := tok.SignedString(key)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// Claims returns the claims of a valid ID token issued at now to clientID
// for the sign-in of nonce: a verified Gmail address, as Google sends them.
func Claims(clientID, nonce string, now time.Time) jwt.MapClaims {
	return jwt.MapClaims{
		"iss": Issuer, "aud": clientID, "azp": clientID, "sub": "110169484474386276334",
		"email": "cliente@gmail.com", "email_verified": true, "nonce": nonce,
		"iat": now.Unix(), "exp": now.Add(time.Hour).Unix(),
	}
}

// Public returns the public key named kid.
func (f *FakeJWKS) Public(t testing.TB, kid string) *rsa.PublicKey {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	key, ok := f.keys[kid]
	if !ok {
		t.Fatalf("googletest: no key %q", kid)
	}
	return &key.PublicKey
}
