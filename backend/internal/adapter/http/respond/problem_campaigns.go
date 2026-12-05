package respond

import (
	"errors"
	"net/http"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/handler/dto"
	appcampaigns "github.com/bergsantana/encomendo/backend/internal/app/campaigns"
	"github.com/bergsantana/encomendo/backend/internal/domain/campaigns"
)

// The codes of Campanhas de WhatsApp (ADR 0043, phase 5): part of the
// contract, listed in the Problem schema (CampaignConflict).
const (
	CodeWhatsAppNotConnected = "whatsapp_not_connected"
	CodeWhatsAppNotReady     = "whatsapp_not_ready"
	CodeTemplateNotApproved  = "template_not_approved"
	CodeTemplateInUse        = "template_in_use"
	CodeCampaignSending      = "campaign_sending"
	CodeAudienceChanged      = "audience_changed"
)

// campaignsProblemFor maps the refusals of the campaigns context. The second
// result is false for any other error. It runs before the generic mapping,
// because these match shared sentinels (ErrConflict, ErrInvalid,
// ErrUnavailable) that would give them a code without their meaning. Meta
// refusing the store's WhatsApp token is never a 401: it would sign the
// staff member out.
func campaignsProblemFor(err error) (Problem, bool) {
	if p, ok := campaignStateProblemFor(err); ok {
		return p, true
	}
	var refused *appcampaigns.ProviderRefusedError
	switch {
	case errors.As(err, &refused):
		// Meta's own text stays in the log (docs/api/openapi.yaml,
		// MetaRefused and TemplateRefused).
		return Problem{Status: http.StatusUnprocessableEntity, Code: CodeProviderRefused, Title: refused.Title}, true
	case errors.Is(err, appcampaigns.ErrWhatsAppUnavailable), errors.Is(err, appcampaigns.ErrWhatsAppBusy):
		return Problem{Status: http.StatusServiceUnavailable, Code: CodeProviderUnavailable, Title: appcampaigns.MsgUnavailable}, true
	case errors.Is(err, appcampaigns.ErrLeadErased):
		return Problem{Status: http.StatusConflict, Code: CodeLeadAnonymized, Title: "Os dados deste interessado foram apagados."}, true
	case errors.Is(err, appcampaigns.ErrIdempotencyKeyRequired):
		return Problem{Status: http.StatusBadRequest, Code: CodeIdempotencyKeyMissing, Title: msgAdKeyMissing}, true
	case errors.Is(err, appcampaigns.ErrStoreNotPublished):
		return Problem{Status: http.StatusConflict, Code: CodeStoreNotPublished, Title: appcampaigns.MsgStoreNotOnAir}, true
	}
	return Problem{}, false
}

// campaignStateProblemFor maps the refusals of the account's, the template's
// and the campaign's state (CampaignConflict).
func campaignStateProblemFor(err error) (Problem, bool) {
	var (
		account  *campaigns.AccountRefusal
		template *campaigns.TemplateRefusal
		inUse    *appcampaigns.TemplateInUseError
		changed  *appcampaigns.AudienceChangedError
		moved    *appcampaigns.MoveRefusedError
	)
	conflict := func(code, title string) (Problem, bool) {
		return Problem{Status: http.StatusConflict, Code: code, Title: title}, true
	}
	switch {
	case errors.As(err, &account) && account.Reconnect:
		return conflict(CodeWhatsAppNotConnected, account.Title)
	case errors.As(err, &account):
		return conflict(CodeWhatsAppNotReady, account.Title)
	case errors.Is(err, appcampaigns.ErrWhatsAppUnauthorized):
		return conflict(CodeWhatsAppNotConnected, campaigns.MsgReconnect)
	case errors.Is(err, appcampaigns.ErrNotConnected):
		return conflict(CodeWhatsAppNotConnected, appcampaigns.MsgNotConnected)
	case errors.As(err, &template):
		return conflict(CodeTemplateNotApproved, template.Title)
	case errors.As(err, &inUse):
		p, _ := conflict(CodeTemplateInUse, appcampaigns.MsgTemplateInUse)
		for _, c := range inUse.Campaigns {
			p.References = append(p.References, Reference{ID: c.ID.String(), Name: c.Name})
		}
		return p, true
	case errors.Is(err, appcampaigns.ErrCampaignSending):
		return conflict(CodeCampaignSending, appcampaigns.MsgCampaignSending)
	case errors.As(err, &changed):
		p, _ := conflict(CodeAudienceChanged, appcampaigns.MsgAudienceChanged)
		p.AudiencePreview = dto.NewAudiencePreview(changed.Preview)
		return p, true
	case errors.As(err, &moved):
		return conflict(CodeInvalidTransition, moved.Title)
	}
	return Problem{}, false
}
