package ads

import (
	"fmt"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Results is what Meta reports for one ad on one day: Gasto, Alcance,
// Impressões, Cliques, Conversas and Contatos. Reach is unique people for the
// day, so days are never summed into a total reach.
type Results struct {
	Day           shared.CivilDate
	Spend         shared.Money
	Reach         int64
	Impressions   int64
	Clicks        int64
	Conversations int64
	Leads         int64
}

// NewResults returns r after checking it. It returns ErrInvalidResults when
// the day is unset, the spend is not BRL or negative, or a count is negative.
func NewResults(r Results) (Results, error) {
	if r.Day.IsZero() {
		return Results{}, fmt.Errorf("%w: day is unset", ErrInvalidResults)
	}
	if r.Spend.Currency() != Currency || r.Spend.IsNegative() {
		return Results{}, fmt.Errorf("%w: spend %s", ErrInvalidResults, r.Spend)
	}
	for name, n := range map[string]int64{
		"reach": r.Reach, "impressions": r.Impressions, "clicks": r.Clicks,
		"conversations": r.Conversations, "leads": r.Leads,
	} {
		if n < 0 {
			return Results{}, fmt.Errorf("%w: %s is negative", ErrInvalidResults, name)
		}
	}
	return r, nil
}

// Totals are the sums of an ad's results. Reach is set only where it is
// Meta's own count of unique people over the whole period (HasReach): reach
// of days is never summed, because one person reached on two days is one
// person (ADR 0043, phase 2).
type Totals struct {
	Spend         shared.Money
	Reach         int64
	HasReach      bool
	Impressions   int64
	Clicks        int64
	Conversations int64
	Leads         int64
}

// ZeroTotals returns the totals of an ad Meta reported nothing for yet.
func ZeroTotals() Totals {
	m, _ := shared.NewMoney(0, Currency) // BRL is a known currency: no error
	return Totals{Spend: m}
}

// SumDays returns the totals of days, with no reach. It returns
// ErrInvalidResults when a day is not BRL or the spend overflows.
func SumDays(days []Results) (Totals, error) {
	t := ZeroTotals()
	for _, d := range days {
		spend, err := t.Spend.Add(d.Spend)
		if err != nil {
			return Totals{}, fmt.Errorf("%w: %w", ErrInvalidResults, err)
		}
		t.Spend = spend
		t.Impressions += d.Impressions
		t.Clicks += d.Clicks
		t.Conversations += d.Conversations
		t.Leads += d.Leads
	}
	return t, nil
}

// NewTotals returns t after checking it as NewResults checks a day: BRL, no
// negative number. It returns ErrInvalidResults otherwise.
func NewTotals(t Totals) (Totals, error) {
	if t.Spend.Currency() != Currency || t.Spend.IsNegative() {
		return Totals{}, fmt.Errorf("%w: spend %s", ErrInvalidResults, t.Spend)
	}
	if t.Reach < 0 || t.Impressions < 0 || t.Clicks < 0 || t.Conversations < 0 || t.Leads < 0 {
		return Totals{}, fmt.Errorf("%w: a total is negative", ErrInvalidResults)
	}
	return t, nil
}

// KeyMetric is the one result a kind is for: Cliques, Conversas or
// Contatos.
type KeyMetric string

// The key metrics (docs/api/openapi.yaml, AdKeyResult).
const (
	MetricClicks        KeyMetric = "clicks"
	MetricConversations KeyMetric = "conversations"
	MetricLeads         KeyMetric = "leads"
)

// KeyResult returns the kind's key metric and its count in t.
func (t Totals) KeyResult(k Kind) (KeyMetric, int64) {
	switch k {
	case KindWhatsApp:
		return MetricConversations, t.Conversations
	case KindLeadForm:
		return MetricLeads, t.Leads
	}
	return MetricClicks, t.Clicks
}
