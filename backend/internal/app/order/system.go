package order

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
	"github.com/bergsantana/encomendo/backend/internal/domain/workflow"
)

// systemGrants are the permissions the system's writes reach through the
// order's ports, as a staff payment or release does: the catalog's sourcing
// of a store page order (order:write) and its suppliers' names
// (catalog:read), and the stock asked and held (order:read, order:write).
var systemGrants = []identity.Permission{identity.PermOrderRead, identity.PermOrderWrite, identity.PermCatalogRead}

// SystemDeps are the System's ports. Every one is required but Stock,
// which is nil while Estoque is not wired, as in Deps.
type SystemDeps struct {
	Repo Repository
	// Measurements queues "Pagamento" for an online payment of a measured
	// order (ADR 0043, phase 4).
	Measurements Measurements
	Catalog      Catalog // Sourcing only: a store page order's first save
	Stock        StockReserver
	Workflows    Workflows
	Store        Store
	Tx           appshared.TxManager
	Events       appshared.EventPublisher
	Clock        appshared.Clock
	IDs          appshared.IDGenerator
}

// System is the order writes the worker makes as the system, for one
// store (ADR 0039): it records an online payment the provider confirmed,
// applies its refund, and releases a store page order placed with no sinal
// due. Each runs the path a staff payment or release runs (the store page
// order's sourcing, the capacity plan and the shelf, the stock hold, the
// same outbox events), so purchasing, stock and production follow as after
// a sinal recorded by hand; none builds the staff view, which reads the
// customer.
//
// Authorization and transactions follow app/relay: ctx carries the store's
// system principal (authz.WithPrincipal, which sets the system scope), each
// method calls authz.RequireSystem and refuses a tenant other than the
// principal's, and runs in s.Tx.WithinTx, which opens a transaction in that
// scope or joins the caller's (a savepoint). The charge worker should call
// them inside its own transaction, so the attempt's state and the order's
// payment or refund commit together and a redelivered event finds both.
// Staff use cases still refuse the system principal: only these methods
// grant it the permissions their ports check (authz.GrantSystem).
type System struct{ s *Service }

// NewSystem returns the System over d, or an error naming the first
// dependency that is missing.
func NewSystem(d SystemDeps) (*System, error) {
	for _, dep := range []struct {
		name    string
		missing bool
	}{
		{"Repo", d.Repo == nil}, {"Measurements", d.Measurements == nil}, {"Catalog", d.Catalog == nil}, {"Workflows", d.Workflows == nil},
		{"Store", d.Store == nil}, {"Tx", d.Tx == nil}, {"Events", d.Events == nil},
		{"Clock", d.Clock == nil}, {"IDs", d.IDs == nil},
	} {
		if dep.missing {
			return nil, fmt.Errorf("order system: %s is required", dep.name)
		}
	}
	// The System runs a subset of the Service's write path; the ports it
	// never reaches (customers, links, messages, keys) stay nil.
	return &System{s: &Service{d: Deps{
		Stock: d.Stock, Repo: d.Repo, Measurements: d.Measurements, Catalog: d.Catalog, Workflows: d.Workflows, Store: d.Store,
		Tx: d.Tx, Events: d.Events, Clock: d.Clock, IDs: d.IDs,
	}}}, nil
}

// OrderDue is what an online charge may ask for. DepositOwed is the sinal
// still to pay and BalanceDue everything still to pay, both in Currency;
// Total is the order's total. AwaitingDeposit says the order waits in
// awaiting_deposit with a sinal owed; Closed that it was handed over or
// cancelled. A store page order with no sinal due owes no deposit.
type OrderDue struct { //nolint:revive // the name is the contract app/charge codes against (step 10.5); Due alone reads as a date
	Order                          shared.OrderID
	Number                         string // "P-0231"
	Currency                       string
	DepositOwed, BalanceDue, Total shared.Money
	AwaitingDeposit, Closed        bool
	// Cancelled says it was cancelled (Closed holds too).
	Cancelled bool
	// Checkout is the order's checkout term (ADR 0046), nil for none: what
	// the store page asks while it awaits, and whether a late payment goes
	// back by itself once it expired.
	Checkout *DueCheckout
}

