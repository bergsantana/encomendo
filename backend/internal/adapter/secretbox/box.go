package secretbox

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strings"
)

// KeySize is the length of every key, AES-256's.
const KeySize = 32

// ErrCorrupt means a ciphertext cannot be opened: it was altered, cut short
// or sealed under another key. It says no more, so it tells an attacker
// nothing about which.
var ErrCorrupt = errors.New("secretbox: ciphertext cannot be opened")

// ErrUnknownKey means Open was asked for a key id the box does not hold.
var ErrUnknownKey = errors.New("secretbox: unknown key id")

// keyIDPattern is what a key id may be: short, printable, with no separator
// used by ParseKeys.
var keyIDPattern = regexp.MustCompile(`^[A-Za-z0-9._-]{1,32}$`)

// Box seals with one current key and opens with any key it holds.
type Box struct {
	current string
	aeads   map[string]cipher.AEAD
}

// New builds a Box from keys (key id to KeySize bytes) and the id that seals.
// It copies nothing it keeps beyond the AEADs, so the caller may wipe keys.
func New(keys map[string][]byte, currentID string) (*Box, error) {
	if len(keys) == 0 {
		return nil, errors.New("secretbox: no keys")
	}
	b := &Box{current: currentID, aeads: make(map[string]cipher.AEAD, len(keys))}
	for id, key := range keys {
		if !keyIDPattern.MatchString(id) {
			return nil, fmt.Errorf("secretbox: key id %q must be 1 to 32 of letters, digits, '.', '_' or '-'", id)
		}
		if len(key) != KeySize {
			return nil, fmt.Errorf("secretbox: key %q is %d bytes, want %d", id, len(key), KeySize)
		}
		block, err := aes.NewCipher(key)
		if err != nil {
			return nil, fmt.Errorf("secretbox: key %q: %w", id, err)
		}
		gcm, err := cipher.NewGCM(block)
		if err != nil {
			return nil, fmt.Errorf("secretbox: key %q: %w", id, err)
		}
		b.aeads[id] = gcm
	}
	if _, ok := b.aeads[currentID]; !ok {
		return nil, fmt.Errorf("secretbox: the current key id %q is not among the keys", currentID)
	}
	return b, nil
}

// ParseKeys reads "id:base64,id:base64" (standard base64 of 32 bytes each,
// the format of PAYMENT_ACCOUNT_KEYS) into a key map. Errors name the key id
// and never the key.
func ParseKeys(spec string) (map[string][]byte, error) {
	keys := map[string][]byte{}
	for _, entry := range strings.Split(spec, ",") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		id, text, ok := strings.Cut(entry, ":")
		if !ok || !keyIDPattern.MatchString(id) {
			return nil, errors.New("secretbox: each key is written id:base64, with an id of letters, digits, '.', '_' or '-'")
		}
		key, err := base64.StdEncoding.Strict().DecodeString(text)
		if err != nil || len(key) != KeySize {
			return nil, fmt.Errorf("secretbox: key %q is not %d bytes in standard base64 (openssl rand -base64 32)", id, KeySize)
		}
		if _, dup := keys[id]; dup {
			return nil, fmt.Errorf("secretbox: key id %q is listed twice", id)
		}
		keys[id] = key
	}
	if len(keys) == 0 {
		return nil, errors.New("secretbox: no keys")
	}
	return keys, nil
}

// CurrentID is the id of the key Seal uses.
func (b *Box) CurrentID() string { return b.current }

// additionalData is what GCM authenticates besides the text: the key id and
// the caller's bind (the owner of the secret), apart by a byte no key id
// holds. A ciphertext copied to another owner's row, or under another key id,
// then fails to open instead of opening for the wrong owner.
func additionalData(keyID string, bind []byte) []byte {
	ad := make([]byte, 0, len(keyID)+1+len(bind))
	ad = append(ad, keyID...)
	ad = append(ad, 0)
	return append(ad, bind...)
}

// Seal encrypts plain under the current key and returns nonce || sealed and
// the key's id. Store both: Open needs the id. bind names what the secret
// belongs to (for a store's Asaas key, the tenant id bytes followed by the
// payment account id bytes); Open must be given the same bytes.
func (b *Box) Seal(plain, bind []byte) ([]byte, string, error) {
	gcm := b.aeads[b.current]
	nonce := make([]byte, gcm.NonceSize(), gcm.NonceSize()+len(plain)+gcm.Overhead())
	if _, err := rand.Read(nonce); err != nil {
		return nil, "", fmt.Errorf("secretbox: draw a nonce: %w", err)
	}
	return gcm.Seal(nonce, nonce, plain, additionalData(b.current, bind)), b.current, nil
}

// Open decrypts what Seal returned, with the key named keyID and the bind
// the secret was sealed with. It returns ErrUnknownKey for an id the box
// does not hold, and ErrCorrupt for a ciphertext that is not authentic
// under that key and bind.
func (b *Box) Open(ciphertext []byte, keyID string, bind []byte) ([]byte, error) {
	gcm, ok := b.aeads[keyID]
	if !ok {
		return nil, fmt.Errorf("%w: %q", ErrUnknownKey, keyID)
	}
	n := gcm.NonceSize()
	if len(ciphertext) < n+gcm.Overhead() {
		return nil, ErrCorrupt
	}
	plain, err := gcm.Open(nil, ciphertext[:n], ciphertext[n:], additionalData(keyID, bind))
	if err != nil {
		return nil, ErrCorrupt
	}
	return plain, nil
}

// KeyIDs lists the ids the box can open, sorted.
func (b *Box) KeyIDs() []string {
	ids := make([]string, 0, len(b.aeads))
	for id := range b.aeads {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return ids
}

// String describes the box by its key ids, never its keys.
func (b *Box) String() string {
	return fmt.Sprintf("secretbox.Box{current:%s keys:%v}", b.current, b.KeyIDs())
}

// GoString is String, for %#v.
func (b *Box) GoString() string { return b.String() }

// LogValue implements slog.LogValuer with the key ids only.
func (b *Box) LogValue() slog.Value {
	return slog.GroupValue(slog.String("current", b.current), slog.Any("keys", b.KeyIDs()))
}
