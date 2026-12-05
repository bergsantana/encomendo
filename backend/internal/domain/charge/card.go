package charge

import (
	"fmt"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// CardTerms is how a store prices a card: the provider's card rates, who
// pays the installment cost ("Juros do parcelamento", ADR 0039 section 3),
// whether "Antecipação automática do cartão" is on, who pays it and what
// it costs ("Taxa de antecipação", ADR 0048 choice H). The anticipation
// payer and rates count only while Anticipation is on: the setting is kept
// while anticipation is off, and has no effect then (ADR 0048 section 5).
type CardTerms struct {
	Rates             Rates
	InstallmentCost   InstallmentCost
	Anticipation      bool
	AnticipationPayer AnticipationPayer
	AnticipationRates AnticipationRates
}

// NoInterest reports whether a card is "sem juros": only when the store
// pays both the installment cost and anticipation (ADR 0048 section 5).
func (t CardTerms) NoInterest() bool {
	return t.InstallmentCost == InstallmentCostStore && !t.clientPaysAnticipation()
}

func (t CardTerms) clientPaysAnticipation() bool {
	return t.Anticipation && t.AnticipationPayer == AnticipationPayerClient
}

// check returns a ValidationError on "installmentCost" for an unknown
// setting, and on "anticipationPayer" for an unknown one while
// anticipation is on.
func (t CardTerms) check() error {
	var errs []error
	if !t.InstallmentCost.Valid() {
		errs = append(errs, fieldError("installmentCost", msgInstallmentCost))
	}
	if t.Anticipation && !t.AnticipationPayer.Valid() {
		errs = append(errs, fieldError("anticipationPayer", msgAnticipationPayer))
	}
	return shared.MergeValidation(errs...)
}

// CardOffer is the card line on a product of the store page ("Parcelamento
// no cartão", ADR 0037): "ou {Count}x de R$ {Installment} sem juros" when the
// store pays both the installment cost and anticipation, "ou até {Count}x
// no cartão" otherwise (ADR 0048 section 5). Installment is zero in the
// second case: what the client pays then depends on the store's rates,
// which the page never shows.
type CardOffer struct {
	Count       int
	NoInterest  bool
	Installment shared.Money // each installment, only when NoInterest
}

// OfferCard returns the card line for a product priced price, and false when
// there is none: a price that cannot be paid online, terms with an unknown
// setting, or a price that does not split in at least two installments.
// The count is MaxInstallmentsFor(price). Cents the division leaves go on
// the first installment (InstallmentLines), so Installment is the others'.
// The terms' rates are not read: the line names no surcharge.
func OfferCard(price shared.Money, terms CardTerms) (CardOffer, bool) {
	if !PayableOnline(price) || terms.check() != nil {
		return CardOffer{}, false
	}
	n := MaxInstallmentsFor(price)
	if n < 2 {
		return CardOffer{}, false
	}
	out := CardOffer{Count: n, NoInterest: terms.NoInterest()}
	if out.NoInterest {
		out.Installment = money(price.Cents()/int64(n), price.Currency())
	}
	return out, true
}

// CardCost returns "Acréscimo do cartão" (ADR 0039 section 3, ADR 0048
// section 5): what the client pays on top of amount for a card in
// installments, one line whatever its parts.
//
// The card is grossed up so the store keeps what it would keep on amount
// paid at once, less what it chose to absorb. With r1 the 1x percent, rN
// the percent for n installments and f the fixed fee, the store keeps
// gross × (1 − rN − a) − f, which is set to amount × (1 − base) − f. The
// fixed fee is charged once per charge in both, so it cancels, and
//
//	gross = ⌈amount × (10000 − base) ÷ (10000 − rN − a)⌉ cents (r in basis points)
//	CardCost = gross − amount
//
// where base is min(r1, rN) when the client pays the installment cost and
// rN when the store does, and a is anticipation's share, r(n) × (n + 1) ÷
// 2 (AnticipationEstimate), when anticipation is on and the client pays
// it, else 0. Both sides are doubled so a stays in integers. base takes
// the smaller of r1 and rN because a band cheaper than 1x leaves the
// client nothing to pay for it, never a discount (ADR 0039). So with the
// store paying both, in 1x without anticipation, or on a band cheaper
// than 1x, the cost is zero; a 1x card carries one only for anticipation.
//
// Rounding up keeps the store whole to the cent of the exact formula (how
// the provider rounds its own fees may still move it by a cent); the store
// absorbs any gap between the estimate and what the provider takes. It
// returns a ValidationError on "installments" out of 1 to 12 or on an
// unknown setting (CardTerms), ErrInvalidRates for the zero Rates or a
// card rate that leaves no room for anticipation's share,
// ErrInvalidAnticipationRates for zero anticipation rates the client
// would pay, and shared.ErrInvalid for a negative amount or one above the
// catalog's bound.
func CardCost(amount shared.Money, installments int, terms CardTerms) (shared.Money, error) {
	if err := checkCard(amount, installments, terms); err != nil {
		return shared.Money{}, err
	}
	r1, ok1 := terms.Rates.BasisPoints(1)
	rn, okN := terms.Rates.BasisPoints(installments)
	if !ok1 || !okN {
		return shared.Money{}, ErrInvalidRates
	}
	var share int64 // twice anticipation's share, when the client pays it
	if terms.clientPaysAnticipation() {
		if !terms.AnticipationRates.valid() {
			return shared.Money{}, ErrInvalidAnticipationRates
		}
		share = terms.AnticipationRates.doubledShare(installments)
	}
	base := rn
	if terms.InstallmentCost == InstallmentCostClient {
		base = min(r1, rn)
	}
	// rN < 10000 (NewRates) and share ≤ 5200, so den is at least
	// 2 − 5200; it is positive for every real card rate (below 74%).
	den := 2*int64(basisPoints-rn) - share
	if den <= 0 {
		return shared.Money{}, fmt.Errorf("%w: card rate %d and anticipation leave nothing", ErrInvalidRates, rn)
	}
	// amount ≤ 10^11 and the factor ≤ 20000, so gross ≤ 2 × 10^15 fits.
	gross := mulDivCeil(amount.Cents(), 2*int64(basisPoints-base), den)
	return money(gross-amount.Cents(), amount.Currency()), nil
}

func checkCard(amount shared.Money, installments int, terms CardTerms) error {
	if amount.Cents() < 0 || amount.Cents() > maxAmountCents {
		return fmt.Errorf("charge: card amount %v: %w", amount, shared.ErrInvalid)
	}
	var errs []error
	if installments < 1 || installments > MaxInstallments {
		errs = append(errs, fieldError("installments", msgInstallments))
	}
	return shared.MergeValidation(append(errs, terms.check())...)
}

// InstallmentLine is one choice of "Em quantas vezes?": what the client
// pays in Count installments ("3x de R$ 100,00 sem juros", or "3x de R$
// 103,62 (total R$ 310,86)").
type InstallmentLine struct {
	Count int
	// Installment is each installment after the first. First carries the
	// cents the division leaves, so First ≥ Installment and First +
	// Installment × (Count − 1) = Total.
	Installment shared.Money
	First       shared.Money
	Total       shared.Money // amount + CardCost
	CardCost    shared.Money // zero "sem juros"
}

// InstallmentLines returns the lines from 1x to maxCount for amount, as the
// store's terms price them (CardCost). The cents the division leaves go
// on the first installment: Asaas's own split of a totalValue is not
// confirmed yet (sandbox check 5, ADR 0039 section 13), and the adapter
// keeps that assumption. It returns the errors of CardCost, and a
// ValidationError on "installments" for maxCount out of 1 to 12.
func InstallmentLines(amount shared.Money, maxCount int, terms CardTerms) ([]InstallmentLine, error) {
	if maxCount < 1 || maxCount > MaxInstallments {
		return nil, fieldError("installments", msgInstallments)
	}
	lines := make([]InstallmentLine, 0, maxCount)
	for n := 1; n <= maxCount; n++ {
		cost, err := CardCost(amount, n, terms)
		if err != nil {
			return nil, err
		}
		total := amount.Cents() + cost.Cents()
		each := total / int64(n)
		lines = append(lines, InstallmentLine{
			Count: n, Installment: money(each, amount.Currency()), First: money(total-each*int64(n-1), amount.Currency()),
			Total: money(total, amount.Currency()), CardCost: cost,
		})
	}
	return lines, nil
}
