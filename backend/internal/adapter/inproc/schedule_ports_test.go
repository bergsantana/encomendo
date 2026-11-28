package inproc_test

import (
	"context"
	"errors"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/adapter/inproc"
	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	apptenancy "github.com/bergsantana/encomendo/backend/internal/app/tenancy"
	"github.com/bergsantana/encomendo/backend/internal/domain/tenancy"
)

type markerFunc func(context.Context) (apporder.MarkResult, error)

func (f markerFunc) MarkAlerts(ctx context.Context) (apporder.MarkResult, error) { return f(ctx) }

type defaultsFunc func(context.Context) (apptenancy.StoreDefaultsView, error)

func (f defaultsFunc) StoreDefaults(ctx context.Context) (apptenancy.StoreDefaultsView, error) {
	return f(ctx)
}

func TestScheduleAlerts_Translates(t *testing.T) {
	t.Parallel()
	a := inproc.NewScheduleAlerts(markerFunc(func(context.Context) (apporder.MarkResult, error) {
		return apporder.MarkResult{Marked: 3, Cleared: 1}, nil
	}))
	if m, c, err := a.MarkAlerts(context.Background()); m != 3 || c != 1 || err != nil {
		t.Errorf("MarkAlerts = %d, %d, %v", m, c, err)
	}
	boom := errors.New("boom")
	failing := inproc.NewScheduleAlerts(markerFunc(func(context.Context) (apporder.MarkResult, error) { return apporder.MarkResult{}, boom }))
	if _, _, err := failing.MarkAlerts(context.Background()); !errors.Is(err, boom) {
		t.Errorf("err = %v, want boom", err)
	}
}

func TestScheduleStore_LocationOfTheStore(t *testing.T) {
	t.Parallel()
	s := inproc.NewScheduleStore(defaultsFunc(func(context.Context) (apptenancy.StoreDefaultsView, error) {
		return apptenancy.StoreDefaultsView{TimeZone: tenancy.ZoneManaus}, nil
	}))
	loc, err := s.Location(context.Background())
	if err != nil || loc.String() != "America/Manaus" {
		t.Errorf("Location = %v, %v; want America/Manaus", loc, err)
	}
	bad := inproc.NewScheduleStore(defaultsFunc(func(context.Context) (apptenancy.StoreDefaultsView, error) {
		return apptenancy.StoreDefaultsView{TimeZone: "Mars/Olympus"}, nil
	}))
	if _, err := bad.Location(context.Background()); err == nil {
		t.Error("an unknown zone was accepted")
	}
}
