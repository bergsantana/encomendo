package order

import (
	"errors"
	"fmt"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/catalog"
	"github.com/bergsantana/encomendo/backend/internal/domain/customer"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/workflow"
)

// ErrInvalidRecord means a stored order cannot be restored: a bug or a
// broken row, never bad input, so it does not match shared.ErrInvalid and
// never becomes a 400.
var ErrInvalidRecord = errors.New("order: invalid stored order")

// Record is every field of an order, as repositories store it.
type Record struct {
	Tenant          shared.TenantID
	ID              shared.OrderID
	Number          Number
	Customer        shared.CustomerID
	WorkflowID      shared.WorkflowID
	WorkflowVersion int
	StatusKey       workflow.StatusKey // the last real status; a cancelled order keeps the one it left
	Lines           []LineRecord
	Terms           Terms
	Payments        []PaymentRecord

	ReleaseDate           shared.CivilDate
	ReleasedBy            shared.UserID
	DepositConfirmedCents *int64 // the deposit due when it was confirmed; nil before
	Promise               shared.CivilDate
	PromiseChangedByHand  bool
	HandedOverAs          Handover
	HandedOverAt          time.Time
	CancelledAt           time.Time
	CancelReason          string
	// CarrierPostedAt is when the carrier posted an order staff had not yet
	// handed over (ADR 0038); zero when it did not.
	CarrierPostedAt time.Time
	// CarrierDeliveredAt is when the tracking said delivered while the order
	// could not be handed over (ADR 0041); zero when it did not.
	CarrierDeliveredAt time.Time

	Tracking  shared.SecretHash
	CreatedAt time.Time
	CreatedBy shared.UserID
	Version   int

	Origin        Origin                 // empty restores as OriginAdmin
	Contact       *PlacedContact         // a store page order's; nil otherwise
	ClientAccount shared.ClientAccountID // zero when in no account

	// Document is the order's own CPF or CNPJ (ADR 0042), zero for none;
	// DocumentDiffers its store page mark. The repository opens the document
	// whenever it reads the order record, whatever the scope; the store page
	// and the client area read the client views instead, which carry neither,
	// and only the staff views answer it, masked by role.
	Document        customer.Document
	DocumentDiffers bool

	// Checkout is the order's checkout term (ADR 0046), nil for none.
	Checkout *Checkout

	// ProgressUnread says the scope that read the record cannot see the
	// items' progress (a store page or a client; ADR 0032), so every item's
	// Stock and StartedOn are empty though a reserved item says reserved.
	// Restore then skips the checks that need them (security review of PR
	// D); such an order is for reading, never for a staff write.
	ProgressUnread bool
}

// LineRecord is a stored line.
type LineRecord struct {
	ID                             shared.OrderLineID
	Kit                            *KitSnapshot
	Price                          shared.Money
	AssemblyDays, SafetyMarginDays *int
	Items                          []ItemRecord
}

// ItemRecord is a stored item. Sourcing comes from the staff-only table.
type ItemRecord struct {
	ID        shared.OrderItemID
	Snapshot  ItemSnapshot
	Sourcing  Sourcing
	Status    ItemStatus
	Check     *Check
	Expected  shared.CivilDate
	ArrivedOn shared.CivilDate
	Promised  shared.CivilDate // the supplier's promised date; zero when none
	Stock     StockState       // stock items only; "" before release (ADR 0032)
	StartedOn shared.CivilDate // in-house items in production; zero otherwise
	// SourcingPending says the item has no sourcing row yet: a store page
	// order before the team's first save (ADR 0033). Sourcing is empty.
	SourcingPending bool
}

