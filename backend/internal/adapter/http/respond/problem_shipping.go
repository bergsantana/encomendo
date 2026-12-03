package respond

import (
	"errors"
	"net/http"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/handler/dto"
	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	appshipping "github.com/bergsantana/encomendo/backend/internal/app/shipping"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
)

// The codes of shipping (ADR 0038). They are part of the contract:
// docs/api/openapi.yaml lists each in the Problem schema. Melhor Envio not
// answering or refusing reuse provider_unavailable and provider_refused.
const (
	// CodeShippingNotConnected is a call that needs the store's Melhor Envio
	// account before it has one.
	CodeShippingNotConnected = "shipping_not_connected"
	// CodeShippingReconnect is a link whose tokens expired or were refused.
	CodeShippingReconnect = "shipping_reconnect"
	// CodeShippingNoOrigin is a call that needs "Endereço de envio" first.
	CodeShippingNoOrigin = "shipping_no_origin"
	// CodeShippingBalance is a checkout the Melhor Envio balance cannot pay.
	CodeShippingBalance = "shipping_balance"
	// CodeShippingOptionGone is a frete option a fresh quote no longer has.
	CodeShippingOptionGone = "shipping_option_gone"
	// CodeShippingQuoteChanged is a frete option whose price moved.
	CodeShippingQuoteChanged = "shipping_quote_changed"
	// CodeLabelState is an order that cannot have a label now.
	CodeLabelState = "label_state"
	// CodeShipmentState is a shipment that cannot do what was asked now.
	CodeShipmentState = "shipment_state"
)

// shippingProblemFor maps the errors of the shipping side of an order. The
// second result is false for any other error. It runs before the generic
// mapping, because several of these match a shared sentinel (ErrConflict,
// ErrInvalid, ErrUnavailable) that would give them a code without their
// meaning.
//
// No title here carries what a client typed: a CPF is never in an error (the
// refusal arrives already masked, appshipping.RefusedError), and none names a
// store's Melhor Envio account.
func shippingProblemFor(err error) (Problem, bool) {
	var changed *apporder.ShippingQuoteChangedError
	var refused *appshipping.RefusedError
	refuse := func(status int, code, title string) (Problem, bool) {
		return Problem{Status: status, Code: code, Title: title}, true
	}
	switch {
	case errors.As(err, &changed):
		p, _ := refuse(http.StatusConflict, CodeShippingQuoteChanged, "O frete mudou. Confira o novo valor e salve de novo.")
		p.ShippingQuote = dto.NewShippingQuoteChanged(changed)
		return p, true
	case errors.As(err, &refused):
		return refuse(http.StatusUnprocessableEntity, CodeProviderRefused, refused.Message())
	case errors.Is(err, appshipping.ErrProviderUnavailable):
		return refuse(http.StatusServiceUnavailable, CodeProviderUnavailable, appshipping.MsgProviderUnavailable)
	}
	return shippingStateProblemFor(err)
}

// shippingStateProblemFor maps the refusals about the state of the store's
// link, the order or a shipment. The second result is false for any other
// error.
func shippingStateProblemFor(err error) (Problem, bool) {
	refuse := func(code, title string) (Problem, bool) {
		return Problem{Status: http.StatusConflict, Code: code, Title: title}, true
	}
	switch {
	case errors.Is(err, appshipping.ErrNotConnected):
		return refuse(CodeShippingNotConnected, "Conecte o Melhor Envio em Configurações › Envio.")
	case errors.Is(err, appshipping.ErrReconnect):
		return refuse(CodeShippingReconnect, appshipping.MsgReconnect)
	case errors.Is(err, appshipping.ErrNoOrigin):
		return refuse(CodeShippingNoOrigin, "Preencha o Endereço de envio em Configurações › Envio.")
	case errors.Is(err, appshipping.ErrInsufficientBalance):
		return refuse(CodeShippingBalance, appshipping.MsgBalance)
	case errors.Is(err, apporder.ErrShippingOptionGone), errors.Is(err, appshipping.ErrOptionGone):
		return refuse(CodeShippingOptionGone, "Esta opção de frete não está mais disponível. Escolha outra.")
	case errors.Is(err, apporder.ErrLabelNotAllowed), errors.Is(err, appshipping.ErrLabelState):
		return refuse(CodeLabelState, "Este pedido não pode ter etiqueta agora.")
	case errors.Is(err, shipping.ErrShipmentBusy):
		return refuse(CodeConflict, "Esta etiqueta está sendo comprada agora. Tente de novo em instantes.")
	case errors.Is(err, shipping.ErrNotTyped):
		return refuse(CodeShipmentState, "Esta etiqueta foi comprada no Encomendo. Cancele a etiqueta em vez de removê-la.")
	case errors.Is(err, shipping.ErrNotLabel):
		return refuse(CodeShipmentState, "Este envio tem só o código de rastreio, sem etiqueta.")
	case errors.Is(err, shipping.ErrShipmentState):
		return refuse(CodeShipmentState, "O envio não está em uma situação que permita isto.")
	}
	return Problem{}, false
}