// DueCheckout is an order's checkout term as a charge reads it: its state,
// what it asks (order.Order.CheckoutKind and CheckoutDue), its deadline and
// what became of a payment made after the system's cancel.
type DueCheckout struct {
	State     order.CheckoutState
	Kind      order.PaymentKind
	Amount    shared.Money
	ExpiresAt time.Time
	Late      order.LatePayment
}

// dueCheckout is o's term for a charge, nil for none.
func dueCheckout(o *order.Order) *DueCheckout {
	c, ok := o.Checkout()
	if !ok {
		return nil
	}
	return &DueCheckout{State: c.State, Kind: o.CheckoutKind(), Amount: o.CheckoutDue(), ExpiresAt: c.ExpiresAt, Late: c.Late}
}

// OnlinePaymentInput is a payment the provider confirmed for one attempt
// of a Cobrança (ADR 0039 section 3). Amount is what counts towards the
// order; CardCost what the client paid on top ("Acréscimo do cartão"),
// zero for a Pix (the zero Money reads as zero). Method is order.MethodPix
// or order.MethodCreditCard. At is when the provider confirmed it; zero
// means now. The release a sinal makes is dated on At's day in the store's
// time zone.
type OnlinePaymentInput struct {
	Tenant       shared.TenantID
	Order        shared.OrderID
	Kind         order.PaymentKind
	Amount       shared.Money
	CardCost     shared.Money
	Method       order.PaymentMethod
	Installments int
	Charge       shared.ChargeID
	Attempt      shared.ChargeAttemptID
	At           time.Time
}

// OnlinePaymentResult is the order payment recorded, and whether it
// confirmed the deposit (and so released the order).
type OnlinePaymentResult struct {
	Payment          shared.PaymentID
	DepositConfirmed bool
}

// OnlineRefundInput is one refund the provider confirmed for an online
// payment: Amount is what went back this time towards the order, never the
// card cost (order.RefundSpec). At zero means now.
type OnlineRefundInput struct {
	Tenant  shared.TenantID
	Order   shared.OrderID
	Payment shared.PaymentID
	Amount  shared.Money
	At      time.Time
}

// caller returns the system principal of ctx, refusing any other caller
// (authz.RequireSystem) and a tenant other than its store
// (authz.ErrScopeMismatch): a job never acts on a store it was not built
// for.
func caller(ctx context.Context, tenant shared.TenantID) (shared.Principal, error) {
	by, err := authz.RequireSystem(ctx)
	if err != nil {
		return shared.Principal{}, err
	}
	if by.TenantID() != tenant {
		return shared.Principal{}, authz.ErrScopeMismatch
	}
	return by, nil
}

// DueFor reads what order id of tenant still owes, for a charge to ask
// (the system's read; nothing is written). It returns the errors of
// RequireSystem, authz.ErrScopeMismatch for another store, and an error
// matching shared.ErrNotFound for an order the store lacks.
func (y *System) DueFor(ctx context.Context, tenant shared.TenantID, id shared.OrderID) (OrderDue, error) {
	if _, err := caller(ctx, tenant); err != nil {
		return OrderDue{}, err
	}
	var out OrderDue
	err := y.s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		o, err := y.s.load(ctx, tenant, id)
		if err != nil {
			return err
		}
		out = OrderDue{
			Order: o.ID(), Number: o.Number().String(), Currency: o.Terms().Freight.Currency(),
			DepositOwed: o.DepositOwed(), BalanceDue: o.BalanceDue(), Total: total(o), Closed: o.Closed(),
			AwaitingDeposit: !o.Closed() && o.Phase() == workflow.PhaseAwaitingDeposit && !o.DepositOwed().IsZero(),
			Checkout:        dueCheckout(o), Cancelled: o.Phase() == workflow.PhaseCancelled,
		}
		return nil
	})
	return out, err
}