// PaymentRecord is a stored payment. Charge and Attempt are zero for a
// payment recorded by hand; CardCost and Refunded may be the zero Money,
// read as zero in the order's currency (payments stored before ADR 0039).
type PaymentRecord struct {
	ID         shared.PaymentID
	Kind       PaymentKind
	Amount     shared.Money
	Method     PaymentMethod
	By         shared.UserID
	At         time.Time
	VoidedBy   shared.UserID
	VoidedAt   time.Time
	VoidReason string

	Charge       shared.ChargeID
	Attempt      shared.ChargeAttemptID
	Installments int
	CardCost     shared.Money
	Refunded     shared.Money
}

// Record returns every field of the order, for the repository to store.
func (o *Order) Record() Record {
	r := Record{
		Tenant: o.tenant, ID: o.id, Number: o.number, Customer: o.customer,
		WorkflowID: o.workflow.ID(), WorkflowVersion: o.workflow.Version(), StatusKey: o.status.Key,
		Terms: cloneTerms(o.terms), ReleaseDate: o.releaseDate, ReleasedBy: o.releasedBy,
		DepositConfirmedCents: clonePtr(o.depositFrozen), Promise: o.promise, PromiseChangedByHand: o.promiseByHand,
		HandedOverAs: o.handedOverAs, HandedOverAt: o.handedOverAt,
		CancelledAt: o.cancelledAt, CancelReason: o.cancelReason, CarrierPostedAt: o.carrierPostedAt,
		CarrierDeliveredAt: o.carrierDeliveredAt,
		Tracking:           o.tracking, CreatedAt: o.createdAt, CreatedBy: o.createdBy, Version: o.version,
		Origin: o.origin, Contact: clonePtr(o.contact), ClientAccount: o.clientAccount,
		Document: o.document, DocumentDiffers: o.documentDiffers, Checkout: clonePtr(o.checkout),
	}
	if o.Phase() == workflow.PhaseCancelled {
		r.StatusKey = o.lastStatus().Key
	}
	for _, l := range o.lines {
		lr := LineRecord{ID: l.id, Kit: clonePtr(l.kit), Price: l.price, AssemblyDays: clonePtr(l.assemblyDays), SafetyMarginDays: clonePtr(l.marginDays)}
		for _, i := range l.items {
			lr.Items = append(lr.Items, ItemRecord{
				ID: i.id, Snapshot: cloneSnapshot(i.snapshot), Sourcing: cloneSourcing(i.sourcing),
				Status: i.status, Check: clonePtr(i.check), Expected: i.expected, ArrivedOn: i.arrivedOn, Promised: i.promised,
				Stock: i.stock, StartedOn: i.startedOn, SourcingPending: i.sourcingPending,
			})
		}
		r.Lines = append(r.Lines, lr)
	}
	for _, p := range o.payments {
		r.Payments = append(r.Payments, PaymentRecord{
			ID: p.id, Kind: p.kind, Amount: p.amount, Method: p.method, By: p.by, At: p.at,
			VoidedBy: p.voidedBy, VoidedAt: p.voidedAt, VoidReason: p.voidReason,
			Charge: p.charge, Attempt: p.attempt, Installments: p.installments, CardCost: p.cardCost, Refunded: p.refunded,
		})
	}
	return r
}

// lastStatus returns the status a cancelled order left. Cancel records it
// as the From of its history entry, and Restore keeps it from the record.
func (o *Order) lastStatus() workflow.Status {
	if o.cancelledFrom.Key != "" {
		return o.cancelledFrom
	}
	return o.workflow.First()
}

