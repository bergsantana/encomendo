package respond

import (
	"fmt"
	"net/http"
	"testing"

	appbilling "github.com/bergsantana/encomendo/backend/internal/app/billing"
	"github.com/bergsantana/encomendo/backend/internal/domain/billing"
)

// Each refusal of Configurações › Plano has its own code and the title of
// ADR 0049 section 13, before the generic 409 it matches; Asaas's outage and
// refusal on the parent account reuse the payment codes, and the refusal
// shows Asaas's masked reasons.
func TestProblemFor_Billing(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		err    error
		status int
		code   string
		title  string
	}{
		{billing.ErrDetailsRequired, http.StatusConflict, "billing_details_required", "Preencha os dados de cobrança antes."},
		{billing.ErrProrationOpen, http.StatusConflict, "billing_invoice_open", "Há uma fatura da mudança de plano em aberto. Pague-a antes."},
		{billing.ErrCancelPending, http.StatusConflict, "billing_cancel_pending",
			"A assinatura está com o cancelamento marcado. Toque em Manter a assinatura para mudar de plano."},
		{billing.ErrNotCancellable, http.StatusConflict, "billing_not_cancellable", "A assinatura já está cancelada ou suspensa."},
		{billing.ErrPlanUnchanged, http.StatusConflict, "plan_unchanged", "Este já é o seu plano."},
		{billing.ErrUpgradedToday, http.StatusConflict, "plan_upgraded_today", "O plano já mudou hoje. Tente de novo amanhã."},
		{billing.ErrInvoiceNotOpen, http.StatusConflict, "invoice_not_open", "Esta fatura não está mais em aberto. Recarregue para ver as faturas."},
		{appbilling.ErrIdempotencyKeyRequired, http.StatusBadRequest, "idempotency_key_required", "Falta o cabeçalho Idempotency-Key."},
		{appbilling.ErrProviderUnavailable, http.StatusServiceUnavailable, "provider_unavailable", "O Asaas não respondeu. Tente de novo em instantes."},
		{&appbilling.RefusedError{Reasons: []string{"CPF inválido"}}, http.StatusUnprocessableEntity, "provider_refused", "O Asaas recusou estes dados: CPF inválido."},
		{appbilling.ErrBillingOff, http.StatusNotFound, "not_found", ""},
		{billing.ErrPlanNotFound, http.StatusNotFound, "not_found", ""},
	} {
		p := problemFor(fmt.Errorf("a billing call: %w", c.err))
		if p.Status != c.status || p.Code != c.code || (c.title != "" && p.Title != c.title) {
			t.Errorf("%v = %d %s %q, want %d %s %q", c.err, p.Status, p.Code, p.Title, c.status, c.code, c.title)
		}
	}
}
