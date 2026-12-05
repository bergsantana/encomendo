package respond

import (
	"errors"
	"net/http"

	appcharge "github.com/bergsantana/encomendo/backend/internal/app/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// The codes of online payments (ADR 0039). They are part of the contract:
// docs/api/openapi.yaml lists each in the Problem schema.
const (
	// CodeProviderUnavailable is Asaas not answering: 503, try again.
	CodeProviderUnavailable = "provider_unavailable"
	// CodeProviderRefused is Asaas refusing the data of the account form.
	CodeProviderRefused = "provider_refused"
	// CodeProviderKeyRejected is Asaas no longer accepting the account's key.
	CodeProviderKeyRejected = "provider_key_rejected"
	// CodeAccountExists is a second account for one store.
	CodeAccountExists = "account_exists"
	// CodePaymentAccountNotFound is a call that needs the store's Asaas
	// account before it has one.
	CodePaymentAccountNotFound = "payment_account_not_found"
	// CodeAccountNotApproved is a call that needs an approved account.
	CodeAccountNotApproved = "account_not_approved"
	// CodeAnticipationUnavailable is an account that does not answer for
	// automatic anticipation.
	CodeAnticipationUnavailable = "anticipation_unavailable"
	// CodeOnlinePaymentOff is an order that takes no online payment now.
	CodeOnlinePaymentOff = "online_payment_off"
	// CodeAmountChanged is an amount due that is no longer the one asked.
	CodeAmountChanged = "amount_changed"
	// CodeNothingToCharge is a kind with nothing owed.
	CodeNothingToCharge = "nothing_to_charge"
	// CodeBelowMinimum is an amount under Asaas's online minimum.
	CodeBelowMinimum = "below_minimum"
	// CodeChargeNotOpen is a Cobrança that is no longer open.
	CodeChargeNotOpen = "charge_not_open"
	// CodeChargeAlreadyPaid is a Cobrança that was paid first.
	CodeChargeAlreadyPaid = "charge_already_paid"
	// CodeChargeState is a payment that cannot take the change asked.
	CodeChargeState = "charge_state"
	// CodeAccountInUse is "Desvincular conta do Asaas" while something is
	// still open (ADR 0047).
	CodeAccountInUse = "account_in_use"
	// CodeDocumentHasAccount is Asaas refusing to open an account for a CPF
	// or CNPJ that already has one (ADR 0047).
	CodeDocumentHasAccount = "document_has_account"
)

// The pt-BR titles of ADR 0047 (docs/product/design-document.md,
// Desvincular conta do Asaas).
const (
	titleAccountInUse       = "Não dá para desvincular agora. Resolva antes as cobranças e os pagamentos em aberto."
	titleDocumentHasAccount = "Este CPF ou CNPJ já tem uma conta no Asaas. O Asaas não abre outra conta para o mesmo documento. " +
		"Fale com o suporte do Encomendo para receber por ela de novo."
)

// OpenItem is one kind of thing that keeps the store's Asaas account in use,
// with account_in_use only (PaymentOpenItem).
type OpenItem struct {
	Kind  string `json:"kind"`
	Count int    `json:"count"`
}

// accountInUseFor is the refusal of an unlink: what is open, and the orders
// behind it named by number.
func accountInUseFor(err error) Problem {
	p := Problem{Status: http.StatusConflict, Code: CodeAccountInUse, Title: titleAccountInUse}
	var inUse *appcharge.AccountInUseError
	if !errors.As(err, &inUse) {
		return p
	}
	for _, c := range inUse.InUse.Items.Counts() {
		p.OpenItems = append(p.OpenItems, OpenItem{Kind: string(c.Kind), Count: c.Count})
	}
	for _, o := range inUse.InUse.Orders {
		p.References = append(p.References, Reference{ID: o.ID.String(), Name: o.Number.String()})
	}
	return p
}

// chargeProblemFor maps the errors of the charge context. The second result
// is false for any other error. It runs before the generic mapping, because
// several charge errors match a shared sentinel (ErrConflict, ErrInvalid,
// ErrUnavailable) that would give them a code without their meaning.
//
// No title here carries what the client typed: a CPF is never in an error,
// and the provider's own reasons arrive already masked (RefusedError).
func chargeProblemFor(err error) (Problem, bool) {
	if p, ok := chargeProviderProblem(err); ok {
		return p, true
	}
	p := func(status int, code, title string) (Problem, bool) {
		return Problem{Status: status, Code: code, Title: title}, true
	}
	switch {
	case errors.Is(err, charge.ErrAccountInUse):
		return accountInUseFor(err), true
	case errors.Is(err, appcharge.ErrIdempotencyKeyRequired):
		return p(http.StatusBadRequest, CodeIdempotencyKeyMissing, "Falta o cabeçalho Idempotency-Key.")
	case errors.Is(err, appcharge.ErrOrderNotFound):
		// The store page finds an order by its link only (ADR 0033).
		return p(http.StatusNotFound, CodeTrackingNotFound, "Não encontramos este pedido. Confira o link.")
	case errors.Is(err, appcharge.ErrAccountExists):
		return p(http.StatusConflict, CodeAccountExists, "Esta loja já tem uma conta de recebimento no Asaas.")
	case errors.Is(err, appcharge.ErrAccountNotFound):
		return p(http.StatusNotFound, CodePaymentAccountNotFound, "A loja ainda não tem conta no Asaas.")
	case errors.Is(err, charge.ErrAccountNotApproved):
		return p(http.StatusConflict, CodeAccountNotApproved, "A conta no Asaas ainda não foi aprovada.")
	case errors.Is(err, appcharge.ErrOnlinePaymentOff):
		return p(http.StatusConflict, CodeOnlinePaymentOff, "Este pedido não pode receber pagamento online agora.")
	case errors.Is(err, appcharge.ErrAmountChanged):
		return p(http.StatusConflict, CodeAmountChanged, appcharge.MsgAmountChanged)
	case errors.Is(err, appcharge.ErrNothingToCharge):
		return withFields(Problem{Status: http.StatusConflict, Code: CodeNothingToCharge, Title: fieldTitle(err, "Este pedido não tem o que cobrar.")}, err), true
	case errors.Is(err, charge.ErrBelowMinimum):
		return withFields(Problem{Status: http.StatusBadRequest, Code: CodeBelowMinimum, Title: fieldTitle(err, "Valor abaixo do mínimo para pagar online.")}, err), true
	case errors.Is(err, charge.ErrChargeNotOpen):
		return p(http.StatusConflict, CodeChargeNotOpen, "Esta cobrança não está mais aberta.")
	case errors.Is(err, charge.ErrAlreadyPaid):
		return p(http.StatusConflict, CodeChargeAlreadyPaid, "Esta cobrança já foi paga. O pagamento aparece no pedido.")
	case errors.Is(err, charge.ErrInvalidMove):
		return p(http.StatusConflict, CodeChargeState, "Este pagamento não pode mudar assim.")
	}
	return Problem{}, false
}

// chargeProviderProblem maps what Asaas did: it did not answer, refused the
// data, or no longer accepts the account's key. A *MessageError brings the
// pt-BR text the use case chose for the screen; the store page's one
// (MsgPaymentUnavailable) stands for any failure at Asaas, so the provider's
// own reasons never reach a client.
func chargeProviderProblem(err error) (Problem, bool) {
	var msg *appcharge.MessageError
	text := ""
	if errors.As(err, &msg) {
		text = msg.Message()
	}
	var refused *appcharge.RefusedError
	switch {
	case errors.Is(err, appcharge.ErrProviderUnavailable), text == appcharge.MsgPaymentUnavailable:
		if text == "" {
			text = appcharge.MsgAsaasUnavailable
		}
		return Problem{Status: http.StatusServiceUnavailable, Code: CodeProviderUnavailable, Title: text}, true
	case errors.Is(err, appcharge.ErrUnsupported) && text != "":
		return Problem{Status: http.StatusConflict, Code: CodeAnticipationUnavailable, Title: text}, true
	case errors.Is(err, appcharge.ErrDocumentHasAccount):
		return Problem{Status: http.StatusUnprocessableEntity, Code: CodeDocumentHasAccount, Title: titleDocumentHasAccount}, true
	case errors.As(err, &refused):
		return Problem{Status: http.StatusUnprocessableEntity, Code: CodeProviderRefused, Title: refused.Message()}, true
	case errors.Is(err, appcharge.ErrProviderUnauthorized):
		return Problem{
			Status: http.StatusConflict, Code: CodeProviderKeyRejected,
			Title: "O Asaas deixou de aceitar a chave de acesso da conta. Fale com o suporte do Encomendo.",
		}, true
	}
	return Problem{}, false
}

// fieldTitle is the first field message of err, or fallback.
func fieldTitle(err error, fallback string) string {
	var ve *shared.ValidationError
	if errors.As(err, &ve) && len(ve.Fields) > 0 {
		return ve.Fields[0].Message
	}
	return fallback
}

// withFields lists the fields of err's ValidationError on p.
func withFields(p Problem, err error) Problem {
	var ve *shared.ValidationError
	if errors.As(err, &ve) {
		for _, f := range ve.Fields {
			p.Errors = append(p.Errors, FieldIssue{Field: f.Field, Message: f.Message})
		}
	}
	return p
}
