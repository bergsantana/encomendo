package billing

import (
	"github.com/bergsantana/encomendo/backend/internal/domain/billing"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Events of the billing use cases, besides the domain's, written to the
// outbox in the transaction that caused them. They carry ids, kinds, plans
// and dates: never the Dados de cobrança. cmd/worker turns them into the
// Dono's e-mails (PR 9).

// NoticeKind names one of the dated e-mails Remind sends, once per store
// and day it is about (billing_notices.kind). The values are stable.
type NoticeKind string

// The dated e-mails (ADR 0049 section 2).
const (
	// NoticeTrialEndsIn3Days: three days before the trial ends.
	NoticeTrialEndsIn3Days NoticeKind = "trial_ends_in_3_days"
	// NoticeTrialEndsTomorrow: the day before the trial ends.
	NoticeTrialEndsTomorrow NoticeKind = "trial_ends_tomorrow"
	// NoticePastDue: the subscription became past due; the day is the
	// grace's end, which names the episode.
	NoticePastDue NoticeKind = "past_due"
	// NoticeSuspensionWarning: "Sua loja será suspensa em 2 dias", two days
	// before the grace ends.
	NoticeSuspensionWarning NoticeKind = "suspension_warning"
)

// ReminderDue is published when Remind finds a dated e-mail due and
// records it: the worker sends it. On is the day it is about (the trial's
// end, the grace's end). Chosen is the plan chosen for after the trial, nil
// when none was, so the e-mail says the store falls to Básico mensal (Q1).
type ReminderDue struct {
	Kind   NoticeKind       `json:"kind"`
	On     shared.CivilDate `json:"on"`
	Plan   billing.PlanRef  `json:"plan"`
	Chosen *billing.PlanRef `json:"chosen,omitempty"`
}

// EventName implements appshared.Event.
func (ReminderDue) EventName() string { return "billing.reminder_due" }

// PaymentRefundDue is published when a payment confirmed at Asaas paid
// nothing: a second payment of an invoice, or a payment of an invoice
// voided or no longer fitting (C23). The system refunds it, and the Dono
// gets an e-mail.
type PaymentRefundDue struct {
	Payment shared.ID `json:"payment"`
	Invoice shared.ID `json:"invoice"`
}

// EventName implements appshared.Event.
func (PaymentRefundDue) EventName() string { return "billing.payment_refund_due" }

// InvoiceChargedBack is published when a paid invoice's payment was taken
// back (a lost chargeback): the invoice is open again, due that day, and
// runs to past due and suspension as any other (ADR 0049 section 6).
type InvoiceChargedBack struct {
	Payment shared.ID `json:"payment"`
	Invoice shared.ID `json:"invoice"`
}

// EventName implements appshared.Event.
func (InvoiceChargedBack) EventName() string { return "billing.invoice_charged_back" }
