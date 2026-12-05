package charge

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// ForSystem is what the worker (cmd/worker) runs for one store, in that
// store's system scope: a system principal and the scope authz.WithPrincipal
// gives it, which authz.RequireSystem checks. It is what the webhook inbox
// processor, the read-back of lost webhooks, the "amount due changed"
// handler and the daily account refresh call; they only loop and wire.
//
// Convention for every method: it opens its own transactions, with no
// provider call inside one, and is safe to repeat, so a failed event is
// retried and a replayed one changes nothing.
type ForSystem interface {
	// ApplyPayment reads the provider payment back with the store's key and
	// moves its attempt: records the order payment, flags "A devolver",
	// applies a refund or a chargeback. It never trusts a webhook body.
	ApplyPayment(ctx context.Context, tenant shared.TenantID, providerPaymentID string) (ApplyResult, error)
	// CancelOpenCharges cancels the order's open Cobranças, at Asaas and
	// in the store, after the amount due changed.
	CancelOpenCharges(ctx context.Context, tenant shared.TenantID, order shared.OrderID) (int, error)
	// RefreshStore reads the account's state and anticipation from Asaas.
	RefreshStore(ctx context.Context, tenant shared.TenantID) error
	// Unsettled lists the provider payments of attempts still pending since
	// before olderThan, for the read-back of lost webhooks.
	Unsettled(ctx context.Context, tenant shared.TenantID, olderThan time.Time, limit int) ([]string, error)
	// ExpireCharges closes the open Cobranças past their expiry and returns
	// how many it closed.
	ExpireCharges(ctx context.Context, tenant shared.TenantID, limit int) (int, error)
	// Holding lists the provider payments of attempts made since whose
	// money the provider accepted and could still give back or lose, for
	// the daily read-back of refunds and chargebacks.
	Holding(ctx context.Context, tenant shared.TenantID, since time.Time, limit int) ([]string, error)
	// ExpireCheckouts cancels the store's orders still awaiting their
	// checkout payment past their deadline, after cancelling their open
	// Cobranças at Asaas (ADR 0046 section 4), and returns how many.
	ExpireCheckouts(ctx context.Context, tenant shared.TenantID, limit int) (int, error)
	// GiveUpLateRefund falls back to "A devolver" for the late payment of a
	// webhook event the inbox gave up on, so its refund never vanishes.
	GiveUpLateRefund(ctx context.Context, tenant shared.TenantID, ev WebhookEvent) error
}

var _ ForSystem = (*Service)(nil)

// Outcome says what ApplyPayment did.
type Outcome string

// The outcomes of ApplyPayment.
const (
	// OutcomeIgnored: the payment is no attempt of this store (a payment the
	// owner made in Asaas itself, or another store's id).
	OutcomeIgnored Outcome = "ignored"
	// OutcomeUnchanged: Asaas says nothing new for the attempt.
	OutcomeUnchanged Outcome = "unchanged"
	// OutcomeWaiting: an installment card is not paid in all its payments
	// yet.
	OutcomeWaiting Outcome = "waiting"
	// OutcomeSettled: the money of a confirmed card landed (confirmed became
	// received).
	OutcomeSettled Outcome = "settled"
	// OutcomeRecorded: the order payment was recorded.
	OutcomeRecorded Outcome = "recorded"
	// OutcomeToRefund: the payment no longer fits the order and is "A
	// devolver".
	OutcomeToRefund Outcome = "to_refund"
	// OutcomeRefunded and OutcomePartlyRefunded: a refund Asaas confirmed
	// was applied.
	OutcomeRefunded       Outcome = "refunded"
	OutcomePartlyRefunded Outcome = "partially_refunded"
	// OutcomeContested: a chargeback was opened.
	OutcomeContested Outcome = "contested"
	// OutcomeContestWon and OutcomeContestLost: Asaas decided it.
	OutcomeContestWon  Outcome = "contest_won"
	OutcomeContestLost Outcome = "contest_lost"
	// OutcomeCancelled: the attempt's payment expired or was deleted unpaid.
	OutcomeCancelled Outcome = "cancelled"
	// OutcomeLateRefund: the payment came after the system cancelled its
	// unpaid checkout order, and the worker asks Asaas to refund it whole
	// (ADR 0046 section 4). ApplyPayment returns OutcomeLateRefunding once
	// Asaas took the request, or OutcomeToRefund when it refused for good.
	OutcomeLateRefund Outcome = "late_refund"
	// OutcomeLateRefunding: Asaas took the automatic refund of a late
	// payment.
	OutcomeLateRefunding Outcome = "late_refunding"
)

