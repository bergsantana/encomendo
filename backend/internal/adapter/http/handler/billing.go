package handler

import (
	"errors"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/handler/dto"
	"github.com/bergsantana/encomendo/backend/internal/adapter/http/respond"
	appbilling "github.com/bergsantana/encomendo/backend/internal/app/billing"
	"github.com/bergsantana/encomendo/backend/internal/domain/billing"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// BillingDeps is what the billing handlers need.
type BillingDeps struct {
	UseCases appbilling.UseCases
	Log      *slog.Logger
}

// Billing serves Configurações › Plano (ADR 0049 section 13):
// GET /api/v1/admin/plan for every role (settings:read), and the routes
// under /api/v1/admin/billing for the Dono (billing:manage). Each use case
// checks its own permission and answers 404 while billing is off; the
// router mounts the group only with BILLING_ENABLED on. The CPF or CNPJ of
// the Dados de cobrança only passes through to Asaas: no answer or log
// carries it whole.
type Billing struct {
	uc  appbilling.UseCases
	log *slog.Logger
}

// NewBilling returns the handlers, or an error when a dependency is
// missing.
func NewBilling(d BillingDeps) (*Billing, error) {
	if d.UseCases == nil || d.Log == nil {
		return nil, errors.New("handler: the billing handlers need use cases and a logger")
	}
	return &Billing{uc: d.UseCases, log: d.Log}, nil
}

func (h *Billing) view(w http.ResponseWriter, r *http.Request, v appbilling.View, err error) {
	reply(w, r, h.log, http.StatusOK, err, func() any { return dto.NewBilling(v) })
}

// Plan is GET /api/v1/admin/plan (getStorePlan).
func (h *Billing) Plan(w http.ResponseWriter, r *http.Request) {
	v, err := h.uc.Plan(r.Context())
	reply(w, r, h.log, http.StatusOK, err, func() any { return dto.NewStorePlan(v) })
}

// Get is GET /api/v1/admin/billing (getBilling).
func (h *Billing) Get(w http.ResponseWriter, r *http.Request) {
	v, err := h.uc.Billing(r.Context())
	h.view(w, r, v, err)
}

// SetDetails is PUT /api/v1/admin/billing/details (setBillingDetails), with
// an Idempotency-Key: it creates or updates the store's customer at Asaas.
func (h *Billing) SetDetails(w http.ResponseWriter, r *http.Request) {
	body, ok := readBody(w, r, h.log, respond.DefaultMaxBodyBytes)
	if !ok {
		return
	}
	key, err := idempotencyKey(r, body)
	if err != nil {
		respond.Error(w, r, h.log, err)
		return
	}
	in, ok := decode(w, r, h.log, func(req dto.BillingDetailsRequest) (appbilling.DetailsRequest, error) {
		return req.Input(key), nil
	})
	if !ok {
		return
	}
	v, err := h.uc.SetDetails(r.Context(), in)
	h.view(w, r, v, err)
}

// PreviewChange is POST /api/v1/admin/billing/plan-change/preview
// (previewPlanChange): it changes nothing.
func (h *Billing) PreviewChange(w http.ResponseWriter, r *http.Request) {
	to, ok := decode(w, r, h.log, func(req dto.PlanChoiceRequest) (billing.PlanRef, error) { return req.Input() })
	if !ok {
		return
	}
	v, err := h.uc.PreviewChange(r.Context(), to)
	reply(w, r, h.log, http.StatusOK, err, func() any { return dto.NewPlanChangePreview(v) })
}

// ChangePlan is PUT /api/v1/admin/billing/plan (changePlan), with an
// Idempotency-Key; also the plan chosen to reactivate a cancelled
// subscription.
func (h *Billing) ChangePlan(w http.ResponseWriter, r *http.Request) {
	body, ok := readBody(w, r, h.log, respond.DefaultMaxBodyBytes)
	if !ok {
		return
	}
	key, err := idempotencyKey(r, body)
	if err != nil {
		respond.Error(w, r, h.log, err)
		return
	}
	to, ok := decode(w, r, h.log, func(req dto.PlanChoiceRequest) (billing.PlanRef, error) { return req.Input() })
	if !ok {
		return
	}
	v, err := h.uc.ChangePlan(r.Context(), appbilling.ChangeRequest{To: to, Key: key})
	h.view(w, r, v, err)
}

// CancelChange is DELETE /api/v1/admin/billing/plan-change?version=N
// (cancelPlanChange): "Manter o plano atual".
func (h *Billing) CancelChange(w http.ResponseWriter, r *http.Request) {
	version, ok := h.versionQuery(w, r)
	if !ok {
		return
	}
	v, err := h.uc.CancelChange(r.Context(), version)
	h.view(w, r, v, err)
}

// RequestCancel is POST /api/v1/admin/billing/cancel (cancelSubscription):
// "Cancelar assinatura".
func (h *Billing) RequestCancel(w http.ResponseWriter, r *http.Request) {
	version, ok := decode(w, r, h.log, func(req dto.SubscriptionVersionRequest) (int, error) { return req.Input() })
	if !ok {
		return
	}
	v, err := h.uc.RequestCancel(r.Context(), version)
	h.view(w, r, v, err)
}

// WithdrawCancel is DELETE /api/v1/admin/billing/cancel?version=N
// (keepSubscription): "Manter a assinatura".
func (h *Billing) WithdrawCancel(w http.ResponseWriter, r *http.Request) {
	version, ok := h.versionQuery(w, r)
	if !ok {
		return
	}
	v, err := h.uc.WithdrawCancel(r.Context(), version)
	h.view(w, r, v, err)
}

// versionQuery reads the required ?version=N of a DELETE, which has no
// body. It answers 400 itself and returns false when it is missing or not
// a whole number from 1.
func (h *Billing) versionQuery(w http.ResponseWriter, r *http.Request) (int, bool) {
	n, err := strconv.Atoi(r.URL.Query().Get("version"))
	if err != nil || n < 1 {
		respond.Error(w, r, h.log, shared.NewValidationError(shared.FieldError{
			Field: "version", Message: "Recarregue a página e tente de novo.",
		}))
		return 0, false
	}
	return n, true
}

// ListInvoices is GET /api/v1/admin/billing/invoices?cursor=&limit=
// (listInvoices).
func (h *Billing) ListInvoices(w http.ResponseWriter, r *http.Request) {
	limit := 0
	if raw := r.URL.Query().Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 {
			respond.Error(w, r, h.log, shared.NewValidationError(shared.FieldError{Field: "limit", Message: "Use de 1 a 100."}))
			return
		}
		limit = n
	}
	v, err := h.uc.ListInvoices(r.Context(), r.URL.Query().Get("cursor"), limit)
	reply(w, r, h.log, http.StatusOK, err, func() any { return dto.NewBillingInvoicePage(v) })
}

// InstallmentLines is GET
// /api/v1/admin/billing/invoices/{invoiceId}/installments
// (listInvoiceInstallments).
func (h *Billing) InstallmentLines(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam[shared.ID](w, r, h.log, "invoiceId")
	if !ok {
		return
	}
	v, err := h.uc.InstallmentLines(r.Context(), id)
	reply(w, r, h.log, http.StatusOK, err, func() any { return dto.NewInstallmentLineList(v) })
}

// Pay is POST /api/v1/admin/billing/invoices/{invoiceId}/pay (payInvoice),
// with an Idempotency-Key. The client never sends an amount: the use case
// prices the payment from the invoice and the card rates.
func (h *Billing) Pay(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam[shared.ID](w, r, h.log, "invoiceId")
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
	in, ok := decode(w, r, h.log, func(req dto.PayInvoiceRequest) (appbilling.PayRequest, error) { return req.Input(id, key) })
	if !ok {
		return
	}
	v, err := h.uc.Pay(r.Context(), in)
	reply(w, r, h.log, http.StatusOK, err, func() any { return dto.NewPayInvoice(v) })
}
