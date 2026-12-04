package ads

import (
	"context"
	"errors"
	"fmt"
	"time"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// MinimumBudgetTTL is how long Meta's minimum is kept per ad account (ADR
// 0043, phase 2): the form may ask as the store types.
const MinimumBudgetTTL = 10 * time.Minute

// linked is a store's usable Meta connection with its token open.
type linked struct {
	conn   *ads.Connection
	access Secret
}

// manager authorizes an ad change: ads:manage, with Meta on.
func (s *Service) manager(ctx context.Context) (shared.Principal, error) {
	by, err := authz.Require(ctx, identity.PermAdsManage)
	if err != nil {
		return shared.Principal{}, err
	}
	if s.d.Publisher == nil {
		return shared.Principal{}, ErrMetaOff
	}
	return by, nil
}

// connected returns the store's connection, once the Dono picked the Page
// and the ad account, with its token open: ErrNotConnected without one,
// ads.ErrReconnectNeeded when Meta refused it or it expired,
// ErrConnectionIncomplete while choosing.
func (s *Service) connected(ctx context.Context) (linked, error) {
	c, err := s.usable(ctx)
	if err != nil {
		return linked{}, err
	}
	if c.State() != ads.ConnectionConnected {
		return linked{}, ErrConnectionIncomplete
	}
	access, err := s.open(c.Tenant(), c.Token())
	if err != nil {
		return linked{}, err
	}
	return linked{conn: c, access: access}, nil
}

// MinimumBudget answers step 3 of "Novo anúncio": Meta's minimum daily
// budget for the store's ad account and, with the daily budget and both
// dates, the plan. It needs ads:manage and META_ENABLED (ErrMetaOff). It
// returns a ValidationError on "daily", "start" or "end" with createAd's
// texts, the connection's errors (ErrNotConnected, ErrConnectionIncomplete,
// ads.ErrReconnectNeeded) and Meta's.
func (s *Service) MinimumBudget(ctx context.Context, in BudgetQuery) (MinimumBudgetView, error) {
	if _, err := s.manager(ctx); err != nil {
		return MinimumBudgetView{}, err
	}
	l, err := s.connected(ctx)
	if err != nil {
		return MinimumBudgetView{}, err
	}
	minimum, err := s.minimum(ctx, l)
	if err != nil {
		return MinimumBudgetView{}, err
	}
	view := MinimumBudgetView{Minimum: minimum}
	if in.Daily == nil || in.Start.IsZero() || in.End.IsZero() {
		return view, nil
	}
	plan, err := s.planOf(ctx, *in.Daily, minimum, in)
	if err != nil {
		return MinimumBudgetView{}, renameFields(err, map[string]string{
			"dailyBudget": "daily", "schedule.start": "start", "schedule.end": "end",
		})
	}
	view.Plan = &plan
	return view, nil
}

// planOf checks the query as createAd checks the form and returns its plan.
func (s *Service) planOf(ctx context.Context, daily int64, minimum shared.Money, in BudgetQuery) (Plan, error) {
	loc, err := s.d.Store.Location(ctx)
	if err != nil {
		return Plan{}, fmt.Errorf("read the store's time zone: %w", err)
	}
	money, err := shared.NewMoney(daily, ads.Currency)
	if err != nil {
		return Plan{}, invalid("dailyBudget", "Informe o orçamento por dia.")
	}
	b, budgetErr := ads.NewBudget(money, minimum)
	sched, schedErr := schedule(in.Start, in.End, shared.DateOf(s.d.Clock.Now(), loc))
	if err := shared.MergeValidation(budgetErr, schedErr); err != nil {
		return Plan{}, err
	}
	p, ok, err := planFor(b, sched)
	if err != nil || !ok {
		return Plan{}, err
	}
	return p, nil
}

// planFor is the plan of a budget over a schedule, with false for a
// schedule with no end.
func planFor(b ads.Budget, sched ads.Schedule) (Plan, bool, error) {
	if !sched.HasEnd() {
		return Plan{}, false, nil
	}
	total, err := b.Total(sched.Days())
	if err != nil {
		return Plan{}, false, err
	}
	return Plan{Days: sched.Days(), Total: total}, true, nil
}

// schedule returns the dates as a Schedule whose start is today or later.
func schedule(start, end, today shared.CivilDate) (ads.Schedule, error) {
	sched, err := ads.NewSchedule(start, end)
	if err != nil {
		return ads.Schedule{}, err
	}
	if start.Before(today) {
		return ads.Schedule{}, invalid("schedule.start", "O início não pode ser antes de hoje.")
	}
	return sched, nil
}

// minimum returns Meta's minimum daily budget of the store's ad account,
// kept MinimumBudgetTTL under a key of the store and the account. A cache
// that fails is a miss (backend/CLAUDE.md, Redis).
func (s *Service) minimum(ctx context.Context, l linked) (shared.Money, error) {
	account := l.conn.Choice().AdAccount.ID
	key, keyErr := appshared.TenantKey(l.conn.Tenant(), "ads", "minimum-budget", account)
	var cents int64
	if keyErr == nil {
		if hit, err := s.d.Cache.Get(ctx, key, &cents); err == nil && hit && cents > 0 {
			return shared.NewMoney(cents, ads.Currency)
		}
	}
	m, err := s.d.Publisher.MinimumBudget(ctx, l.access, account)
	if err != nil {
		return shared.Money{}, s.metaFailed(ctx, l.conn, fmt.Errorf("read the minimum budget: %w", err))
	}
	if m.Currency() != ads.Currency {
		return shared.Money{}, fmt.Errorf("meta answered a minimum budget in %s: %w", m.Currency(), ErrMetaUnavailable)
	}
	if keyErr == nil {
		_ = s.d.Cache.Set(ctx, key, m.Cents(), MinimumBudgetTTL) // a cache that fails only costs a call to Meta
	}
	return m, nil
}

// invalid is a ValidationError on one field.
func invalid(field, message string) error {
	return shared.NewValidationError(shared.FieldError{Field: field, Message: message})
}

// renameFields returns err with its fields renamed by names, for a query
// whose parameters are named apart from the form's.
func renameFields(err error, names map[string]string) error {
	var ve *shared.ValidationError
	if !errors.As(err, &ve) {
		return err
	}
	fields := make([]shared.FieldError, 0, len(ve.Fields))
	for _, f := range ve.Fields {
		if n, ok := names[f.Field]; ok {
			f.Field = n
		}
		fields = append(fields, f)
	}
	return shared.NewValidationError(fields...)
}
