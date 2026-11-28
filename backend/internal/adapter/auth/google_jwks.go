package auth

import (
	"context"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
)

// GoogleCertsURL is where Google publishes the keys of its ID tokens.
const GoogleCertsURL = "https://www.googleapis.com/oauth2/v3/certs"

const (
	// maxJWKSAge caps how long a key set is kept, whatever its
	// Cache-Control says, so a rotation is seen within an hour (ADR 0033).
	maxJWKSAge = time.Hour
	// jwksRefetchEvery is the least time between two fetches. An unknown
	// kid refetches at most this often, so tokens with made-up kids can't
	// make the API hammer Google.
	jwksRefetchEvery = time.Minute
	// maxJWKSBody bounds the body read; Google's set is about 2 KB.
	maxJWKSBody = 1 << 20
	// minRSABits refuses keys too short to trust.
	minRSABits = 2048
)

// HTTPJWKS reads Google's key set over HTTP and keeps it as long as its
// Cache-Control max-age says, at most maxJWKSAge and at least
// jwksRefetchEvery. An unknown kid refetches the set at most once per
// jwksRefetchEvery. It implements JWKSSource and is safe for concurrent
// use: one fetch runs at a time, and callers wait for it.
type HTTPJWKS struct {
	url    string
	client *http.Client
	clock  appshared.Clock

	mu        sync.Mutex
	keys      map[string]*rsa.PublicKey
	expires   time.Time // when keys go stale
	lastFetch time.Time // when the last fetch started, successful or not
	lastErr   error     // what the last fetch failed with, or nil
}

// NewHTTPJWKS returns the key set at url (GoogleCertsURL in production; a
// fake set's URL, GOOGLE_JWKS_URL, in development) read with client, whose
// Timeout bounds every fetch. It returns an error for a URL that is not
// http(s), a nil client, a client without a timeout, or a nil clock.
func NewHTTPJWKS(url string, client *http.Client, clock appshared.Clock) (*HTTPJWKS, error) {
	if !strings.HasPrefix(url, "https://") && !strings.HasPrefix(url, "http://") {
		return nil, errors.New("auth: the Google key set URL must be http(s)")
	}
	if client == nil || client.Timeout <= 0 || clock == nil {
		return nil, errors.New("auth: the Google key set needs an HTTP client with a timeout and a clock")
	}
	return &HTTPJWKS{url: url, client: client, clock: clock}, nil
}

// Key returns the key named kid. A stale set is fetched again first; a kid
// the fresh set lacks fetches it again only if the last fetch is at least
// jwksRefetchEvery old. It returns ErrUnknownKID when the kid is still
// missing, and an error when the set can't be fetched or read.
func (j *HTTPJWKS) Key(ctx context.Context, kid string) (*rsa.PublicKey, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	now := j.clock.Now()
	if key, ok := j.keys[kid]; ok && now.Before(j.expires) {
		return key, nil
	}
	// A set fetched less than jwksRefetchEvery ago is fresh (cacheAge never
	// keeps one shorter), unless that fetch failed: then its error stands
	// for the rest of the minute, so an outage costs one fetch a minute.
	if !j.lastFetch.IsZero() && now.Sub(j.lastFetch) < jwksRefetchEvery {
		if j.lastErr != nil {
			return nil, j.lastErr
		}
		return nil, ErrUnknownKID
	}
	j.lastFetch = now
	if j.lastErr = j.fetch(ctx, now); j.lastErr != nil {
		return nil, j.lastErr
	}
	if key, ok := j.keys[kid]; ok {
		return key, nil
	}
	return nil, ErrUnknownKID
}

// fetch replaces the set. Call with j.mu held. A failed fetch keeps the
// old set as it was.
func (j *HTTPJWKS) fetch(ctx context.Context, now time.Time) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, j.url, nil)
	if err != nil {
		return fmt.Errorf("google keys request: %w", err)
	}
	res, err := j.client.Do(req)
	if err != nil {
		return fmt.Errorf("fetch google keys: %w", err)
	}
	defer func() { _ = res.Body.Close() }() // the body is read or abandoned by now
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("fetch google keys: status %d", res.StatusCode)
	}
	keys, err := parseJWKS(io.LimitReader(res.Body, maxJWKSBody))
	if err != nil {
		return err
	}
	j.keys, j.expires = keys, now.Add(cacheAge(res.Header.Get("Cache-Control")))
	return nil
}

// cacheAge reads max-age from a Cache-Control header, clamped to
// [jwksRefetchEvery, maxJWKSAge]; without one it is maxJWKSAge.
func cacheAge(header string) time.Duration {
	for _, directive := range strings.Split(header, ",") {
		name, value, ok := strings.Cut(strings.TrimSpace(directive), "=")
		if !ok || !strings.EqualFold(name, "max-age") {
			continue
		}
		secs, err := strconv.ParseInt(strings.Trim(value, `"`), 10, 64)
		switch {
		case err != nil || secs < 0:
			return maxJWKSAge
		case secs >= int64(maxJWKSAge/time.Second):
			return maxJWKSAge
		default:
			return max(time.Duration(secs)*time.Second, jwksRefetchEvery)
		}
	}
	return maxJWKSAge
}

// jwk is one key of a JWK set (RFC 7517), the fields an RSA key has.
type jwk struct {
	Kty string `json:"kty"`
	Kid string `json:"kid"`
	Use string `json:"use"`
	Alg string `json:"alg"`
	N   string `json:"n"`
	E   string `json:"e"`
}

// parseJWKS reads a JWK set and keeps its RS256 signing keys. A set with
// none, or with a malformed RSA key, is an error.
func parseJWKS(r io.Reader) (map[string]*rsa.PublicKey, error) {
	var set struct {
		Keys []jwk `json:"keys"`
	}
	if err := json.NewDecoder(r).Decode(&set); err != nil {
		return nil, fmt.Errorf("read google keys: %w", err)
	}
	keys := map[string]*rsa.PublicKey{}
	for _, k := range set.Keys {
		if k.Kty != "RSA" || k.Kid == "" || (k.Use != "" && k.Use != "sig") || (k.Alg != "" && k.Alg != "RS256") {
			continue
		}
		key, err := rsaKey(k)
		if err != nil {
			return nil, fmt.Errorf("read google key %q: %w", k.Kid, err)
		}
		keys[k.Kid] = key
	}
	if len(keys) == 0 {
		return nil, errors.New("read google keys: no RS256 signing key")
	}
	return keys, nil
}

func rsaKey(k jwk) (*rsa.PublicKey, error) {
	n, err := base64.RawURLEncoding.DecodeString(k.N)
	if err != nil {
		return nil, errors.New("modulus is not base64url")
	}
	e, err := base64.RawURLEncoding.DecodeString(k.E)
	if err != nil || len(e) == 0 || len(e) > 4 {
		return nil, errors.New("exponent is not a small base64url number")
	}
	exp := int(new(big.Int).SetBytes(e).Int64())
	key := &rsa.PublicKey{N: new(big.Int).SetBytes(n), E: exp}
	if key.N.BitLen() < minRSABits || exp < 3 || exp%2 == 0 {
		return nil, errors.New("key too short or exponent unusable")
	}
	return key, nil
}
