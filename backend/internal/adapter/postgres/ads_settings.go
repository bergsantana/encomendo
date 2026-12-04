package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	appads "github.com/bergsantana/encomendo/backend/internal/app/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// AdsSettings implements appads.Settings on ads_settings (0036), in a staff
// or system scope of a store only.
type AdsSettings struct{}

var _ appads.Settings = (*AdsSettings)(nil)

// NewAdsSettings returns the repository.
func NewAdsSettings() *AdsSettings { return &AdsSettings{} }

// Get implements appads.Settings.
func (*AdsSettings) Get(ctx context.Context) (appads.StoredSettings, error) {
	db, tenant, err := metaScope(ctx)
	if err != nil {
		return appads.StoredSettings{}, err
	}
	var rows []struct {
		PrivacyURL *string `gorm:"column:privacy_url"`
		Version    int     `gorm:"column:version"`
	}
	err = db.Table("ads_settings").Select("privacy_url, version").Where("tenant_id = ?", tenant.String()).Limit(1).Find(&rows).Error
	if err != nil {
		return appads.StoredSettings{}, wrap("read the ads settings", err)
	}
	if len(rows) == 0 {
		return appads.StoredSettings{}, nil
	}
	return appads.StoredSettings{PrivacyURL: textOf(rows[0].PrivacyURL), Version: rows[0].Version}, nil
}

// Save implements appads.Settings: version 0 inserts the row as version 1,
// and a row already there (a save racing this one) is a conflict; any other
// version updates the row at that version.
func (*AdsSettings) Save(ctx context.Context, privacyURL string, version int) error {
	db, tenant, err := metaScope(ctx)
	if err != nil {
		return err
	}
	link := nilIfEmpty(privacyURL)
	if version == 0 {
		err := db.Exec(`INSERT INTO ads_settings (tenant_id, privacy_url, version) VALUES (?, ?, 1)`, tenant.String(), link).Error
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return shared.ErrVersionConflict
		}
		return wrap("save the ads settings", err)
	}
	res := db.Table("ads_settings").Where("tenant_id = ? AND version = ?", tenant.String(), version).
		Updates(map[string]any{"privacy_url": link, "version": version + 1, "updated_at": time.Now().UTC()})
	ok, err := affected(res, "save the ads settings")
	if err != nil {
		return err
	}
	if !ok {
		return shared.ErrVersionConflict
	}
	return nil
}
