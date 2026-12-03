package handler

import (
	"net/http"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/handler/dto"
	"github.com/bergsantana/encomendo/backend/internal/adapter/http/respond"
	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// createdBy lists the staff members behind the shipments of a purchase.
func createdBy(v apporder.LabelView) []shared.UserID {
	out := make([]shared.UserID, 0, len(v.Shipments))
	for _, s := range v.Shipments {
		out = append(out, s.Record.CreatedBy)
	}
	return out
}

// The shipping side of an order (ADR 0038): the frete calculator, a typed
// tracking code, "Comprar etiqueta" and "Enviar código pelo WhatsApp". The
// shipments' own list, print, cancel and removal are Shipping's.

// ShippingQuote is POST /api/v1/admin/orders/shipping-quote: nothing is
// saved. It is its own path: the mux prefers the literal word to
// /orders/{orderId}, and an order id is never a word.
func (h *Orders) ShippingQuote(w http.ResponseWriter, r *http.Request) {
	in, ok := decode(w, r, h.log, dto.OrderShippingQuoteRequest.Input)
	if !ok {
		return
	}
	v, err := h.uc.ShippingQuote(r.Context(), in)
	h.answer(w, r, http.StatusOK, err, func() any { return dto.NewShippingQuote(v) })
}

// AddTrackingCode is POST /api/v1/admin/orders/{orderId}/shipments
// ("Informar código de rastreio"): 201 with the order, the shipment and the
// wa.me link that sends the code.
func (h *Orders) AddTrackingCode(w http.ResponseWriter, r *http.Request) {
	id, ok := h.orderID(w, r)
	if !ok {
		return
	}
	in, ok := decode(w, r, h.log, func(req dto.TrackingCodeRequest) (apporder.TrackingCodeInput, error) { return req.Input(id) })
	if !ok {
		return
	}
	v, err := h.uc.AddTrackingCode(r.Context(), in)
	if err != nil {
		respond.Error(w, r, h.log, err)
		return
	}
	names := actorNames(r.Context(), h.names, h.log, v.Shipment.Record.CreatedBy)
	reply(w, r, h.log, http.StatusCreated, nil, func() any { return dto.NewTrackingCodeAdded(v, seesCosts(r), names) })
}

// BuyLabel is POST /api/v1/admin/orders/{orderId}/shipments/label ("Comprar
// etiqueta"): 201, also for a replay of the same Idempotency-Key and body.
// The recipient's CPF, when the carrier needs it, goes to Melhor Envio and
// nowhere else: the idempotency hash is made without it, so no CPF can be
// recovered from idempotency_keys.request_hash by trying CPFs (code design
// section 11, M2). A replay with another CPF but the same other fields is the
// same request.
func (h *Orders) BuyLabel(w http.ResponseWriter, r *http.Request) {
	id, ok := h.orderID(w, r)
	if !ok {
		return
	}
	body, ok := readBody(w, r, h.log, respond.DefaultMaxBodyBytes)
	if !ok {
		return
	}
	key, err := idempotencyKey(r, dto.BuyLabelHashBody(body))
	if err != nil {
		respond.Error(w, r, h.log, err)
		return
	}
	in, ok := decode(w, r, h.log, func(req dto.BuyLabelRequest) (apporder.LabelInput, error) { return req.Input(id, key), nil })
	if !ok {
		return
	}
	v, err := h.uc.BuyLabel(r.Context(), in)
	if err != nil {
		respond.Error(w, r, h.log, err)
		return
	}
	names := actorNames(r.Context(), h.names, h.log, createdBy(v)...)
	reply(w, r, h.log, http.StatusCreated, nil, func() any { return dto.NewLabelPurchase(v, names) })
}

// SendShipmentMessage is POST
// /api/v1/admin/orders/{orderId}/shipments/{shipmentId}/whatsapp: the wa.me
// link that sends the carrier and the code. Nothing is sent.
func (h *Orders) SendShipmentMessage(w http.ResponseWriter, r *http.Request) {
	var body dto.EmptyRequest
	if err := respond.Decode(w, r, &body, respond.DefaultMaxBodyBytes); err != nil {
		respond.Error(w, r, h.log, err)
		return
	}
	id, ok := h.orderID(w, r)
	if !ok {
		return
	}
	shipment, ok := idParam[shared.ShipmentID](w, r, h.log, "shipmentId")
	if !ok {
		return
	}
	v, err := h.uc.SendShipmentMessage(r.Context(), id, shipment)
	h.answer(w, r, http.StatusOK, err, func() any { return dto.ShipmentMessage{WhatsAppURL: v.WhatsAppURL} })
}
