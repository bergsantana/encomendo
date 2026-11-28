package schedule

import (
	"context"
	"errors"
	"fmt"
	"time"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// CheckHour is the store's local hour from which its daily check runs: the
// marks are there when the team starts the day (ADR 0032).
const CheckHour = 6

// Alerts runs the order context's alert check of the store in the scope
// (adapter/inproc over app/order's AlertChecker).
type Alerts interface {
	MarkAlerts(ctx context.Context) (marked, cleared int, err error)
}

// Checks keeps the day each store was last checked (daily_checks), in the
// store's own system scope.
type Checks interface {
	// CheckedOn returns the day the store was last checked, and false when
	// it never was.
	CheckedOn(ctx context.Context, tenant shared.TenantID) (shared.CivilDate, bool, error)
	// MarkChecked records day as the store's last check.
	MarkChecked(ctx context.Context, tenant shared.TenantID, day shared.CivilDate) error
}

// CheckerDeps are the Checker's ports; every one is required.
type CheckerDeps struct {
	Store  Store
	Alerts Alerts
	Checks Checks
	Tx     appshared.TxManager
	Clock  appshared.Clock
}

// Checker is the daily Pode atrasar / Atrasada check of cmd/worker (ADR
// 0032).
type Checker struct{ d CheckerDeps }

// NewChecker returns the checker over d, or an error naming the first
// missing port.
func NewChecker(d CheckerDeps) (*Checker, error) {
	switch {
	case d.Store == nil:
		return nil, errors.New("schedule checker: Store is required")
	case d.Alerts == nil:
		return nil, errors.New("schedule checker: Alerts is required")
	case d.Checks == nil:
		return nil, errors.New("schedule checker: Checks is required")
	case d.Tx == nil:
		return nil, errors.New("schedule checker: Tx is required")
	case d.Clock == nil:
		return nil, errors.New("schedule checker: Clock is required")
	}
	return &Checker{d: d}, nil
}

// CheckResult is what one CheckStore did: nothing (Ran false) before the
// store's check hour or once it was checked today, or the alerts it marked
// and cleared.
type CheckResult struct {
	Ran             bool
	Day             shared.CivilDate
	Marked, Cleared int
}

// CheckStore runs the daily check of the store in the scope once per local
// day, from CheckHour in the store's time zone: it marks the alerts that
// are new and records the day, in one transaction, so a failed check runs
// again on the next wake. Only the system principal may call it
// (authz.RequireSystem).
func (c *Checker) CheckStore(ctx context.Context) (CheckResult, error) {
	by, err := authz.RequireSystem(ctx)
	if err != nil {
		return CheckResult{}, err
	}
	var out CheckResult
	err = c.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		loc, err := c.d.Store.Location(ctx)
		if err != nil {
			return fmt.Errorf("store time zone: %w", err)
		}
		local := c.d.Clock.Now().In(loc)
		day := shared.DateOf(local, loc)
		if due, err := c.due(ctx, by.TenantID(), local, day); err != nil || !due {
			out = CheckResult{Day: day}
			return err
		}
		marked, cleared, err := c.d.Alerts.MarkAlerts(ctx)
		if err != nil {
			return fmt.Errorf("mark alerts: %w", err)
		}
		if err := c.d.Checks.MarkChecked(ctx, by.TenantID(), day); err != nil {
			return fmt.Errorf("record the check: %w", err)
		}
		out = CheckResult{Ran: true, Day: day, Marked: marked, Cleared: cleared}
		return nil
	})
	return out, err
}

// due reports whether the store's check should run now: from CheckHour on,
// and not already today.
func (c *Checker) due(ctx context.Context, tenant shared.TenantID, local time.Time, day shared.CivilDate) (bool, error) {
	if local.Hour() < CheckHour {
		return false, nil
	}
	last, ok, err := c.d.Checks.CheckedOn(ctx, tenant)
	if err != nil {
		return false, fmt.Errorf("last check: %w", err)
	}
	return !ok || last.Before(day), nil
}
