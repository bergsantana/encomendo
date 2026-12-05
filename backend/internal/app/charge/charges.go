package charge

import (
	"context"
	"errors"
	"fmt"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// ErrNothingToCharge means the order owes nothing of the kind asked, so no
// Cobrança can be made. It matches shared.ErrConflict and, through the
// field message, shared.ErrInvalid.
var ErrNothingToCharge = fmt.Errorf("charge: nothing is owed of that kind: %w", shared.ErrConflict)

// CreateCharge makes a Cobrança for what the order still owes of in.Kind
// ("Cobrar pelo Asaas"), for staff with order:write. The amount is read from
// the order, never sent by the client: the sinal still owed, or the saldo.
// The Cobrança is payable for 3 days on the order's tracking page, by Pix or
// card (ADR 0039 section 3). A retry with the same Idempotency-Key returns
// the same Cobrança.
//
// It returns ErrIdempotencyKeyRequired, a ValidationError on "kind",
// charge.ErrAccountNotApproved when the store can't charge online yet,
// ErrNothingToCharge, charge.ErrBelowMinimum (with the message "Pagamentos
// online a partir de R$ 5,00."), ErrOnlinePaymentOff for a closed order and
// order.ErrAwaitingCheckout for one awaiting its payment at checkout.
func (s *Service) CreateCharge(ctx context.Context, in CreateChargeInput) (OrderCharge, error) {
	by, err := authz.Require(ctx, identity.PermOrderWrite)
	if err != nil {
		return OrderCharge{}, err
	}
	if in.Key.IsZero() {
		return OrderCharge{}, ErrIdempotencyKeyRequired
	}
	if !in.Kind.Valid() {
		return OrderCharge{}, invalid("kind", "Escolha o que cobrar: o sinal ou o saldo.")
	}
	var out *charge.Charge
	err = s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		if c, replay, err := s.replay(ctx, by.TenantID(), in.Key); err != nil || replay {
			out = c
			return err
		}
		c, err := s.newStaffCharge(ctx, by, in)
		if err != nil {
			return err
		}
		if err := s.d.Charges.Create(ctx, c); err != nil {
			return fmt.Errorf("save the charge: %w", err)
		}
		if err := s.d.Idempotency.Remember(ctx, in.Key, c.ID().String(), idempotencyTTL); err != nil {
			return err
		}
		out = c
		return s.d.Events.Publish(ctx, Created{Charge: c.ID(), Order: c.Order(), Kind: c.Kind(), Amount: c.Amount(), By: by.UserID()})
	})
	if err != nil {
		return OrderCharge{}, err
	}
	return s.viewOf(ctx, out, by), nil
}

// replay returns the charge a key already made, with true, or false for a
// new key.
func (s *Service) replay(ctx context.Context, tenant shared.TenantID, key appshared.IdempotencyKey) (*charge.Charge, bool, error) {
	resource, ok, err := s.d.Idempotency.Recall(ctx, key)
	if err != nil || !ok {
		return nil, false, err
	}
	id, err := shared.ParseChargeID(resource)
	if err != nil {
		return nil, false, fmt.Errorf("the idempotency key names a bad charge id: %w", err)
	}
	c, err := s.d.Charges.ByID(ctx, tenant, id)
	return c, true, err
}

// newStaffCharge builds the Cobrança of in.Kind for the amount the order
// still owes.
func (s *Service) newStaffCharge(ctx context.Context, by shared.Principal, in CreateChargeInput) (*charge.Charge, error) {
	tenant := by.TenantID()
	// Held until the Cobrança commits, so an unlink can't slip in between
	// this read and the insert (ADR 0047).
	if err := s.d.Accounts.LockShared(ctx, tenant); err != nil {
		return nil, fmt.Errorf("lock the payment account: %w", err)
	}
	acc, _, err := s.d.Accounts.ByTenant(ctx, tenant)
	if errors.Is(err, ErrAccountNotFound) {
		return nil, charge.ErrAccountNotApproved
	}
	if err != nil {
		return nil, fmt.Errorf("read the account: %w", err)
	}
	if !acc.Approved() {
		return nil, charge.ErrAccountNotApproved
	}
	due, err := s.d.Orders.DueFor(ctx, tenant, in.Order)
	if err != nil {
		return nil, fmt.Errorf("read what the order owes: %w", err)
	}
	if due.awaiting() {
		// The store page asks the checkout payment itself (ADR 0046 choice J).
		return nil, order.ErrAwaitingCheckout
	}
	if due.Closed {
		return nil, ErrOnlinePaymentOff
	}
	amount := owedOf(due, in.Kind)
	if amount.Cents() <= 0 {
		return nil, refuse(ErrNothingToCharge, "kind", "Este pedido não tem "+kindWord(in.Kind)+" a cobrar.")
	}
	c, err := charge.New(charge.NewSpec{
		Tenant: tenant, ID: shared.ChargeID(s.d.IDs.NewID()), Order: in.Order, Kind: in.Kind, Amount: amount,
		Origin: charge.OriginStaff, By: by.UserID(), Now: s.d.Clock.Now(),
	})
	if errors.Is(err, charge.ErrBelowMinimum) {
		return nil, refuse(charge.ErrBelowMinimum, "kind", belowMinimumMessage())
	}
	return c, err
}

