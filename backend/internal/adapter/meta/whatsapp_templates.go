package meta

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	appcampaigns "github.com/bergsantana/encomendo/backend/internal/app/campaigns"
	"github.com/bergsantana/encomendo/backend/internal/domain/campaigns"
)

type templateComponent struct {
	Type    string           `json:"type"`
	Text    string           `json:"text,omitempty"`
	Example *templateExample `json:"example,omitempty"`
	Buttons []templateButton `json:"buttons,omitempty"`
}

type templateExample struct {
	BodyText [][]string `json:"body_text"`
}

type templateButton struct {
	Type string `json:"type"`
	Text string `json:"text"`
	URL  string `json:"url"`
}

type templateRequest struct {
	Name       string              `json:"name"`
	Language   string              `json:"language"`
	Category   string              `json:"category"`
	Components []templateComponent `json:"components"`
}

type templateResponse struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	Status         string `json:"status"`
	RejectedReason string `json:"rejected_reason"`
}

// templateBody is the MARKETING template's body in pt_BR (check 32): the
// text, with Sample as the example of {{1}} when it holds one, the fixed
// footer and the optional URL button with a fixed address.
func templateBody(in appcampaigns.TemplateInput) templateRequest {
	body := templateComponent{Type: "BODY", Text: in.Body}
	if strings.Contains(in.Body, "{{1}}") {
		body.Example = &templateExample{BodyText: [][]string{{in.Sample}}}
	}
	components := []templateComponent{body, {Type: "FOOTER", Text: in.Footer}}
	if in.ButtonLabel != "" {
		components = append(components, templateComponent{Type: "BUTTONS", Buttons: []templateButton{
			{Type: "URL", Text: in.ButtonLabel, URL: in.ButtonURL},
		}})
	}
	return templateRequest{Name: in.Name, Language: campaigns.TemplateLanguage, Category: "MARKETING", Components: components}
}

// CreateTemplate implements appcampaigns.Templates: POST
// /{waba}/message_templates, sent once (Meta takes no idempotency key here:
// a retry looks the name up first, FindTemplate).
func (w *WhatsApp) CreateTemplate(ctx context.Context, access appcampaigns.Secret, wabaID string, in appcampaigns.TemplateInput) (appcampaigns.MetaTemplate, error) {
	path, err := idPath(wabaID, "/message_templates")
	if err != nil {
		return appcampaigns.MetaTemplate{}, err
	}
	var out templateResponse
	err = w.do(ctx, call{method: http.MethodPost, path: path, body: templateBody(in), token: tokenOf(access), out: &out}, false)
	if err != nil {
		return appcampaigns.MetaTemplate{}, err
	}
	if !metaIDPattern.MatchString(out.ID) {
		return appcampaigns.MetaTemplate{}, fmt.Errorf("meta POST %s: %w: the answer has no id", path, appcampaigns.ErrWhatsAppUnavailable)
	}
	return metaTemplateOf(out), nil
}

// metaTemplateOf reads a template's status: one this build does not know
// (in appeal, pending deletion) reads as pending, and Meta's reason "NONE"
// as none.
func metaTemplateOf(t templateResponse) appcampaigns.MetaTemplate {
	status, ok := templateStatuses[t.Status]
	if !ok {
		status = campaigns.TemplatePending
	}
	reason := strings.TrimSpace(t.RejectedReason)
	if reason == noReason {
		reason = ""
	}
	return appcampaigns.MetaTemplate{MetaID: t.ID, Status: status, Reason: reason}
}

