package charge

import (
	"fmt"
	"math/bits"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// MinOnlineCents is the smallest amount paid online: R$ 5,00, the
// provider's minimum as assumed until the sandbox checks it (ADR 0039
// section 13). Below it the store page shows the manual flow, and "Cobrar
// pelo Asaas" is disabled with the reason.
const MinOnlineCents int64 = 500

// MaxInstallments is the most installments a card takes (the user's answer
// 3).
const MaxInstallments = 12

// MinInstallmentCents is the least one installment of a card may be, R$
// 5,00, the card's usual minimum as assumed until the sandbox checks it
// (ADR 0039 section 13). It limits how many installments an amount is
// offered in (MaxInstallmentsFor).
const MinInstallmentCents int64 = 500

// MaxInstallmentsFor returns the most installments amount may be paid in:
// MaxInstallments, fewer when an installment would fall under
// MinInstallmentCents, and 1 for the smallest amounts. The installments of
// an amount that carries a card cost are larger, so counting on the amount
// alone is the safe side.
func MaxInstallmentsFor(amount shared.Money) int {
	if amount.Cents() <= 0 {
		return 1
	}
	n := amount.Cents() / MinInstallmentCents
	return int(clamp(n, 1, MaxInstallments))
}

// CardOffer is the card line on a product of the store page ("Parcelamento
// no cartão", ADR 0037): "ou {Count}x de R$ {Installment} sem juros" when the
// store pays the installment cost, "ou até {Count}x no cartão" when the
// client does. Installment is zero in the second case: what the client
// pays then depends on the store's rates, which the page never shows.
type CardOffer struct {
	Count       int
	NoInterest  bool
	Installment shared.Money // each installment, only when NoInterest
}

// OfferCard returns the card line for a product priced price, and false when
// there is none: a price that cannot be paid online, or one that does not
// split in at least two installments. The count is MaxInstallmentsFor(price).
// Cents the division leaves go on the first installment (InstallmentLines),
// so Installment is the others'.
func OfferCard(price shared.Money, who InstallmentCost) (CardOffer, bool) {
	if !PayableOnline(price) || !who.Valid() {
		return CardOffer{}, false
	}
	n := MaxInstallmentsFor(price)
	if n < 2 {
		return CardOffer{}, false
	}
	out := CardOffer{Count: n, NoInterest: who == InstallmentCostStore}
	if out.NoInterest {
		out.Installment = money(price.Cents()/int64(n), price.Currency())
	}
	return out, true
}

// maxAmountCents bounds every amount a charge takes: the catalog's bound
// (R$ 1.000.000.000,00), so every product below fits in 128 bits and every
// quotient in int64.
const maxAmountCents int64 = 100_000_000_000

// feeBasisPoints is the Taxa do Encomendo, 1% (the user's answer 6).
const feeBasisPoints = 100

// basisPoints is 100%.
const basisPoints = 10_000

// PayableOnline reports whether amount may be paid online: at least
// MinOnlineCents and within the catalog's bound.
func PayableOnline(amount shared.Money) bool {
	return amount.Cents() >= MinOnlineCents && amount.Cents() <= maxAmountCents
}

// Fee returns the Taxa do Encomendo on what the client pays: 1% of paid,
// card cost and frete included, in cents, rounded half up (ADR 0039 section
// 4). Encomendo computes it, so the split is a fixed value known before the
// payment and never depends on the provider's net amount. It is zero for an
// amount that is not above zero.
func Fee(paid shared.Money) shared.Money {
	if paid.Cents() <= 0 {
		return money(0, paid.Currency())
	}
	return money(mulDivHalfUp(paid.Cents(), feeBasisPoints, basisPoints), paid.Currency())
}

// FeeRefundSpec is one refund of an attempt, for FeeRefund. Every amount is
// in one currency and measured as Paid is: the amount towards the order of
// an attempt (a card with a card cost is refunded whole, so a partial
// refund never meets one).
type FeeRefundSpec struct {
	Fee            shared.Money // the attempt's fee
	FeeRefunded    shared.Money // the fee already returned by earlier refunds
	Paid           shared.Money // what refunds are measured against
	RefundedBefore shared.Money // refunded by earlier refunds
	Refund         shared.Money // this refund
}

// FeeRefund returns the part of the Taxa do Encomendo a refund gives back
// (ADR 0039 section 14, the user's answer 17): fee × refunded ÷ paid,
// rounded half up, counted on everything refunded so far and less the fee
// already returned. Counting it cumulatively means the parts of several
// partial refunds add up to exactly the fee once everything went back, and
// it is never above the fee not yet refunded, nor below zero. Refunds are
// taken as at most what was paid.
func FeeRefund(s FeeRefundSpec) shared.Money {
	currency := s.Fee.Currency()
	left := s.Fee.Cents() - s.FeeRefunded.Cents()
	paid := s.Paid.Cents()
	if left <= 0 || paid <= 0 || s.Refund.Cents() <= 0 {
		return money(0, currency)
	}
	refunded := clamp(s.RefundedBefore.Cents()+s.Refund.Cents(), 0, paid)
	due := mulDivHalfUp(clamp(s.Fee.Cents(), 0, paid), refunded, paid) - s.FeeRefunded.Cents()
	return money(clamp(due, 0, left), currency)
}

// InstallmentCost says who pays what the provider charges for card
// installments ("Juros do parcelamento"; ADR 0039 section 3). The values
// are part of the API contract.
type InstallmentCost string

// The installment cost settings.
const (
	// InstallmentCostStore: "A loja paga (parcelado sem juros)". The client
	// pays the amount whatever the installments.
	InstallmentCostStore InstallmentCost = "store"
	// InstallmentCostClient: "O cliente paga (o valor da parcela aumenta)".
	InstallmentCostClient InstallmentCost = "client"
)

// Valid reports whether c is a known setting.
func (c InstallmentCost) Valid() bool { return c == InstallmentCostStore || c == InstallmentCostClient }

// RateBand is one band of the provider's card rates: the percent charged,
// in basis points (299 is 2,99%), on cards of up to UpTo installments and
// more than the previous band's.
type RateBand struct {
	UpTo        int
	BasisPoints int
}

// Rates is the provider's card rates for one store: a percent per band of
// installments and a fixed fee per charge, as Asaas charges them (2,99% in
// 1x, 3,49% in 2 to 6x, 3,99% in 7 to 12x, plus R$ 0,49). They come from
// the store's account when the provider gives them, else from the server's
// configuration (the user's answer 21). Anticipation is not in them (the
// user's answer 16). The zero Rates is not usable; build one with NewRates.
type Rates struct {
	bands      []RateBand
	fixedCents int64
}

// NewRates returns rates of bands, in order, and a fixed fee per charge in
// cents. It returns ErrInvalidRates unless the bands' UpTo rise strictly
// from at least 1 to exactly MaxInstallments, every percent is 0 to 99,99%
// and the fixed fee is not negative.
func NewRates(bands []RateBand, fixedCents int64) (Rates, error) {
	if len(bands) == 0 || fixedCents < 0 || bands[len(bands)-1].UpTo != MaxInstallments {
		return Rates{}, ErrInvalidRates
	}
	prev := 0
	for _, b := range bands {
		if b.UpTo <= prev || b.BasisPoints < 0 || b.BasisPoints >= basisPoints {
			return Rates{}, ErrInvalidRates
		}
		prev = b.UpTo
	}
	return Rates{bands: append([]RateBand(nil), bands...), fixedCents: fixedCents}, nil
}

// Bands returns the rate bands, as a new slice.
func (r Rates) Bands() []RateBand { return append([]RateBand(nil), r.bands...) }

// FixedCents returns the provider's fixed fee per card charge.
func (r Rates) FixedCents() int64 { return r.fixedCents }

// BasisPoints returns the percent charged on a card in n installments, and
// false when n is out of 1 to MaxInstallments or the rates are the zero
// value.
func (r Rates) BasisPoints(n int) (int, bool) {
	if n < 1 || n > MaxInstallments {
		return 0, false
	}
	for _, b := range r.bands {
		if n <= b.UpTo {
			return b.BasisPoints, true
		}
	}
	return 0, false
}

// CardCost returns "Acréscimo do cartão" (ADR 0039 section 3): what the
// client pays on top of amount for a card in installments.
//
// It is zero when the store pays the installment cost, and in 1x. When the
// client pays, the card is grossed up so the store keeps what it would keep
// on amount paid at once. With r1 the 1x percent, rN the percent for n
// installments and f the fixed fee, the store keeps amount × (1 − r1) − f
// in 1x and gross × (1 − rN) − f in n installments. The fixed fee is
// charged once per charge in both, so it cancels, and
//
//	gross = ⌈amount × (10000 − r1) ÷ (10000 − rN)⌉ cents (r in basis points)
//	CardCost = gross − amount
//
// Rounding up keeps the store whole to the cent of the exact formula (how
// the provider rounds its own fee may still move it by a cent). A band
// cheaper than 1x gives zero, never a discount. Anticipation is the
// store's choice and cost and is never in it (the user's answer 16). It
// returns a ValidationError on "installments" out of 1 to 12 or on
// "installmentCost" for an unknown setting, ErrInvalidRates for the zero
// Rates, and ErrInvalid for a negative amount or one above the catalog's
// bound.
func CardCost(amount shared.Money, installments int, rates Rates, who InstallmentCost) (shared.Money, error) {
	if err := checkCard(amount, installments, who); err != nil {
		return shared.Money{}, err
	}
	r1, ok1 := rates.BasisPoints(1)
	rn, okN := rates.BasisPoints(installments)
	if !ok1 || !okN {
		return shared.Money{}, ErrInvalidRates
	}
	if who == InstallmentCostStore || installments == 1 || rn <= r1 {
		return money(0, amount.Currency()), nil
	}
	gross := mulDivCeil(amount.Cents(), int64(basisPoints-r1), int64(basisPoints-rn))
	return money(gross-amount.Cents(), amount.Currency()), nil
}

func checkCard(amount shared.Money, installments int, who InstallmentCost) error {
	if amount.Cents() < 0 || amount.Cents() > maxAmountCents {
		return fmt.Errorf("charge: card amount %v: %w", amount, shared.ErrInvalid)
	}
	var errs []error
	if installments < 1 || installments > MaxInstallments {
		errs = append(errs, fieldError("installments", msgInstallments))
	}
	if !who.Valid() {
		errs = append(errs, fieldError("installmentCost", msgInstallmentCost))
	}
	return shared.MergeValidation(errs...)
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
// store's setting prices them (CardCost). The cents the division leaves go
// on the first installment: Asaas's own split of a totalValue is not
// confirmed yet (sandbox check 5, ADR 0039 section 13), and the adapter
// keeps that assumption. It returns the errors of CardCost, and a
// ValidationError on "installments" for maxCount out of 1 to 12.
func InstallmentLines(amount shared.Money, maxCount int, rates Rates, who InstallmentCost) ([]InstallmentLine, error) {
	if maxCount < 1 || maxCount > MaxInstallments {
		return nil, fieldError("installments", msgInstallments)
	}
	lines := make([]InstallmentLine, 0, maxCount)
	for n := 1; n <= maxCount; n++ {
		cost, err := CardCost(amount, n, rates, who)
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

// mulDivHalfUp returns a × b ÷ c rounded half up, for a, b ≥ 0 and c > 0
// whose quotient fits in int64. The product is taken in 128 bits, so a fee
// on the largest amount never overflows.
func mulDivHalfUp(a, b, c int64) int64 {
	q, r := mulDiv(a, b, c)
	if 2*r >= uint64(c) { //nolint:gosec // c > 0, checked by the callers
		q++
	}
	return int64(q) //nolint:gosec // the quotient fits: callers pass b ≤ c or bounded amounts
}

// mulDivCeil returns ⌈a × b ÷ c⌉ under mulDivHalfUp's conditions.
func mulDivCeil(a, b, c int64) int64 {
	q, r := mulDiv(a, b, c)
	if r > 0 {
		q++
	}
	return int64(q) //nolint:gosec // the quotient fits: callers pass bounded amounts
}

func mulDiv(a, b, c int64) (q, r uint64) {
	hi, lo := bits.Mul64(uint64(a), uint64(b)) //nolint:gosec // a, b ≥ 0, checked by the callers
	return bits.Div64(hi, lo, uint64(c))       //nolint:gosec // c > 0 and the quotient fits, so Div64 can't panic
}

func clamp(v, lo, hi int64) int64 { return min(max(v, lo), hi) }

// money builds an amount in a currency the caller already holds as valid;
// a zero Money when it isn't, which the callers' own checks reach first.
func money(cents int64, currency string) shared.Money {
	m, err := shared.NewMoney(cents, currency)
	if err != nil {
		return shared.Money{}
	}
	return m
}