func owedOf(due OrderDue, kind order.PaymentKind) shared.Money {
	if kind == order.PaymentDeposit {
		return due.DepositOwed
	}
	return due.BalanceDue
}

func kindWord(kind order.PaymentKind) string {
	if kind == order.PaymentDeposit {
		return "sinal"
	}
	return "saldo"
}

func belowMinimumMessage() string {
	return "Pagamentos online a partir de " + money(charge.MinOnlineCents, Currency).PtBR() + "."
}

// CancelCharge closes an open Cobrança ("Cancelar cobrança"), for staff with
// order:write: its pending attempts are cancelled at Asaas first, so the
// link stops working, and then the Cobrança is cancelled. It returns
// ErrChargeNotFound, charge.ErrChargeNotOpen, and charge.ErrAlreadyPaid when
// Asaas says an attempt was paid in the meantime (the payment will be
// recorded as any other). An outage carries MsgAsaasUnavailable.
func (s *Service) CancelCharge(ctx context.Context, id shared.ChargeID) (OrderCharge, error) {
	by, err := authz.Require(ctx, identity.PermOrderWrite)
	if err != nil {
		return OrderCharge{}, err
	}
	tenant := by.TenantID()
	if err := s.cancelAtProvider(ctx, tenant, id); err != nil {
		return OrderCharge{}, err
	}
	var out *charge.Charge
	err = s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		c, err := s.d.Charges.ByID(ctx, tenant, id)
		if err != nil {
			return err
		}
		if err := c.Cancel(); err != nil {
			return err
		}
		if err := s.d.Charges.Save(ctx, c); err != nil {
			return fmt.Errorf("save the charge: %w", err)
		}
		out = c
		if err := s.note(ctx, Note{Charge: id, Kind: NoteCancelled, By: by.UserID()}); err != nil {
			return err
		}
		return s.d.Events.Publish(ctx, Cancelled{Charge: id, Order: c.Order(), Amount: c.Amount(), By: by.UserID()})
	})
	if err != nil {
		return OrderCharge{}, err
	}
	return s.viewOf(ctx, out, by), nil
}

// cancelAtProvider cancels the pending attempts of an open charge at Asaas,
// in no transaction. An attempt Asaas no longer has is already gone. One it
// refuses to cancel is read back: paid means the charge can't be cancelled.
func (s *Service) cancelAtProvider(ctx context.Context, tenant shared.TenantID, id shared.ChargeID) error {
	var (
		refs []charge.ProviderRefs
		key  Secret
	)
	err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		c, err := s.d.Charges.ByID(ctx, tenant, id)
		if err != nil {
			return err
		}
		if c.State() != charge.StateOpen {
			return charge.ErrChargeNotOpen
		}
		for _, a := range c.Attempts() {
			if a.State() == charge.AttemptPending {
				refs = append(refs, a.Provider())
			}
		}
		if len(refs) == 0 {
			return nil
		}
		acc, sec, err := s.d.Accounts.ByTenant(ctx, tenant)
		if err != nil {
			return err
		}
		key, err = s.openKey(tenant, acc, sec)
		return err
	})
	if err != nil {
		return err
	}
	for _, r := range refs {
		if err := s.cancelRef(ctx, tenant, key, r); err != nil {
			return err
		}
	}
	return nil
}