// ApplyResult is what ApplyPayment did and to what.
type ApplyResult struct {
	Outcome Outcome
	Charge  shared.ChargeID
	Attempt shared.ChargeAttemptID
}

// providerFacts is what one provider payment, or its whole installment,
// says, read before the transaction.
type providerFacts struct {
	payment  ProviderPayment   // the payment named by the event
	payments []ProviderPayment // the installment's payments, or just payment
	key      Secret
}

func (f providerFacts) all(keep func(ProviderPayment) bool) bool {
	return slices.IndexFunc(f.payments, func(p ProviderPayment) bool { return !keep(p) }) < 0
}

func (f providerFacts) any(keep func(ProviderPayment) bool) bool {
	return slices.IndexFunc(f.payments, keep) >= 0
}

func (f providerFacts) total() (sum int64) {
	for _, p := range f.payments {
		sum += p.AmountCents
	}
	return sum
}

func (f providerFacts) refunded() (sum int64) {
	for _, p := range f.payments {
		sum += p.RefundedCents()
	}
	return sum
}

// feeBack sums the split amounts Asaas gave back in its done refunds.
func (f providerFacts) feeBack() (sum int64) {
	for _, p := range f.payments {
		for _, r := range p.Refunds {
			if !r.Done {
				continue
			}
			for _, sp := range r.Splits {
				sum += sp.AmountCents
			}
		}
	}
	return sum
}

// ApplyPayment implements ForSystem. Errors: the provider's (an outage is
// worth retrying; an unauthorized key marks the account and is not),
// ErrPaymentMismatch for a payment that is not what the attempt asked for,
// charge.ErrPartialInstallmentRefund for a partial refund of a card in
// installments made in Asaas itself, and what the order's ports return
// (other than order.ErrPaymentExceedsDue and order.ErrOrderClosed, which
// make the payment "A devolver").
func (s *Service) ApplyPayment(ctx context.Context, tenant shared.TenantID, providerPaymentID string) (ApplyResult, error) {
	if err := s.requireSystem(ctx, tenant); err != nil {
		return ApplyResult{}, err
	}
	facts, ok, err := s.readProvider(ctx, tenant, providerPaymentID)
	if err != nil || !ok {
		return ApplyResult{Outcome: OutcomeIgnored}, err
	}
	var (
		res     ApplyResult
		pending []charge.ProviderRefs
	)
	err = s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		c, err := s.locate(ctx, tenant, facts)
		if errors.Is(err, ErrChargeNotFound) {
			res = ApplyResult{Outcome: OutcomeIgnored}
			return nil
		}
		if err != nil {
			return err
		}
		a, err := s.attemptFor(c, facts)
		if err != nil {
			return err
		}
		pending = pendingRefs(c, a.ID())
		res, err = s.apply(ctx, c, a, facts)
		return err
	})
	if err != nil {
		return ApplyResult{}, err
	}
	if res.Outcome == OutcomeLateRefund {
		return s.refundLate(ctx, tenant, res, facts.key)
	}
	if res.Outcome == OutcomeRecorded {
		for _, r := range pending {
			s.cancelQuietly(ctx, facts.key, r) // paying one attempt cancels the others (ADR 0039 section 2)
		}
	}
	return res, nil
}

