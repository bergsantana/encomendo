package audit

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// MinKeyLength is the shortest key NewService takes: shorter, and the entry
// ids could be guessed.
const MinKeyLength = 32

// keyLabel separates the audit key from the reset-code key it is derived
// from, so the two uses stay apart (ADR 0021, ADR 0034).
const keyLabel = "encomendo audit cursor v1"

// MinResetCodeKeyLength is the shortest reset-code key DeriveKey takes. It
// equals app/identity's MinResetCodeKeyLength, which this context does not
// import: a weak source key would make the derived one weak too.
const MinResetCodeKeyLength = 32

// DeriveKey derives the audit key from the reset-code key:
// HMAC-SHA256(resetCodeKey, label), as ADR 0021 derives the rate-limit key.
// The composition root passes the result to NewService. It returns an error
// for a key shorter than MinResetCodeKeyLength, so a worker wired for Purge
// alone cannot start with a weak one.
func DeriveKey(resetCodeKey []byte) ([]byte, error) {
	if len(resetCodeKey) < MinResetCodeKeyLength {
		return nil, fmt.Errorf("audit: the reset code key has %d bytes, want at least %d", len(resetCodeKey), MinResetCodeKeyLength)
	}
	return mac(resetCodeKey, []byte(keyLabel)), nil
}

func mac(key []byte, parts ...[]byte) []byte {
	m := hmac.New(sha256.New, key)
	for _, p := range parts {
		m.Write(p)
	}
	return m.Sum(nil)
}

// opaque makes the entry ids and seals the page cursors. It is built from
// one key; each use gets its own sub-key.
type opaque struct {
	idKey, nonceKey []byte
	aead            cipher.AEAD
}

func newOpaque(key []byte) (opaque, error) {
	block, err := aes.NewCipher(mac(key, []byte("cursor")))
	if err != nil {
		return opaque{}, fmt.Errorf("audit cursor cipher: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return opaque{}, fmt.Errorf("audit cursor cipher: %w", err)
	}
	return opaque{idKey: mac(key, []byte("id")), nonceKey: mac(key, []byte("nonce")), aead: aead}, nil
}

// entryID is hex(HMAC(key, store ‖ xact ‖ first row)) cut to 32 digits: it
// is stable across pages and says nothing of the cluster's counters.
func (o opaque) entryID(tenant shared.TenantID, xact uint64, firstRow int64) string {
	var n [16]byte
	binary.BigEndian.PutUint64(n[:8], xact)
	binary.BigEndian.PutUint64(n[8:], uint64(firstRow)) //nolint:gosec // a row id is positive; the bits are only hashed
	sum := mac(o.idKey, tenant[:], n[:])
	return hex.EncodeToString(sum)[:32]
}

// seal turns a position into a cursor only this server can read, bound to
// the store so another store's cursor is refused. The nonce is an HMAC of
// what is sealed, so the cursor needs no random source and one position
// always gives one cursor.
func (o opaque) seal(tenant shared.TenantID, p Position) string {
	var plain [24]byte
	binary.BigEndian.PutUint64(plain[0:8], uint64(p.At.UnixNano()))
	binary.BigEndian.PutUint64(plain[8:16], p.Xact)
	binary.BigEndian.PutUint64(plain[16:24], uint64(p.FirstRow)) //nolint:gosec // a row id is positive; the bits are only sealed
	nonce := mac(o.nonceKey, tenant[:], plain[:])[:o.aead.NonceSize()]
	sealed := o.aead.Seal(append([]byte(nil), nonce...), nonce, plain[:], tenant[:])
	return base64.RawURLEncoding.EncodeToString(sealed)
}

// open reads a cursor sealed for tenant. It returns a validation error for
// a cursor that was altered, made for another store, or is not one.
func (o opaque) open(tenant shared.TenantID, cursor string) (Position, error) {
	bad := shared.NewValidationError(shared.FieldError{Field: "cursor", Message: "Cursor inválido."})
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil || len(raw) < o.aead.NonceSize() {
		return Position{}, bad
	}
	nonce, sealed := raw[:o.aead.NonceSize()], raw[o.aead.NonceSize():]
	plain, err := o.aead.Open(nil, nonce, sealed, tenant[:])
	if err != nil || len(plain) != 24 {
		return Position{}, bad
	}
	return Position{
		At:       time.Unix(0, int64(binary.BigEndian.Uint64(plain[0:8]))).UTC(), //nolint:gosec // sealed by seal
		Xact:     binary.BigEndian.Uint64(plain[8:16]),
		FirstRow: int64(binary.BigEndian.Uint64(plain[16:24])), //nolint:gosec // sealed by seal
	}, nil
}
