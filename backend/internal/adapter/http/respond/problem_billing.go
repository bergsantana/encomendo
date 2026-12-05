package respond

import (
	"errors"
	"net/http"

	appbilling "github.com/bergsantana/encomendo/backend/internal/app/billing"
	"github.com/bergsantana/encomendo/backend/internal/domain/billing"
)

// The codes of Configurações › Plano (ADR 0049 section 13). They are part
// of the contract: docs/api/openapi.yaml lists each in the Problem schema.
const (
	// CodeBillingDetailsRequired is a plan chosen or an invoice paid before
	// the Dados de cobrança exist.
	CodeBillingDetailsRequired = "billing_details_required"
	// CodeBillingInvoiceOpen is a change or a cancel while an upgrade's
	// proration invoice is open.
	CodeBillingInvoiceOpen = "billing_invoice_open"
	// CodeBillingCancelPending is a plan change while a cancel is marked.
	CodeBillingCancelPending = "billing_cancel_pending"
	// CodeBillingNotCancellable is a cancel of a subscription already
	// cancelled or suspended.
	CodeBillingNotCancellable = "billing_not_cancellable"
	// CodePlanUnchanged is a change to the plan the store already has, or
	// already marked.
	CodePlanUnchanged = "plan_unchanged"
	// CodePlanUpgradedToday is a second upgrade on the day of one with a
	// proration invoice: one proration per subscription and day.
	CodePlanUpgradedToday = "plan_upgraded_today"
	// CodeInvoiceNotOpen is a payment of an invoice paid, void or no longer
	// fitting the subscription.
	CodeInvoiceNotOpen = "invoice_not_open"
)

// The pt-BR titles of ADR 0049 section 13.
const (
	titleBillingDetailsRequired = "Preencha os dados de cobrança antes."
	titleBillingInvoiceOpen     = "Há uma fatura da mudança de plano em aberto. Pague-a antes."
	titleBillingCancelPending   = "A assinatura está com o cancelamento marcado. Toque em Manter a assinatura para mudar de plano."
	titleBillingNotCancellable  = "A assinatura já está cancelada ou suspensa."
	titlePlanUnchanged          = "Este já é o seu plano."
	titlePlanUpgradedToday      = "O plano já mudou hoje. Tente de novo amanhã."
	titleInvoiceNotOpen         = "Esta fatura não está mais em aberto. Recarregue para ver as faturas."
	titleBillingUnavailable     = "O Asaas não respondeu. Tente de novo em instantes."
	titleOwnsUnpaidStore        = "Uma loja sua está suspensa por falta de pagamento. Reative-a em Configurações › Plano antes de criar outra."
)

// billingProblemFor maps the billing context's refusals and what Asaas did
// with the parent account's calls. The second result is false for any
// other error. It runs before the generic mapping: each conflict matches
// shared.ErrConflict, and Asaas's outage shared.ErrUnavailable, which would
// give them a code without their meaning.
//
// Asaas's own reasons arrive masked (appbilling.RefusedError), so no title
// here carries the CPF or CNPJ the Dono typed.
func billingProblemFor(err error) (Problem, bool) {
	p := func(status int, code, title string) (Problem, bool) {
		return Problem{Status: status, Code: code, Title: title}, true
	}
	var refused *appbilling.RefusedError
	switch {
	case errors.As(err, &refused):
		return p(http.StatusUnprocessableEntity, CodeProviderRefused, refused.Message())
	case errors.Is(err, appbilling.ErrProviderUnavailable):
		return p(http.StatusServiceUnavailable, CodeProviderUnavailable, titleBillingUnavailable)
	case errors.Is(err, appbilling.ErrIdempotencyKeyRequired):
		return p(http.StatusBadRequest, CodeIdempotencyKeyMissing, "Falta o cabeçalho Idempotency-Key.")
	case errors.Is(err, billing.ErrDetailsRequired):
		return p(http.StatusConflict, CodeBillingDetailsRequired, titleBillingDetailsRequired)
	case errors.Is(err, billing.ErrProrationOpen):
		return p(http.StatusConflict, CodeBillingInvoiceOpen, titleBillingInvoiceOpen)
	case errors.Is(err, billing.ErrCancelPending):
		return p(http.StatusConflict, CodeBillingCancelPending, titleBillingCancelPending)
	case errors.Is(err, billing.ErrNotCancellable):
		return p(http.StatusConflict, CodeBillingNotCancellable, titleBillingNotCancellable)
	case errors.Is(err, billing.ErrPlanUnchanged):
		return p(http.StatusConflict, CodePlanUnchanged, titlePlanUnchanged)
	case errors.Is(err, billing.ErrUpgradedToday):
		return p(http.StatusConflict, CodePlanUpgradedToday, titlePlanUpgradedToday)
	case errors.Is(err, billing.ErrInvoiceNotOpen):
		return p(http.StatusConflict, CodeInvoiceNotOpen, titleInvoiceNotOpen)
	}
	return Problem{}, false
}