// readProvider reads the payment, and its installment's payments, from
// Asaas with the store's key, outside any transaction. ok is false for a
// payment Asaas does not have for the account.
func (s *Service) readProvider(ctx context.Context, tenant shared.TenantID, id string) (providerFacts, bool, error) {
	_, key, err := s.keyOf(ctx, tenant)
	if err != nil {
		return providerFacts{}, false, err
	}
	f := providerFacts{key: key}
	f.payment, err = s.d.Provider.GetPayment(ctx, key, id)
	if errors.Is(err, ErrNotFound) {
		return f, false, nil
	}
	if err != nil {
		return f, false, s.keyFailure(ctx, tenant, "read the payment", err)
	}
	f.payments = []ProviderPayment{f.payment}
	if f.payment.InstallmentID != "" {
		if f.payments, err = s.d.Provider.ListInstallmentPayments(ctx, key, f.payment.InstallmentID); err != nil {
			return f, false, s.keyFailure(ctx, tenant, "read the installment", err)
		}
	}
	return f, true, nil
}

// locate finds and locks the charge holding the payment's attempt.
func (s *Service) locate(ctx context.Context, tenant shared.TenantID, f providerFacts) (*charge.Charge, error) {
	if f.payment.InstallmentID != "" {
		return s.d.Charges.ByProviderInstallment(ctx, tenant, f.payment.InstallmentID)
	}
	return s.d.Charges.ByProviderPayment(ctx, tenant, f.payment.ID)
}

// attemptFor returns the charge's attempt for the provider payment and
// checks that it is the one asked for: the same reference and the same
// total.
func (s *Service) attemptFor(c *charge.Charge, f providerFacts) (charge.Attempt, error) {
	for _, a := range c.Attempts() {
		refs := a.Provider()
		if refs.Payment != f.payment.ID && (refs.Installment == "" || refs.Installment != f.payment.InstallmentID) {
			continue
		}
		// Every payment Encomendo makes names its attempt; one that names
		// nothing, or another, is not this attempt's (security review of
		// step 10.6, L2).
		if f.payment.ExternalReference != a.ID().String() {
			return charge.Attempt{}, ErrPaymentMismatch
		}
		if f.total() != a.Price().Total.Cents() {
			return charge.Attempt{}, ErrPaymentMismatch
		}
		return a, nil
	}
	return charge.Attempt{}, ErrChargeNotFound
}

func pendingRefs(c *charge.Charge, keep shared.ChargeAttemptID) []charge.ProviderRefs {
	var refs []charge.ProviderRefs
	for _, a := range c.Attempts() {
		if a.State() == charge.AttemptPending && a.ID() != keep {
			refs = append(refs, a.Provider())
		}
	}
	return refs
}

// apply moves the attempt by what the provider says, saves the charge and
// returns what it did.
func (s *Service) apply(ctx context.Context, c *charge.Charge, a charge.Attempt, f providerFacts) (ApplyResult, error) {
	res := ApplyResult{Outcome: OutcomeUnchanged, Charge: c.ID(), Attempt: a.ID()}
	var err error
	switch {
	case f.any(func(p ProviderPayment) bool {
		return p.Status == StatusChargebackRequested || p.Status == StatusChargebackDispute
	}):
		res.Outcome, err = s.applyContest(c, a)
	case f.any(func(p ProviderPayment) bool { return p.Status == StatusAwaitingChargebackReversal }):
		res.Outcome, err = s.applyContestWon(c, a)
	case f.refunded() > 0 || f.all(func(p ProviderPayment) bool { return p.Status == StatusRefunded }):
		res.Outcome, err = s.applyRefund(ctx, c, a, f)
	case f.all(func(p ProviderPayment) bool { return p.Status.IsPaid() }):
		res.Outcome, err = s.applyPaid(ctx, c, a, f)
	case f.any(func(p ProviderPayment) bool { return p.Status.IsPaid() }):
		res.Outcome = OutcomeWaiting
	case f.any(func(p ProviderPayment) bool {
		return p.Status == StatusOverdue || p.Status == StatusDeleted || p.Deleted
	}):
		res.Outcome, err = s.applyExpired(c, a)
	}
	if err != nil || res.Outcome == OutcomeUnchanged || res.Outcome == OutcomeWaiting {
		return res, err
	}
	if err := s.d.Charges.Save(ctx, c); err != nil {
		return res, fmt.Errorf("save the charge: %w", err)
	}
	return res, nil
}

