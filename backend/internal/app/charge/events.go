package charge

import (
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Events of the charge use cases, written to the outbox in the transaction
// that caused them. They carry ids and amounts only: never a key, a token or
// a CPF. The history lines of the order screen ("Ana criou uma cobrança",
// "O sistema cancelou a cobrança de {valor} (o pedido mudou)") and the
// worker's follow-ups read them.

// Created is published when staff create a Cobrança.
type Created struct {
	Charge shared.ChargeID   `json:"charge"`
	Order  shared.OrderID    `json:"order"`
	Kind   order.PaymentKind `json:"kind"`
	Amount shared.Money      `json:"amount"`
	By     shared.UserID     `json:"by"`
}

// EventName implements appshared.Event.
func (Created) EventName() string { return "charge.created" }

// Cancelled is published when a Cobrança is cancelled, by staff (By set) or
// by the system after the order changed (By zero).
type Cancelled struct {
	Charge shared.ChargeID `json:"charge"`
	Order  shared.OrderID  `json:"order"`
	Amount shared.Money    `json:"amount"`
	By     shared.UserID   `json:"by"`
}

// EventName implements appshared.Event.
func (Cancelled) EventName() string { return "charge.cancelled" }

// RefundRequested is published when the owner asked Asaas for a refund. The
// order payment changes only when Asaas confirms it, through ApplyPayment.
type RefundRequested struct {
	Charge  shared.ChargeID        `json:"charge"`
	Attempt shared.ChargeAttemptID `json:"attempt"`
	Order   shared.OrderID         `json:"order"`
	Amount  shared.Money           `json:"amount"`
	By      shared.UserID          `json:"by"`
}

// EventName implements appshared.Event.
func (RefundRequested) EventName() string { return "charge.refund_requested" }

// PaymentSeen is published by the store page's check when Asaas says an
// attempt was paid and the order does not show it yet. The worker calls
// ApplyPayment for the provider payment, which records it: the store page
// scope can't write the payment itself.
type PaymentSeen struct {
	Charge          shared.ChargeID        `json:"charge"`
	Attempt         shared.ChargeAttemptID `json:"attempt"`
	ProviderPayment string                 `json:"providerPayment"`
}

// EventName implements appshared.Event.
func (PaymentSeen) EventName() string { return "charge.payment_seen" }

// KeyRejected is published when Asaas refused a store's key during a store
// page call, which can't change the account itself. The worker reads the
// account back from Asaas (RefreshStore), which marks it only when Asaas
// refuses the key again.
type KeyRejected struct {
	Account shared.PaymentAccountID `json:"account"`
}

// EventName implements appshared.Event.
func (KeyRejected) EventName() string { return "charge.key_rejected" }
