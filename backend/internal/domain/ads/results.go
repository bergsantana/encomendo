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
