package meta

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

// signaturePrefix starts the X-Hub-Signature-256 header.
const signaturePrefix = "sha256="

// Sign returns the X-Hub-Signature-256 value for body under the app secret:
// "sha256=" and the lower-case hex HMAC-SHA256 (assumptions.go, check 11).
// The dev fake uses it to sign the webhooks it posts.
func Sign(rawBody []byte, appSecret string) string {
	mac := hmac.New(sha256.New, []byte(appSecret))
	mac.Write(rawBody) // hash.Hash.Write never returns an error
	return signaturePrefix + hex.EncodeToString(mac.Sum(nil))
}

// VerifySignature reports whether header is the X-Hub-Signature-256 of the
// raw body under the app secret. Call it on the raw bytes, before anything
// reads the body. The comparison takes the same time whatever the header
// holds. A missing header, one without the "sha256=" prefix, one that is not
// hex, an empty secret, a tampered body and another secret are all false.
func VerifySignature(rawBody []byte, header, appSecret string) bool {
	if appSecret == "" {
		return false
	}
	digest, ok := strings.CutPrefix(strings.TrimSpace(header), signaturePrefix)
	if !ok {
		return false
	}
	got, err := hex.DecodeString(digest)
	if err != nil {
		return false
	}
	mac := hmac.New(sha256.New, []byte(appSecret))
	mac.Write(rawBody) // hash.Hash.Write never returns an error
	return hmac.Equal(got, mac.Sum(nil))
}
