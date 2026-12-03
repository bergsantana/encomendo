package secretbox_test

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/adapter/secretbox"
	"github.com/bergsantana/encomendo/backend/internal/app/charge"
)

var _ charge.KeyVault = (*secretbox.Box)(nil)

// bind stands for the tenant and payment account ids of a store's key.
var bind = []byte("tenant-a|account-a")

func key(t *testing.T) []byte {
	t.Helper()
	k := make([]byte, secretbox.KeySize)
	if _, err := rand.Read(k); err != nil {
		t.Fatal(err)
	}
	return k
}

func newBox(t *testing.T, current string, ids ...string) (*secretbox.Box, map[string][]byte) {
	t.Helper()
	keys := map[string][]byte{}
	for _, id := range ids {
		keys[id] = key(t)
	}
	b, err := secretbox.New(keys, current)
	if err != nil {
		t.Fatal(err)
	}
	return b, keys
}

func TestBox_SealOpen_RoundTrips(t *testing.T) {
	t.Parallel()
	b, _ := newBox(t, "k1", "k1")
	for _, plain := range [][]byte{[]byte("$aact_hmlg_abc"), {}, bytes.Repeat([]byte{0xff}, 4096)} {
		ct, id, err := b.Seal(plain, bind)
		if err != nil {
			t.Fatal(err)
		}
		if id != "k1" {
			t.Fatalf("key id = %q, want k1", id)
		}
		got, err := b.Open(ct, id, bind)
		if err != nil || !bytes.Equal(got, plain) {
			t.Fatalf("Open = %q, %v; want %q", got, err, plain)
		}
	}
}

func TestBox_Seal_UsesAFreshNonceAndHidesThePlaintext(t *testing.T) {
	t.Parallel()
	b, _ := newBox(t, "k1", "k1")
	plain := []byte("the-same-secret-text")
	a, _, _ := b.Seal(plain, bind)
	c, _, _ := b.Seal(plain, bind)
	if bytes.Equal(a, c) {
		t.Error("two seals of the same text are identical: the nonce is not fresh")
	}
	if bytes.Contains(a, plain) {
		t.Error("the ciphertext contains the plaintext")
	}
}

func TestBox_Open_AfterRotationOldKeyStillOpens(t *testing.T) {
	t.Parallel()
	k1, k2 := key(t), key(t)
	old, err := secretbox.New(map[string][]byte{"2026-01": k1}, "2026-01")
	if err != nil {
		t.Fatal(err)
	}
	ct, id, _ := old.Seal([]byte("store key"), bind)

	rotated, err := secretbox.New(map[string][]byte{"2026-01": k1, "2026-07": k2}, "2026-07")
	if err != nil {
		t.Fatal(err)
	}
	got, err := rotated.Open(ct, id, bind)
	if err != nil || string(got) != "store key" {
		t.Fatalf("old ciphertext after rotation: %q, %v", got, err)
	}
	_, newID, _ := rotated.Seal([]byte("x"), bind)
	if newID != "2026-07" {
		t.Errorf("seals under %q, want the current key 2026-07", newID)
	}
}

func TestBox_Open_Failures(t *testing.T) {
	t.Parallel()
	b, _ := newBox(t, "k1", "k1", "k2")
	ct, id, _ := b.Seal([]byte("secret"), bind)

	flip := func(i int) []byte { c := bytes.Clone(ct); c[i] ^= 1; return c }
	tests := map[string]struct {
		ct   []byte
		id   string
		want error
	}{
		"tampered nonce":    {flip(0), id, secretbox.ErrCorrupt},
		"tampered body":     {flip(len(ct) - 1), id, secretbox.ErrCorrupt},
		"truncated":         {ct[:len(ct)-1], id, secretbox.ErrCorrupt},
		"too short":         {ct[:5], id, secretbox.ErrCorrupt},
		"empty":             {nil, id, secretbox.ErrCorrupt},
		"another known key": {ct, "k2", secretbox.ErrCorrupt},
		"an unknown key id": {ct, "k9", secretbox.ErrUnknownKey},
		"another box's key": {ct, "", secretbox.ErrUnknownKey},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got, err := b.Open(tt.ct, tt.id, bind)
			if !errors.Is(err, tt.want) || got != nil {
				t.Errorf("Open = %q, %v; want nil and %v", got, err, tt.want)
			}
		})
	}
}

