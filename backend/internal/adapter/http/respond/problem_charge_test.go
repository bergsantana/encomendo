package respond

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	appcharge "github.com/bergsantana/encomendo/backend/internal/app/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// fieldRefusal is a rule's sentinel that is also a ValidationError, as the
// charge use cases make them.
type fieldRefusal struct {
	rule  error
	field *shared.ValidationError
}

func (e *fieldRefusal) Error() string   { return e.rule.Error() }
func (e *fieldRefusal) Unwrap() []error { return []error{e.rule, e.field} }

func refusal(rule error, message string) error {
	return &fieldRefusal{rule: rule, field: shared.NewValidationError(shared.FieldError{Field: "kind", Message: message})}
}

// Each error of the charge context is its own code, status and pt-BR title,
// ahead of the shared sentinel it also matches.
func TestProblemFor_Charges(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		err    error
		status int
		code   string
		title  string
	}{
		"Asaas down with the text": {
			&appcharge.MessageError{Text: appcharge.MsgAsaasUnavailable, Err: fmt.Errorf("x: %w", appcharge.ErrProviderUnavailable)},
			503, CodeProviderUnavailable, "Não foi possível falar com o Asaas agora. Tente de novo em instantes.",
		},
		"Asaas down with no text": {appcharge.ErrProviderUnavailable, 503, CodeProviderUnavailable, appcharge.MsgAsaasUnavailable},
		"Asaas refusing": {
			&appcharge.RefusedError{Reasons: []string{"E-mail em uso."}}, 422, CodeProviderRefused, "O Asaas recusou estes dados: E-mail em uso..",
		},
		"the store page's text for any failure": {
			&appcharge.MessageError{Text: appcharge.MsgPaymentUnavailable, Err: &appcharge.RefusedError{Reasons: []string{"secret reason"}}},
			503, CodeProviderUnavailable, appcharge.MsgPaymentUnavailable,
		},
		"a key Asaas rejects":        {fmt.Errorf("x: %w", appcharge.ErrProviderUnauthorized), 409, CodeProviderKeyRejected, "O Asaas deixou de aceitar a chave de acesso da conta. Fale com o suporte do Encomendo."},
		"anticipation off":           {&appcharge.MessageError{Text: appcharge.MsgAnticipationOff, Err: appcharge.ErrUnsupported}, 409, CodeAnticipationUnavailable, appcharge.MsgAnticipationOff},
		"a second account":           {fmt.Errorf("x: %w", appcharge.ErrAccountExists), 409, CodeAccountExists, "Esta loja já tem uma conta de recebimento no Asaas."},
		"no account":                 {appcharge.ErrAccountNotFound, 404, CodePaymentAccountNotFound, "A loja ainda não tem conta no Asaas."},
		"not approved":               {charge.ErrAccountNotApproved, 409, CodeAccountNotApproved, "A conta no Asaas ainda não foi aprovada."},
		"payment off":                {appcharge.ErrOnlinePaymentOff, 409, CodeOnlinePaymentOff, "Este pedido não pode receber pagamento online agora."},
		"the amount changed":         {&appcharge.MessageError{Text: appcharge.MsgAmountChanged, Err: appcharge.ErrAmountChanged}, 409, CodeAmountChanged, "O valor do pedido mudou. Confira e tente de novo."},
		"nothing to charge":          {refusal(appcharge.ErrNothingToCharge, "Este pedido não tem sinal a cobrar."), 409, CodeNothingToCharge, "Este pedido não tem sinal a cobrar."},
		"below the minimum":          {refusal(charge.ErrBelowMinimum, "Pagamentos online a partir de R$ 5,00."), 400, CodeBelowMinimum, "Pagamentos online a partir de R$ 5,00."},
		"a charge that is shut":      {charge.ErrChargeNotOpen, 409, CodeChargeNotOpen, "Esta cobrança não está mais aberta."},
		"a charge paid first":        {charge.ErrAlreadyPaid, 409, CodeChargeAlreadyPaid, "Esta cobrança já foi paga. O pagamento aparece no pedido."},
		"a move that is refused":     {charge.ErrInvalidMove, 409, CodeChargeState, "Este pagamento não pode mudar assim."},
		"no key":                     {appcharge.ErrIdempotencyKeyRequired, 400, CodeIdempotencyKeyMissing, "Falta o cabeçalho Idempotency-Key."},
		"an unknown tracking":        {appcharge.ErrOrderNotFound, 404, CodeTrackingNotFound, "Não encontramos este pedido. Confira o link."},
		"a refund above the payment": {refusal(charge.ErrRefundExceeds, "O valor passa do que pode ser devolvido (R$ 400,00)."), 400, CodeInvalid, ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p := problemFor(tc.err)
			if p.Status != tc.status || p.Code != tc.code || (tc.title != "" && p.Title != tc.title) {
				t.Errorf("problem = %d %s %q, want %d %s %q", p.Status, p.Code, p.Title, tc.status, tc.code, tc.title)
			}
		})
	}
	// A refusal lists its fields, whatever its code.
	p := problemFor(refusal(charge.ErrBelowMinimum, "Pagamentos online a partir de R$ 5,00."))
	if len(p.Errors) != 1 || p.Errors[0].Field != "kind" {
		t.Errorf("errors = %+v", p.Errors)
	}
}

// The store page's closed problem never carries Asaas's reasons or the
// state of the store's account, whatever error comes back, and its instance
// names the route and never the tracking token.
func TestStoreError_HidesTheProviderAndTheToken(t *testing.T) {
	t.Parallel()
	for _, err := range []error{
		&appcharge.RefusedError{Reasons: []string{"conta bloqueada"}},
		fmt.Errorf("x: %w", appcharge.ErrProviderUnauthorized),
	} {
		rec := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodPost, "/api/v1/store/track/SECRETTOKEN/payment/pix", nil)
		StoreError(rec, r, discardLogger(), err)
		var p Problem
		if e := json.Unmarshal(rec.Body.Bytes(), &p); e != nil {
			t.Fatal(e)
		}
		if rec.Code != 503 || p.Code != CodeProviderUnavailable || p.Title != appcharge.MsgPaymentUnavailable ||
			strings.Contains(rec.Body.String(), "bloqueada") || strings.Contains(rec.Body.String(), "SECRETTOKEN") {
			t.Errorf("%v answered %d %s", err, rec.Code, rec.Body.String())
		}
		if p.Instance != "/api/v1/store/track/{token}/payment/pix" {
			t.Errorf("instance = %q", p.Instance)
		}
		if rec.Header().Get("Retry-After") == "" {
			t.Error("a 503 without Retry-After")
		}
	}
}
