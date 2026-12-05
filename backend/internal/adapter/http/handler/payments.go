package handler

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strconv"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/handler/dto"
	"github.com/bergsantana/encomendo/backend/internal/adapter/http/respond"
	appcharge "github.com/bergsantana/encomendo/backend/internal/app/charge"
	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// PaymentsDeps is what the online payment handlers need.
type PaymentsDeps struct {
	UseCases appcharge.UseCases
	// Links makes the tracking link and the wa.me message of a Cobrança.
	Links ChargeLinks
	Log   *slog.Logger
}

// Payments serves online payments through Asaas for staff (ADR 0039): the
// owner's Pagamento section under /api/v1/admin/payments and the order's
// Cobranças under /api/v1/admin/orders/{orderId}/charges. Each use case
// checks its own permission (payment:account, order:read, order:write or
// order:override), and the Taxa do Encomendo is in the owner's answers only.
// The router mounts it only with ASAAS_ENABLED on.
type Payments struct {
	uc    appcharge.UseCases
	links ChargeLinks
	log   *slog.Logger
}

// ChargeLinks sends a tracking link carrying the message of a Cobrança
// (app/order's SendChargeLink).
type ChargeLinks interface {
	SendChargeLink(ctx context.Context, id shared.OrderID, ask apporder.ChargeAsk) (apporder.LinkView, error)
}

// NewPayments returns the handlers, or an error when a dependency is
// missing.
func NewPayments(d PaymentsDeps) (*Payments, error) {
	if d.UseCases == nil || d.Links == nil || d.Log == nil {
		return nil, errors.New("handler: the payment handlers need use cases, a link maker and a logger")
	}
	return &Payments{uc: d.UseCases, links: d.Links, log: d.Log}, nil
}

func (h *Payments) account(w http.ResponseWriter, r *http.Request, status int, v appcharge.AccountView, err error) {
	reply(w, r, h.log, status, err, func() any { return dto.NewPaymentAccount(v) })
}

// GetAccount is GET /api/v1/admin/payments/account: the state, even for a
// store with no account (exists false).
func (h *Payments) GetAccount(w http.ResponseWriter, r *http.Request) {
	v, err := h.uc.Account(r.Context())
	h.account(w, r, http.StatusOK, v, err)
}

// OpenAccount is POST /api/v1/admin/payments/account ("Criar conta no
// Asaas"): 201. The CPF or CNPJ only passes to Asaas, and never reaches a
// log or an answer.
func (h *Payments) OpenAccount(w http.ResponseWriter, r *http.Request) {
	in, ok := decode(w, r, h.log, func(req dto.OpenAccountRequest) (appcharge.OpenAccountInput, error) { return req.Input() })
	if !ok {
		return
	}
	v, err := h.uc.OpenAccount(r.Context(), in)
	h.account(w, r, http.StatusCreated, v, err)
}

// RefreshAccount is POST /api/v1/admin/payments/account/refresh
// ("Atualizar situação").
func (h *Payments) RefreshAccount(w http.ResponseWriter, r *http.Request) {
	var body dto.EmptyRequest
	if err := respond.Decode(w, r, &body, respond.DefaultMaxBodyBytes); err != nil {
		respond.Error(w, r, h.log, err)
		return
	}
	v, err := h.uc.RefreshAccount(r.Context())
	h.account(w, r, http.StatusOK, v, err)
}

// SetAnticipation is PUT /api/v1/admin/payments/account/anticipation.
func (h *Payments) SetAnticipation(w http.ResponseWriter, r *http.Request) {
	on, ok := decode(w, r, h.log, func(req dto.AnticipationRequest) (bool, error) { return req.Input() })
	if !ok {
		return
	}
	v, err := h.uc.SetAnticipation(r.Context(), on)
	h.account(w, r, http.StatusOK, v, err)
}

// SetInstallmentCost is PUT /api/v1/admin/payments/account/installment-cost.
func (h *Payments) SetInstallmentCost(w http.ResponseWriter, r *http.Request) {
	cost, ok := decode(w, r, h.log, func(req dto.InstallmentCostRequest) (charge.InstallmentCost, error) { return req.Input() })
	if !ok {
		return
	}
	v, err := h.uc.SetInstallmentCost(r.Context(), cost)
	h.account(w, r, http.StatusOK, v, err)
}

