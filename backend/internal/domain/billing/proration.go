package billing

import (
	"fmt"

	"github.com/bergsantana/encomendo/backend/internal/domain/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// MinInvoiceCents is the smallest invoice Asaas takes, R$ 5,00, as the
// charge context assumes it (charge.MinOnlineCents). A proration below it
// is waived (ADR 0049 section 4).
const MinInvoiceCents = charge.MinOnlineCents

// ProrationInput is an upgrade to price: the old and new prices of one
// period of the same cycle, the days left in the current period and its
// length, and whether the next period's renewal is already paid.
type ProrationInput struct {
	From, To       shared.Money
	DaysLeft       int
	DaysInPeriod   int
	NextPeriodPaid bool
}

// Proration is what an upgrade asks at once.
type Proration struct {
	// Amount is the proration invoice's amount: zero when Waived.
	Amount shared.Money
	// Waived reports that the amount came out below MinInvoiceCents, so no
	// invoice is issued: "Sem cobrança extra: a diferença é menor que R$
	// 5,00."
	Waived bool
}

// Prorate prices an upgrade by days (ADR 0049 section 4):
//
//	⌊(To − From) × DaysLeft ÷ DaysInPeriod⌋ + (To − From when NextPeriodPaid)
//
// rounded down, so the Dono never pays for a part of a day, and waived
// below MinInvoiceCents. The second term pays the difference for the next
// period, whose renewal was paid at the old price. Básico mensal →
// Profissional mensal with 20 of 30 days left is 6000 × 20 ÷ 30 = R$
// 40,00. It returns shared.ErrInvalid unless To is above From in the same
// currency, both within the catalogue's bound, DaysInPeriod is positive and
// DaysLeft is 0 to DaysInPeriod.
func Prorate(in ProrationInput) (Proration, error) {
	if err := in.check(); err != nil {
		return Proration{}, err
	}
	diff := in.To.Cents() - in.From.Cents()
	cents := diff * int64(in.DaysLeft) / int64(in.DaysInPeriod)
	if in.NextPeriodPaid {
		cents += diff
	}
	if cents < MinInvoiceCents {
		return Proration{Amount: brl(0, in.To.Currency()), Waived: true}, nil
	}
	return Proration{Amount: brl(cents, in.To.Currency())}, nil
}

func (in ProrationInput) check() error {
	switch {
	case in.From.Currency() != in.To.Currency() || in.From.Currency() == "":
		return fmt.Errorf("billing: prorate %v to %v: %w", in.From, in.To, shared.ErrInvalid)
	case in.From.Cents() < 0 || in.To.Cents() <= in.From.Cents() || in.To.Cents() > maxPriceCents:
		return fmt.Errorf("billing: prorate %v to %v is not an upgrade: %w", in.From, in.To, shared.ErrInvalid)
	case in.DaysInPeriod < 1 || in.DaysLeft < 0 || in.DaysLeft > in.DaysInPeriod:
		return fmt.Errorf("billing: prorate %d of %d days: %w", in.DaysLeft, in.DaysInPeriod, shared.ErrInvalid)
	}
	return nil
}

// brl builds an amount in a currency the caller already holds as valid; a
// zero Money when it isn't, which the callers' own checks reach first.
func brl(cents int64, currency string) shared.Money {
	m, err := shared.NewMoney(cents, currency)
	if err != nil {
		return shared.Money{}
	}
	return m
}
