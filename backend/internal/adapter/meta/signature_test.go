package meta_test

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"strings"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/adapter/meta"
)

const appSecret = "app-secret-xyz"

var leadgenBody = []byte(`{"object":"page","entry":[{"id":"100200300","time":1764860000,"changes":[{"field":"leadgen","value":{"leadgen_id":"444","page_id":"100200300","form_id":"f1","ad_id":"a1"}}]}]}`)

func TestVerifySignature(t *testing.T) {
	t.Parallel()
	mac := hmac.New(sha256.New, []byte(appSecret))
	mac.Write(leadgenBody)
	digest := mac.Sum(nil)
	good := "sha256=" + hex.EncodeToString(digest)
	tests := []struct {
		name   string
		body   []byte
		header string
		secret string
		want   bool
	}{
		{"correct signature", leadgenBody, good, appSecret, true},
		{"surrounding spaces", leadgenBody, "  " + good + " ", appSecret, true},
		{"tampered body", append([]byte(nil), append(leadgenBody, ' ')...), good, appSecret, false},
		{"another secret", leadgenBody, good, "other-secret", false},
		{"empty secret", leadgenBody, good, "", false},
		{"no header", leadgenBody, "", appSecret, false},
		{"no prefix", leadgenBody, hex.EncodeToString(digest), appSecret, false},
		{"upper-case prefix", leadgenBody, "SHA256=" + hex.EncodeToString(digest), appSecret, false},
		{"the old sha1 prefix", leadgenBody, "sha1=" + hex.EncodeToString(digest[:20]), appSecret, false},
		{"base64 instead of hex", leadgenBody, "sha256=" + base64.StdEncoding.EncodeToString(digest), appSecret, false},
		{"not hex", leadgenBody, "sha256=zz", appSecret, false},
		{"truncated", leadgenBody, good[:len(good)-2], appSecret, false},
		{"empty digest", leadgenBody, "sha256=", appSecret, false},
		{"upper-case hex is the same digest", leadgenBody, "sha256=" + strings.ToUpper(hex.EncodeToString(digest)), appSecret, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := meta.VerifySignature(tt.body, tt.header, tt.secret); got != tt.want {
				t.Errorf("VerifySignature() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestSign_RoundTripsAndKnownVector(t *testing.T) {
	t.Parallel()
	sig := meta.Sign(leadgenBody, appSecret)
	if !strings.HasPrefix(sig, "sha256=") || len(sig) != len("sha256=")+64 || sig != strings.ToLower(sig) {
		t.Errorf("Sign() = %q, want sha256= and 64 lower-case hex digits", sig)
	}
	if !meta.VerifySignature(leadgenBody, sig, appSecret) {
		t.Error("a signature made by Sign does not verify")
	}
	// RFC 4231 test case 2 under HMAC-SHA256: key "Jefe", data "what do ya want for nothing?".
	const want = "sha256=5bdcc146bf60754e6a042426089575c75a003f089d2739839dec58b964ec3843"
	if got := meta.Sign([]byte("what do ya want for nothing?"), "Jefe"); got != want {
		t.Errorf("Sign(RFC 4231 case 2) = %q, want %q", got, want)
	}
}
