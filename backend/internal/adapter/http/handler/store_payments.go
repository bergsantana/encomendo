package handler

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/handler/dto"
	"github.com/bergsantana/encomendo/backend/internal/adapter/http/respond"
	appcharge "github.com/bergsantana/encomendo/backend/internal/app/charge"
)

// StorePaymentsDeps is what the store page's payment handlers need.
type StorePaymentsDeps struct {
	UseCases appcharge.ForStorefront
	Log      *slog.Logger
}

// StorePayments serves the store page's online payment under
// /api/v1/store/track/{token}/payment (ADR 0039 section 2): the payment block
// of the confirmation, tracking page and Minhas encomendas, a Pix code, a
// card payment and the check. The order is found by its tracking token alone,
// as on the tracking page, and every failure of a token is the same
// tracking_not_found.
//
// Every answer is the client's own: the amount due, the ways to pay, their
// own open Pix code or card link. Never the Taxa do Encomendo, the account
// or who made a Cobrança (rule 7). The payer's CPF or CNPJ goes to Asaas and
// nowhere else: it is held as a Secret, the handler never logs a body, and
// no problem repeats it. Every answer is Cache-Control: no-store, as a
// Pix code and an invoice link are the client's own.
//
// The router mounts it only with ASAAS_ENABLED on, behind the store host
// middleware and the per-IP rules.
type StorePayments struct {
	uc  appcharge.ForStorefront
	log *slog.Logger
}

// NewStorePayments returns the handlers, or an error when a dependency is
// missing.
func NewStorePayments(d StorePaymentsDeps) (*StorePayments, error) {
	if d.UseCases == nil || d.Log == nil {
		return nil, errors.New("handler: the store page payment handlers need use cases and a logger")
	}
	return &StorePayments{uc: d.UseCases, log: d.Log}, nil
}

// Get is GET /api/v1/store/track/{token}/payment.
func (h *StorePayments) Get(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	token, err := trackingToken(r)
	if err != nil {
		respond.StoreError(w, r, h.log, err)
		return
	}
	v, err := h.uc.PaymentOptions(r.Context(), token)
	h.reply(w, r, err, func() any { return dto.NewStorePayment(v) })
}

// Pix is POST /api/v1/store/track/{token}/payment/pix ("Pagar com Pix"). A
// tap on the same amount again answers the Pix code that is still open.
func (h *StorePayments) Pix(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	token, err := trackingToken(r)
	if err != nil {
		respond.StoreError(w, r, h.log, err)
		return
	}
	in, ok := decodeStore(w, r, h.log, func(req dto.StorePayerRequest) (appcharge.PixInput, error) { return req.PixInput(token) })
	if !ok {
		return
	}
	v, err := h.uc.PayPix(r.Context(), in)
	h.reply(w, r, err, func() any { return dto.NewStorePix(v) })
}

// Card is POST /api/v1/store/track/{token}/payment/card ("Pagar com
// cartão"): the client types the card on Asaas's page, never here.
func (h *StorePayments) Card(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	token, err := trackingToken(r)
	if err != nil {
		respond.StoreError(w, r, h.log, err)
		return
	}
	in, ok := decodeStore(w, r, h.log, func(req dto.StoreCardRequest) (appcharge.CardInput, error) { return req.CardInput(token) })
	if !ok {
		return
	}
	v, err := h.uc.PayCard(r.Context(), in)
	h.reply(w, r, err, func() any { return dto.NewStoreCard(v) })
}

// Check is POST /api/v1/store/track/{token}/payment/check: the page asks
// whether its pending payment was seen. The use case reads Asaas back at
// most a few times a minute per attempt.
func (h *StorePayments) Check(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	var body dto.EmptyRequest
	if err := respond.Decode(w, r, &body, respond.DefaultMaxBodyBytes); err != nil {
		respond.StoreError(w, r, h.log, err)
		return
	}
	token, err := trackingToken(r)
	if err != nil {
		respond.StoreError(w, r, h.log, err)
		return
	}
	v, err := h.uc.Check(r.Context(), token)
	h.reply(w, r, err, func() any { return dto.NewStorePaymentCheck(v) })
}

// reply writes err as a closed store problem, or 200 with body().
func (h *StorePayments) reply(w http.ResponseWriter, r *http.Request, err error, body func() any) {
	if err != nil {
		respond.StoreError(w, r, h.log, err)
		return
	}
	respond.JSON(w, r, h.log, http.StatusOK, body())
}

// decodeStore reads the request body into an R, refusing unknown fields,
// then turns it into the use case's input. On any failure it has answered a
// closed store problem and returns false. The problem names fields, never
// what they held.
func decodeStore[R, I any](w http.ResponseWriter, r *http.Request, log *slog.Logger, input func(R) (I, error)) (I, bool) {
	var (
		req  R
		zero I
	)
	if err := respond.Decode(w, r, &req, respond.DefaultMaxBodyBytes); err != nil {
		respond.StoreError(w, r, log, err)
		return zero, false
	}
	in, err := input(req)
	if err != nil {
		respond.StoreError(w, r, log, err)
		return zero, false
	}
	return in, true
}
