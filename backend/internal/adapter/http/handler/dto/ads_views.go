package dto

import (
	"time"

	appads "github.com/bergsantana/encomendo/backend/internal/app/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// AdBudgetPlan is the AdBudgetPlan schema: "Até R$ {total} em {n} dias".
type AdBudgetPlan struct {
	Days  int          `json:"days"`
	Total shared.Money `json:"total"`
}

func newPlan(p *appads.Plan) *AdBudgetPlan {
	if p == nil {
		return nil
	}
	return &AdBudgetPlan{Days: p.Days, Total: p.Total}
}

// MinimumBudget is the MinimumBudget schema.
type MinimumBudget struct {
	Minimum shared.Money  `json:"minimum"`
	Plan    *AdBudgetPlan `json:"plan,omitempty"`
}

// NewMinimumBudget maps the minimum and the plan.
func NewMinimumBudget(v appads.MinimumBudgetView) MinimumBudget {
	return MinimumBudget{Minimum: v.Minimum, Plan: newPlan(v.Plan)}
}

// MetaCity is the MetaCity schema.
type MetaCity struct {
	Key    string `json:"key"`
	Name   string `json:"name"`
	Region string `json:"region"`
}

// MetaCities is the MetaCities schema, never null.
type MetaCities struct {
	Items []MetaCity `json:"items"`
}

// NewMetaCities maps the cities.
func NewMetaCities(list []appads.City) MetaCities {
	out := MetaCities{Items: make([]MetaCity, 0, len(list))}
	for _, c := range list {
		out.Items = append(out.Items, MetaCity{Key: c.Key, Name: c.Name, Region: c.Region})
	}
	return out
}

// AdKeyResult is the AdKeyResult schema.
type AdKeyResult struct {
	Metric string `json:"metric"`
	Count  int64  `json:"count"`
}

// AdDay is the AdDay schema: one day of Meta's results.
type AdDay struct {
	Day           shared.CivilDate `json:"day"`
	Spend         shared.Money     `json:"spend"`
	Reach         int64            `json:"reach"`
	Impressions   int64            `json:"impressions"`
	Clicks        int64            `json:"clicks"`
	Conversations int64            `json:"conversations"`
	Leads         int64            `json:"leads"`
}

// AdTotals is the AdTotals schema; Reach only where it is Meta's own count.
type AdTotals struct {
	Spend         shared.Money `json:"spend"`
	Reach         *int64       `json:"reach,omitempty"`
	Impressions   int64        `json:"impressions"`
	Clicks        int64        `json:"clicks"`
	Conversations int64        `json:"conversations"`
	Leads         int64        `json:"leads"`
	// Orders and OrdersValue are "Pedidos" and "Valor dos pedidos", from
	// Encomendo's own orders (ADR 0043, phase 4).
	Orders      int64        `json:"orders"`
	OrdersValue shared.Money `json:"ordersValue"`
}

func newTotals(t ads.Totals, o appads.OrderTotals) AdTotals {
	out := AdTotals{
		Spend: t.Spend, Impressions: t.Impressions, Clicks: t.Clicks, Conversations: t.Conversations, Leads: t.Leads,
		Orders: o.Count, OrdersValue: o.Value,
	}
	out.OrdersValue = *orderValue(o.Value)
	if t.HasReach {
		reach := t.Reach
		out.Reach = &reach
	}
	return out
}

// AdResults is the AdResults schema: the days of a period, oldest first.
type AdResults struct {
	From   shared.CivilDate `json:"from"`
	To     shared.CivilDate `json:"to"`
	Days   []AdDay          `json:"days"`
	Totals AdTotals         `json:"totals"`
}

func newResults(v appads.ResultsView) AdResults {
	out := AdResults{From: v.From, To: v.To, Days: make([]AdDay, 0, len(v.Days)), Totals: newTotals(v.Totals, v.Orders)}
	for _, d := range v.Days {
		out.Days = append(out.Days, AdDay{
			Day: d.Day, Spend: d.Spend, Reach: d.Reach, Impressions: d.Impressions, Clicks: d.Clicks,
			Conversations: d.Conversations, Leads: d.Leads,
		})
	}
	return out
}

// AdSummary is the AdSummary schema: one row of "Anúncios". Staff data,
// never on the store page (rule 7).
type AdSummary struct {
	ID     shared.ID `json:"id"`
	Name   string    `json:"name"`
	Kind   string    `json:"kind"`
	Target AdTarget  `json:"target"`
	Status string    `json:"status"`
	Issue  string    `json:"issue,omitempty"`
	// PausedFor is written for a paused ad the system paused (ADR 0049
	// section 9): "Pausado: o plano Básico não inclui anúncios" or
	// "Pausado: a loja está suspensa".
	PausedFor   string       `json:"pausedFor,omitempty"`
	DailyBudget shared.Money `json:"dailyBudget"`
	Schedule    AdSchedule   `json:"schedule"`
	SpendToday  shared.Money `json:"spendToday"`
	SpendTotal  shared.Money `json:"spendTotal"`
	KeyResult   AdKeyResult  `json:"keyResult"`
	// Orders and OrdersValue are a row's whole-life "Pedidos"; the Ad
	// schema carries them in its totals instead, so NewAd leaves them out.
	Orders           *int64        `json:"orders,omitempty"`
	OrdersValue      *shared.Money `json:"ordersValue,omitempty"`
	ResultsUpdatedAt *time.Time    `json:"resultsUpdatedAt,omitempty"`
	CreatedAt        time.Time     `json:"createdAt"`
	Version          int           `json:"version"`
}

// NewAdSummary maps one row.
func NewAdSummary(v appads.AdSummary) AdSummary {
	return AdSummary{
		ID: v.ID, Name: v.Name, Kind: string(v.Kind), Target: newAdTarget(v.Target), Status: string(v.Status),
		Issue: string(v.Issue), PausedFor: string(v.PausedFor), DailyBudget: v.DailyBudget, Schedule: newAdSchedule(v.Schedule), SpendToday: v.SpendToday,
		SpendTotal: v.SpendTotal, KeyResult: AdKeyResult{Metric: string(v.KeyResult.Metric), Count: v.KeyResult.Count},
		Orders: &v.Orders.Count, OrdersValue: orderValue(v.Orders.Value),
		ResultsUpdatedAt: timeOrNil(v.ResultsUpdatedAt), CreatedAt: v.CreatedAt.UTC(), Version: v.Version,
	}
}

// AdPage is the AdPage schema.
type AdPage struct {
	Items      []AdSummary `json:"items"`
	NextCursor string      `json:"nextCursor,omitempty"`
}

// NewAdPage maps one page of "Anúncios".
func NewAdPage(p shared.Page[appads.AdSummary]) AdPage {
	out := AdPage{Items: make([]AdSummary, 0, len(p.Items)), NextCursor: p.NextCursor}
	for _, v := range p.Items {
		out.Items = append(out.Items, NewAdSummary(v))
	}
	return out
}

// Ad is the Ad schema: one ad with its results. Staff data, never on the
// store page (rule 7).
type Ad struct {
	AdSummary
	RejectionReason    string        `json:"rejectionReason,omitempty"`
	Photo              AdPhoto       `json:"photo"`
	Text               string        `json:"text"`
	Headline           string        `json:"headline,omitempty"`
	WelcomeMessage     string        `json:"welcomeMessage,omitempty"`
	LeadForm           *AdLeadForm   `json:"leadForm,omitempty"`
	Area               AdArea        `json:"area"`
	Plan               *AdBudgetPlan `json:"plan,omitempty"`
	Totals             AdTotals      `json:"totals"`
	Results            AdResults     `json:"results"`
	BudgetChangesLeft  int           `json:"budgetChangesLeft"`
	NextBudgetChangeAt *time.Time    `json:"nextBudgetChangeAt,omitempty"`
	CreatedBy          Actor         `json:"createdBy"`
	UpdatedAt          time.Time     `json:"updatedAt"`
	// EndedAt is written for an ended ad only ("Encerrado em {data}").
	EndedAt *time.Time `json:"endedAt,omitempty"`
}

// NewAd maps one ad. The rejection reason is written for a rejected ad
// only, the kind's own fields for their kind only.
func NewAd(v appads.AdView) Ad {
	out := Ad{
		AdSummary: NewAdSummary(v.AdSummary), Photo: newAdPhoto(v.Photo), Text: v.Text,
		Headline: v.Creative.Headline, WelcomeMessage: v.Creative.WelcomeMessage,
		Area: AdArea{CityKey: v.Area.CityKey(), CityName: v.Area.Name(), Region: v.Area.Region(), RadiusKm: v.Area.RadiusKm()},
		Plan: newPlan(v.Plan), Totals: newTotals(v.Totals, v.Orders), Results: newResults(v.Results),
		BudgetChangesLeft: v.BudgetChangesLeft, NextBudgetChangeAt: timeOrNil(v.NextBudgetChangeAt),
		CreatedBy: Actor{ID: v.CreatedBy.ID, Name: v.CreatedBy.Name}, UpdatedAt: v.UpdatedAt.UTC(),
	}
	out.Orders, out.OrdersValue = nil, nil
	if v.Status == ads.StatusRejected {
		out.RejectionReason = v.RejectionReason
	}
	if v.Status == ads.StatusEnded {
		out.EndedAt = timeOrNil(v.EndedAt)
	}
	if f := v.Creative.LeadForm; f != nil && v.Kind == ads.KindLeadForm {
		out.LeadForm = &AdLeadForm{AsksEmail: f.AsksEmail, AsksOptIn: f.AsksOptIn}
	}
	return out
}

// orderValue is "Valor dos pedidos": zero reais, never null, for an ad with
// no orders.
func orderValue(m shared.Money) *shared.Money {
	if m.Currency() == "" {
		m = ads.ZeroTotals().Spend
	}
	return &m
}
