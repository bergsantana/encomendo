package billing

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/billing"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Outcome is what applying Asaas's word on a payment did.
type Outcome string

// The outcomes of ApplyPayment.
const (
	OutcomeUnchanged   Outcome = "unchanged"    // nothing new
	OutcomeCreated     Outcome = "created"      // a creating row learned its Asaas payment
	OutcomePaid        Outcome = "paid"         // it paid its invoice
	OutcomeRefundDue   Outcome = "refund_due"   // it paid nothing and is refunded (C23)
	OutcomeRefunded    Outcome = "refunded"     // the refund is done
	OutcomeChargedBack Outcome = "charged_back" // taken back; the invoice is open again
	OutcomeCancelled   Outcome = "cancelled"    // deleted unpaid
	OutcomeUnknown     Outcome = "unknown"      // no payment of the store matches it
)

// followUp is the Asaas call a transaction left for after it commits.
type followUp struct {
	refund *billing.Payment // refund_due: refund it, then mark it refunded
	cancel *billing.Payment // pending for an invoice no longer open: delete it
	// stray is a payment the store's Asaas subscription generated that no
	// open renewal took: cancelled when pending, refunded when paid (C23).
	stray *ProviderPayment
}

// ApplyPayment reads one Asaas payment back with the parent key and applies
// what Asaas says, in the store's system scope: the one path that records,
// refunds or takes back a payment, from a webhook or a read-back. It never
// trusts a webhook body. A payment the store's Asaas subscription generated
// is taken by the open renewal invoice it is due for. Applying the same
// word twice changes nothing.
//
// It returns ErrPaymentMismatch for a payment of another customer,
// ErrBillingOff while billing is off, and the Provider's errors.
func (s *System) ApplyPayment(ctx context.Context, tenant shared.TenantID, asaasID string) (Outcome, error) {
	if err := requireStore(ctx, tenant); err != nil {
		return "", err
	}
	if !s.d.Enabled {
		return "", ErrBillingOff // a System built with billing off has no Provider
	}
	pp, err := s.d.Provider.GetPayment(ctx, asaasID)
	if err != nil {
		return "", fmt.Errorf("read the payment back from Asaas: %w", err)
	}
	return s.applyRemote(ctx, tenant, pp)
}

// applyRemote applies pp in one transaction, then makes the Asaas call it
// left. A refund that call could not make stays due, and the store's next
// action comes within settleAfter, so the worker tries it again soon
// rather than on the next dated step, which may be weeks away.
func (c core) applyRemote(ctx context.Context, tenant shared.TenantID, pp ProviderPayment) (Outcome, error) {
	var (
		outcome Outcome
		fu      followUp
	)
	err := c.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		var err error
		outcome, fu, err = c.applyInTx(ctx, tenant, pp)
		return err
	})
	if err != nil {
		return "", err
	}
	err = c.follow(ctx, tenant, fu)
	if err != nil && fu.refund != nil {
		if serr := c.schedule(ctx, tenant); serr != nil {
			return outcome, errors.Join(err, serr)
		}
	}
	return outcome, err
}

// applyInTx decides what pp means for the store's payment and saves it.
func (c core) applyInTx(ctx context.Context, tenant shared.TenantID, pp ProviderPayment) (Outcome, followUp, error) {
	st, err := c.load(ctx, tenant)
	if err != nil {
		return "", followUp{}, err
	}
	p, err := c.findPayment(ctx, st, pp)
	if err != nil {
		return "", followUp{}, err
	}
	if p == nil {
		if pp.SubscriptionID != "" && pp.SubscriptionID == st.sub.AsaasSubscription() {
			return OutcomeUnknown, followUp{stray: &pp}, nil
		}
		return OutcomeUnknown, followUp{}, nil
	}
	if pp.CustomerID != "" && st.sub.AsaasCustomer() != "" && pp.CustomerID != st.sub.AsaasCustomer() {
		return "", followUp{}, fmt.Errorf("payment %s of customer %s: %w", pp.ID, pp.CustomerID, ErrPaymentMismatch)
	}
	a := applier{core: c, st: st, p: p, pp: pp, outcome: OutcomeUnchanged}
	if err := a.apply(ctx); err != nil {
		return "", followUp{}, err
	}
	if err := a.saveAll(ctx); err != nil {
		return "", followUp{}, err
	}
	return a.outcome, a.fu, nil
}

