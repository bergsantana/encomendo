package charge

import (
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

// maxAmountCents bounds every amount a charge takes: the catalog's bound
// (R$ 1.000.000.000,00), so every product below fits in 128 bits and every
// quotient in int64.
const maxAmountCents int64 = 100_000_000_000

// basisPoints is 100%.
const basisPoints = 10_000

// PayableOnline reports whether amount may be paid online: at least
// MinOnlineCents and within the catalog's bound.
func PayableOnline(amount shared.Money) bool {
	return amount.Cents() >= MinOnlineCents && amount.Cents() <= maxAmountCents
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
// configuration (the user's answer 21). Anticipation is not in them: its
// rates are AnticipationRates (ADR 0048 choice F). The zero Rates is not
// usable; build one with NewRates.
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
