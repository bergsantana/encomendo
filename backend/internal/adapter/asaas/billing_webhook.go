package asaas

import (
	"encoding/json"
	"strings"

	appbilling "github.com/bergsantana/encomendo/backend/internal/app/billing"
)

// BillingEnvelope is what the public billing webhook reads of a body before
// storing it: the event's id (opaque, it contains '&'), its type, and the
// Asaas customer the payment is about, empty for an event with no payment.
// Nothing else is read there, and no amount or status is ever taken from a
// body (ADR 0049 section 10).
type BillingEnvelope struct {
	ID, Type, CustomerID string
}

// ParseBillingEnvelope reads the envelope of a parent account's webhook
// body. It returns ErrBadWebhook for a body that is no event: not JSON, or
// without an id or an event name.
func ParseBillingEnvelope(body []byte) (BillingEnvelope, error) {
	var in struct {
		ID      string `json:"id"`
		Event   string `json:"event"`
		Payment *struct {
			Customer string `json:"customer"`
		} `json:"payment"`
	}
	if err := json.Unmarshal(body, &in); err != nil || in.ID == "" || in.Event == "" {
		return BillingEnvelope{}, ErrBadWebhook
	}
	env := BillingEnvelope{ID: in.ID, Type: in.Event}
	if in.Payment != nil {
		env.CustomerID = in.Payment.Customer
	}
	return env, nil
}

// ParseBillingDelivery is ParseBillingEnvelope as the parent webhook's
// handler takes it (handler.BillingWebhookDeps.Parse): the event's id,
// type and customer, with the body left for the handler to set.
func ParseBillingDelivery(body []byte) (appbilling.WebhookDelivery, error) {
	env, err := ParseBillingEnvelope(body)
	if err != nil {
		return appbilling.WebhookDelivery{}, err
	}
	return appbilling.WebhookDelivery{CustomerID: env.CustomerID, EventID: env.ID, EventType: env.Type}, nil
}

// ParseBillingWebhook reads a stored body for the billing worker: which
// payment to read back. It is an appbilling.WebhookParser. Only the events of
// BillingEvents that name their payment ask for anything; any other is
// WebhookOther, stored and ignored.
func ParseBillingWebhook(body []byte) (appbilling.WebhookEvent, error) {
	var in struct {
		Event   string `json:"event"`
		Payment *struct {
			ID string `json:"id"`
		} `json:"payment"`
	}
	if _, err := ParseBillingEnvelope(body); err != nil {
		return appbilling.WebhookEvent{}, err
	}
	if err := json.Unmarshal(body, &in); err != nil {
		return appbilling.WebhookEvent{}, ErrBadWebhook
	}
	if in.Payment == nil || in.Payment.ID == "" || !IsBillingEvent(in.Event) || !strings.HasPrefix(in.Event, "PAYMENT_") {
		return appbilling.WebhookEvent{Kind: appbilling.WebhookOther}, nil
	}
	return appbilling.WebhookEvent{Kind: appbilling.WebhookPayment, PaymentID: in.Payment.ID}, nil
}

var _ appbilling.WebhookParser = ParseBillingWebhook