// findPayment returns the store's payment pp is: by its Asaas id or
// installment id, else by its externalReference (a creating row), else, for
// a payment the store's Asaas subscription generated, a new row for the
// open renewal it is due for (adopted, already inserted). Nil when none.
func (c core) findPayment(ctx context.Context, st *state, pp ProviderPayment) (*billing.Payment, error) {
	tenant := st.sub.TenantID()
	for _, id := range []string{pp.ID, pp.InstallmentID} {
		if id == "" {
			continue
		}
		p, err := c.d.Repo.PaymentByAsaas(ctx, tenant, id)
		if !errors.Is(err, ErrPaymentNotFound) {
			return p, err
		}
	}
	if id, err := shared.ParseID(pp.ExternalReference); err == nil {
		p, err := c.d.Repo.Payment(ctx, tenant, id)
		if !errors.Is(err, ErrPaymentNotFound) {
			return p, err
		}
	}
	if pp.SubscriptionID == "" || pp.SubscriptionID != st.sub.AsaasSubscription() {
		return nil, nil
	}
	return c.adopt(ctx, st, pp)
}

// adopt makes the row of a payment the Asaas subscription generated, for
// the open renewal due on its due date.
func (c core) adopt(ctx context.Context, st *state, pp ProviderPayment) (*billing.Payment, error) {
	for _, inv := range st.invoices {
		if !inv.Open() || inv.Kind() != billing.InvoiceRenewal || (inv.Due() != pp.DueDate && inv.PeriodStart() != pp.DueDate) {
			continue
		}
		p, err := billing.NewPayment(billing.PaymentSpec{
			ID: c.newID(), Invoice: inv, Source: billing.PaymentSubscription, Installments: 1, Now: c.d.Clock.Now(),
		})
		if err != nil {
			return nil, err
		}
		if err := p.MarkCreated(refOf(pp)); err != nil {
			return nil, err
		}
		if err := c.d.Repo.InsertPayment(ctx, p); err != nil {
			return nil, fmt.Errorf("save the subscription's payment: %w", err)
		}
		return p, nil
	}
	return nil, nil
}

// applier applies one Asaas payment to its row.
type applier struct {
	core
	st      *state
	p       *billing.Payment
	pp      ProviderPayment
	ch      changes
	fu      followUp
	outcome Outcome
	dirty   bool
}

func (a *applier) apply(ctx context.Context) error {
	if a.p.State() == billing.PaymentCreating && a.pp.Status != StatusDeleted && a.pp.InvoiceURL != "" {
		if err := a.p.MarkCreated(refOf(a.pp)); err != nil {
			return err
		}
		a.mark(OutcomeCreated)
	}
	switch a.pp.Status {
	case StatusPaid:
		return a.paid(ctx)
	case StatusRefunded, StatusChargedBack:
		return a.takenBack(ctx)
	case StatusDeleted:
		if a.p.State() == billing.PaymentCreating || a.p.State() == billing.PaymentPending {
			if err := a.p.Cancel(); err != nil {
				return err
			}
			a.mark(OutcomeCancelled)
		}
	}
	return a.cancelIfStray(ctx)
}

func (a *applier) mark(o Outcome) {
	a.outcome, a.dirty = o, true
}

