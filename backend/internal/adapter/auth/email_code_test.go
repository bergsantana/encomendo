package auth

import (
	"bytes"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/ratelimit"
	appidentity "github.com/bergsantana/encomendo/backend/internal/app/identity"
)

func TestDeriveLoginCodeKey_IsApartFromTheResetAndPseudonymKeys(t *testing.T) {
	t.Parallel()
	reset := bytes.Repeat([]byte("r"), appidentity.MinResetCodeKeyLength)
	key, err := DeriveLoginCodeKey(reset)
	if err != nil {
		t.Fatal(err)
	}
	if len(key) != 32 || bytes.Equal(key, reset) || bytes.Equal(key, ratelimit.DerivePseudonymKey(reset)) {
		t.Errorf("derived key %x: want 32 bytes apart from the reset and pseudonym keys", key)
	}
	again, _ := DeriveLoginCodeKey(reset)
	other, _ := DeriveLoginCodeKey(bytes.Repeat([]byte("s"), appidentity.MinResetCodeKeyLength))
	if !bytes.Equal(key, again) || bytes.Equal(key, other) {
		t.Error("the derivation must be stable per reset key and differ across keys")
	}
}

func TestDeriveLoginCodeKey_RefusesAShortResetKey(t *testing.T) {
	t.Parallel()
	if key, err := DeriveLoginCodeKey(make([]byte, appidentity.MinResetCodeKeyLength-1)); err == nil || key != nil {
		t.Errorf("a short reset key: %x, %v; want an error", key, err)
	}
}
