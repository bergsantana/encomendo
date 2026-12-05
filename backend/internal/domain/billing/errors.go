package billing

import (
	"errors"
	"fmt"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Errors a request can cause. Each matches the shared sentinel that gives
// its HTTP status; respond/problem.go gives the conflicts their own codes
// (ADR 0049 section 13).
var (
	// ErrPlanNotFound means no current catalogue row has the plan, cycle and
	// version asked: 404 not_found. An older version is never chosen again.
	ErrPlanNotFound = fmt.Errorf("billing: plan not found: %w", shared.ErrNotFound)
	// ErrPlanUnchanged means the plan asked is already the plan, or the
	// change already marked: 409 plan_unchanged.
	ErrPlanUnchanged = fmt.Errorf("billing: plan unchanged: %w", shared.ErrConflict)
	// ErrProrationOpen means an upgrade's proration invoice is still open:
	// no other change and no cancel until it is paid. 409
	// billing_invoice_open.
	ErrProrationOpen = fmt.Errorf("billing: a proration invoice is open: %w", shared.ErrConflict)
	// ErrUpgradedToday means the plan was already upgraded today with a
	// proration invoice: a second one would price the same days again and
	// clash with the first (one proration per subscription and day). The
	// Dono upgrades again the next day. It matches shared.ErrConflict.
	ErrUpgradedToday = fmt.Errorf("billing: the plan was already upgraded today: %w", shared.ErrConflict)
	// ErrCancelPending means a cancel is marked, so the plan can't change
	// until the Dono keeps the subscription: 409 billing_cancel_pending.
	ErrCancelPending = fmt.Errorf("billing: a cancel is pending: %w", shared.ErrConflict)
	// ErrNotCancellable means the subscription is suspended or already
	// cancelled, or its cancel has already taken effect: 409
	// billing_not_cancellable.
	ErrNotCancellable = fmt.Errorf("billing: subscription not cancellable: %w", shared.ErrConflict)
	// ErrDetailsRequired means a plan is chosen before the Dados de cobrança
	// exist: 409 billing_details_required.
	ErrDetailsRequired = fmt.Errorf("billing: billing details required: %w", shared.ErrConflict)
	// ErrInvoiceNotOpen means the invoice is paid or void, or no longer
	// fits the subscription (a renewal of a cancelled one): it takes no
	// payment, and a payment confirmed for it is refunded (C23). 409
	// invoice_not_open.
	ErrInvoiceNotOpen = fmt.Errorf("billing: invoice not open: %w", shared.ErrConflict)
	// ErrTrialNotStarted means billing has not started the store's trial
	// yet, so there is no date to choose or cancel against. It matches
	// shared.ErrConflict.
	ErrTrialNotStarted = fmt.Errorf("billing: trial not started: %w", shared.ErrConflict)
	// ErrInvalidMove means a transition the state does not allow, such as
	// ending a trial of an active subscription or confirming a refunded
	// payment. It matches shared.ErrConflict: a replay or a stale read.
	ErrInvalidMove = fmt.Errorf("billing: invalid move: %w", shared.ErrConflict)
	// ErrNotDue means a dated step asked before its day, such as a
	// suspension before the grace ends. It matches shared.ErrConflict.
	ErrNotDue = fmt.Errorf("billing: not due yet: %w", shared.ErrConflict)
	// ErrFeatureNotInPlan means the store's plan does not include a feature
	// (Anúncios, Interessados, Campanhas): 403 plan_feature_unavailable
	// (ADR 0049 section 9).
	ErrFeatureNotInPlan = fmt.Errorf("billing: feature not in the plan: %w", shared.ErrForbidden)
)

// Errors for records built from missing or malformed parts. Rows reach the
// Restore functions from the database and the catalogue from a migration's
// seed, so these are bugs: they match no sentinel and the API answers 500.
var (
	// ErrInvalidCatalogue means the plan catalogue breaks a rule NewCatalogue
	// checks: a broken seed.
	ErrInvalidCatalogue = errors.New("billing: invalid plan catalogue")
	// ErrInvalidRecord means a stored subscription, invoice or payment breaks
	// a rule its Restore function checks: a broken row.
	ErrInvalidRecord = errors.New("billing: invalid stored record")
)

// Field messages (docs/product/design-document.md, "Planos e assinatura").
const (
	msgInstallmentsRange   = "Use de 1 a 12 parcelas no cartão."
	msgInstallmentsYearly  = "Só a fatura de um plano anual pode ser parcelada."
	msgInstallmentsMinimum = "Cada parcela precisa ser de pelo menos R$ 5,00."
	msgNameRequired        = "Informe o nome ou a razão social."
	msgNameInvalid         = "Use um nome de até 100 caracteres, sem caracteres especiais."
	msgEmailInvalid        = "Confira o e-mail."
)

// fieldError is a ValidationError on one field.
func fieldError(field, message string) error {
	return shared.NewValidationError(shared.FieldError{Field: field, Message: message})
}
