package billing

import "github.com/bergsantana/encomendo/backend/internal/domain/shared"

// Events of the billing context. The outbox stores each under the store of
// the transaction that published it, so none repeats the tenant id. They
// carry ids, plans and dates, never the Dados de cobrança. The names are
// stable; consumers select on them.

// Event is one fact a transition reports, published through the outbox.
// It matches appshared.Event.
type Event interface {
	EventName() string
}

// TrialStarted is published when the store's one trial starts; the Dono
// gets an e-mail.
type TrialStarted struct {
	EndsOn shared.CivilDate `json:"endsOn"`
}

// EventName implements Event.
func (TrialStarted) EventName() string { return "billing.trial_started" }

// PlanChanged is published when the plan the store is on changes: the
// trial's end, an upgrade, a pending change applied, a change while
// overdue, a reactivation on another plan. By is zero when the system made
// it.
type PlanChanged struct {
	From PlanRef       `json:"from"`
	To   PlanRef       `json:"to"`
	By   shared.UserID `json:"by"`
}

// EventName implements Event.
func (PlanChanged) EventName() string { return "billing.plan_changed" }

// FeaturesRemoved is published when the plan the store is now on lacks
// features the old one had (C13): the worker pauses the store's ads and
// cancels its scheduled campaigns.
type FeaturesRemoved struct {
	Features []Feature `json:"features"`
}

// EventName implements Event.
func (FeaturesRemoved) EventName() string { return "billing.features_removed" }

// SuspendReason says why a store became unpaid.
type SuspendReason string

// The reasons.
const (
	SuspendUnpaid    SuspendReason = "unpaid"    // the grace ended with an invoice unpaid
	SuspendCancelled SuspendReason = "cancelled" // the Dono's cancel took effect
)

// StoreSuspended is published when the subscription becomes suspended or
// cancelled, so the store becomes unpaid: the effects of C13 run for every
// feature.
type StoreSuspended struct {
	Reason SuspendReason `json:"reason"`
}

// EventName implements Event.
func (StoreSuspended) EventName() string { return "billing.store_suspended" }

// StoreReactivated is published when a payment brings a suspended or
// cancelled subscription back to active. Nothing paused resumes by itself.
type StoreReactivated struct {
	Plan PlanRef `json:"plan"`
}

// EventName implements Event.
func (StoreReactivated) EventName() string { return "billing.store_reactivated" }

// InvoiceIssued is published for every new invoice; the Dono gets an
// e-mail.
type InvoiceIssued struct {
	InvoiceID   shared.ID        `json:"invoiceId"`
	Kind        InvoiceKind      `json:"kind"`
	AmountCents int64            `json:"amountCents"`
	Due         shared.CivilDate `json:"due"`
}

// EventName implements Event.
func (InvoiceIssued) EventName() string { return "billing.invoice_issued" }

// InvoicePaid is published when a payment pays an invoice.
type InvoicePaid struct {
	InvoiceID shared.ID `json:"invoiceId"`
}

// EventName implements Event.
func (InvoicePaid) EventName() string { return "billing.invoice_paid" }

// CancelRequested is published when the Dono cancels the subscription.
// AtOnce is true when it took effect in the same transaction.
type CancelRequested struct {
	EffectiveOn shared.CivilDate `json:"effectiveOn"`
	AtOnce      bool             `json:"atOnce"`
	By          shared.UserID    `json:"by"`
}

// EventName implements Event.
func (CancelRequested) EventName() string { return "billing.cancel_requested" }

// CancelWithdrawn is published when the Dono keeps the subscription
// ("Manter a assinatura").
type CancelWithdrawn struct {
	By shared.UserID `json:"by"`
}

// EventName implements Event.
func (CancelWithdrawn) EventName() string { return "billing.cancel_withdrawn" }

// SubscriptionChanged is published whenever the invoices or the Asaas
// subscription may no longer match the subscription: the worker runs
// Reconcile on it (C22), which is idempotent.
type SubscriptionChanged struct{}

// EventName implements Event.
func (SubscriptionChanged) EventName() string { return "billing.subscription_changed" }