// SetAnticipationPayer is PUT
// /api/v1/admin/payments/account/anticipation-payer ("Taxa de
// antecipação", ADR 0048 choice H), with an Idempotency-Key.
func (h *Payments) SetAnticipationPayer(w http.ResponseWriter, r *http.Request) {
	body, ok := readBody(w, r, h.log, respond.DefaultMaxBodyBytes)
	if !ok {
		return
	}
	key, err := idempotencyKey(r, body)
	if err != nil {
		respond.Error(w, r, h.log, err)
		return
	}
	in, ok := decode(w, r, h.log, func(req dto.AnticipationPayerRequest) (appcharge.AnticipationPayerInput, error) {
		return req.Input(key)
	})
	if !ok {
		return
	}
	v, err := h.uc.SetAnticipationPayer(r.Context(), in)
	h.account(w, r, http.StatusOK, v, err)
}

// AcceptTerms is POST /api/v1/admin/payments/account/terms.
func (h *Payments) AcceptTerms(w http.ResponseWriter, r *http.Request) {
	version, ok := decode(w, r, h.log, func(req dto.AcceptTermsRequest) (int, error) { return req.Input() })
	if !ok {
		return
	}
	v, err := h.uc.AcceptTerms(r.Context(), version)
	h.account(w, r, http.StatusOK, v, err)
}