func TestBox_Open_WrongBindFails(t *testing.T) {
	t.Parallel()
	b, _ := newBox(t, "k1", "k1")
	ct, id, err := b.Seal([]byte("secret"), bind)
	if err != nil {
		t.Fatal(err)
	}
	for name, other := range map[string][]byte{"another store": []byte("tenant-b|account-b"), "empty": nil, "a prefix": bind[:5]} {
		if got, err := b.Open(ct, id, other); !errors.Is(err, secretbox.ErrCorrupt) || got != nil {
			t.Errorf("%s: Open = %q, %v; want ErrCorrupt", name, got, err)
		}
	}
}

func TestBox_Open_WithAnotherBoxsKeyFails(t *testing.T) {
	t.Parallel()
	a, _ := newBox(t, "k1", "k1")
	b, _ := newBox(t, "k1", "k1") // same id, different key bytes
	ct, id, _ := a.Seal([]byte("secret"), bind)
	if _, err := b.Open(ct, id, bind); !errors.Is(err, secretbox.ErrCorrupt) {
		t.Errorf("Open under a different key = %v, want ErrCorrupt", err)
	}
}

func TestNew_Refuses(t *testing.T) {
	t.Parallel()
	good := key(t)
	tests := map[string]struct {
		keys    map[string][]byte
		current string
		want    string
	}{
		"no keys":           {nil, "k1", "no keys"},
		"a short key":       {map[string][]byte{"k1": good[:16]}, "k1", "16 bytes"},
		"a missing current": {map[string][]byte{"k1": good}, "k2", "current key id"},
		"a bad id":          {map[string][]byte{"k 1": good}, "k 1", "key id"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, err := secretbox.New(tt.keys, tt.current)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("New error = %v, want it to mention %q", err, tt.want)
			}
		})
	}
}

func TestParseKeys(t *testing.T) {
	t.Parallel()
	k1, k2 := key(t), key(t)
	spec := "a:" + base64.StdEncoding.EncodeToString(k1) + ", b:" + base64.StdEncoding.EncodeToString(k2)
	keys, err := secretbox.ParseKeys(spec)
	if err != nil || !bytes.Equal(keys["a"], k1) || !bytes.Equal(keys["b"], k2) {
		t.Fatalf("ParseKeys = %v, %v", keys, err)
	}
	bad := map[string]string{
		"empty":      "",
		"no id":      base64.StdEncoding.EncodeToString(k1),
		"short key":  "a:" + base64.StdEncoding.EncodeToString(k1[:8]),
		"not base64": "a:@@@",
		"twice":      "a:" + base64.StdEncoding.EncodeToString(k1) + ",a:" + base64.StdEncoding.EncodeToString(k2),
	}
	for name, spec := range bad {
		if _, err := secretbox.ParseKeys(spec); err == nil {
			t.Errorf("%s: ParseKeys accepted %q", name, spec)
		}
	}
	// A bad key's error names its id and never the key.
	_, err = secretbox.ParseKeys("a:" + base64.StdEncoding.EncodeToString(k1[:8]))
	if err == nil || strings.Contains(err.Error(), base64.StdEncoding.EncodeToString(k1[:8])) {
		t.Errorf("error %v shows the key", err)
	}
}

func TestBox_PrintsNoKey(t *testing.T) {
	t.Parallel()
	b, keys := newBox(t, "k1", "k1", "k2")
	var logged strings.Builder
	slog.New(slog.NewTextHandler(&logged, nil)).Info("box", "box", b)
	for _, out := range []string{fmt.Sprint(b), fmt.Sprintf("%v %+v %#v %s", b, b, b, b), logged.String()} {
		for _, k := range keys {
			if strings.Contains(out, base64.StdEncoding.EncodeToString(k)) || strings.Contains(out, string(k)) {
				t.Fatalf("output shows a key: %s", out)
			}
		}
		if !strings.Contains(out, "k1") {
			t.Errorf("output %q lacks the key id", out)
		}
	}
}

func FuzzBox_OpenNeverPanicsAndRoundTrips(f *testing.F) {
	k := make([]byte, secretbox.KeySize)
	b, err := secretbox.New(map[string][]byte{"k1": k}, "k1")
	if err != nil {
		f.Fatal(err)
	}
	f.Add([]byte("seed"), []byte("junk"))
	f.Fuzz(func(t *testing.T, plain, junk []byte) {
		ct, id, err := b.Seal(plain, bind)
		if err != nil {
			t.Fatal(err)
		}
		got, err := b.Open(ct, id, bind)
		if err != nil || !bytes.Equal(got, plain) {
			t.Fatalf("round trip: %q, %v", got, err)
		}
		_, _ = b.Open(junk, id, bind) // must not panic
	})
}