// cancelRef cancels one provider payment, or its whole installment.
func (s *Service) cancelRef(ctx context.Context, tenant shared.TenantID, key Secret, r charge.ProviderRefs) error {
	var err error
	if r.Installment != "" {
		err = s.d.Provider.CancelInstallment(ctx, key, r.Installment)
	} else {
		err = s.d.Provider.CancelPayment(ctx, key, r.Payment)
	}
	switch {
	case err == nil, errors.Is(err, ErrNotFound):
		return nil
	case errors.Is(err, ErrProviderRefused):
		if p, gerr := s.d.Provider.GetPayment(ctx, key, r.Payment); gerr == nil && p.Status.IsPaid() {
			return charge.ErrAlreadyPaid
		}
		return fmt.Errorf("cancel the payment at the provider: %w", err)
	default:
		return s.keyFailure(ctx, tenant, "cancel the payment at the provider", err)
	}
}

// ChargeToSend returns the Cobrança of the order the team is about to send
// to the client ("Enviar pelo WhatsApp", order:write): its kind and amount
// come from here, so the message never repeats what a client of the API
// typed. It returns ErrChargeNotFound for one that is not the order's and
// charge.ErrChargeNotOpen for one that is paid, cancelled, refunded or past
// its 3 days.
func (s *Service) ChargeToSend(ctx context.Context, ord shared.OrderID, id shared.ChargeID) (OrderCharge, error) {
	by, err := authz.Require(ctx, identity.PermOrderWrite)
	if err != nil {
		return OrderCharge{}, err
	}
	var c *charge.Charge
	err = s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		c, err = s.d.Charges.ByID(ctx, by.TenantID(), id)
		return err
	})
	if err != nil {
		return OrderCharge{}, fmt.Errorf("read charge %s: %w", id, err)
	}
	if c.Order() != ord {
		return OrderCharge{}, ErrChargeNotFound
	}
	v := chargeView(c, by.Role(), s.d.Clock.Now())
	if v.State != charge.StateOpen {
		return OrderCharge{}, charge.ErrChargeNotOpen
	}
	return v, nil
}

// Charges returns the order's Cobranças with their attempts, newest first,
// for any role that reads orders (order:read). The Taxa do Encomendo is in
// the owner's answer only.
func (s *Service) Charges(ctx context.Context, order shared.OrderID) ([]OrderCharge, error) {
	by, err := authz.Require(ctx, identity.PermOrderRead)
	if err != nil {
		return nil, err
	}
	var (
		list  []*charge.Charge
		notes []Note
	)
	err = s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		if list, err = s.d.Charges.ByOrder(ctx, by.TenantID(), order); err != nil {
			return err
		}
		notes, err = s.d.Charges.Notes(ctx, by.TenantID(), order)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("read the charges of order %s: %w", order, err)
	}
	now := s.d.Clock.Now()
	out := make([]OrderCharge, len(list))
	for i, c := range list {
		out[i] = chargeView(c, by.Role(), now)
		out[i].Events = eventsOf(c, notes)
	}
	s.nameEvents(ctx, by.TenantID(), out)
	return out, nil
}

// eventsOf lists what happened to c, oldest first: made by a person (a
// Cobrança the client made has no such line), then its notes.
func eventsOf(c *charge.Charge, notes []Note) []Event {
	var out []Event
	if by := c.CreatedBy(); !by.IsZero() {
		out = append(out, Event{Kind: EventCreated, At: c.CreatedAt(), By: by, Amount: c.Amount()})
	}
	for _, n := range notes {
		if n.Charge != c.ID() {
			continue
		}
		e := Event{At: n.At, By: n.By, Amount: c.Amount()}
		switch n.Kind {
		case NoteCancelled:
			e.Kind = EventCancelled
		case NoteRefundRequested:
			e.Kind, e.Amount = EventRefundRequested, n.Amount
		default:
			continue
		}
		out = append(out, e)
	}
	return out
}

// nameEvents fills the names of the people in the events. A name that
// cannot be read is left empty: the line then says only who it can.
func (s *Service) nameEvents(ctx context.Context, tenant shared.TenantID, charges []OrderCharge) {
	if s.d.Actors == nil {
		return
	}
	seen := map[shared.UserID]bool{}
	var ids []shared.UserID
	for _, c := range charges {
		for _, e := range c.Events {
			if !e.By.IsZero() && !seen[e.By] {
				seen[e.By] = true
				ids = append(ids, e.By)
			}
		}
	}
	if len(ids) == 0 {
		return
	}
	names, err := s.d.Actors.Names(ctx, tenant, ids)
	if err != nil {
		return
	}
	for _, c := range charges {
		for k := range c.Events {
			c.Events[k].ByName = names[c.Events[k].By]
		}
	}
}