// write runs change on order id of tenant as the system, in one
// transaction: the store's facts and day, the order with a store page
// order's sourcing filled (loadForWrite), the capacity plan and the shelf
// (prepare), then change, which returns the order's events, or none to
// save nothing; then the stock hold, the save and the events (save).
func (y *System) write(ctx context.Context, tenant shared.TenantID, id shared.OrderID, change func(ctx context.Context, o *order.Order, w writeCtx) ([]appshared.Event, error)) error {
	by, err := caller(ctx, tenant)
	if err != nil {
		return err
	}
	ctx, err = authz.GrantSystem(ctx, systemGrants...)
	if err != nil {
		return err
	}
	return y.s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		w, err := y.s.writeCtx(ctx, by)
		if err != nil {
			return err
		}
		o, err := y.s.loadForWrite(ctx, tenant, id)
		if err != nil {
			return err
		}
		if err := y.s.prepare(ctx, []*order.Order{o}, w.read()); err != nil {
			return err
		}
		events, err := change(ctx, o, w)
		if err != nil || events == nil {
			return err
		}
		return y.s.save(ctx, o, w, events)
	})
}

// at is t, or the clock's now when t is zero, with its day in the store's
// time zone.
func (y *System) at(t time.Time, w writeCtx) (time.Time, shared.CivilDate) {
	if t.IsZero() {
		return w.now, w.today
	}
	return t, shared.DateOf(t, w.facts.Location)
}

// RecordOnlinePayment records, as the system, a payment the provider
// confirmed (ADR 0039 section 3): order.payment_recorded, and, when it
// confirms the sinal, order.deposit_confirmed and the system's move on,
// as a sinal recorded by hand publishes, so purchasing, stock and
// production follow. The release is planned and the stock held as a staff
// payment's is.
//
// A redelivery is safe: an attempt the order already has a payment of
// records nothing and answers that payment, with DepositConfirmed false.
// It returns the domain's refusals unchanged: order.ErrPaymentExceedsDue
// for an amount above what is still to pay (the charge becomes "A
// devolver"), order.ErrOrderClosed, a *shared.ValidationError for a
// method, installments or card cost the domain refuses; and the errors of
// DueFor.
func (y *System) RecordOnlinePayment(ctx context.Context, in OnlinePaymentInput) (OnlinePaymentResult, error) {
	var out OnlinePaymentResult
	err := y.write(ctx, in.Tenant, in.Order, func(_ context.Context, o *order.Order, w writeCtx) ([]appshared.Event, error) {
		if i := slices.IndexFunc(o.Payments(), func(p order.Payment) bool { _, a, _ := p.Charge(); return a == in.Attempt }); i >= 0 {
			out = OnlinePaymentResult{Payment: o.Payments()[i].ID()}
			return nil, nil
		}
		at, today := y.at(in.At, w)
		id := shared.PaymentID(y.s.d.IDs.NewID())
		from := o.Status()
		awaited := o.AwaitsCheckout()
		confirmed, err := o.RecordOnlinePayment(order.OnlinePaymentSpec{
			PaymentSpec: order.PaymentSpec{ID: id, Kind: in.Kind, Amount: in.Amount, Method: in.Method, By: w.by, At: at, Today: today},
			Charge:      in.Charge, Attempt: in.Attempt, Installments: in.Installments, CardCost: in.CardCost,
		})
		if err != nil {
			return nil, err
		}
		out = OnlinePaymentResult{Payment: id, DepositConfirmed: confirmed}
		events := []appshared.Event{order.PaymentRecorded{Order: o.ID(), Payment: id, Kind: in.Kind}}
		if confirmed {
			release, _ := o.ReleaseDate() // a confirmed deposit releases the order
			events = append(events, order.DepositConfirmed{Order: o.ID(), ReleaseDate: release})
		}
		if awaited && !o.AwaitsCheckout() {
			// The staff e-mail and the order's work start now (ADR 0046 choice I).
			events = append(events, order.PaidAtCheckout{Order: o.ID()})
		}
		return append(events, systemMove(o, from)...), nil
	})
	if err != nil {
		return OnlinePaymentResult{}, err
	}
	return out, nil
}

