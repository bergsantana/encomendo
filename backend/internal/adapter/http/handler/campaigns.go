package handler

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/handler/dto"
	"github.com/bergsantana/encomendo/backend/internal/adapter/http/respond"
	appcampaigns "github.com/bergsantana/encomendo/backend/internal/app/campaigns"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/campaigns"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Campaigns serves Campanhas de WhatsApp (ADR 0043, phase 5): the store's
// WhatsApp account under /api/v1/admin/campaigns/whatsapp, the templates
// under /api/v1/admin/message-templates, the campaigns under
// /api/v1/admin/campaigns and the aceites under the customer's and the
// Interessado's whatsapp-news. Each use case checks its own permission. The
// router mounts these routes only while campaigns are served (META_ENABLED
// and META_WHATSAPP_CONFIG_ID); otherwise each answers 404. Staff data:
// none is on the store page (rule 7), and no answer carries a token or the
// people a campaign went to.
type Campaigns struct {
	uc  appcampaigns.UseCases
	log *slog.Logger
}

// NewCampaigns returns the handlers, or an error when a dependency is
// missing.
func NewCampaigns(uc appcampaigns.UseCases, log *slog.Logger) (*Campaigns, error) {
	if uc == nil || log == nil {
		return nil, errors.New("handler: the campaigns handlers need use cases and a logger")
	}
	return &Campaigns{uc: uc, log: log}, nil
}

// StartSignup is POST /api/v1/admin/campaigns/whatsapp/signup: what the
// admin opens Meta's Embedded Signup with. Never cached: the state serves
// once.
func (h *Campaigns) StartSignup(w http.ResponseWriter, r *http.Request) {
	if _, ok := decode(w, r, h.log, func(dto.EmptyRequest) (struct{}, error) { return struct{}{}, nil }); !ok {
		return
	}
	v, err := h.uc.StartSignup(r.Context())
	if err == nil {
		w.Header().Set("Cache-Control", "no-store")
	}
	reply(w, r, h.log, http.StatusOK, err, func() any { return dto.NewWhatsAppSignup(v) })
}

// GetAccount is GET /api/v1/admin/campaigns/whatsapp/account.
func (h *Campaigns) GetAccount(w http.ResponseWriter, r *http.Request) {
	v, err := h.uc.Account(r.Context())
	reply(w, r, h.log, http.StatusOK, err, func() any { return dto.NewWhatsAppAccount(v) })
}

// CompleteSignup is POST /api/v1/admin/campaigns/whatsapp/account.
func (h *Campaigns) CompleteSignup(w http.ResponseWriter, r *http.Request) {
	in, ok := decode(w, r, h.log, dto.CompleteWhatsAppSignupRequest.Input)
	if !ok {
		return
	}
	v, err := h.uc.CompleteSignup(r.Context(), in)
	reply(w, r, h.log, http.StatusOK, err, func() any { return dto.NewWhatsAppAccount(v) })
}

// Disconnect is DELETE /api/v1/admin/campaigns/whatsapp/account.
func (h *Campaigns) Disconnect(w http.ResponseWriter, r *http.Request) {
	reply(w, r, h.log, http.StatusNoContent, h.uc.Disconnect(r.Context()), nil)
}

// ListTemplates is GET /api/v1/admin/message-templates.
func (h *Campaigns) ListTemplates(w http.ResponseWriter, r *http.Request) {
	list, err := h.uc.Templates(r.Context())
	reply(w, r, h.log, http.StatusOK, err, func() any { return dto.NewMessageTemplateList(list) })
}

// CreateTemplate is POST /api/v1/admin/message-templates: "Novo modelo",
// with its Idempotency-Key.
func (h *Campaigns) CreateTemplate(w http.ResponseWriter, r *http.Request) {
	in, ok := decodeKeyed(w, r, h.log, dto.NewMessageTemplateRequest.Input)
	if !ok {
		return
	}
	v, err := h.uc.CreateTemplate(r.Context(), in)
	reply(w, r, h.log, http.StatusCreated, err, func() any { return dto.NewMessageTemplate(v) })
}

// DeleteTemplate is DELETE /api/v1/admin/message-templates/{templateId}.
func (h *Campaigns) DeleteTemplate(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam[shared.ID](w, r, h.log, "templateId")
	if !ok {
		return
	}
	reply(w, r, h.log, http.StatusNoContent, h.uc.DeleteTemplate(r.Context(), id), nil)
}

// ListCampaigns is GET /api/v1/admin/campaigns, one page, of ?status when
// given.
func (h *Campaigns) ListCampaigns(w http.ResponseWriter, r *http.Request) {
	page, err := pageRequest(r)
	if err != nil {
		respond.Error(w, r, h.log, err)
		return
	}
	status := r.URL.Query().Get("status")
	if status != "" {
		if _, err := campaigns.ParseCampaignStatus(status); err != nil {
			respond.Error(w, r, h.log, shared.NewValidationError(shared.FieldError{Field: "status", Message: "Escolha um status da lista."}))
			return
		}
	}
	v, err := h.uc.Campaigns(r.Context(), status, page)
	reply(w, r, h.log, http.StatusOK, err, func() any { return dto.NewPage(v, dto.NewCampaignSummary) })
}

// CreateCampaign is POST /api/v1/admin/campaigns: "Nova campanha".
func (h *Campaigns) CreateCampaign(w http.ResponseWriter, r *http.Request) {
	in, ok := decode(w, r, h.log, dto.CampaignRequest.Input)
	if !ok {
		return
	}
	v, err := h.uc.CreateCampaign(r.Context(), in)
	reply(w, r, h.log, http.StatusCreated, err, func() any { return dto.NewCampaign(v) })
}

