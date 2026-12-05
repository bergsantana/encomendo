package ads

import (
	"context"
	"fmt"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// The periods of results (ADR 0043, phase 2).
const (
	// DefaultPeriodDays is the default: the last 30 days.
	DefaultPeriodDays = 30
	// MaxPeriodDays is the longest period asked for, both days counted.
	MaxPeriodDays = 91
	// photoURLTTL is how long a photo's signed URL reads.
	photoURLTTL = 15 * time.Minute
)

// reader authorizes a read of ads: ads:read, in the plan, with Meta on.
func (s *Service) reader(ctx context.Context) error {
	if _, err := s.require(ctx, identity.PermAdsRead); err != nil {
		return err
	}
	if s.d.Publisher == nil {
		return ErrMetaOff
	}
	return nil
}

// List reads "Anúncios", newest first (ads:read, META_ENABLED or
// ErrMetaOff). It reads Encomendo only, never Meta, so it works whatever
// state the connection is in. A filter with an unknown status is a
// ValidationError on "status".
func (s *Service) List(ctx context.Context, f ListFilter, page shared.PageRequest) (shared.Page[AdSummary], error) {
	if err := s.reader(ctx); err != nil {
		return shared.Page[AdSummary]{}, err
	}
	if f.Status != "" && !knownStatus(f.Status) {
		return shared.Page[AdSummary]{}, invalid("status", "Escolha uma situação da lista.")
	}
	today, err := s.today(ctx)
	if err != nil {
		return shared.Page[AdSummary]{}, err
	}
	var (
		got    shared.Page[*ads.Ad]
		spent  map[shared.ID]shared.Money
		orders map[shared.ID]OrderTotals
	)
	err = s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		var err error
		if got, err = s.d.Ads.List(ctx, f, page); err != nil {
			return err
		}
		ids := make([]shared.ID, 0, len(got.Items))
		for _, a := range got.Items {
			ids = append(ids, a.ID())
		}
		if spent, err = s.d.Ads.SpendOn(ctx, ids, today); err != nil {
			return err
		}
		orders, err = s.d.Ads.Orders(ctx, ids, Window{})
		return err
	})
	if err != nil {
		return shared.Page[AdSummary]{}, fmt.Errorf("list the ads: %w", err)
	}
	names, err := s.targetNames(ctx, got.Items)
	if err != nil {
		return shared.Page[AdSummary]{}, err
	}
	out := shared.Page[AdSummary]{Items: make([]AdSummary, 0, len(got.Items)), NextCursor: got.NextCursor}
	for _, a := range got.Items {
		sum := summaryOf(a, names, spent[a.ID()])
		sum.Orders = ordersOr0(orders[a.ID()])
		out.Items = append(out.Items, sum)
	}
	return out, nil
}

func knownStatus(st ads.Status) bool {
	switch st {
	case ads.StatusDraft, ads.StatusInReview, ads.StatusActive, ads.StatusPaused, ads.StatusEnded, ads.StatusRejected:
		return true
	}
	return false
}

// targetNames reads the current names of the ads' items and kits.
func (s *Service) targetNames(ctx context.Context, list []*ads.Ad) (map[shared.ID]TargetFacts, error) {
	targets := make([]ads.Target, 0, len(list))
	for _, a := range list {
		if t := a.Target(); t.Kind == ads.TargetItem || t.Kind == ads.TargetKit {
			targets = append(targets, t)
		}
	}
	if len(targets) == 0 {
		return map[shared.ID]TargetFacts{}, nil
	}
	facts, err := s.d.Catalog.Targets(ctx, targets)
	if err != nil {
		return nil, fmt.Errorf("read the ads' targets: %w", err)
	}
	return facts, nil
}

// summaryOf is one row of "Anúncios"; spendToday is zero when absent.
func summaryOf(a *ads.Ad, targets map[shared.ID]TargetFacts, spendToday shared.Money) AdSummary {
	if spendToday.Currency() == "" {
		spendToday = ads.ZeroTotals().Spend
	}
	tot := a.Totals()
	metric, count := tot.KeyResult(a.Kind())
	return AdSummary{
		ID: a.ID(), Name: a.Name(), Kind: a.Kind(), Target: TargetView{Target: a.Target(), Name: targets[a.Target().ID].Name},
		Status: a.Status(), Issue: a.Issue(), PausedFor: pausedFor(a), DailyBudget: a.Budget().Daily(), Schedule: a.Schedule(),
		SpendToday: spendToday, SpendTotal: tot.Spend, KeyResult: KeyResult{Metric: metric, Count: count},
		Orders: ordersOr0(OrderTotals{}), ResultsUpdatedAt: a.ResultsFetchedAt(), CreatedAt: a.CreatedAt(), Version: a.Version(),
	}
}

// Get reads one ad with its results by day (ads:read, META_ENABLED or
// ErrMetaOff), from Encomendo only. The period is both dates or neither: to
// not before from and at most 91 days (ValidationErrors on "to"); without
// them the last 30 days up to today, never before the ad's start. It
// returns ErrAdNotFound for an ad the store does not have.
func (s *Service) Get(ctx context.Context, id shared.ID, p Period) (AdView, error) {
	if err := s.reader(ctx); err != nil {
		return AdView{}, err
	}
	if err := p.check(); err != nil {
		return AdView{}, err
	}
	var a *ads.Ad
	err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		var err error
		a, err = s.d.Ads.ByID(ctx, id)
		return err
	})
	if err != nil {
		return AdView{}, err
	}
	return s.viewOf(ctx, a, p)
}

func (p Period) check() error {
	switch {
	case p.From.IsZero() != p.To.IsZero():
		return invalid("to", "Escolha o início e o fim do período.")
	case p.From.IsZero():
		return nil
	case p.To.Before(p.From):
		return invalid("to", "O fim do período deve ser depois do início.")
	case p.From.DaysUntil(p.To) >= MaxPeriodDays:
		return invalid("to", "Escolha um período de até 90 dias.")
	}
	return nil
}

// resolve returns the period to read: p, or the default up to today.
func (p Period) resolve(today shared.CivilDate, sched ads.Schedule) Period {
	if !p.From.IsZero() {
		return p
	}
	from := today.AddDays(1 - DefaultPeriodDays)
	if from.Before(sched.Start()) {
		from = sched.Start()
	}
	if from.After(today) {
		from = today
	}
	return Period{From: from, To: today}
}

// ordersOr0 is t, or no orders in reais when the ad has none.
func ordersOr0(t OrderTotals) OrderTotals {
	if t.Value.Currency() == "" {
		t.Value = ads.ZeroTotals().Spend
	}
	return t
}

// pausedFor is the cause the screen shows: only on a paused ad, since an ad
// in review keeps its cause until Meta approves it and the poll pauses it.
func pausedFor(a *ads.Ad) ads.PauseCause {
	if a.Status() != ads.StatusPaused {
		return ads.PauseNone
	}
	return a.PausedFor()
}
