package config

import (
	"net/mail"
	"strings"
	"time"
)

// DevBillingWebhookToken is the parent webhook's token on a local stack
// (docker-compose, fakeasaas) when ASAAS_BILLING_WEBHOOK_TOKEN is unset. It
// is in the repository, so Load refuses it outside development and test.
const DevBillingWebhookToken = "encomendo-dev-asaas-billing-webhook-token" //nolint:gosec // G101: a public development value on purpose, refused outside development by billing

// MinBillingWebhookToken is the shortest parent webhook token accepted (ADR
// 0049 section 15).
const MinBillingWebhookToken = 32

// BillingWebhookPath is the parent account's webhook, on the API.
const BillingWebhookPath = "/api/v1/webhooks/asaas-billing"

// Billing configures plans and billing (ADR 0049): Encomendo's own Asaas
// account billing the stores. With Enabled false, the default and
// production's until the user turns it on (C16), nothing else is read: the
// billing routes answer 404, the worker skips billing, every feature is
// included and the fee stays the per-store value of ADR 0048.
type Billing struct {
	Enabled bool
	// BaseURL and APIKey are Asaas's API root and Encomendo's own (parent)
	// key: ASAAS_BASE_URL and ASAAS_API_KEY, required here even with
	// ASAAS_ENABLED off.
	BaseURL string
	APIKey  Secret
	// WebhookBaseURL is ASAAS_WEBHOOK_BASE_URL, the API's public base.
	WebhookBaseURL string
	// WebhookToken is ASAAS_BILLING_WEBHOOK_TOKEN, the parent webhook's
	// authToken, at least MinBillingWebhookToken characters.
	WebhookToken Secret
	// WebhookEmail is ASAAS_BILLING_WEBHOOK_EMAIL, where Asaas warns when
	// the parent webhook's queue pauses.
	WebhookEmail string
	// LiveSince is BILLING_LIVE_SINCE, a day (midnight UTC): no trial
	// starts before it (ADR 0049 section 2).
	LiveSince time.Time
	// CardRates is ASAAS_CARD_RATES, the fallback of Encomendo's own card
	// rates for the 12x surcharge (C11).
	CardRates CardRates
}

// WebhookURL is the parent webhook's public URL, which EnsureWebhook
// registers.
func (b Billing) WebhookURL() string { return b.WebhookBaseURL + BillingWebhookPath }

// billing reads the billing settings (ADR 0049 section 15). With
// BILLING_ENABLED off nothing else is read.
func (r *reader) billing(env Environment) Billing {
	b := Billing{Enabled: r.boolean("BILLING_ENABLED", false)}
	if !b.Enabled {
		return Billing{}
	}
	b.BaseURL = strings.TrimRight(r.required("ASAAS_BASE_URL"), "/")
	b.APIKey = Secret{value: r.required("ASAAS_API_KEY")}
	b.WebhookBaseURL = strings.TrimRight(r.required("ASAAS_WEBHOOK_BASE_URL"), "/")
	r.checkURL("ASAAS_BASE_URL", b.BaseURL, env)
	r.checkURL("ASAAS_WEBHOOK_BASE_URL", b.WebhookBaseURL, env)
	b.WebhookToken = r.billingWebhookToken(env)
	b.WebhookEmail = r.required("ASAAS_BILLING_WEBHOOK_EMAIL")
	if b.WebhookEmail != "" {
		_, err := mail.ParseAddress(b.WebhookEmail)
		r.check(err == nil && !strings.ContainsAny(b.WebhookEmail, "<> "), "ASAAS_BILLING_WEBHOOK_EMAIL must be an e-mail address, got %q", b.WebhookEmail)
	}
	if since := r.required("BILLING_LIVE_SINCE"); since != "" {
		day, err := time.Parse(time.DateOnly, since)
		r.check(err == nil && day.Year() >= 2000, "BILLING_LIVE_SINCE must be a day as YYYY-MM-DD, got %q", since)
		b.LiveSince = day
	}
	b.CardRates = r.cardRates()
	return b
}

// billingWebhookToken reads ASAAS_BILLING_WEBHOOK_TOKEN: the development
// value when unset on a local stack, required and long enough elsewhere,
// and never the development value outside it.
func (r *reader) billingWebhookToken(env Environment) Secret {
	token := r.str("ASAAS_BILLING_WEBHOOK_TOKEN", "")
	if token == "" && env.IsLocal() {
		return Secret{value: DevBillingWebhookToken}
	}
	r.check(len(token) >= MinBillingWebhookToken,
		"ASAAS_BILLING_WEBHOOK_TOKEN must be set, with at least %d characters", MinBillingWebhookToken)
	r.check(env.IsLocal() || token != DevBillingWebhookToken,
		"ASAAS_BILLING_WEBHOOK_TOKEN must not be the development value outside development")
	return Secret{value: token}
}