// UnlinkAccount is DELETE /api/v1/admin/payments/account ("Desvincular
// conta do Asaas", ADR 0047): 204 with no body, or 409 account_in_use
// naming what is open.
func (h *Payments) UnlinkAccount(w http.ResponseWriter, r *http.Request) {
	if err := h.uc.UnlinkAccount(r.Context()); err != nil {
		respond.Error(w, r, h.log, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// defaultFeeMonths is how many months "Ver por mês" shows when the call
// names none.
const defaultFeeMonths = 12

// Fees is GET /api/v1/admin/payments/fees?months=N: the Taxa do Encomendo
// per month, the owner's.
func (h *Payments) Fees(w http.ResponseWriter, r *http.Request) {
	months := defaultFeeMonths
	if raw := r.URL.Query().Get("months"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil {
			respond.Error(w, r, h.log, shared.NewValidationError(shared.FieldError{Field: "months", Message: "Escolha de 1 a 36 meses."}))
			return
		}
		months = n
	}
	v, err := h.uc.MonthFees(r.Context(), months)
	reply(w, r, h.log, http.StatusOK, err, func() any { return dto.NewMonthFeeList(v) })
}

// Attention is GET /api/v1/admin/payments/attention: the payments Hoje lists
// as "A devolver" and "Contestada".
func (h *Payments) Attention(w http.ResponseWriter, r *http.Request) {
	v, err := h.uc.Attention(r.Context())
	reply(w, r, h.log, http.StatusOK, err, func() any { return dto.NewPaymentAttentionList(v) })
}

// ListCharges is GET /api/v1/admin/orders/{orderId}/charges.
func (h *Payments) ListCharges(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam[shared.OrderID](w, r, h.log, "orderId")
	if !ok {
		return
	}
	v, err := h.uc.Charges(r.Context(), id)
	if err != nil {
		respond.Error(w, r, h.log, err)
		return
	}
	reply(w, r, h.log, http.StatusOK, nil, func() any { return dto.NewOrderChargeList(v, h.status(r)) })
}

// status is the store's online payment status for the order screen. One
// that cannot be read is logged and answered as not approved, with the
// minimum: the list of Cobranças is still the answer, and the screen then
// offers no new one (the same choice as Portal.approved).
func (h *Payments) status(r *http.Request) appcharge.StatusView {
	st, err := h.uc.Status(r.Context())
	if err == nil {
		return st
	}
	h.log.WarnContext(r.Context(), "online payment status unreadable", "error", err.Error())
	minimum, _ := shared.NewMoney(charge.MinOnlineCents, appcharge.Currency)
	return appcharge.StatusView{Minimum: minimum}
}

// CreateCharge is POST /api/v1/admin/orders/{orderId}/charges ("Criar
// cobrança"): 201, also for a replay of the same Idempotency-Key and body.
func (h *Payments) CreateCharge(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam[shared.OrderID](w, r, h.log, "orderId")
	if !ok {
		return
	}
	body, ok := readBody(w, r, h.log, respond.DefaultMaxBodyBytes)
	if !ok {
		return
	}
	key, err := idempotencyKey(r, body)
	if err != nil {
		respond.Error(w, r, h.log, err)
		return
	}
	in, ok := decode(w, r, h.log, func(req dto.CreateChargeRequest) (appcharge.CreateChargeInput, error) { return req.Input(id, key) })
	if !ok {
		return
	}
	v, err := h.uc.CreateCharge(r.Context(), in)
	reply(w, r, h.log, http.StatusCreated, err, func() any { return dto.NewOrderCharge(v) })
}

// chargeOf reads the order and charge of the path and checks that the
// order holds the charge, so a charge is never reached through another
// order's path: a stranger's id is a 404 like an unknown one.
func (h *Payments) chargeOf(w http.ResponseWriter, r *http.Request) (shared.ChargeID, bool) {
	order, ok := idParam[shared.OrderID](w, r, h.log, "orderId")
	if !ok {
		return shared.ChargeID{}, false
	}
	id, ok := idParam[shared.ChargeID](w, r, h.log, "chargeId")
	if !ok {
		return shared.ChargeID{}, false
	}
	list, err := h.uc.Charges(r.Context(), order)
	if err != nil {
		respond.Error(w, r, h.log, err)
		return shared.ChargeID{}, false
	}
	if !slices.ContainsFunc(list, func(c appcharge.OrderCharge) bool { return c.ID == id }) {
		respond.Error(w, r, h.log, appcharge.ErrChargeNotFound)
		return shared.ChargeID{}, false
	}
	return id, true
}

// SendChargeLink is POST /api/v1/admin/orders/{orderId}/charges/{chargeId}/tracking-link
// ("Enviar pelo WhatsApp"): a new tracking link and the wa.me message that
// asks the client to pay this open Cobrança. Nothing is sent.
func (h *Payments) SendChargeLink(w http.ResponseWriter, r *http.Request) {
	var body dto.EmptyRequest
	if err := respond.Decode(w, r, &body, respond.DefaultMaxBodyBytes); err != nil {
		respond.Error(w, r, h.log, err)
		return
	}
	ord, ok := idParam[shared.OrderID](w, r, h.log, "orderId")
	if !ok {
		return
	}
	id, ok := h.chargeOf(w, r)
	if !ok {
		return
	}
	c, err := h.uc.ChargeToSend(r.Context(), ord, id)
	if err != nil {
		respond.Error(w, r, h.log, err)
		return
	}
	v, err := h.links.SendChargeLink(r.Context(), ord, apporder.ChargeAsk{Kind: c.Kind, Amount: c.Amount})
	reply(w, r, h.log, http.StatusOK, err, func() any { return dto.NewTrackingLink(v) })
}

// CancelCharge is POST /api/v1/admin/orders/{orderId}/charges/{chargeId}/cancel
// ("Cancelar cobrança").
func (h *Payments) CancelCharge(w http.ResponseWriter, r *http.Request) {
	var body dto.EmptyRequest
	if err := respond.Decode(w, r, &body, respond.DefaultMaxBodyBytes); err != nil {
		respond.Error(w, r, h.log, err)
		return
	}
	id, ok := h.chargeOf(w, r)
	if !ok {
		return
	}
	v, err := h.uc.CancelCharge(r.Context(), id)
	reply(w, r, h.log, http.StatusOK, err, func() any { return dto.NewOrderCharge(v) })
}

// RefundCharge is POST /api/v1/admin/orders/{orderId}/charges/{chargeId}/refund
// ("Devolver pelo Asaas"): owner only. The money goes back when Asaas
// confirms, so the answer is the Cobrança as it is now, with the request
// recorded.
func (h *Payments) RefundCharge(w http.ResponseWriter, r *http.Request) {
	body, ok := readBody(w, r, h.log, respond.DefaultMaxBodyBytes)
	if !ok {
		return
	}
	key, err := idempotencyKey(r, body)
	if err != nil {
		respond.Error(w, r, h.log, err)
		return
	}
	var req dto.RefundChargeRequest
	if err := respond.Decode(w, r, &req, respond.DefaultMaxBodyBytes); err != nil {
		respond.Error(w, r, h.log, err)
		return
	}
	id, ok := h.chargeOf(w, r)
	if !ok {
		return
	}
	in, err := req.Input(id, key)
	if err != nil {
		respond.Error(w, r, h.log, err)
		return
	}
	v, err := h.uc.Refund(r.Context(), in)
	reply(w, r, h.log, http.StatusOK, err, func() any { return dto.NewOrderCharge(v) })
}
