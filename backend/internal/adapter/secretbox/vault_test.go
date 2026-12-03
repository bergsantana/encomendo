package secretbox_test

import (
	"bytes"
	"errors"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/adapter/secretbox"
	appshipping "github.com/bergsantana/encomendo/backend/internal/app/shipping"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// A Box built from SHIPPING_TOKEN_KEYS is the Vault of app/shipping.
var _ appshipping.Vault = (*secretbox.Box)(nil)

func vaultKey(b byte) []byte { return bytes.Repeat([]byte{b}, secretbox.KeySize) }

func newVault(t *testing.T, current string, keys map[string][]byte) *secretbox.Box {
	t.Helper()
	box, err := secretbox.New(keys, current)
	if err != nil {
		t.Fatal(err)
	}
	return box
}

// TestVault_RoundTripBindAndRotate: a token opens under the store and slot it
// was sealed for and nowhere else, a wrong key id never opens it, and after
// a rotation the old ciphertext still opens while new ones use the new key.
func TestVault_RoundTripBindAndRotate(t *testing.T) {
	t.Parallel()
	storeA, storeB := shared.TenantID{1}, shared.TenantID{2}
	bindA := appshipping.TokenBind(storeA, appshipping.SlotAccess)
	old := newVault(t, "2026-06", map[string][]byte{"2026-06": vaultKey(1)})

	ct, keyID, err := old.Seal([]byte("access-token-1"), bindA)
	if err != nil || keyID != "2026-06" {
		t.Fatalf("Seal = %q, %v", keyID, err)
	}
	if bytes.Contains(ct, []byte("access-token-1")) {
		t.Fatal("the ciphertext holds the token in clear")
	}
	if got, err := old.Open(ct, keyID, bindA); err != nil || string(got) != "access-token-1" {
		t.Fatalf("Open = %q, %v", got, err)
	}

	for name, bind := range map[string][]byte{
		"another store":       appshipping.TokenBind(storeB, appshipping.SlotAccess),
		"the refresh slot":    appshipping.TokenBind(storeA, appshipping.SlotRefresh),
		"no bind at all":      nil,
		"the store's id only": storeA[:],
	} {
		if _, err := old.Open(ct, keyID, bind); !errors.Is(err, secretbox.ErrCorrupt) {
			t.Errorf("opened for %s: %v, want ErrCorrupt", name, err)
		}
	}
	if _, err := old.Open(ct, "other", bindA); !errors.Is(err, secretbox.ErrUnknownKey) {
		t.Errorf("a key id the ring lacks = %v, want ErrUnknownKey", err)
	}
	wrongKey := newVault(t, "2026-06", map[string][]byte{"2026-06": vaultKey(9)})
	if _, err := wrongKey.Open(ct, keyID, bindA); !errors.Is(err, secretbox.ErrCorrupt) {
		t.Errorf("another key under the same id = %v, want ErrCorrupt", err)
	}
	if _, err := newVault(t, "k", map[string][]byte{"k": vaultKey(1)}).Open(ct, "k", bindA); !errors.Is(err, secretbox.ErrCorrupt) {
		t.Errorf("the id is part of what is authenticated: %v, want ErrCorrupt", err)
	}

	// Rotation: a second key seals from now on, and the first still opens.
	rotated := newVault(t, "2026-12", map[string][]byte{"2026-06": vaultKey(1), "2026-12": vaultKey(2)})
	if got, err := rotated.Open(ct, "2026-06", bindA); err != nil || string(got) != "access-token-1" {
		t.Errorf("a rotated ring opens the old ciphertext: %q, %v", got, err)
	}
	fresh, freshID, err := rotated.Seal([]byte("access-token-2"), bindA)
	if err != nil || freshID != "2026-12" {
		t.Fatalf("Seal after rotating = %q, %v", freshID, err)
	}
	if _, err := old.Open(fresh, freshID, bindA); !errors.Is(err, secretbox.ErrUnknownKey) {
		t.Errorf("the old ring opened a token of the new key: %v", err)
	}
	// The same token sealed twice never repeats its ciphertext.
	again, _, _ := old.Seal([]byte("access-token-1"), bindA)
	if bytes.Equal(again, ct) {
		t.Error("two seals of one token are identical: the nonce repeats")
	}
}