// PreviewAudience is POST /api/v1/admin/campaigns/audience: the count and
// the cost now. Nothing is written.
func (h *Campaigns) PreviewAudience(w http.ResponseWriter, r *http.Request) {
	in, ok := decode(w, r, h.log, dto.AudiencePreviewRequest.Input)
	if !ok {
		return
	}
	v, err := h.uc.Preview(r.Context(), in)
	reply(w, r, h.log, http.StatusOK, err, func() any { return dto.NewAudiencePreview(v) })
}

// campaignID reads the path's campaignId; one that is not an id answers
// 404.
func (h *Campaigns) campaignID(w http.ResponseWriter, r *http.Request) (shared.ID, bool) {
	return idParam[shared.ID](w, r, h.log, "campaignId")
}

// GetCampaign is GET /api/v1/admin/campaigns/{campaignId}.
func (h *Campaigns) GetCampaign(w http.ResponseWriter, r *http.Request) {
	id, ok := h.campaignID(w, r)
	if !ok {
		return
	}
	v, err := h.uc.Campaign(r.Context(), id)
	reply(w, r, h.log, http.StatusOK, err, func() any { return dto.NewCampaign(v) })
}

// UpdateCampaign is PUT /api/v1/admin/campaigns/{campaignId}.
func (h *Campaigns) UpdateCampaign(w http.ResponseWriter, r *http.Request) {
	id, ok := h.campaignID(w, r)
	if !ok {
		return
	}
	in, ok := decode(w, r, h.log, func(req dto.UpdateCampaignRequest) (appcampaigns.UpdateInput, error) { return req.Input(id) })
	if !ok {
		return
	}
	v, err := h.uc.UpdateCampaign(r.Context(), in)
	reply(w, r, h.log, http.StatusOK, err, func() any { return dto.NewCampaign(v) })
}

// DeleteCampaign is DELETE /api/v1/admin/campaigns/{campaignId}: "Excluir
// rascunho".
func (h *Campaigns) DeleteCampaign(w http.ResponseWriter, r *http.Request) {
	id, ok := h.campaignID(w, r)
	if !ok {
		return
	}
	reply(w, r, h.log, http.StatusNoContent, h.uc.DeleteCampaign(r.Context(), id), nil)
}

// SendCampaign is POST /api/v1/admin/campaigns/{campaignId}/send, with its
// Idempotency-Key.
func (h *Campaigns) SendCampaign(w http.ResponseWriter, r *http.Request) {
	id, ok := h.campaignID(w, r)
	if !ok {
		return
	}
	in, ok := decodeKeyed(w, r, h.log, func(req dto.SendCampaignRequest, key appshared.IdempotencyKey) (appcampaigns.SendInput, error) {
		return req.Input(id, key)
	})
	if !ok {
		return
	}
	v, err := h.uc.SendCampaign(r.Context(), in)
	reply(w, r, h.log, http.StatusOK, err, func() any { return dto.NewCampaign(v) })
}

// CancelCampaign is POST /api/v1/admin/campaigns/{campaignId}/cancel.
func (h *Campaigns) CancelCampaign(w http.ResponseWriter, r *http.Request) {
	id, ok := h.campaignID(w, r)
	if !ok {
		return
	}
	in, ok := decode(w, r, h.log, func(req dto.VersionRequest) (appcampaigns.CancelInput, error) {
		v, err := req.Input()
		return appcampaigns.CancelInput{ID: id, Version: v}, err
	})
	if !ok {
		return
	}
	v, err := h.uc.CancelCampaign(r.Context(), in)
	reply(w, r, h.log, http.StatusOK, err, func() any { return dto.NewCampaign(v) })
}

// GetCustomerNews is GET /api/v1/admin/customers/{customerId}/whatsapp-news.
func (h *Campaigns) GetCustomerNews(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam[shared.CustomerID](w, r, h.log, "customerId")
	if !ok {
		return
	}
	v, err := h.uc.CustomerNews(r.Context(), id)
	reply(w, r, h.log, http.StatusOK, err, func() any { return dto.NewNewsConsentState(v) })
}

// SetCustomerNews is PUT /api/v1/admin/customers/{customerId}/whatsapp-news.
func (h *Campaigns) SetCustomerNews(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam[shared.CustomerID](w, r, h.log, "customerId")
	if !ok {
		return
	}
	subscribed, ok := decode(w, r, h.log, dto.NewsConsentRequest.Value)
	if !ok {
		return
	}
	v, err := h.uc.SetCustomerNews(r.Context(), id, subscribed)
	reply(w, r, h.log, http.StatusOK, err, func() any { return dto.NewNewsConsentState(v) })
}

// GetLeadNews is GET /api/v1/admin/leads/{leadId}/whatsapp-news.
func (h *Campaigns) GetLeadNews(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam[shared.ID](w, r, h.log, "leadId")
	if !ok {
		return
	}
	v, err := h.uc.LeadNews(r.Context(), id)
	reply(w, r, h.log, http.StatusOK, err, func() any { return dto.NewNewsConsentState(v) })
}

// SetLeadNews is PUT /api/v1/admin/leads/{leadId}/whatsapp-news.
func (h *Campaigns) SetLeadNews(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam[shared.ID](w, r, h.log, "leadId")
	if !ok {
		return
	}
	subscribed, ok := decode(w, r, h.log, dto.NewsConsentRequest.Value)
	if !ok {
		return
	}
	v, err := h.uc.SetLeadNews(r.Context(), id, subscribed)
	reply(w, r, h.log, http.StatusOK, err, func() any { return dto.NewNewsConsentState(v) })
}