// applyPaid records a paid attempt on the order, or flags it "A devolver".
func (s *Service) applyPaid(ctx context.Context, c *charge.Charge, a charge.Attempt, f providerFacts) (Outcome, error) {
	received := f.all(func(p ProviderPayment) bool { return p.Status == StatusReceived })
	_, recorded := a.OrderPayment()
	switch a.State() {
	case charge.AttemptContested:
		return s.applyContestWon(c, a)
	case charge.AttemptConfirmed:
		if received {
			return OutcomeSettled, c.Received(a.ID())
		}
		return OutcomeUnchanged, nil
	case charge.AttemptPending, charge.AttemptCancelled:
		if recorded {
			return OutcomeUnchanged, nil
		}
	case charge.AttemptToRefund:
		return s.lateAgain(ctx, c, a)
	default:
		return OutcomeUnchanged, nil
	}
	if otherPaid(c, a.ID()) {
		return OutcomeToRefund, c.MarkToRefund(a.ID())
	}
	payment, err := s.record(ctx, c, a, f)
	switch {
	case errors.Is(err, order.ErrOrderClosed):
		return s.toRefundClosed(ctx, c, a)
	case errors.Is(err, order.ErrPaymentExceedsDue):
		return OutcomeToRefund, c.MarkToRefund(a.ID())
	case err != nil:
		return OutcomeUnchanged, err
	}
	return OutcomeRecorded, c.MarkPaid(charge.PaidSpec{Attempt: a.ID(), Received: received, Payment: payment})
}

// otherPaid reports whether another attempt of the charge produced the order
// payment, so this one is late.
func otherPaid(c *charge.Charge, id shared.ChargeAttemptID) bool {
	for _, o := range c.Attempts() {
		if _, ok := o.OrderPayment(); ok && o.ID() != id {
			return true
		}
	}
	return false
}

// record asks the order to record the payment, in a nested transaction, so
// a refusal leaves nothing half written for the "A devolver" that follows.
func (s *Service) record(ctx context.Context, c *charge.Charge, a charge.Attempt, f providerFacts) (shared.PaymentID, error) {
	p := a.Price()
	method := order.MethodPix
	if a.Method() == charge.MethodCard {
		method = order.MethodCreditCard
	}
	at := f.payment.PaidAt
	if at.IsZero() {
		at = s.d.Clock.Now()
	}
	var id shared.PaymentID
	err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		var err error
		id, _, err = s.d.Orders.RecordOnlinePayment(ctx, OnlinePayment{
			Tenant: c.TenantID(), Order: c.Order(), Kind: c.Kind(), Amount: p.Amount, CardCost: p.CardCost, Method: method,
			Installments: a.Installments(), Charge: c.ID(), Attempt: a.ID(), At: at,
		})
		return err
	})
	return id, err
}

