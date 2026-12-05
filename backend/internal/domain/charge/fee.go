package charge

import (
	"fmt"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// FeeRate is the Taxa do Encomendo of a store, in basis points (100 is 1%).
// It is the store's own rate, read from tenants.fee_basis_points, which
// only the platform sets until plans arrive (ADR 0048 answer 6, choice E).
// Each attempt keeps the rate it was priced with, so a new rate never
// changes a fee already split.
type FeeRate int

// The bounds of a fee rate, as the column's CHECK holds them (ADR 0048
// choice E).
const (
	// DefaultFeeRate is 1%, the rate of every store until its plan says
	// otherwise, and the rate of every attempt made before ADR 0048.
	DefaultFeeRate FeeRate = 100
	// MinFeeRate is 0,01%: a rate of zero would be an attempt with no
	// split, which ADR 0039 section 4 never makes.
	MinFeeRate FeeRate = 1
	// MaxFeeRate is 10%.
	MaxFeeRate FeeRate = 1000
)

// NewFeeRate returns the rate of bp basis points. It returns
// ErrInvalidFeeRate unless bp is MinFeeRate to MaxFeeRate.
func NewFeeRate(bp int) (FeeRate, error) {
	r := FeeRate(bp)
	if !r.Valid() {
		return 0, fmt.Errorf("%w: %d basis points", ErrInvalidFeeRate, bp)
	}
	return r, nil
}

// Valid reports whether r is MinFeeRate to MaxFeeRate.
func (r FeeRate) Valid() bool { return r >= MinFeeRate && r <= MaxFeeRate }

// BasisPoints returns the rate in basis points.
func (r FeeRate) BasisPoints() int { return int(r) }

// Fee returns the Taxa do Encomendo on what the client pays: rate of paid,
// card cost (with its anticipation part) and frete included, in cents,
// rounded half up (ADR 0039 section 4, ADR 0048 section 4). Encomendo
// computes it, so the split is a fixed value known before the payment and
// never depends on the provider's net amount. It is zero for an amount
// that is not above zero, and for a rate that is not Valid: PriceOf
// refuses such a rate before it prices anything, so no attempt meets it.
func Fee(paid shared.Money, rate FeeRate) shared.Money {
	if paid.Cents() <= 0 || !rate.Valid() {
		return money(0, paid.Currency())
	}
	return money(mulDivHalfUp(paid.Cents(), int64(rate), basisPoints), paid.Currency())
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
// already returned. It reads the attempt's own fee, so the rate the
// attempt was made with is the one returned (ADR 0048 choice E). Counting
// it cumulatively means the parts of several partial refunds add up to
// exactly the fee once everything went back, and it is never above the
// fee not yet refunded, nor below zero. Refunds are taken as at most what
// was paid.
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
