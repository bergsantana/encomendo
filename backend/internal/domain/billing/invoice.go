package billing

import (
	"fmt"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// InvoiceKind says why an invoice exists. The values are part of the API
// contract and of billing_invoices.kind.
type InvoiceKind string

// The kinds (ADR 0049 sections 2 to 4).
const (
	// InvoiceFirst is the first period after the trial, due on the period's
	// first day, which is the trial's end.
	InvoiceFirst InvoiceKind = "first"
	// InvoiceRenewal is a later period, issued RenewalLeadDays before it
	// starts and due on its first day.
	InvoiceRenewal InvoiceKind = "renewal"
	// InvoiceProration is an upgrade's difference for the days left, due
	// the day of the upgrade.
	InvoiceProration InvoiceKind = "proration"
	// InvoiceReactivation is the plan chosen after a cancel, due the day it
	// is chosen; paying it starts a period on the payment date.
	InvoiceReactivation InvoiceKind = "reactivation"
)

// Valid reports whether k is a known kind.
func (k InvoiceKind) Valid() bool {
	switch k {
	case InvoiceFirst, InvoiceRenewal, InvoiceProration, InvoiceReactivation:
		return true
	}
	return false
}

// paysPeriod reports whether an invoice of kind k pays a whole period.
func (k InvoiceKind) paysPeriod() bool { return k != InvoiceProration }

// InvoiceState is where an invoice stands. The values are part of the API
// contract.
type InvoiceState string

// The invoice states. Open moves to paid or void; a lost chargeback moves a
// paid invoice back to open (Reopen).
const (
	InvoiceStateOpen InvoiceState = "open"
	InvoiceStatePaid InvoiceState = "paid"
	InvoiceStateVoid InvoiceState = "void"
)

// Valid reports whether s is a known state.
func (s InvoiceState) Valid() bool {
	return s == InvoiceStateOpen || s == InvoiceStatePaid || s == InvoiceStateVoid
}

// VoidReason says why an invoice was voided. The values are stored in
// billing_invoices.void_reason.
type VoidReason string

// The reasons.
const (
	// VoidReissued: the plan, cycle or price changed, and the invoice is
	// issued again (C22).
	VoidReissued VoidReason = "reissued"
	// VoidCancelled: the subscription is cancelled, or will be.
	VoidCancelled VoidReason = "cancelled"
	// VoidSuperseded: the invoice no longer pays any period the
	// subscription has, after a reactivation re-dated it.
	VoidSuperseded VoidReason = "superseded"
)

// Valid reports whether r is a known reason.
func (r VoidReason) Valid() bool {
	return r == VoidReissued || r == VoidCancelled || r == VoidSuperseded
}

// Invoice is one of Encomendo's invoices to a store (a Fatura, never a
// Cobrança): a snapshot of the plan it prices, the period it pays, its
// amount and due date. Only a Subscription issues one.
type Invoice struct {
	tenant       shared.TenantID
	id           shared.ID
	subscription shared.ID
	kind         InvoiceKind
	plan         PlanRef
	periodStart  shared.CivilDate
	periodEnd    shared.CivilDate
	amount       shared.Money
	due          shared.CivilDate
	state        InvoiceState
	paidAt       time.Time
	voidReason   VoidReason
	issuedAt     time.Time
	version      int
}

// invoiceSpec is what a subscription issues.
type invoiceSpec struct {
	id     shared.ID
	kind   InvoiceKind
	plan   PlanRef
	start  shared.CivilDate
	end    shared.CivilDate
	amount shared.Money
	due    shared.CivilDate
	now    time.Time
}

func (s *Subscription) issue(sp invoiceSpec) (*Invoice, error) {
	inv := &Invoice{
		tenant: s.tenant, id: sp.id, subscription: s.id, kind: sp.kind, plan: sp.plan, periodStart: sp.start,
		periodEnd: sp.end, amount: sp.amount, due: sp.due, state: InvoiceStateOpen, issuedAt: sp.now, version: 1,
	}
	if sp.id.IsZero() || sp.now.IsZero() || !inv.wellFormed() {
		return nil, fmt.Errorf("billing: issue a %s invoice of %v: %w", sp.kind, sp.plan, shared.ErrInvalid)
	}
	return inv, nil
}

// wellFormed reports whether the invoice keeps the rules every invoice
// keeps, whatever its state.
func (i *Invoice) wellFormed() bool {
	return !i.tenant.IsZero() && !i.subscription.IsZero() && i.kind.Valid() && i.plan.valid() &&
		!i.periodStart.IsZero() && i.periodEnd.After(i.periodStart) && !i.due.IsZero() &&
		i.amount.Currency() == "BRL" && i.amount.Cents() >= MinInvoiceCents && i.amount.Cents() <= 2*maxPriceCents
}

// InvoiceRecord is an invoice as a repository stores it.
type InvoiceRecord struct {
	Tenant       shared.TenantID
	ID           shared.ID
	Subscription shared.ID
	Kind         InvoiceKind
	Plan         PlanRef
	PeriodStart  shared.CivilDate
	PeriodEnd    shared.CivilDate
	Amount       shared.Money
	Due          shared.CivilDate
	State        InvoiceState
	PaidAt       time.Time // set exactly when paid
	VoidReason   VoidReason
	IssuedAt     time.Time
	Version      int
}

// RestoreInvoice rebuilds a stored invoice. It returns ErrInvalidRecord for
// a record that breaks a rule a stored invoice keeps.
func RestoreInvoice(r InvoiceRecord) (*Invoice, error) {
	inv := &Invoice{
		tenant: r.Tenant, id: r.ID, subscription: r.Subscription, kind: r.Kind, plan: r.Plan, periodStart: r.PeriodStart,
		periodEnd: r.PeriodEnd, amount: r.Amount, due: r.Due, state: r.State, paidAt: r.PaidAt, voidReason: r.VoidReason,
		issuedAt: r.IssuedAt, version: r.Version,
	}
	ok := !r.ID.IsZero() && r.Version >= 1 && inv.wellFormed() && r.State.Valid() &&
		(r.State == InvoiceStatePaid) == !r.PaidAt.IsZero() && (r.State == InvoiceStateVoid) == r.VoidReason.Valid()
	if !ok {
		return nil, fmt.Errorf("restore invoice %v: %w", r.ID, ErrInvalidRecord)
	}
	return inv, nil
}

// TenantID returns the store billed.
func (i *Invoice) TenantID() shared.TenantID { return i.tenant }

// ID returns the invoice's id.
func (i *Invoice) ID() shared.ID { return i.id }

// Subscription returns the id of the subscription that issued it.
func (i *Invoice) Subscription() shared.ID { return i.subscription }

// Kind returns why the invoice exists.
func (i *Invoice) Kind() InvoiceKind { return i.kind }

// Plan returns the catalogue row the invoice prices.
func (i *Invoice) Plan() PlanRef { return i.plan }

// PeriodStart returns the first day of the period the invoice pays.
func (i *Invoice) PeriodStart() shared.CivilDate { return i.periodStart }

// PeriodEnd returns the day after the last day the invoice pays: the next
// period's start.
func (i *Invoice) PeriodEnd() shared.CivilDate { return i.periodEnd }

// Amount returns what the invoice asks. An "Acréscimo do cartão" is never
// part of it (Payment.Surcharge).
func (i *Invoice) Amount() shared.Money { return i.amount }

// Due returns the due date.
func (i *Invoice) Due() shared.CivilDate { return i.due }

// State returns where the invoice stands.
func (i *Invoice) State() InvoiceState { return i.state }

// Open reports whether the invoice still takes a payment.
func (i *Invoice) Open() bool { return i.state == InvoiceStateOpen }

// PaidAt returns when it was paid; zero unless paid.
func (i *Invoice) PaidAt() time.Time { return i.paidAt }

// VoidReason returns why it was voided; "" unless void.
func (i *Invoice) VoidReason() VoidReason { return i.voidReason }

// IssuedAt returns when it was issued.
func (i *Invoice) IssuedAt() time.Time { return i.issuedAt }

// Version returns the version the invoice was read or issued at.
func (i *Invoice) Version() int { return i.version }

// AllowsInstallments reports whether the invoice may be paid on the card in
// up to 12 installments: an invoice of a yearly plan, of any kind (C11).
func (i *Invoice) AllowsInstallments() bool { return i.plan.Cycle == CycleYearly }

// overdue reports whether the invoice is open past the day after its due
// date: what makes a subscription past due.
func (i *Invoice) overdue(today shared.CivilDate) bool {
	return i.state == InvoiceStateOpen && onOrAfter(today, i.due.AddDays(pastDueAfterDays))
}

func (i *Invoice) markPaid(at time.Time) {
	i.state, i.paidAt = InvoiceStatePaid, at
}

func (i *Invoice) void(reason VoidReason) {
	i.state, i.voidReason = InvoiceStateVoid, reason
}

// Redate moves the period the invoice pays to start on start, keeping its
// length in its plan's cycle: what paying a suspended or cancelled
// subscription does (ADR 0049 section 3). The due date stays, as history.
// It returns ErrInvoiceNotOpen for a void invoice, and shared.ErrInvalid
// for an unset start or a proration, which pays days, not a period.
func (i *Invoice) Redate(start shared.CivilDate) error {
	if i.state == InvoiceStateVoid {
		return ErrInvoiceNotOpen
	}
	if start.IsZero() || !i.kind.paysPeriod() {
		return fmt.Errorf("billing: re-date a %s invoice to %q: %w", i.kind, start, shared.ErrInvalid)
	}
	i.periodStart, i.periodEnd = start, i.plan.Cycle.End(start)
	return nil
}

// Reopen opens a paid invoice again, due today: a chargeback was lost, so
// the invoice is unpaid and runs to past due and suspension as any other
// (ADR 0049 section 6). It returns ErrInvalidMove unless the invoice is
// paid.
func (i *Invoice) Reopen(today shared.CivilDate) error {
	if i.state != InvoiceStatePaid || today.IsZero() {
		return ErrInvalidMove
	}
	i.state, i.paidAt, i.due = InvoiceStateOpen, time.Time{}, today
	return nil
}