// applyRefund applies the refunds Asaas confirmed: what it refunded beyond
// what the attempt already counts. A refund of everything on a contested
// attempt is a lost chargeback.
func (s *Service) applyRefund(ctx context.Context, c *charge.Charge, a charge.Attempt, f providerFacts) (Outcome, error) {
	switch a.State() {
	case charge.AttemptConfirmed, charge.AttemptReceived, charge.AttemptPartiallyRefunded, charge.AttemptToRefund, charge.AttemptContested:
	default:
		return OutcomeUnchanged, nil
	}
	before, _ := a.Refunded()
	left := a.Price().Amount.Cents() - before.Cents()
	whole := f.all(func(p ProviderPayment) bool { return p.Status == StatusRefunded || p.RefundedCents() >= p.AmountCents })
	delta := left
	if !whole {
		delta = min(f.refunded()-before.Cents(), left)
	}
	if delta <= 0 {
		return OutcomeUnchanged, nil
	}
	payment, recorded := a.OrderPayment()
	if a.State() == charge.AttemptContested {
		return s.applyContestLost(ctx, c, a, f, payment, left)
	}
	amount := money(delta, a.Price().Amount.Currency())
	if _, err := c.Refund(a.ID(), amount); err != nil {
		return OutcomeUnchanged, err
	}
	if recorded {
		if _, err := s.d.Orders.RefundOnlinePayment(ctx, c.TenantID(), c.Order(), payment, amount, s.d.Clock.Now()); err != nil {
			return OutcomeUnchanged, fmt.Errorf("refund the order payment: %w", err)
		}
	} else if whole {
		// A late payment goes back whole (ADR 0046): only then is it refunded.
		if err := s.lateRefunded(ctx, c, a, amount); err != nil {
			return OutcomeUnchanged, err
		}
	}
	if whole {
		return OutcomeRefunded, nil
	}
	return OutcomePartlyRefunded, nil
}

// applyContestLost refunds everything left of a contested attempt, as the
// provider decided, with the fee Asaas reversed, and voids the order payment
// when there is one.
func (s *Service) applyContestLost(ctx context.Context, c *charge.Charge, a charge.Attempt, f providerFacts, payment shared.PaymentID, left int64) (Outcome, error) {
	cur := a.Price().Fee.Currency()
	void, err := c.ResolveContest(charge.ContestResult{Attempt: a.ID(), Won: false, FeeBack: money(f.feeBack(), cur)})
	if err != nil {
		return OutcomeUnchanged, err
	}
	if void {
		amount := money(left, a.Price().Amount.Currency())
		if _, err := s.d.Orders.RefundOnlinePayment(ctx, c.TenantID(), c.Order(), payment, amount, s.d.Clock.Now()); err != nil {
			return OutcomeUnchanged, fmt.Errorf("void the order payment: %w", err)
		}
	}
	return OutcomeContestLost, nil
}

// applyContest marks a chargeback opened on a paid attempt.
func (s *Service) applyContest(c *charge.Charge, a charge.Attempt) (Outcome, error) {
	switch a.State() {
	case charge.AttemptConfirmed, charge.AttemptReceived, charge.AttemptPartiallyRefunded:
		return OutcomeContested, c.Contest(a.ID())
	}
	return OutcomeUnchanged, nil
}

// applyContestWon applies a chargeback the store won.
func (s *Service) applyContestWon(c *charge.Charge, a charge.Attempt) (Outcome, error) {
	if a.State() != charge.AttemptContested {
		return OutcomeUnchanged, nil
	}
	_, err := c.ResolveContest(charge.ContestResult{Attempt: a.ID(), Won: true})
	return OutcomeContestWon, err
}

// applyExpired cancels a pending attempt whose payment is overdue or
// deleted at Asaas.
func (s *Service) applyExpired(c *charge.Charge, a charge.Attempt) (Outcome, error) {
	if a.State() != charge.AttemptPending {
		return OutcomeUnchanged, nil
	}
	return OutcomeCancelled, c.CancelAttempt(a.ID())
}

// CancelOpenCharges implements ForSystem: for each open Cobrança of the
// order, it cancels the pending attempts at Asaas, then the Cobrança, and
// publishes Cancelled with no author ("O sistema cancelou a cobrança de
// {valor} (o pedido mudou)"). A Cobrança paid in the meantime is left to
// ApplyPayment. It returns how many it cancelled.
func (s *Service) CancelOpenCharges(ctx context.Context, tenant shared.TenantID, ord shared.OrderID) (int, error) {
	if err := s.requireSystem(ctx, tenant); err != nil {
		return 0, err
	}
	var open []*charge.Charge
	err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		var err error
		open, err = s.d.Charges.OpenByOrder(ctx, tenant, ord)
		return err
	})
	if err != nil {
		return 0, fmt.Errorf("read the open charges: %w", err)
	}
	done := 0
	for _, c := range open {
		ok, err := s.cancelBySystem(ctx, tenant, c.ID())
		if err != nil {
			return done, err
		}
		if ok {
			done++
		}
	}
	return done, nil
}

