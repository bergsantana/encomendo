package charge

import (
	"fmt"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// AnticipationPayer says who pays what card anticipation costs ("Taxa de
// antecipação: a loja paga / o cliente paga"; ADR 0048 choice H). It acts
// on card payments only, and only while "Antecipação automática do cartão"
// is on; a Pix is never touched. The values are part of the API contract.
type AnticipationPayer string

// The anticipation payer settings.
const (
	// AnticipationPayerStore: the store absorbs it, as before ADR 0048.
	AnticipationPayerStore AnticipationPayer = "store"
	// AnticipationPayerClient: it is grossed up into "Acréscimo do cartão".
	AnticipationPayerClient AnticipationPayer = "client"
)

// Valid reports whether p is a known setting.
func (p AnticipationPayer) Valid() bool {
	return p == AnticipationPayerStore || p == AnticipationPayerClient
}

// AnticipationSource says where anticipation rates came from. The values
// are part of the API contract and of charge_attempts.anticipation_source.
type AnticipationSource string

// The sources.
const (
	// AnticipationFromAsaas: read from the store's account at the provider.
	AnticipationFromAsaas AnticipationSource = "asaas"
	// AnticipationFromTable: the server's table (ASAAS_ANTICIPATION_RATES).
	// Every value priced from it is shown "(estimado)".
	AnticipationFromTable AnticipationSource = "table"
)

// Valid reports whether s is a known source.
func (s AnticipationSource) Valid() bool {
	return s == AnticipationFromAsaas || s == AnticipationFromTable
}

// MaxAnticipationBasisPoints is 4% ao mês. A reported rate above it is
// suspect: the table prices instead, and the owner is warned (ADR 0048
// answer 7, choice F). The table itself stays within it.
const MaxAnticipationBasisPoints = 400

// AnticipationRates is what anticipating a card costs a store: a monthly
// rate in basis points for a card in 1x and one for a card in
// installments, where they came from, and whether the provider reported a
// rate so high the table replaced it (ADR 0048 choice F). The zero value
// is not usable; build one with NewAnticipationTable or
// ResolveAnticipation.
type AnticipationRates struct {
	one, installments int
	source            AnticipationSource
	suspect           bool
}

// NewAnticipationTable returns the server's table of rates, one for 1x and
// installments for 2x and up, in basis points per month. It returns
// ErrInvalidAnticipationRates unless both are 1 to
// MaxAnticipationBasisPoints.
func NewAnticipationTable(one, installments int) (AnticipationRates, error) {
	if !anticipationRateOK(one) || !anticipationRateOK(installments) {
		return AnticipationRates{}, fmt.Errorf("%w: %d and %d basis points", ErrInvalidAnticipationRates, one, installments)
	}
	return AnticipationRates{one: one, installments: installments, source: AnticipationFromTable}, nil
}

func anticipationRateOK(bp int) bool { return bp >= 1 && bp <= MaxAnticipationBasisPoints }

// OneBP returns the monthly rate of a card in 1x, in basis points.
func (r AnticipationRates) OneBP() int { return r.one }

// InstallmentBP returns the monthly rate of a card in installments, in
// basis points.
func (r AnticipationRates) InstallmentBP() int { return r.installments }

// BasisPoints returns the monthly rate of a card in n installments, and
// false for n out of 1 to MaxInstallments or for the zero value.
func (r AnticipationRates) BasisPoints(n int) (int, bool) {
	if n < 1 || n > MaxInstallments || !r.valid() {
		return 0, false
	}
	if n == 1 {
		return r.one, true
	}
	return r.installments, true
}

// Source returns where the rates came from: AnticipationFromAsaas only
// when both were the provider's.
func (r AnticipationRates) Source() AnticipationSource { return r.source }

// Suspect reports whether the provider reported a rate above
// MaxAnticipationBasisPoints, which the table replaced.
func (r AnticipationRates) Suspect() bool { return r.suspect }

func (r AnticipationRates) valid() bool {
	return r.source.Valid() && anticipationRateOK(r.one) && anticipationRateOK(r.installments)
}

// ReportedAnticipation is what the provider reported for a store's
// anticipation, in basis points per month; zero for a rate it left out.
type ReportedAnticipation struct {
	OneBP         int
	InstallmentBP int
}

// ResolveAnticipation returns the rates that price a store's anticipation
// (ADR 0048 choice F): each reported rate that is missing, zero or below,
// or above MaxAnticipationBasisPoints is replaced by fallback's, and a
// rate above it also marks the result Suspect. The source is the
// provider's only when neither rate was replaced, so anything the table
// priced reads "(estimado)". fallback must come from NewAnticipationTable.
func ResolveAnticipation(reported ReportedAnticipation, fallback AnticipationRates) AnticipationRates {
	out := AnticipationRates{one: reported.OneBP, installments: reported.InstallmentBP, source: AnticipationFromAsaas}
	if !anticipationRateOK(out.one) {
		out.one, out.source = fallback.one, AnticipationFromTable
	}
	if !anticipationRateOK(out.installments) {
		out.installments, out.source = fallback.installments, AnticipationFromTable
	}
	out.suspect = reported.OneBP > MaxAnticipationBasisPoints || reported.InstallmentBP > MaxAnticipationBasisPoints
	return out
}

// doubledShare returns twice the share of a card in n installments that
// anticipation takes, in basis points: r(n) × (n + 1). A card in full
// waits about a month and n installments wait (n + 1) ÷ 2 months on
// average (ADR 0048 choice G); doubling keeps the half in integers. The
// caller has checked n and the rates.
func (r AnticipationRates) doubledShare(n int) int64 {
	bp, _ := r.BasisPoints(n)
	return int64(bp) * int64(n+1)
}

// AnticipationEstimate returns about what anticipating amount paid by card
// in installments costs the store (ADR 0048 choice G):
//
//	⌈amount × r(n) × (n + 1) ÷ 20000⌉ cents
//
// with r(1) the 1x rate and r(n) the installment rate, per month. R$
// 1.000,00 in 1x at 2,00% ao mês is R$ 20,00; in 3x at 2,49% it is R$
// 49,80. It is an estimate: the provider counts days, not months, and the
// screens say "cerca de". It returns shared.ErrInvalid for a negative
// amount, a ValidationError on "installments" out of 1 to 12, and
// ErrInvalidAnticipationRates for the zero rates.
func AnticipationEstimate(amount shared.Money, installments int, rates AnticipationRates) (shared.Money, error) {
	if amount.IsNegative() {
		return shared.Money{}, fmt.Errorf("charge: anticipation of %v: %w", amount, shared.ErrInvalid)
	}
	if installments < 1 || installments > MaxInstallments {
		return shared.Money{}, fieldError("installments", msgInstallments)
	}
	if !rates.valid() {
		return shared.Money{}, ErrInvalidAnticipationRates
	}
	// The product is taken in 128 bits, so any amount fits: the share is at
	// most 400 × 13 = 5200, below 20000, so the quotient is below amount.
	return money(mulDivCeil(amount.Cents(), rates.doubledShare(installments), 2*basisPoints), amount.Currency()), nil
}