// paid confirms the payment: it pays its invoice when the invoice is open,
// has no other confirmed payment and still fits the subscription;
// otherwise it is refunded (C23). A payment already confirmed is a replay.
func (a *applier) paid(ctx context.Context) error {
	if a.p.State() != billing.PaymentCreating && a.p.State() != billing.PaymentPending {
		return nil
	}
	if !a.pp.Method.Valid() {
		return fmt.Errorf("payment %s paid with no method Asaas named: %w", a.pp.ID, ErrPaymentMismatch)
	}
	inv, err := a.invoiceOf(ctx, a.p.Invoice())
	if err != nil {
		return err
	}
	paidAt := a.pp.PaidAt
	if paidAt.IsZero() {
		paidAt = a.d.Clock.Now()
	}
	pays, err := a.confirm(ctx, inv, paidAt)
	if err != nil {
		return err
	}
	if pays {
		out, err := a.st.sub.ApplyPaid(a.st.cat, inv, a.st.invoices, paidAt)
		if err == nil {
			a.ch.take(a.st, out)
			a.ch.touch(inv)
			a.mark(OutcomePaid)
			return nil
		}
		if !errors.Is(err, billing.ErrInvoiceNotOpen) {
			return err
		}
		if err := a.p.MarkRefundDue(); err != nil {
			return err
		}
	}
	a.refundDue()
	return nil
}

// confirm confirms the payment against its invoice's other payments and
// reports whether it pays the invoice.
func (a *applier) confirm(ctx context.Context, inv *billing.Invoice, paidAt time.Time) (bool, error) {
	siblings, err := a.d.Repo.InvoicePayments(ctx, inv.TenantID(), inv.ID())
	if err != nil {
		return false, fmt.Errorf("read the invoice's payments: %w", err)
	}
	return a.p.Confirm(inv, siblings, a.pp.Method, paidAt)
}

func (a *applier) refundDue() {
	a.mark(OutcomeRefundDue)
	a.fu.refund = a.p
	a.ch.events = append(a.ch.events, PaymentRefundDue{Payment: a.p.ID(), Invoice: a.p.Invoice()})
}

// takenBack applies money that went back: the refund the system asked, or,
// on a payment that paid its invoice, a lost chargeback (or a refund made
// outside Encomendo): the invoice is unpaid again, due today (ADR 0049
// section 6).
func (a *applier) takenBack(ctx context.Context) error {
	switch a.p.State() {
	case billing.PaymentRefundDue:
		if err := a.p.MarkRefunded(); err != nil {
			return err
		}
		a.mark(OutcomeRefunded)
	case billing.PaymentConfirmed:
		if err := a.p.ChargeBack(); err != nil {
			return err
		}
		inv, err := a.invoiceOf(ctx, a.p.Invoice())
		if err != nil {
			return err
		}
		if inv.State() == billing.InvoiceStatePaid {
			if err := inv.Reopen(billing.Today(a.d.Clock.Now())); err != nil {
				return err
			}
			a.ch.touch(inv)
			a.ch.subscriptionChanged = true
		}
		a.ch.events = append(a.ch.events, InvoiceChargedBack{Payment: a.p.ID(), Invoice: inv.ID()})
		a.mark(OutcomeChargedBack)
	}
	return nil
}

// cancelIfStray asks for a pending payment whose invoice is no longer open
// to be deleted at Asaas: another payment paid it, or it was voided.
func (a *applier) cancelIfStray(ctx context.Context) error {
	if a.p.State() != billing.PaymentPending {
		return nil
	}
	inv, err := a.invoiceOf(ctx, a.p.Invoice())
	if err != nil {
		return err
	}
	if !inv.Open() {
		a.fu.cancel = a.p
	}
	return nil
}

// invoiceOf returns the invoice from the ledger, or reads it (a void one,
// or a paid one of an older period), adding a paid one to the ledger.
func (a *applier) invoiceOf(ctx context.Context, id shared.ID) (*billing.Invoice, error) {
	return a.st.invoice(ctx, a.d.Repo, id)
}