// cancelBySystem cancels one open charge, and reports whether it did.
func (s *Service) cancelBySystem(ctx context.Context, tenant shared.TenantID, id shared.ChargeID) (bool, error) {
	err := s.cancelAtProvider(ctx, tenant, id)
	if errors.Is(err, charge.ErrAlreadyPaid) || errors.Is(err, charge.ErrChargeNotOpen) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return s.closeBySystem(ctx, tenant, id)
}

// closeBySystem cancels, in the store, an open charge whose attempts were
// cancelled at Asaas, with the system's note and event, and reports whether
// it did: one paid or closed meanwhile is left as it is.
func (s *Service) closeBySystem(ctx context.Context, tenant shared.TenantID, id shared.ChargeID) (bool, error) {
	cancelled := false
	err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		c, err := s.d.Charges.ByID(ctx, tenant, id)
		if err != nil {
			return err
		}
		if err := c.Cancel(); err != nil {
			if errors.Is(err, charge.ErrChargeNotOpen) {
				return nil
			}
			return err
		}
		if err := s.d.Charges.Save(ctx, c); err != nil {
			return fmt.Errorf("save the charge: %w", err)
		}
		cancelled = true
		if err := s.note(ctx, Note{Charge: id, Kind: NoteCancelled}); err != nil {
			return err
		}
		return s.d.Events.Publish(ctx, Cancelled{Charge: id, Order: c.Order(), Amount: c.Amount()})
	})
	return cancelled, err
}

// RefreshStore implements ForSystem.
func (s *Service) RefreshStore(ctx context.Context, tenant shared.TenantID) error {
	if err := s.requireSystem(ctx, tenant); err != nil {
		return err
	}
	return s.refresh(ctx, tenant)
}

// Holding implements ForSystem: the provider payments of the attempts made
// at or after since that hold money (confirmed, received, partly refunded,
// contested or "A devolver"), newest charge first, from at most limit
// charges. A refund or a chargeback whose webhook was lost, or sat in a
// queue Asaas paused, is found when ApplyPayment reads these back (security
// review of step 10.6, M2).
func (s *Service) Holding(ctx context.Context, tenant shared.TenantID, since time.Time, limit int) ([]string, error) {
	if err := s.requireSystem(ctx, tenant); err != nil {
		return nil, err
	}
	var list []*charge.Charge
	err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		var err error
		list, err = s.d.Charges.Holding(ctx, tenant, since, limit)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("read the charges holding money: %w", err)
	}
	var ids []string
	for _, c := range list {
		for _, a := range c.Attempts() {
			if holds(a.State()) && !a.CreatedAt().Before(since) {
				ids = append(ids, a.Provider().Payment)
			}
		}
	}
	return ids, nil
}

// holds reports whether an attempt in state holds money the provider could
// still give back or lose.
func holds(s charge.AttemptState) bool {
	switch s {
	case charge.AttemptConfirmed, charge.AttemptReceived, charge.AttemptPartiallyRefunded, charge.AttemptContested,
		charge.AttemptToRefund:
		return true
	}
	return false
}

// Unsettled implements ForSystem.
func (s *Service) Unsettled(ctx context.Context, tenant shared.TenantID, olderThan time.Time, limit int) ([]string, error) {
	if err := s.requireSystem(ctx, tenant); err != nil {
		return nil, err
	}
	var list []*charge.Charge
	err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		var err error
		list, err = s.d.Charges.Stale(ctx, tenant, olderThan, limit)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("read the stale charges: %w", err)
	}
	var ids []string
	for _, c := range list {
		for _, a := range c.Attempts() {
			if a.State() == charge.AttemptPending && a.CreatedAt().Before(olderThan) {
				ids = append(ids, a.Provider().Payment)
			}
		}
	}
	return ids, nil
}