// FindTemplate implements appcampaigns.Templates: GET
// /{waba}/message_templates?name=, whose filter may match more than the
// exact name, so only the exact one counts.
func (w *WhatsApp) FindTemplate(ctx context.Context, access appcampaigns.Secret, wabaID, name string) (appcampaigns.MetaTemplate, bool, error) {
	path, err := idPath(wabaID, "/message_templates")
	if err != nil {
		return appcampaigns.MetaTemplate{}, false, err
	}
	var page struct {
		Data []templateResponse `json:"data"`
	}
	q := url.Values{"name": {name}, "fields": {"id,name,status,rejected_reason"}, "limit": {"100"}}
	if err := w.do(ctx, call{method: http.MethodGet, path: path, query: q, token: tokenOf(access), out: &page, read: true}, false); err != nil {
		return appcampaigns.MetaTemplate{}, false, err
	}
	for _, t := range page.Data {
		if t.Name == name && metaIDPattern.MatchString(t.ID) {
			return metaTemplateOf(t), true, nil
		}
	}
	return appcampaigns.MetaTemplate{}, false, nil
}

// DeleteTemplate implements appcampaigns.Templates: DELETE
// /{waba}/message_templates?name=&hsm_id=; one Meta no longer has is no
// error.
func (w *WhatsApp) DeleteTemplate(ctx context.Context, access appcampaigns.Secret, wabaID, name, metaID string) error {
	path, err := idPath(wabaID, "/message_templates")
	if err != nil {
		return err
	}
	q := url.Values{"name": {name}}
	if metaID != "" {
		q.Set("hsm_id", metaID)
	}
	err = w.do(ctx, call{method: http.MethodDelete, path: path, query: q, token: tokenOf(access), repeatable: true}, false)
	if waGone(err) {
		return nil
	}
	return err
}

type marketingRequest struct {
	MessagingProduct string            `json:"messaging_product"`
	RecipientType    string            `json:"recipient_type"`
	To               string            `json:"to"`
	Type             string            `json:"type"`
	Template         marketingTemplate `json:"template"`
}

type marketingTemplate struct {
	Name       string               `json:"name"`
	Language   marketingLanguage    `json:"language"`
	Components []marketingComponent `json:"components,omitempty"`
}

type marketingLanguage struct {
	Code string `json:"code"`
}

type marketingComponent struct {
	Type       string               `json:"type"`
	Parameters []marketingParameter `json:"parameters"`
}

type marketingParameter struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

// marketingBody is one marketing message (check 31): the template by name in
// pt_BR, with the body's {{1}} only when FirstName is set. The button's
// address is fixed in the template, so it takes no parameter.
func marketingBody(m appcampaigns.MarketingMessage) marketingRequest {
	t := marketingTemplate{Name: m.TemplateName, Language: marketingLanguage{Code: campaigns.TemplateLanguage}}
	if m.FirstName != "" {
		t.Components = []marketingComponent{{Type: "body", Parameters: []marketingParameter{{Type: "text", Text: m.FirstName}}}}
	}
	return marketingRequest{MessagingProduct: "whatsapp", RecipientType: "individual", To: m.To, Type: "template", Template: t}
}

// SendMarketing implements appcampaigns.Sender: POST
// /{phone_number_id}/marketing_messages, the Marketing Messages API, sent
// exactly once: a lost answer is ErrWhatsAppUnavailable and never retried,
// since a repeated marketing message is worse than a missing one.
func (w *WhatsApp) SendMarketing(ctx context.Context, access appcampaigns.Secret, phoneNumberID string, m appcampaigns.MarketingMessage) (string, error) {
	path, err := idPath(phoneNumberID, "/marketing_messages")
	if err != nil {
		return "", err
	}
	var out struct {
		Messages []struct {
			ID string `json:"id"`
		} `json:"messages"`
	}
	if err := w.do(ctx, call{method: http.MethodPost, path: path, body: marketingBody(m), token: tokenOf(access), out: &out}, true); err != nil {
		return "", err
	}
	if len(out.Messages) == 0 || !messageIDPattern.MatchString(out.Messages[0].ID) {
		// Meta took the request and named no message: it may have gone.
		return "", fmt.Errorf("meta POST %s: %w: the answer has no message id", path, appcampaigns.ErrWhatsAppUnavailable)
	}
	return out.Messages[0].ID, nil
}
