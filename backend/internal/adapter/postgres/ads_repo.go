package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm/clause"

	"github.com/bergsantana/encomendo/backend/internal/adapter/postgres/models"
	appads "github.com/bergsantana/encomendo/backend/internal/app/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Ads implements appads.Ads on ads and ad_results (0035). Like
// MetaConnections it serves only a staff or system scope of a store: the
// store page could not read the tables anyway (not_store), and refusing
// first tells a caller's bug from an empty store.
type Ads struct{}

var _ appads.Ads = (*Ads)(nil)

// NewAds returns the repository.
func NewAds() *Ads { return &Ads{} }

// ByID implements appads.Ads.
func (*Ads) ByID(ctx context.Context, id shared.ID) (*ads.Ad, error) {
	db, tenant, err := metaScope(ctx)
	if err != nil {
		return nil, err
	}
	var rows []models.Ad
	err = db.Table("ads").Select(models.AdColumns).Where("tenant_id = ? AND id = ?", tenant.String(), id.String()).
		Limit(1).Find(&rows).Error
	if err != nil {
		return nil, wrap("read the ad", err)
	}
	if len(rows) == 0 {
		return nil, appads.ErrAdNotFound
	}
	return restoreAd(rows[0])
}

func restoreAd(m models.Ad) (*ads.Ad, error) {
	rec, err := m.ToRecord()
	if err != nil {
		return nil, fmt.Errorf("stored ad %s is invalid: %s", m.ID, err.Error())
	}
	a, err := ads.Restore(rec)
	if err != nil {
		return nil, fmt.Errorf("stored ad %s is invalid: %s", m.ID, err.Error())
	}
	return a, nil
}

func restoreAds(rows []models.Ad) ([]*ads.Ad, error) {
	out := make([]*ads.Ad, 0, len(rows))
	for _, m := range rows {
		a, err := restoreAd(m)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, nil
}

// List implements appads.Ads: newest first, by created_at then id, one page
// past the cursor.
func (*Ads) List(ctx context.Context, f appads.ListFilter, page shared.PageRequest) (shared.Page[*ads.Ad], error) {
	db, tenant, err := metaScope(ctx)
	if err != nil {
		return shared.Page[*ads.Ad]{}, err
	}
	after, paged, err := parseCursor(page.Cursor())
	if err != nil {
		return shared.Page[*ads.Ad]{}, err
	}
	q := db.Table("ads").Select(models.AdColumns).Where("tenant_id = ?", tenant.String())
	if f.Status != "" {
		q = q.Where("status = ?", string(f.Status))
	}
	if paged {
		q = q.Where("(created_at, id) < (?, ?)", after.time(), after.id)
	}
	var rows []models.Ad
	if err := q.Order("created_at DESC, id DESC").Limit(page.Limit() + 1).Find(&rows).Error; err != nil {
		return shared.Page[*ads.Ad]{}, wrap("list the ads", err)
	}
	var next string
	if len(rows) > page.Limit() {
		rows = rows[:page.Limit()]
		last := rows[len(rows)-1]
		next = positionOf(last.CreatedAt, last.ID).cursor()
	}
	items, err := restoreAds(rows)
	if err != nil {
		return shared.Page[*ads.Ad]{}, err
	}
	return shared.Page[*ads.Ad]{Items: items, NextCursor: next}, nil
}

// Insert implements appads.Ads. A target that is not the store's item or
// kit (ads_target_of_store) is appads.ErrTargetGone.
func (*Ads) Insert(ctx context.Context, a *ads.Ad) error {
	db, tenant, err := metaScope(ctx)
	if err != nil {
		return err
	}
	if a.TenantID() != tenant || a.Version() != 0 {
		return fmt.Errorf("insert an ad of another store, or one already stored: %w", shared.ErrForbidden)
	}
	err = db.Table("ads").Create(models.AdFromRecord(a.Record()).InsertValues()).Error
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23503" {
		return appads.ErrTargetGone
	}
	return wrap("insert the ad", err)
}

// Update implements appads.Ads: the row at the version the ad was read at,
// raised by one.
func (*Ads) Update(ctx context.Context, a *ads.Ad) error {
	db, tenant, err := metaScope(ctx)
	if err != nil {
		return err
	}
	m := models.AdFromRecord(a.Record())
	res := db.Table("ads").Where("tenant_id = ? AND id = ? AND version = ?", tenant.String(), m.ID, a.Version()).
		Updates(m.UpdateValues(a.Version() + 1))
	ok, err := affected(res, "update the ad")
	if err != nil {
		return err
	}
	if !ok {
		return shared.ErrVersionConflict
	}
	return nil
}

