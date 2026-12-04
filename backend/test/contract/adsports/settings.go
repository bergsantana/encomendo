package adsports

import (
	"context"
	"errors"
	"testing"

	appads "github.com/bergsantana/encomendo/backend/internal/app/ads"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// SettingsHarness is an ads settings repository with what the suite needs
// around it.
type SettingsHarness struct {
	Settings appads.Settings
	Tx       appshared.TxManager
	// NewStore returns a new store with a staff user.
	NewStore func(t *testing.T) Store
}

// RunSettings runs the contract of appads.Settings: a store that never
// saved reads the zero row; version 0 inserts and a second insert is a
// conflict; a save at the stored version raises it, any other is a
// conflict; "" removes the link; another store reads its own row only; the
// store page is refused.
func RunSettings(t *testing.T, fresh func(t *testing.T) SettingsHarness) {
	t.Helper()
	t.Run("the settings' contract", func(t *testing.T) {
		t.Parallel()
		settingsContract(t, fresh(t))
	})
}

func settingsContract(t *testing.T, h SettingsHarness) {
	s, other := h.NewStore(t), h.NewStore(t)
	run := func(scope appshared.Scope, fn func(ctx context.Context) error) error {
		return h.Tx.WithinTx(appshared.WithScope(context.Background(), scope), fn)
	}
	get := func(st Store) appads.StoredSettings {
		var got appads.StoredSettings
		if err := run(st.Staff(), func(ctx context.Context) error { var err error; got, err = h.Settings.Get(ctx); return err }); err != nil {
			t.Fatal(err)
		}
		return got
	}
	save := func(link string, version int) error {
		return run(s.Staff(), func(ctx context.Context) error { return h.Settings.Save(ctx, link, version) })
	}
	if got := get(s); got != (appads.StoredSettings{}) {
		t.Errorf("never saved = %+v", got)
	}
	if err := save("https://loja.example.com/p", 0); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]int{"a second first save": 0, "a stale version": 7} {
		if err := save("https://x.example.com", c); !errors.Is(err, shared.ErrVersionConflict) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := save("", 1); err != nil {
		t.Fatal(err)
	}
	if got := get(s); got.PrivacyURL != "" || got.Version != 2 {
		t.Errorf("after removing the link = %+v", got)
	}
	if got := get(other); got.Version != 0 {
		t.Errorf("another store reads %+v", got)
	}
	if err := run(s.Page(), func(ctx context.Context) error { _, err := h.Settings.Get(ctx); return err }); err == nil {
		t.Error("the store page read the settings")
	}
}