func (st *state) invoice(ctx context.Context, repo Repository, id shared.ID) (*billing.Invoice, error) {
	for _, inv := range st.invoices {
		if inv.ID() == id {
			return inv, nil
		}
	}
	inv, err := repo.Invoice(ctx, st.sub.TenantID(), id)
	if err != nil {
		return nil, fmt.Errorf("read invoice %s: %w", id, err)
	}
	if inv.State() != billing.InvoiceStateVoid {
		st.invoices = append(st.invoices, inv)
	}
	return inv, nil
}

func (a *applier) saveAll(ctx context.Context) error {
	if a.dirty {
		if err := a.d.Repo.SavePayment(ctx, a.p); err != nil {
			return fmt.Errorf("save payment %s: %w", a.p.ID(), err)
		}
	}
	if !a.ch.changed {
		return a.publish(ctx, &a.ch)
	}
	return a.save(ctx, a.st, &a.ch)
}

// follow makes the Asaas call a transaction left, then records it. A
// failure leaves the payment for the next read-back.
func (c core) follow(ctx context.Context, tenant shared.TenantID, fu followUp) error {
	switch {
	case fu.refund != nil:
		return c.refund(ctx, tenant, fu.refund)
	case fu.cancel != nil:
		return c.cancelAtAsaas(ctx, tenant, fu.cancel)
	case fu.stray != nil:
		return c.undoStray(ctx, *fu.stray)
	}
	return nil
}

// refund refunds a refund_due payment in full at Asaas, then marks it
// refunded. A refusal may mean Asaas already refunded it (a lost answer, or
// a save here that failed after it): the payment is read back and applied,
// which records the refund; one still owed after that keeps the refusal.
func (c core) refund(ctx context.Context, tenant shared.TenantID, p *billing.Payment) error {
	ref := p.Asaas()
	var err error
	if ref.InstallmentID != "" {
		err = c.d.Provider.RefundInstallment(ctx, ref.InstallmentID)
	} else {
		err = c.d.Provider.RefundPayment(ctx, ref.PaymentID)
	}
	if errors.Is(err, ErrProviderRefused) && ref.PaymentID != "" {
		return c.refundRefused(ctx, tenant, ref.PaymentID, fmt.Errorf("refund payment %s at Asaas: %w", p.ID(), err))
	}
	if err != nil {
		return fmt.Errorf("refund payment %s at Asaas: %w", p.ID(), err)
	}
	return c.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		cur, err := c.d.Repo.Payment(ctx, tenant, p.ID())
		if err != nil || cur.State() != billing.PaymentRefundDue {
			return err
		}
		if err := cur.MarkRefunded(); err != nil {
			return err
		}
		return c.d.Repo.SavePayment(ctx, cur)
	})
}

// refundRefused reads back a payment whose refund Asaas refused and
// applies it. It returns refused when the payment is still owed its refund.
func (c core) refundRefused(ctx context.Context, tenant shared.TenantID, asaasID string, refused error) error {
	out, err := c.readBack(ctx, tenant, asaasID)
	if err != nil {
		return errors.Join(refused, err)
	}
	if out != OutcomeRefunded {
		return refused
	}
	return nil
}

// cancelAtAsaas deletes an unpaid payment at Asaas (one already gone is
// fine), then marks it cancelled. A creating row is first looked up by its
// reference.
func (c core) cancelAtAsaas(ctx context.Context, tenant shared.TenantID, p *billing.Payment) error {
	refs := []billing.AsaasRef{p.Asaas()}
	if p.State() == billing.PaymentCreating {
		found, err := c.d.Provider.PaymentsByReference(ctx, p.ID().String())
		if err != nil {
			return fmt.Errorf("look payment %s up at Asaas: %w", p.ID(), err)
		}
		refs = refs[:0]
		for _, pp := range found {
			refs = append(refs, refOf(pp))
		}
	}
	for _, ref := range refs {
		err := c.deleteAtAsaas(ctx, ref)
		if errors.Is(err, ErrProviderRefused) && ref.PaymentID != "" {
			// Paid meanwhile, its webhook not applied yet: apply what Asaas
			// says, which refunds a payment for nothing (C23).
			_, err := c.readBack(ctx, tenant, ref.PaymentID)
			return err
		}
		if err != nil {
			return fmt.Errorf("cancel payment %s at Asaas: %w", p.ID(), err)
		}
	}
	return c.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		cur, err := c.d.Repo.Payment(ctx, tenant, p.ID())
		if err != nil || (cur.State() != billing.PaymentPending && cur.State() != billing.PaymentCreating) {
			return err
		}
		if err := cur.Cancel(); err != nil {
			return err
		}
		return c.d.Repo.SavePayment(ctx, cur)
	})
}

