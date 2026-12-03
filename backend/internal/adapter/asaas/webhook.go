package asaas

import (
	"encoding/json"
	"errors"

	"github.com/bergsantana/encomendo/backend/internal/app/charge"
)

// ErrBadWebhook means a webhook body is not an Asaas event: not JSON, or
// without an id or an event name.
var ErrBadWebhook = errors.New("asaas: not a webhook event")

// ParseWebhook reads the identifying fields of an Asaas webhook body: the
// event id (opaque, it contains '&'), the event type, the account the event
// is about, and the payment and installment ids of a payment event. It reads
// nothing else on purpose: the worker reads the payment back from Asaas and
// never takes an amount or a status from the body (ADR 0039 section 5).
// Unknown fields and unknown event types are fine.
func ParseWebhook(body []byte) (charge.WebhookEvent, error) {
	var in struct {
		ID      string `json:"id"`
		Event   string `json:"event"`
		Account struct {
			ID string `json:"id"`
		} `json:"account"`
		Payment *struct {
			ID          string `json:"id"`
			Installment string `json:"installment"`
		} `json:"payment"`
	}
	if err := json.Unmarshal(body, &in); err != nil || in.ID == "" || in.Event == "" {
		return charge.WebhookEvent{}, ErrBadWebhook
	}
	ev := charge.WebhookEvent{ID: in.ID, Type: in.Event, AccountID: in.Account.ID}
	if in.Payment != nil {
		ev.PaymentID, ev.InstallmentID = in.Payment.ID, in.Payment.Installment
	}
	return ev, nil
}
