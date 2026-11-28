package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// DueStore is one active store the worker may check, as encomendo_platform
// reads it (0019): its id, time zone and last check. Nothing else of a
// store is readable to that role.
type DueStore struct {
	Tenant    shared.TenantID
	TimeZone  string
	CheckedOn shared.CivilDate // zero when the store was never checked
}

// PlatformStores lists the stores over a connection as encomendo_platform
// (cmd/worker's PLATFORM_DATABASE_URL), outside any TxManager: the role
// reads no tenant data, so it needs no RLS scope.
type PlatformStores struct{ db *DB }

// NewPlatformStores returns the store list over db, which must be the
// platform role's connection.
func NewPlatformStores(db *DB) *PlatformStores { return &PlatformStores{db: db} }

type dueStoreRow struct {
	ID        string     `gorm:"column:id"`
	TimeZone  string     `gorm:"column:time_zone"`
	CheckedOn *time.Time `gorm:"column:checked_on"`
}

// Active returns every active store, in id order. A suspended store is
// left out: it is refused on every request (ADR 0022), and so is its check.
func (p *PlatformStores) Active(ctx context.Context) ([]DueStore, error) {
	var rows []dueStoreRow
	err := p.db.gorm.WithContext(ctx).Raw(`SELECT t.id, s.time_zone, d.checked_on
		FROM tenants t
		JOIN tenant_settings s ON s.tenant_id = t.id
		LEFT JOIN daily_checks d ON d.tenant_id = t.id
		WHERE t.status = 'active'
		ORDER BY t.id`).Scan(&rows).Error
	if err != nil {
		return nil, wrap("list the stores", err)
	}
	out := make([]DueStore, 0, len(rows))
	for _, r := range rows {
		id, err := shared.ParseTenantID(r.ID)
		if err != nil {
			return nil, fmt.Errorf("stored store id: %w", err)
		}
		s := DueStore{Tenant: id, TimeZone: r.TimeZone}
		if r.CheckedOn != nil {
			s.CheckedOn = shared.DateOf(*r.CheckedOn, nil)
		}
		out = append(out, s)
	}
	return out, nil
}