// readBack reads an Asaas payment and applies it.
func (c core) readBack(ctx context.Context, tenant shared.TenantID, asaasID string) (Outcome, error) {
	pp, err := c.d.Provider.GetPayment(ctx, asaasID)
	if err != nil {
		return "", fmt.Errorf("read payment %s back: %w", asaasID, err)
	}
	return c.applyRemote(ctx, tenant, pp)
}

func (c core) deleteAtAsaas(ctx context.Context, ref billing.AsaasRef) error {
	var err error
	switch {
	case ref.InstallmentID != "":
		err = c.d.Provider.CancelInstallment(ctx, ref.InstallmentID)
	case ref.PaymentID != "":
		err = c.d.Provider.CancelPayment(ctx, ref.PaymentID)
	}
	if isNotFound(err) {
		return nil
	}
	return err
}

// undoStray cancels or refunds a payment of the store's Asaas subscription
// that no open renewal took: it is for nothing (C23).
func (c core) undoStray(ctx context.Context, pp ProviderPayment) error {
	var err error
	switch pp.Status {
	case StatusPending:
		err = c.d.Provider.CancelPayment(ctx, pp.ID)
	case StatusPaid:
		err = c.d.Provider.RefundPayment(ctx, pp.ID)
	}
	if err != nil && !isNotFound(err) {
		return fmt.Errorf("undo the stray subscription payment %s: %w", pp.ID, err)
	}
	return nil
}

// settleAll settles with Asaas every payment of the store unsettled
// settleAfter after it was made: read back, refunded or cancelled. A
// failure is returned per payment and left for the next run.
func (c core) settleAll(ctx context.Context, tenant shared.TenantID) (int, []error) {
	var due []*billing.Payment
	err := c.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		var err error
		due, err = c.d.Repo.Unsettled(ctx, tenant, c.d.Clock.Now().Add(-settleAfter), 0)
		return err
	})
	if err != nil {
		return 0, []error{fmt.Errorf("read the unsettled payments: %w", err)}
	}
	settled := 0
	var errs []error
	for _, p := range due {
		if err := ctx.Err(); err != nil {
			return settled, append(errs, err)
		}
		if err := c.settle(ctx, tenant, p); err != nil {
			errs = append(errs, err)
			continue
		}
		settled++
	}
	return settled, errs
}

// settle settles one payment: a refund due is refunded; a pending one is
// read back; a creating one is looked up by its reference, and cancelled
// when Asaas never made it.
func (c core) settle(ctx context.Context, tenant shared.TenantID, p *billing.Payment) error {
	switch p.State() {
	case billing.PaymentRefundDue:
		return c.refund(ctx, tenant, p)
	case billing.PaymentPending:
		_, err := c.readBack(ctx, tenant, p.Asaas().PaymentID)
		return err
	case billing.PaymentCreating:
		found, err := c.d.Provider.PaymentsByReference(ctx, p.ID().String())
		if err != nil {
			return fmt.Errorf("look payment %s up at Asaas: %w", p.ID(), err)
		}
		if len(found) == 0 {
			return c.cancelAtAsaas(ctx, tenant, p)
		}
		_, err = c.applyRemote(ctx, tenant, found[0])
		return err
	}
	return nil
}
