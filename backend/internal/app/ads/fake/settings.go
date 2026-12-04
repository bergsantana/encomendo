package fake

import (
	"context"
	"sync"

	appads "github.com/bergsantana/encomendo/backend/internal/app/ads"
	sharedfake "github.com/bergsantana/encomendo/backend/internal/app/shared/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Settings is an appads.Settings in memory, with the scope rules of
// Connections and versions as ads_settings keeps them.
type Settings struct {
	conns *Connections
	mu    sync.Mutex
	rows  map[shared.TenantID]appads.StoredSettings
}

var _ appads.Settings = (*Settings)(nil)

// NewSettings returns no store's settings.
func NewSettings() *Settings {
	return &Settings{conns: NewConnections(), rows: map[shared.TenantID]appads.StoredSettings{}}
}

// Get implements appads.Settings.
func (r *Settings) Get(ctx context.Context) (appads.StoredSettings, error) {
	t, err := r.conns.tenant(ctx)
	if err != nil {
		return appads.StoredSettings{}, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.rows[t], nil
}

// Save implements appads.Settings.
func (r *Settings) Save(ctx context.Context, privacyURL string, version int) error {
	t, err := r.conns.tenant(ctx)
	if err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.rows[t].Version != version {
		return shared.ErrVersionConflict
	}
	sharedfake.KeepOnRollback(ctx, &r.mu, r.rows, t)
	r.rows[t] = appads.StoredSettings{PrivacyURL: privacyURL, Version: version + 1}
	return nil
}