// Refund asks Asaas to give back all or part of one paid attempt ("Devolver
// pelo Asaas"), for the owner (order:override). A partial refund is allowed
// for a Pix and a card in full; a card in installments goes back whole
// (charge.ErrPartialInstallmentRefund). The Taxa do Encomendo is returned in
// proportion (charge.FeeRefund), named to Asaas as the split refund.
//
// The order's payment changes only when Asaas confirms the refund, through
// ApplyPayment; this call records the request as a RefundRequested event.
// A retry with the same Idempotency-Key does not ask Asaas twice. It returns
// ErrIdempotencyKeyRequired, ErrChargeNotFound,
// charge.ErrAttemptNotFound, charge.ErrRefundExceeds (with the message "O
// valor passa do que pode ser devolvido (R$ …).") and charge.ErrInvalidMove
// for an attempt that holds no money.
func (s *Service) Refund(ctx context.Context, in RefundRequest) (OrderCharge, error) {
	by, err := authz.Require(ctx, identity.PermOrderOverride)
	if err != nil {
		return OrderCharge{}, err
	}
	if in.Key.IsZero() {
		return OrderCharge{}, ErrIdempotencyKeyRequired
	}
	tenant := by.TenantID()
	plan, replayed, err := s.planRefund(ctx, tenant, in)
	if err != nil {
		return OrderCharge{}, err
	}
	if replayed {
		return s.viewOf(ctx, plan.charge, by), nil
	}
	if err := s.askRefund(ctx, tenant, plan); err != nil {
		return OrderCharge{}, err
	}
	err = s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		if err := s.d.Idempotency.Remember(ctx, in.Key, plan.attempt.ID().String(), idempotencyTTL); err != nil {
			return err
		}
		if err := s.note(ctx, Note{Charge: plan.charge.ID(), Kind: NoteRefundRequested, By: by.UserID(), Amount: plan.amount}); err != nil {
			return err
		}
		return s.d.Events.Publish(ctx, RefundRequested{
			Charge: plan.charge.ID(), Attempt: plan.attempt.ID(), Order: plan.charge.Order(), Amount: plan.amount, By: by.UserID(),
		})
	})
	if err != nil {
		return OrderCharge{}, err
	}
	return s.viewOf(ctx, plan.charge, by), nil
}

// refundPlan is a refund checked against the domain and ready to ask Asaas.
type refundPlan struct {
	charge  *charge.Charge
	attempt charge.Attempt
	amount  shared.Money // towards the order
	fee     shared.Money // the Taxa do Encomendo that goes back with it
	whole   bool
	key     Secret
}

// planRefund reads the charge, validates the refund on a copy of it (the
// domain's own checks) and opens the key. replayed is true when the
// idempotency key already asked for it.
func (s *Service) planRefund(ctx context.Context, tenant shared.TenantID, in RefundRequest) (refundPlan, bool, error) {
	var (
		plan     refundPlan
		replayed bool
	)
	err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		// An unlink in progress is waited for, and then the account is gone
		// (ADR 0047).
		if err := s.d.Accounts.LockShared(ctx, tenant); err != nil {
			return fmt.Errorf("lock the payment account: %w", err)
		}
		c, err := s.d.Charges.ByID(ctx, tenant, in.Charge)
		if err != nil {
			return err
		}
		plan.charge = c
		if _, ok, err := s.d.Idempotency.Recall(ctx, in.Key); err != nil || ok {
			replayed = ok
			return err
		}
		a, ok := attemptOf(c, in.Attempt)
		if !ok {
			return charge.ErrAttemptNotFound
		}
		plan.attempt = a
		if err := s.checkRefund(c, a, in.Amount, &plan); err != nil {
			return err
		}
		acc, sec, err := s.d.Accounts.ByTenant(ctx, tenant)
		if err != nil {
			return err
		}
		plan.key, err = s.openKey(tenant, acc, sec)
		return err
	})
	return plan, replayed, err
}