// Restore rebuilds an order from its record and the workflow it was made
// with, which the caller loads by r.WorkflowID and r.WorkflowVersion. It
// returns ErrInvalidRecord when wf is not that workflow, a status or item
// state does not belong to it, or a field is missing.
func Restore(r Record, wf workflow.Workflow) (*Order, error) {
	if wf.ID() != r.WorkflowID || wf.Version() != r.WorkflowVersion {
		return nil, fmt.Errorf("%w: order %v is on workflow %v v%d", ErrInvalidRecord, r.ID, r.WorkflowID, r.WorkflowVersion)
	}
	status, ok := wf.Status(r.StatusKey)
	if !ok || status.Phase == workflow.PhaseCancelled {
		return nil, fmt.Errorf("%w: order %v has status %q", ErrInvalidRecord, r.ID, r.StatusKey)
	}
	if r.ID.IsZero() || r.Tenant.IsZero() || !r.Number.Valid() || r.Version < 1 || len(r.Lines) == 0 {
		return nil, fmt.Errorf("%w: order %v is missing fields", ErrInvalidRecord, r.ID)
	}
	origin := r.Origin
	if origin == "" {
		origin = OriginAdmin
	}
	if !origin.Valid() || (origin == OriginStore) != (r.Contact != nil) {
		return nil, fmt.Errorf("%w: order %v has origin %q", ErrInvalidRecord, r.ID, r.Origin)
	}
	if !checkCheckoutRecord(r.Checkout, origin, !r.CancelledAt.IsZero()) {
		return nil, fmt.Errorf("%w: order %v has a checkout term that does not fit it", ErrInvalidRecord, r.ID)
	}
	if s := r.Terms.Shipping; s != nil && (r.Terms.Handover != HandoverDelivery || s.Option.Price.Currency() != r.Terms.Freight.Currency()) {
		// A quoted option belongs to a delivery, in the order's currency; the frete may
		// differ from its price once staff adjusted it, so it is not compared.
		return nil, fmt.Errorf("%w: order %v has a shipping choice that does not fit its terms", ErrInvalidRecord, r.ID)
	}
	o := &Order{
		tenant: r.Tenant, id: r.ID, number: r.Number, customer: r.Customer, workflow: wf, status: status,
		terms: cloneTerms(r.Terms), releaseDate: r.ReleaseDate, releasedBy: r.ReleasedBy,
		depositFrozen: clonePtr(r.DepositConfirmedCents), promise: r.Promise, promiseByHand: r.PromiseChangedByHand,
		handedOverAs: r.HandedOverAs, handedOverAt: r.HandedOverAt, carrierPostedAt: r.CarrierPostedAt,
		carrierDeliveredAt: r.CarrierDeliveredAt,
		tracking:           r.Tracking, createdAt: r.CreatedAt, createdBy: r.CreatedBy, version: r.Version,
		origin: origin, contact: clonePtr(r.Contact), clientAccount: r.ClientAccount,
		document: r.Document, documentDiffers: r.DocumentDiffers && !r.Document.IsZero(),
		checkout: clonePtr(r.Checkout),
	}
	if !r.CancelledAt.IsZero() {
		o.cancelledFrom, o.status = status, workflow.Cancelled
		o.cancelledAt, o.cancelReason = r.CancelledAt, r.CancelReason
	}
	if err := o.restoreLines(r.Lines, r.ProgressUnread); err != nil {
		return nil, err
	}
	for _, p := range r.Payments {
		pay, err := o.restorePayment(p)
		if err != nil {
			return nil, err
		}
		o.payments = append(o.payments, pay)
	}
	return o, nil
}

// restorePayment rebuilds a stored payment. It returns ErrInvalidRecord for
// a charge without its attempt (or the reverse), a card cost or a refund on
// a payment recorded by hand, a negative card cost, or a refund that is
// negative or above the amount.
func (o *Order) restorePayment(p PaymentRecord) (Payment, error) {
	currency := o.currency()
	cardCost, refunded := orZero(p.CardCost, currency), orZero(p.Refunded, currency)
	online := !p.Attempt.IsZero()
	switch {
	case p.Charge.IsZero() == online,
		!online && (!cardCost.IsZero() || !refunded.IsZero() || p.Installments != 0),
		cardCost.Currency() != currency || cardCost.IsNegative(),
		refunded.Currency() != currency || refunded.IsNegative() || refunded.Cents() > p.Amount.Cents():
		return Payment{}, fmt.Errorf("%w: payment %v of order %v", ErrInvalidRecord, p.ID, o.id)
	}
	return Payment{
		id: p.ID, kind: p.Kind, amount: p.Amount, method: p.Method, by: p.By, at: p.At,
		voidedBy: p.VoidedBy, voidedAt: p.VoidedAt, voidReason: p.VoidReason,
		charge: p.Charge, attempt: p.Attempt, installments: p.Installments, cardCost: cardCost, refunded: refunded,
	}, nil
}

