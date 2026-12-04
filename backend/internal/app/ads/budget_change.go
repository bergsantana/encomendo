package ads

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/ads"
)

// ChangeBudget is "Mudar orçamento" (ads:manage). The budget is checked as
// Create checks it, against Meta's minimum of now. A draft changes only in
// Encomendo (unless a failed send made its ad set); an ad at Meta changes
// its ad set's daily_budget first and is
// saved once Meta answered, within Meta's 4 changes per hour.
//
// It returns a ValidationError on "dailyBudget", a *MoveRefusedError
// (MsgCannotBudget) for an ended or rejected ad, a *BudgetLimitError past
// the limit (Encomendo's count, or Meta's after changes in Ads Manager),
// ads.ErrSubmitInProgress while a send of the draft runs, ErrAdNotFound,
// shared.ErrVersionConflict, the connection's errors and Meta's.
func (s *Service) ChangeBudget(ctx context.Context, in BudgetInput) (AdView, error) {
	if _, err := s.manager(ctx); err != nil {
		return AdView{}, err
	}
	l, err := s.connected(ctx)
	if err != nil {
		return AdView{}, err
	}
	loc, err := s.d.Store.Location(ctx)
	if err != nil {
		return AdView{}, fmt.Errorf("read the store's time zone: %w", err)
	}
	a, err := s.adAt(ctx, in.ID, in.Version)
	if err != nil {
		return AdView{}, err
	}
	before, atMeta := a.Budget(), a.BudgetAtMeta()
	b, err := s.newBudget(ctx, l, a, in)
	if err != nil {
		return AdView{}, s.budgetRefused(err, a, loc)
	}
	// A draft whose failed send made the ad set holds its budget at Meta too.
	if atMeta && b != before {
		if err := s.d.Publisher.SetDailyBudget(ctx, l.access, a.Meta().AdSetID, b); err != nil {
			return AdView{}, s.budgetAtMeta(ctx, l, err, loc)
		}
	}
	saved, err := s.saveMove(ctx, ActionInput{ID: in.ID, Version: in.Version}, func(a *ads.Ad) error {
		return s.budgetRefused(a.ChangeBudget(b, s.d.Clock.Now()), a, loc)
	})
	if err != nil {
		return AdView{}, err
	}
	return s.viewOf(ctx, saved, Period{})
}

// newBudget checks the change on the ad as read, which it changes: it may
// change, the budget is not below Meta's minimum, and Meta's hourly limit
// allows it.
func (s *Service) newBudget(ctx context.Context, l linked, a *ads.Ad, in BudgetInput) (ads.Budget, error) {
	now := s.d.Clock.Now()
	switch {
	case a.Status().Final():
		return ads.Budget{}, ads.ErrInvalidTransition
	case a.Submitting(now):
		return ads.Budget{}, ads.ErrSubmitInProgress
	}
	minimum, err := s.minimum(ctx, l)
	if err != nil {
		return ads.Budget{}, err
	}
	b, err := ads.NewBudget(in.Daily, minimum)
	if err != nil {
		return ads.Budget{}, err
	}
	if err := a.ChangeBudget(b, now); err != nil {
		return ads.Budget{}, err
	}
	return b, nil
}

// budgetRefused words the domain's refusals of a budget change.
func (s *Service) budgetRefused(err error, a *ads.Ad, loc *time.Location) error {
	if errors.Is(err, ads.ErrBudgetChangeLimit) {
		at, _ := a.NextBudgetChangeAt(s.d.Clock.Now())
		return budgetLimit(at, loc)
	}
	return refused(err, MsgCannotBudget)
}

// budgetAtMeta words Meta's failure of a budget change: its own hourly
// limit, after changes made in Ads Manager, is the same answer as
// Encomendo's, with the next change allowed within the hour at the latest.
func (s *Service) budgetAtMeta(ctx context.Context, l linked, err error, loc *time.Location) error {
	if errors.Is(err, ErrBudgetLimitAtMeta) {
		return budgetLimit(s.d.Clock.Now().Add(time.Hour), loc)
	}
	return s.metaFailed(ctx, l.conn, fmt.Errorf("change the ad set's budget: %w", err))
}

// budgetLimit is the *BudgetLimitError for a change allowed at at, rounded
// up to the minute the store reads in its own time zone.
func budgetLimit(at time.Time, loc *time.Location) error {
	if t := at.Truncate(time.Minute); t.Before(at) {
		at = t.Add(time.Minute)
	}
	return &BudgetLimitError{
		RetryAt: at,
		Title:   "A Meta permite mudar o orçamento 4 vezes por hora. Tente de novo às " + at.In(loc).Format("15:04") + ".",
	}
}
