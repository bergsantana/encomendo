package charge

import (
	"errors"
	"fmt"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Errors of the charge context. The HTTP adapter maps each to its problem
// code.
var (
	// ErrInvalidMove means a charge or an attempt can't go from its state to
	// the one asked (states.go). It matches shared.ErrConflict.
	ErrInvalidMove = fmt.Errorf("charge: invalid state move: %w", shared.ErrConflict)
	// ErrBelowMinimum means an amount is below what the provider takes
	// online (MinOnlineCents; ADR 0039 section 13). It matches
	// shared.ErrInvalid.
	ErrBelowMinimum = fmt.Errorf("charge: amount below the online minimum: %w", shared.ErrInvalid)
	// ErrChargeNotOpen means the charge is no longer open, so it takes no
	// new attempt and can't be cancelled. It matches shared.ErrConflict.
	ErrChargeNotOpen = fmt.Errorf("charge: not open: %w", shared.ErrConflict)
	// ErrAlreadyPaid means another attempt of the charge was paid first:
	// the late one is "A devolver" (MarkToRefund). It matches
	// shared.ErrConflict.
	ErrAlreadyPaid = fmt.Errorf("charge: already paid: %w", shared.ErrConflict)
	// ErrAttemptNotFound means the charge has no attempt with that id. It
	// matches shared.ErrNotFound.
	ErrAttemptNotFound = fmt.Errorf("charge: attempt not found: %w", shared.ErrNotFound)
	// ErrRefundExceeds means a refund is not above zero or is above what the
	// attempt still holds. It matches shared.ErrInvalid.
	ErrRefundExceeds = fmt.Errorf("charge: refund above what was paid: %w", shared.ErrInvalid)
	// ErrPartialInstallmentRefund means a partial refund of a card paid in
	// installments: those are refunded whole until the sandbox shows how
	// Asaas spreads a partial one (ADR 0039 section 14). It matches
	// shared.ErrInvalid.
	ErrPartialInstallmentRefund = fmt.Errorf("charge: a card in installments is refunded whole: %w", shared.ErrInvalid)
	// ErrAccountNotApproved means the store's account is not approved, so it
	// can't charge or change its card settings. It matches
	// shared.ErrConflict.
	ErrAccountNotApproved = fmt.Errorf("charge: account not approved: %w", shared.ErrConflict)
	// ErrAccountInUse means the account can't be unlinked while a Cobrança,
	// an attempt, a refund, an order awaiting its checkout payment, a store
	// page order with a saldo to receive or a webhook event is still open
	// (ADR 0047, ADR 0048 choice J). It matches shared.ErrConflict.
	ErrAccountInUse = fmt.Errorf("charge: the payment account is still in use: %w", shared.ErrConflict)
	// ErrInvalidRates means a card rates table is not usable: bands that do
	// not cover 1 to 12 installments in order, or a rate not below 100%. It
	// matches shared.ErrInvalid.
	ErrInvalidRates = fmt.Errorf("charge: invalid card rates: %w", shared.ErrInvalid)
	// ErrInvalidFeeRate means a Taxa do Encomendo rate is outside
	// MinFeeRate to MaxFeeRate (ADR 0048 choice E). It matches
	// shared.ErrInvalid.
	ErrInvalidFeeRate = fmt.Errorf("charge: invalid fee rate: %w", shared.ErrInvalid)
	// ErrInvalidAnticipationRates means anticipation rates are not usable:
	// the zero value, or a table rate outside 1 to
	// MaxAnticipationBasisPoints (ADR 0048 choice F). It matches
	// shared.ErrInvalid.
	ErrInvalidAnticipationRates = fmt.Errorf("charge: invalid anticipation rates: %w", shared.ErrInvalid)
	// ErrInvalidRecord means a stored account or charge can't be restored: a
	// bug or a broken row, never bad input, so it matches no sentinel.
	ErrInvalidRecord = errors.New("charge: invalid stored record")
)

// fieldError is a ValidationError on one field.
func fieldError(field, message string) error {
	return shared.NewValidationError(shared.FieldError{Field: field, Message: message})
}

// pt-BR field messages (docs/product/design-document.md, Milestone 10
// screens).
const (
	msgInstallments      = "Use de 1 a 12 parcelas no cartão."
	msgMethod            = "Escolha Pix ou cartão."
	msgInstallmentCost   = "Escolha quem paga os juros do parcelamento."
	msgAnticipationPayer = "Escolha quem paga a taxa de antecipação."
	msgAmount            = "Informe um valor maior que zero."
	msgReasonTooLong     = "Use um motivo de até 500 caracteres."
)
