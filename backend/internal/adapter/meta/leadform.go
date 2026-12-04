package meta

import (
	"context"
	"fmt"
	"net/http"
	"net/url"

	appads "github.com/bergsantana/encomendo/backend/internal/app/ads"
)

// The fixed texts of a lead form (ADR 0043): the store's form is in
// Portuguese, whatever the person's Facebook language is.
const (
	leadFormLocale     = "pt_BR"
	privacyLinkText    = "Política de privacidade"
	thankYouTitle      = "Obrigado!"
	thankYouBody       = "A loja vai falar com você pelo WhatsApp."
	thankYouButton     = "Ver a loja"
	optInKey           = "novidades_whatsapp"
	optInDisclaimer    = "Novidades da loja"
	optInDisclaimerTip = "Marque se quiser receber novidades da loja pelo WhatsApp. Você pode parar quando quiser."
)

// LeadFormQuestion is one question of a lead form.
type LeadFormQuestion struct {
	Type string `json:"type"`
}

// PrivacyPolicy is the link every lead form must show.
type PrivacyPolicy struct {
	URL      string `json:"url"`
	LinkText string `json:"link_text"`
}

// ThankYouPage is the end screen of a lead form, with a button to the
// store page.
type ThankYouPage struct {
	Title      string `json:"title"`
	Body       string `json:"body"`
	ButtonType string `json:"button_type"`
	ButtonText string `json:"button_text"`
	WebsiteURL string `json:"website_url"`
}

// DisclaimerBody is the text of a custom disclaimer.
type DisclaimerBody struct {
	Text string `json:"text"`
}

// Checkbox is one box of a custom disclaimer.
type Checkbox struct {
	Key                string `json:"key"`
	Text               string `json:"text"`
	IsRequired         bool   `json:"is_required"`
	IsCheckedByDefault bool   `json:"is_checked_by_default"`
}

// CustomDisclaimer holds the opt-in box, never checked by default and never
// required (ADR 0043, answer 5).
type CustomDisclaimer struct {
	Title      string         `json:"title"`
	Body       DisclaimerBody `json:"body"`
	Checkboxes []Checkbox     `json:"checkboxes"`
}

// LeadFormRequest is the body of POST /{page}/leadgen_forms.
type LeadFormRequest struct {
	Name             string             `json:"name"`
	Locale           string             `json:"locale"`
	Questions        []LeadFormQuestion `json:"questions"`
	PrivacyPolicy    PrivacyPolicy      `json:"privacy_policy"`
	ThankYouPage     ThankYouPage       `json:"thank_you_page"`
	CustomDisclaimer *CustomDisclaimer  `json:"custom_disclaimer,omitempty"`
}

// NewLeadFormRequest returns the form's body: name and phone always, the
// email when asked, and the opt-in box, unchecked, when asked
// (assumptions.go, check 19). It returns ErrMissingFact without a name, a
// privacy link or a thank-you link.
func NewLeadFormRequest(f appads.LeadForm) (LeadFormRequest, error) {
	switch {
	case f.Name == "":
		return LeadFormRequest{}, missing("form name")
	case f.PrivacyURL == "":
		return LeadFormRequest{}, missing("privacy url")
	case f.ThankYouURL == "":
		return LeadFormRequest{}, missing("thank-you url")
	}
	req := LeadFormRequest{
		Name: f.Name, Locale: leadFormLocale,
		Questions:     []LeadFormQuestion{{Type: "FULL_NAME"}, {Type: "PHONE"}},
		PrivacyPolicy: PrivacyPolicy{URL: f.PrivacyURL, LinkText: privacyLinkText},
		ThankYouPage: ThankYouPage{Title: thankYouTitle, Body: thankYouBody, ButtonType: "VIEW_WEBSITE",
			ButtonText: thankYouButton, WebsiteURL: f.ThankYouURL},
	}
	if f.AsksEmail {
		req.Questions = append(req.Questions, LeadFormQuestion{Type: "EMAIL"})
	}
	if f.AsksOptIn {
		text := f.OptInText
		if text == "" {
			text = "Quero receber novidades da loja pelo WhatsApp"
		}
		req.CustomDisclaimer = &CustomDisclaimer{Title: optInDisclaimer, Body: DisclaimerBody{Text: optInDisclaimerTip},
			Checkboxes: []Checkbox{{Key: optInKey, Text: text}}}
	}
	return req, nil
}

// CreateLeadForm makes the form on the Page: it reads the Page's own token
// with the business token, since Meta creates a Page's forms only with it
// (check 19), then sends POST /{page}/leadgen_forms with key as
// X-Client-Idempotent-Key.
func (cl *Client) CreateLeadForm(ctx context.Context, access appads.Secret, pageID string, form appads.LeadForm, key appads.IdempotencyKey) (string, error) {
	body, err := NewLeadFormRequest(form)
	if err != nil {
		return "", err
	}
	if pageID == "" || key == "" {
		return "", missing("page id or idempotency key")
	}
	page, err := cl.PageAccess(ctx, access, pageID)
	if err != nil {
		return "", err
	}
	var out idResponse
	path := "/" + url.PathEscape(pageID) + "/leadgen_forms"
	err = cl.do(ctx, call{method: http.MethodPost, path: path, body: body, token: page, out: &out, idem: key})
	if err != nil {
		return "", err
	}
	if out.ID == "" {
		return "", fmt.Errorf("meta POST %s: %w: the answer has no id", path, appads.ErrMetaUnavailable)
	}
	return out.ID, nil
}
