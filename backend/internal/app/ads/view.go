package ads

import (
	"context"
	"fmt"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// viewOf is the ad as the ad's page shows it: its results of period p (or
// the default), the target's current name, the photo's URL and the author's
// name.
func (s *Service) viewOf(ctx context.Context, a *ads.Ad, p Period) (AdView, error) {
	today, err := s.today(ctx)
	if err != nil {
		return AdView{}, err
	}
	p = p.resolve(today, a.Schedule())
	window, err := s.window(ctx, p)
	if err != nil {
		return AdView{}, err
	}
	var (
		days          []ads.Results
		spent         map[shared.ID]shared.Money
		life, inRange map[shared.ID]OrderTotals
	)
	err = s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		var err error
		if days, err = s.d.Ads.Days(ctx, a.ID(), p.From, p.To); err != nil {
			return err
		}
		if spent, err = s.d.Ads.SpendOn(ctx, []shared.ID{a.ID()}, today); err != nil {
			return err
		}
		if life, err = s.d.Ads.Orders(ctx, []shared.ID{a.ID()}, Window{}); err != nil {
			return err
		}
		inRange, err = s.d.Ads.Orders(ctx, []shared.ID{a.ID()}, window)
		return err
	})
	if err != nil {
		return AdView{}, fmt.Errorf("read the ad's results: %w", err)
	}
	targets, err := s.targetNames(ctx, []*ads.Ad{a})
	if err != nil {
		return AdView{}, err
	}
	v, err := s.baseView(a, targets, spent[a.ID()])
	if err != nil {
		return AdView{}, err
	}
	sum, err := ads.SumDays(days)
	if err != nil {
		return AdView{}, err
	}
	v.Orders = ordersOr0(life[a.ID()])
	v.Results = ResultsView{From: p.From, To: p.To, Days: orEmpty(days), Totals: sum, Orders: ordersOr0(inRange[a.ID()])}
	v.Photo = s.photoView(ctx, a, targets)
	v.CreatedBy = s.actor(ctx, a.CreatedBy())
	return v, nil
}

// baseView is the ad's own part of the view.
func (s *Service) baseView(a *ads.Ad, targets map[shared.ID]TargetFacts, spendToday shared.Money) (AdView, error) {
	now := s.d.Clock.Now()
	plan, hasPlan, err := planFor(a.Budget(), a.Schedule())
	if err != nil {
		return AdView{}, err
	}
	v := AdView{
		AdSummary: summaryOf(a, targets, spendToday), RejectionReason: a.RejectionReason(), Text: a.Text(),
		Creative: a.Creative(), Area: a.Area(), Totals: a.Totals(), BudgetChangesLeft: a.BudgetChangesLeft(now),
		UpdatedAt: a.UpdatedAt(), EndedAt: a.EndedAt(),
	}
	if hasPlan {
		v.Plan = &plan
	}
	if next, ok := a.NextBudgetChangeAt(now); ok {
		v.NextBudgetChangeAt = next
	}
	return v, nil
}

// photoView signs a URL for the ad's photo while it is still the target's,
// or the page's cover; with none, or when storage fails, the view has no
// URL (Meta keeps its own copy).
func (s *Service) photoView(ctx context.Context, a *ads.Ad, targets map[shared.ID]TargetFacts) PhotoView {
	v := PhotoView{Photo: a.Photo()}
	var key string
	if a.Photo().Source == ads.PhotoCatalog {
		for _, ph := range targets[a.Target().ID].Photos {
			if ph.ID == a.Photo().ID {
				key = ph.Key
			}
		}
	} else if facts, err := s.d.Store.Facts(ctx); err == nil && facts.Cover != nil {
		key = facts.Cover.Key
	}
	if key == "" {
		return v
	}
	if url, exp, err := s.d.Photos.SignGet(ctx, key, photoURLTTL); err == nil {
		v.URL, v.ExpiresAt = url, exp
	}
	return v
}

// actor names the staff member; a name that cannot be read is left empty.
func (s *Service) actor(ctx context.Context, id shared.UserID) Actor {
	names, err := s.d.Names.Members(ctx, []shared.UserID{id})
	if err != nil {
		return Actor{ID: id}
	}
	return Actor{ID: id, Name: names[id]}
}

// window is the instants period p's days span in the store's time zone:
// "Pedidos" of a period count the orders placed on its days (ADR 0043,
// phase 4).
func (s *Service) window(ctx context.Context, p Period) (Window, error) {
	loc, err := s.d.Store.Location(ctx)
	if err != nil {
		return Window{}, fmt.Errorf("read the store's time zone: %w", err)
	}
	from, err := time.ParseInLocation(time.DateOnly, p.From.String(), loc)
	if err != nil {
		return Window{}, fmt.Errorf("start of %s: %w", p.From, err)
	}
	to, err := time.ParseInLocation(time.DateOnly, p.To.AddDays(1).String(), loc)
	if err != nil {
		return Window{}, fmt.Errorf("start of %s: %w", p.To.AddDays(1), err)
	}
	return Window{From: from, To: to}, nil
}