// Delete implements appads.Ads: only a draft, at the version it was read
// at.
func (*Ads) Delete(ctx context.Context, a *ads.Ad) error {
	db, tenant, err := metaScope(ctx)
	if err != nil {
		return err
	}
	res := db.Exec(`DELETE FROM ads WHERE tenant_id = ? AND id = ? AND version = ? AND status = 'draft'`,
		tenant.String(), a.ID().String(), a.Version())
	ok, err := affected(res, "delete the draft")
	if err != nil {
		return err
	}
	if !ok {
		return shared.ErrVersionConflict
	}
	return nil
}

// ToPoll implements appads.Ads, oldest first.
func (*Ads) ToPoll(ctx context.Context, now time.Time) ([]*ads.Ad, error) {
	db, tenant, err := metaScope(ctx)
	if err != nil {
		return nil, err
	}
	var rows []models.Ad
	err = db.Table("ads").Select(models.AdColumns).
		Where("tenant_id = ?", tenant.String()).
		Where(`status IN ('in_review', 'active', 'paused')
			OR (status = 'ended' AND ended_at > ? AND (results_fetched_at IS NULL OR results_fetched_at <= ?))`,
			now.UTC().Add(-appads.PollEndedFor), now.UTC().Add(-appads.PollEndedEvery)).
		Order("created_at, id").Find(&rows).Error
	if err != nil {
		return nil, wrap("list the ads to read", err)
	}
	return restoreAds(rows)
}

// Days implements appads.Ads.
func (*Ads) Days(ctx context.Context, id shared.ID, from, to shared.CivilDate) ([]ads.Results, error) {
	db, tenant, err := metaScope(ctx)
	if err != nil {
		return nil, err
	}
	var rows []models.AdResult
	err = db.Where("tenant_id = ? AND ad_id = ? AND day BETWEEN ? AND ?", tenant.String(), id.String(), from.String(), to.String()).
		Order("day").Find(&rows).Error
	if err != nil {
		return nil, wrap("read the ad's days", err)
	}
	out := make([]ads.Results, 0, len(rows))
	for _, m := range rows {
		r, err := m.ToResults()
		if err != nil {
			return nil, fmt.Errorf("stored day of ad %s is invalid: %s", id, err.Error())
		}
		out = append(out, r)
	}
	return out, nil
}

// SpendOn implements appads.Ads.
func (*Ads) SpendOn(ctx context.Context, ids []shared.ID, day shared.CivilDate) (map[shared.ID]shared.Money, error) {
	db, tenant, err := metaScope(ctx)
	if err != nil {
		return nil, err
	}
	out := map[shared.ID]shared.Money{}
	if len(ids) == 0 {
		return out, nil
	}
	keys := make([]string, 0, len(ids))
	for _, id := range ids {
		keys = append(keys, id.String())
	}
	var rows []models.AdResult
	err = db.Where("tenant_id = ? AND ad_id IN ? AND day = ?", tenant.String(), keys, day.String()).Find(&rows).Error
	if err != nil {
		return nil, wrap("read the ads' spend", err)
	}
	for _, m := range rows {
		id, err := shared.ParseID(m.AdID)
		if err != nil {
			return nil, fmt.Errorf("stored day of ad %q is invalid: %s", m.AdID, err.Error())
		}
		if out[id], err = shared.NewMoney(m.SpendCents, m.Currency); err != nil {
			return nil, fmt.Errorf("stored day of ad %s is invalid: %s", id, err.Error())
		}
	}
	return out, nil
}

// SaveDays implements appads.Ads: one upsert per day, so a day Meta
// revised replaces the one stored.
func (*Ads) SaveDays(ctx context.Context, id shared.ID, days []ads.Results, fetchedAt time.Time) error {
	db, tenant, err := metaScope(ctx)
	if err != nil {
		return err
	}
	if len(days) == 0 {
		return nil
	}
	rows := make([]models.AdResult, 0, len(days))
	for _, d := range days {
		rows = append(rows, models.AdResultFrom(tenant, id, d, fetchedAt))
	}
	err = db.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "tenant_id"}, {Name: "ad_id"}, {Name: "day"}},
		DoUpdates: clause.AssignmentColumns([]string{"spend_cents", "reach", "impressions", "clicks", "conversations", "leads",
			"fetched_at"}),
	}).Create(&rows).Error
	return wrap("save the ad's days", err)
}
