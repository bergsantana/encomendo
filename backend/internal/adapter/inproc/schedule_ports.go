package inproc

import (
	"context"
	"fmt"
	"time"

	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	appschedule "github.com/bergsantana/encomendo/backend/internal/app/schedule"
)

// AlertMarker is what ScheduleAlerts needs of app/order:
// *apporder.AlertChecker.
type AlertMarker interface {
	MarkAlerts(ctx context.Context) (apporder.MarkResult, error)
}

// ScheduleAlerts implements appschedule.Alerts over app/order's alert
// checker (ADR 0032). It only translates; the system principal and its
// scope go through unchanged.
type ScheduleAlerts struct{ orders AlertMarker }

var _ appschedule.Alerts = (*ScheduleAlerts)(nil)

// NewScheduleAlerts returns the adapter over orders.
func NewScheduleAlerts(orders AlertMarker) *ScheduleAlerts { return &ScheduleAlerts{orders: orders} }

// MarkAlerts implements appschedule.Alerts.
func (a *ScheduleAlerts) MarkAlerts(ctx context.Context) (int, int, error) {
	r, err := a.orders.MarkAlerts(ctx)
	if err != nil {
		return 0, 0, err
	}
	return r.Marked, r.Cleared, nil
}

// ScheduleStore implements appschedule.Store over tenancy's StoreDefaults,
// which needs only a tenant in the scope, so the worker's system scope
// reads it.
type ScheduleStore struct{ tenancy TenancyDefaults }

var _ appschedule.Store = (*ScheduleStore)(nil)

// NewScheduleStore returns the adapter over t.
func NewScheduleStore(t TenancyDefaults) *ScheduleStore { return &ScheduleStore{tenancy: t} }

// Location implements appschedule.Store.
func (s *ScheduleStore) Location(ctx context.Context) (*time.Location, error) {
	v, err := s.tenancy.StoreDefaults(ctx)
	if err != nil {
		return nil, err
	}
	loc, err := v.TimeZone.Location()
	if err != nil {
		return nil, fmt.Errorf("store time zone %q: %w", v.TimeZone, err)
	}
	return loc, nil
}