// checkRefund applies the refund to a copy of c, so the domain decides what
// is allowed and what fee goes back, and fills the plan.
func (s *Service) checkRefund(c *charge.Charge, a charge.Attempt, asked shared.Money, plan *refundPlan) error {
	refunded, _ := a.Refunded()
	left := a.Price().Amount.Cents() - refunded.Cents()
	amount := asked
	if asked.IsZero() {
		amount = money(left, a.Price().Amount.Currency())
	}
	trial, err := charge.Restore(c.Record())
	if err != nil {
		return fmt.Errorf("copy the charge: %w", err)
	}
	fee, err := trial.Refund(a.ID(), amount)
	switch {
	case errors.Is(err, charge.ErrRefundExceeds):
		return refuse(charge.ErrRefundExceeds, "amount", "O valor passa do que pode ser devolvido ("+money(left, a.Price().Amount.Currency()).PtBR()+").")
	case errors.Is(err, charge.ErrPartialInstallmentRefund):
		return refuse(charge.ErrPartialInstallmentRefund, "amount", "Cartão parcelado: só devolução total.")
	case err != nil:
		return err
	}
	plan.amount, plan.fee, plan.whole = amount, fee, amount.Cents() == left
	return nil
}

func attemptOf(c *charge.Charge, id shared.ChargeAttemptID) (charge.Attempt, bool) {
	for _, a := range c.Attempts() {
		if a.ID() == id {
			return a, true
		}
	}
	return charge.Attempt{}, false
}

// askRefund asks Asaas, in no transaction. A partial refund names the amount;
// a whole one leaves it zero, which refunds in full, card cost included.
func (s *Service) askRefund(ctx context.Context, tenant shared.TenantID, p refundPlan) error {
	refs := p.attempt.Provider()
	in := RefundInput{Description: "Devolução pelo Encomendo"}
	if !p.whole {
		in.AmountCents = p.amount.Cents()
	}
	var err error
	if p.attempt.Installments() > 1 {
		// Each installment has its own split; Asaas gives the fee back with
		// the whole card, and ApplyPayment follows what it reports.
		err = s.d.Provider.RefundInstallment(ctx, p.key, refs.Installment, in)
	} else {
		in.SplitRefunds, err = s.splitRefunds(ctx, p, refs.Payment)
		if err == nil {
			_, err = s.d.Provider.RefundPayment(ctx, p.key, refs.Payment, in)
		}
	}
	if err != nil {
		return s.keyFailure(ctx, tenant, "refund the payment at the provider", err)
	}
	return nil
}

// splitRefunds names Encomendo's split of the payment and the fee to give
// back from it. It reads the payment to find the split's id.
func (s *Service) splitRefunds(ctx context.Context, p refundPlan, paymentID string) ([]SplitRefund, error) {
	if p.fee.Cents() <= 0 {
		return nil, nil
	}
	pay, err := s.d.Provider.GetPayment(ctx, p.key, paymentID)
	if err != nil {
		return nil, err
	}
	split, ok := feeSplit(pay.Splits, s.d.FeeWalletID)
	if !ok {
		return nil, nil
	}
	return []SplitRefund{{SplitID: split.ID, AmountCents: p.fee.Cents()}}, nil
}

// feeSplit picks Encomendo's split: the one for its wallet, else the only
// one.
func feeSplit(splits []ProviderSplit, wallet string) (ProviderSplit, bool) {
	for _, sp := range splits {
		if wallet != "" && sp.WalletID == wallet {
			return sp, true
		}
	}
	if len(splits) == 1 {
		return splits[0], true
	}
	return ProviderSplit{}, false
}

// note appends n to the charge's notes, stamped now, in the caller's
// transaction.
func (s *Service) note(ctx context.Context, n Note) error {
	n.ID, n.At = s.d.IDs.NewID(), s.d.Clock.Now()
	if err := s.d.Charges.Note(ctx, n); err != nil {
		return fmt.Errorf("note the charge: %w", err)
	}
	return nil
}

// viewOf is c as the caller sees it, with its events. Notes that cannot be
// read leave the events without them: the write that came before already
// succeeded and its answer must not fail for a line of history.
func (s *Service) viewOf(ctx context.Context, c *charge.Charge, by shared.Principal) OrderCharge {
	v := chargeView(c, by.Role(), s.d.Clock.Now())
	var notes []Note
	err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		var err error
		notes, err = s.d.Charges.Notes(ctx, by.TenantID(), c.Order())
		return err
	})
	if err != nil {
		notes = nil
	}
	v.Events = eventsOf(c, notes)
	all := []OrderCharge{v}
	s.nameEvents(ctx, by.TenantID(), all)
	return all[0]
}