// RefundOnlinePayment applies, as the system, a refund the provider
// confirmed for one online payment, and reports whether it voided the
// payment (ADR 0039 section 7): a full refund voids it as "Devolvido pelo
// Asaas" and publishes order.payment_voided; a partial one lowers what it
// counts and publishes order.payment_refunded. Neither undoes the release.
//
// A payment already void was refunded whole before: a redelivery answers
// true and writes nothing. A partial refund carries no id of its own, so
// the caller records each refund on its attempt in the same transaction
// (see System) and never applies one twice. It returns
// order.ErrPaymentNotFound, order.ErrNotOnlinePayment,
// order.ErrRefundExceedsPayment, and the errors of DueFor.
func (y *System) RefundOnlinePayment(ctx context.Context, in OnlineRefundInput) (voided bool, err error) {
	err = y.write(ctx, in.Tenant, in.Order, func(_ context.Context, o *order.Order, w writeCtx) ([]appshared.Event, error) {
		if i := slices.IndexFunc(o.Payments(), func(p order.Payment) bool { return p.ID() == in.Payment }); i >= 0 && o.Payments()[i].Voided() {
			voided = true
			return nil, nil
		}
		at, _ := y.at(in.At, w)
		var err error
		voided, err = o.RefundPayment(order.RefundSpec{Payment: in.Payment, Amount: in.Amount, By: w.by, At: at})
		if err != nil {
			return nil, err
		}
		if voided {
			return []appshared.Event{order.PaymentVoided{Order: o.ID(), Payment: in.Payment}}, nil
		}
		return []appshared.Event{order.PaymentRefunded{Order: o.ID(), Payment: in.Payment}}, nil
	})
	if err != nil {
		return false, err
	}
	return voided, nil
}

// ReleaseWithoutDeposit releases, as the system, a store page order placed
// with no sinal due, on order.placed_without_deposit ("Pedido sem sinal:
// liberado pelo sistema"; ADR 0039 section 9): the release is dated today,
// planned and held as a staff release is, and publishes
// order.released_no_deposit and the system's move on, so purchasing, stock
// and production follow.
//
// An order already released, closed, or that asks for a sinal now (staff
// changed its percent meanwhile) leaves nothing to do: nil, and nothing is
// written, so a redelivered event is safe. It returns
// order.ErrInvalidTransition for an order outside awaiting_deposit that
// was never released, and the errors of DueFor.
func (y *System) ReleaseWithoutDeposit(ctx context.Context, tenant shared.TenantID, id shared.OrderID) error {
	return y.write(ctx, tenant, id, func(_ context.Context, o *order.Order, w writeCtx) ([]appshared.Event, error) {
		from := o.Status()
		err := o.ReleaseWithoutDeposit(w.today, w.now)
		switch {
		case errors.Is(err, order.ErrAlreadyReleased), errors.Is(err, order.ErrOrderClosed), errors.Is(err, order.ErrDepositDue),
			errors.Is(err, order.ErrAwaitingCheckout):
			return nil, nil
		case err != nil:
			return nil, err
		}
		release, _ := o.ReleaseDate() // the system just set it
		return append([]appshared.Event{order.ReleasedNoDeposit{Order: o.ID(), ReleaseDate: release}}, systemMove(o, from)...), nil
	})
}

