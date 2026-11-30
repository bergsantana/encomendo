package inproc

import (
	"context"
	"fmt"
	"time"

	appaudit "github.com/bergsantana/encomendo/backend/internal/app/audit"
)

// AuditStoreZone implements appaudit.StoreZone over tenancy's StoreDefaults,
// as ScheduleStore does for schedule.
type AuditStoreZone struct{ tenancy TenancyDefaults }

var _ appaudit.StoreZone = (*AuditStoreZone)(nil)

// NewAuditStoreZone returns the adapter over t.
func NewAuditStoreZone(t TenancyDefaults) *AuditStoreZone { return &AuditStoreZone{tenancy: t} }

// Location implements appaudit.StoreZone.
func (z *AuditStoreZone) Location(ctx context.Context) (*time.Location, error) {
	v, err := z.tenancy.StoreDefaults(ctx)
	if err != nil {
		return nil, err
	}
	loc, err := v.TimeZone.Location()
	if err != nil {
		return nil, fmt.Errorf("store time zone %q: %w", v.TimeZone, err)
	}
	return loc, nil
}
