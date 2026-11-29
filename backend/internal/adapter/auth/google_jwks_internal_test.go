package auth

import (
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"fmt"
	"math/big"
	"strings"
	"testing"
	"time"
)

func jwkJSON(t *testing.T, bits int, extra string) string {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, bits)
	if err != nil {
		t.Fatal(err)
	}
	return fmt.Sprintf(`{"kty":"RSA","kid":"k","n":%q,"e":%q%s}`,
		base64.RawURLEncoding.EncodeToString(key.N.Bytes()),
		base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.E)).Bytes()), extra)
}

func TestParseJWKS_KeepsOnlyRS256SigningKeys(t *testing.T) {
	t.Parallel()
	good := jwkJSON(t, 2048, `,"use":"sig","alg":"RS256"`)
	short := strings.Replace(jwkJSON(t, 1024, ""), `"kid":"k"`, `"kid":"short"`, 1)
	keys, err := parseJWKS(strings.NewReader(`{"keys":[` + good + `,{"kty":"EC","kid":"ec"},` + short + `]}`))
	if err != nil || len(keys) != 1 || keys["k"] == nil {
		t.Fatalf("keys = %v, %v; want the usable RSA key alone, the short one left out", keys, err)
	}
	for name, body := range map[string]string{
		"a 1024-bit key":         `{"keys":[` + jwkJSON(t, 1024, "") + `]}`,
		"only an encryption key": `{"keys":[` + jwkJSON(t, 2048, `,"use":"enc"`) + `]}`,
		"only an RS512 key":      `{"keys":[` + jwkJSON(t, 2048, `,"alg":"RS512"`) + `]}`,
		"no keys":                `{"keys":[]}`,
		"not JSON":               `<html>`,
		"a bad modulus":          `{"keys":[{"kty":"RSA","kid":"k","n":"!!","e":"AQAB"}]}`,
		"an even exponent":       `{"keys":[{"kty":"RSA","kid":"k","n":"AQAB","e":"Ag"}]}`,
	} {
		if keys, err := parseJWKS(strings.NewReader(body)); err == nil {
			t.Errorf("%s: %v; want an error", name, keys)
		}
	}
}

func TestCacheAge_ClampsMaxAge(t *testing.T) {
	t.Parallel()
	for header, want := range map[string]time.Duration{
		"public, max-age=19856, must-revalidate, no-transform": time.Hour,
		"max-age=600":         10 * time.Minute,
		"MAX-AGE=600":         10 * time.Minute,
		`max-age="600"`:       10 * time.Minute,
		"max-age=5":           time.Minute,
		"max-age=-1":          time.Hour,
		"max-age=abc":         time.Hour,
		"max-age=99999999999": time.Hour,
		"":                    time.Hour,
	} {
		if got := cacheAge(header); got != want {
			t.Errorf("cacheAge(%q) = %v, want %v", header, got, want)
		}
	}
}