// ShipByCarrier is the system's move when Melhor Envio reports an order's
// labels posted (ADR 0041, amending ADR 0038 answer 13), on the outbox event
// shipping.shipment_posted: the order goes to its first status of phase
// shipped ("Enviado"), recorded as "O sistema", only when a staff member
// could make that move now. When the workflow version has no shipped status
// (an order made before ADR 0041) or a guard forbids it (an order not yet
// ready), the post is only noted (order.CarrierPostedAt, a carrier_posted
// history entry) and Hoje shows "Postado, mas ainda em {status}". The
// promised date never moves with the carrier (ADR 0038 answer 8).
//
// confirmed is the event's Confirmed: whether Melhor Envio itself said so
// (security review of the design, M4). An unconfirmed post never moves the
// order: it only notes the post (order.NoteCarrierPost).
//
// A redelivery is safe: an order already shipped, handed over, cancelled or
// noted writes nothing. A pickup order has no label: it is left alone instead
// of failing the event for good. It returns the errors of DueFor.
func (y *System) ShipByCarrier(ctx context.Context, tenant shared.TenantID, id shared.OrderID, ref shipping.TrackingRef, confirmed bool) error {
	if !confirmed {
		return y.noteCarrierPost(ctx, tenant, id, ref)
	}
	return y.carrierMove(ctx, tenant, id, func(o *order.Order, w writeCtx) (order.CarrierMove, error) {
		return o.ShipByCarrier(ref, w.today, w.now)
	})
}

// DeliverByCarrier is the system's hand-over when Melhor Envio confirms every
// live label of an order delivered (ADR 0041), on the outbox event
// shipping.shipment_delivered: the order goes to its first status of phase
// handed_over as a delivery, recorded as "O sistema", when the guards hold,
// from shipped or, on a workflow version made before the shipped phase, from
// ready. Otherwise, usually for its balance (answer 7), the delivery is
// noted (order.CarrierDeliveredAt, a carrier_delivered entry) and Hoje shows
// "Entregue pela transportadora, mas ainda em {status}" until someone hands
// it over. The event only ever carries a delivery Melhor Envio confirmed.
//
// A redelivery is safe, a pickup is left alone, and the stock the order
// still holds is consumed with the hand-over (stockSync). It returns the
// errors of DueFor.
func (y *System) DeliverByCarrier(ctx context.Context, tenant shared.TenantID, id shared.OrderID, ref shipping.TrackingRef) error {
	return y.carrierMove(ctx, tenant, id, func(o *order.Order, w writeCtx) (order.CarrierMove, error) {
		return o.DeliverByCarrier(ref, w.today, w.now)
	})
}

// carrierMove runs a move of the carrier's on order id as the system and
// saves it with the move's events, or, for a first note, with none (Hoje
// reads it). It saves nothing when nothing changed, and leaves a pickup
// alone.
func (y *System) carrierMove(ctx context.Context, tenant shared.TenantID, id shared.OrderID, move func(*order.Order, writeCtx) (order.CarrierMove, error)) error {
	return y.write(ctx, tenant, id, func(_ context.Context, o *order.Order, w writeCtx) ([]appshared.Event, error) {
		res, err := move(o, w)
		switch {
		case errors.Is(err, order.ErrNotDelivery):
			return nil, nil
		case err != nil:
			return nil, err
		case res.Moved:
			return advanceEvents(o, res.Result), nil
		case res.Noted:
			return []appshared.Event{}, nil
		}
		return nil, nil
	})
}

// noteCarrierPost records a post Melhor Envio has not confirmed, without
// moving the order. It saves nothing for an order already noted, shipped,
// handed over or cancelled, and leaves a pickup alone like the confirmed
// path.
func (y *System) noteCarrierPost(ctx context.Context, tenant shared.TenantID, id shared.OrderID, ref shipping.TrackingRef) error {
	return y.write(ctx, tenant, id, func(_ context.Context, o *order.Order, w writeCtx) ([]appshared.Event, error) {
		noted, err := o.NoteCarrierPost(ref, w.now)
		switch {
		case errors.Is(err, order.ErrNotDelivery):
			return nil, nil
		case err != nil:
			return nil, err
		case !noted:
			return nil, nil
		}
		// Noted for the first time: saved with no event; Hoje reads it.
		return []appshared.Event{}, nil
	})
}