// orZero returns m, or zero in currency when m is the zero Money.
func orZero(m shared.Money, currency string) shared.Money {
	if m.Currency() == "" {
		return mustMoney(0, currency)
	}
	return m
}

func (o *Order) restoreLines(lines []LineRecord, progressUnread bool) error {
	for _, lr := range lines {
		l := Line{id: lr.ID, kit: clonePtr(lr.Kit), price: lr.Price, assemblyDays: clonePtr(lr.AssemblyDays), marginDays: clonePtr(lr.SafetyMarginDays)}
		for _, ir := range lr.Items {
			if progressUnread && ir.Status == ItemReserved {
				// The status says what the scope could not read.
				ir.Stock = StockReserved
			}
			if err := checkItemRecord(ir); err != nil {
				return err
			}
			if ir.SourcingPending && (o.origin != OriginStore || !sourcingEmpty(ir.Sourcing)) {
				// Only a store page order waits for its sourcing (ADR 0033).
				return fmt.Errorf("%w: item %v has pending sourcing", ErrInvalidRecord, ir.ID)
			}
			l.items = append(l.items, Item{
				id: ir.ID, line: lr.ID, snapshot: cloneSnapshot(ir.Snapshot), sourcing: cloneSourcing(ir.Sourcing),
				status: ir.Status, check: clonePtr(ir.Check), expected: ir.Expected, arrivedOn: ir.ArrivedOn, promised: ir.Promised,
				stock: ir.Stock, startedOn: ir.StartedOn, sourcingPending: ir.SourcingPending,
			})
		}
		o.lines = append(o.lines, l)
	}
	return nil
}

// checkItemRecord returns ErrInvalidRecord for a stored item whose state
// breaks a rule a stored item always keeps: a status outside its mode's
// lifecycles; a stock state on an item that is not stock, or an unknown
// one; reserved without the stock state that says so, or that stock state
// on an item in another status but installed (the two live in different
// tables, so no CHECK ties them, ADR 0032); a start day on an item that is
// not in-house, or on one back in Na fila. An item in production may have
// no start day: it was moved by hand before milestone 6.
func checkItemRecord(ir ItemRecord) error {
	mode := ir.Snapshot.SourcingMode
	switch {
	case !validItemStatus(mode, ir.Status):
		return fmt.Errorf("%w: item %v has status %q", ErrInvalidRecord, ir.ID, ir.Status)
	case !ir.Stock.Valid() || (ir.Stock != "" && mode != catalog.ModeStock):
		return fmt.Errorf("%w: item %v has stock state %q", ErrInvalidRecord, ir.ID, ir.Stock)
	case ir.Status == ItemReserved && ir.Stock != StockReserved:
		return fmt.Errorf("%w: item %v is reserved without its stock state", ErrInvalidRecord, ir.ID)
	case ir.Stock == StockReserved && ir.Status != ItemReserved && ir.Status != ItemInstalled:
		// A reserved item is off the shelf: it never takes the bought path.
		return fmt.Errorf("%w: item %v has stock reserved in status %q", ErrInvalidRecord, ir.ID, ir.Status)
	case !ir.StartedOn.IsZero() && ir.Status == ItemPlanned:
		return fmt.Errorf("%w: item %v is queued with a start day", ErrInvalidRecord, ir.ID)
	case !ir.StartedOn.IsZero() && mode != catalog.ModeInHouse:
		return fmt.Errorf("%w: item %v has a start day", ErrInvalidRecord, ir.ID)
	}
	return nil
}
