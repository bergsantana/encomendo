package ads

import (
	"fmt"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Currency is the only currency an ad is bought in: the store's ad account
// is in BRL (ADR 0043).
const Currency = "BRL"

// Budget is what an ad may spend per day, in whole centavos of BRL, which is
// Meta's minor unit for the real. The zero value is not a valid budget.
type Budget struct{ daily shared.Money }

// NewBudget returns a daily budget. It returns a ValidationError on
// "dailyBudget" unless daily is BRL, above zero and not below minimum. The
// minimum comes from Meta's minimum_budgets for the store's ad account and
// is never a constant here. A minimum that is not BRL is a bug and returns
// shared.ErrCurrencyMismatch.
func NewBudget(daily, minimum shared.Money) (Budget, error) {
	if minimum.Currency() != Currency {
		return Budget{}, shared.ErrCurrencyMismatch
	}
	switch {
	case daily.Currency() != Currency:
		return Budget{}, fieldError("dailyBudget", "O orçamento deve ser em reais.")
	case daily.Cents() <= 0:
		return Budget{}, fieldError("dailyBudget", "Informe o orçamento por dia.")
	case daily.Cents() < minimum.Cents():
		return Budget{}, fieldError("dailyBudget", fmt.Sprintf("O orçamento mínimo por dia é %s.", minimum.PtBR()))
	}
	return Budget{daily: daily}, nil
}

// RestoreBudget returns a stored daily budget, which was checked against the
// minimum when it was set: Meta's minimum may have risen since, and the ad
// keeps its budget. It returns ErrInvalidAd unless daily is BRL and above
// zero.
func RestoreBudget(daily shared.Money) (Budget, error) {
	if daily.Currency() != Currency || daily.Cents() <= 0 {
		return Budget{}, fmt.Errorf("%w: daily budget %s", ErrInvalidAd, daily)
	}
	return Budget{daily: daily}, nil
}

// Daily returns the amount per day.
func (b Budget) Daily() shared.Money { return b.daily }

// IsZero reports whether b is the unset value.
func (b Budget) IsZero() bool { return b.daily.Currency() == "" }

// Total returns the most the ad can spend over days days, which the screen
// shows before the store confirms. Meta may overspend a day by 25%, so it is
// the planned amount, not a cap. It returns shared.ErrInvalid when days is
// below 1 and shared.ErrMoneyOverflow when the product does not fit in int64
// cents.
func (b Budget) Total(days int) (shared.Money, error) {
	if days < 1 {
		return shared.Money{}, fmt.Errorf("ads: total of %d days: %w", days, shared.ErrInvalid)
	}
	cents := b.daily.Cents()
	if cents > (1<<63-1)/int64(days) {
		return shared.Money{}, shared.ErrMoneyOverflow
	}
	return shared.NewMoney(cents*int64(days), Currency)
}
