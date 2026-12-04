package shipping

import (
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// The limits of the "Remuneração por postagem" (ADR 0040).
const (
	// MaxPostingFeeBasisPoints is 100%: the percent is in hundredths of a
	// percent.
	MaxPostingFeeBasisPoints = 10_000
	// MaxPostingFeeFixedCents is R$ 100,00.
	MaxPostingFeeFixedCents = 10_000

	basisPointsPerUnit = 10_000
)

const (
	msgPostingFeePercent = "Use uma porcentagem de 0 a 100, com até duas casas decimais."
	msgPostingFeeFixed   = "Use um valor de R$ 0,00 a R$ 100,00."
)

// PostingFeeInput is the "Remuneração por postagem" as a form sends it:
// "Porcentagem sobre o frete" in basis points (1000 is 10%) and "Valor fixo
// por envio" in cents of BRL.
type PostingFeeInput struct {
	BasisPoints int
	FixedCents  int64
}

// PostingFee is the store's pay for posting a package, added to every
// Melhor Envio option a quote shows and never to a Tabela de frete option
// (ADR 0040): a percent of the carrier's price, in basis points, plus a fixed
// amount. The zero value is no fee. It is internal: no client view carries
// it (rule 7).
type PostingFee struct {
	basisPoints int
	fixedCents  int64
}

// NewPostingFee checks in and returns the fee. It returns a ValidationError
// on "postingFee.basisPoints" for a percent outside 0 to 100% (0 to 10000
// basis points) and on "postingFee.fixedCents" for a fixed amount outside
// R$ 0,00 to R$ 100,00, both at once when both are wrong.
func NewPostingFee(in PostingFeeInput) (PostingFee, error) {
	var errs []error
	if in.BasisPoints < 0 || in.BasisPoints > MaxPostingFeeBasisPoints {
		errs = append(errs, fieldError("postingFee.basisPoints", msgPostingFeePercent))
	}
	if in.FixedCents < 0 || in.FixedCents > MaxPostingFeeFixedCents {
		errs = append(errs, fieldError("postingFee.fixedCents", msgPostingFeeFixed))
	}
	if err := shared.MergeValidation(errs...); err != nil {
		return PostingFee{}, err
	}
	return PostingFee{basisPoints: in.BasisPoints, fixedCents: in.FixedCents}, nil
}

// BasisPoints returns the percent in hundredths of a percent.
func (f PostingFee) BasisPoints() int { return f.basisPoints }

// Fixed returns the fixed amount, in BRL (zero for none).
func (f PostingFee) Fixed() shared.Money { return brl(f.fixedCents) }

// IsZero reports whether the store charges no fee at all.
func (f PostingFee) IsZero() bool { return f.basisPoints == 0 && f.fixedCents == 0 }

// Input returns the fee as a form sends it.
func (f PostingFee) Input() PostingFeeInput {
	return PostingFeeInput{BasisPoints: f.basisPoints, FixedCents: f.fixedCents}
}

// Apply adds the fee to a carrier's price and returns the price the client
// sees and the fee inside it, both in BRL. The fee is price × percent,
// rounded half up to the cent, plus the fixed amount, in integer arithmetic
// only. A price that is not a non-negative amount in BRL, or one so large the
// total would not fit, is returned as it was with a zero fee: Melhor Envio
// quotes in reais, and a quote never fails over the fee.
func (f PostingFee) Apply(price shared.Money) (total, fee shared.Money) {
	zero := brl(0)
	if price.Currency() != Currency || price.IsNegative() {
		return price, zero
	}
	cents := price.Cents()
	// Split the price so cents × basis points never overflows: the quotient
	// part is at most MaxInt64 / 10000 × 10000, the remainder part below
	// 10000 × 10000.
	q, r := cents/basisPointsPerUnit, cents%basisPointsPerUnit
	pct := q*int64(f.basisPoints) + (r*int64(f.basisPoints)+basisPointsPerUnit/2)/basisPointsPerUnit
	fee, err := brl(pct).Add(brl(f.fixedCents))
	if err != nil {
		return price, zero
	}
	total, err = price.Add(fee)
	if err != nil {
		return price, zero
	}
	return total, fee
}
