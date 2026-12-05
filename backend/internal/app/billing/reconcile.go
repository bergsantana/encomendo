package billing

import (
	"context"
	"fmt"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/billing"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// SubscriptionAction is what Reconcile did to the store's Asaas
// subscription.
type SubscriptionAction string

// The actions.
const (
	SubscriptionKept    SubscriptionAction = ""
	SubscriptionCreated SubscriptionAction = "created"
	SubscriptionUpdated SubscriptionAction = "updated"
	SubscriptionDeleted SubscriptionAction = "deleted"
)

// ReconcileRun is what one Reconcile did.
type ReconcileRun struct {
	Issued       int
	Voided       int
	Cancelled    int
	Subscription SubscriptionAction
}

// Reconcile makes the store's invoices, payments and Asaas subscription
// match its subscription, for the worker on billing.subscription_changed
// (C22): in one transaction it voids the open invoices that no longer fit
// and issues the missing ones (billing.Subscription.Reconcile, until it
// answers StepNone); then, with no transaction open, it deletes at Asaas
// the unpaid payments of invoices no longer open, and deletes, creates or
// updates the Asaas subscription; last it records what Asaas answered. A
// replay changes nothing: a fitting invoice stays, a payment already gone
// is fine, and a subscription that lost its id in a crash is found by its
// externalReference before another is made.
func (s *System) Reconcile(ctx context.Context, tenant shared.TenantID) (ReconcileRun, error) {
	if err := requireStore(ctx, tenant); err != nil {
		return ReconcileRun{}, err
	}
	if !s.d.Enabled {
		return ReconcileRun{}, nil
	}
	var (
		run    ReconcileRun
		strays []*billing.Payment
		want   wantedSubscription
	)
	err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		st, err := s.load(ctx, tenant)
		if err != nil {
			return err
		}
		if err := s.reconcileInvoices(ctx, st, &run); err != nil {
			return err
		}
		if strays, err = s.strays(ctx, st); err != nil {
			return err
		}
		want, err = wanted(st)
		return err
	})
	if err != nil {
		return run, err
	}
	for _, p := range strays {
		if err := s.cancelAtAsaas(ctx, tenant, p); err != nil {
			return run, err
		}
		run.Cancelled++
	}
	if run.Subscription, err = s.syncSubscription(ctx, tenant, want); err != nil {
		return run, err
	}
	return run, s.schedule(ctx, tenant)
}

func (s *System) reconcileInvoices(ctx context.Context, st *state, run *ReconcileRun) error {
	var ch changes
	now := s.d.Clock.Now()
	for range maxSteps {
		out, err := st.sub.Reconcile(st.cat, st.invoices, s.newID(), now)
		if err != nil {
			return err
		}
		if !out.Changed() {
			break
		}
		run.Voided += len(out.Voided)
		if out.Issued != nil {
			run.Issued++
		}
		ch.take(st, out)
	}
	return s.save(ctx, st, &ch)
}

// strays returns the unpaid payments of invoices no longer open: paid by
// another payment, or voided. A creating row made in the last settleAfter
// is left to the Pay that made it.
func (s *System) strays(ctx context.Context, st *state) ([]*billing.Payment, error) {
	now := s.d.Clock.Now()
	open, err := s.d.Repo.Unsettled(ctx, st.sub.TenantID(), now.Add(time.Nanosecond), 0)
	if err != nil {
		return nil, fmt.Errorf("read the unsettled payments: %w", err)
	}
	var out []*billing.Payment
	for _, p := range open {
		if p.State() == billing.PaymentRefundDue ||
			(p.State() == billing.PaymentCreating && now.Sub(p.CreatedAt()) < settleAfter) {
			continue
		}
		inv, err := st.invoice(ctx, s.d.Repo, p.Invoice())
		if err != nil {
			return nil, err
		}
		if !inv.Open() {
			out = append(out, p)
		}
	}
	return out, nil
}

// wantedSubscription is what the Asaas subscription should be.
type wantedSubscription struct {
	id     string // the one the subscription holds
	delete bool
	create bool
	in     SubscriptionInput
}

// wanted decides the Asaas subscription (ADR 0049 sections 2 to 5): none
// while trialing, suspended, cancelled or with a cancel pending; made once
// the current period is paid, renewing at the next period's plan from the
// end of the last paid period; kept, at the next period's price and cycle,
// while active or past due.
func wanted(st *state) (wantedSubscription, error) {
	sub := st.sub
	w := wantedSubscription{id: sub.AsaasSubscription()}
	switch sub.State() {
	case billing.StateActive, billing.StatePastDue:
	default:
		w.delete = w.id != ""
		return w, nil
	}
	if sub.CancelPending() {
		w.delete = w.id != ""
		return w, nil
	}
	if sub.AsaasCustomer() == "" {
		return w, nil
	}
	price, err := nextPrice(st)
	if err != nil {
		return w, err
	}
	nextDue := sub.PeriodEnd()
	if inv := paidPeriod(st, nextDue); inv != nil {
		nextDue = inv.PeriodEnd()
	}
	w.in = SubscriptionInput{
		CustomerID: sub.AsaasCustomer(), ExternalReference: sub.ID().String(), Cycle: price.Ref.Cycle,
		AmountCents: price.Price.Cents(), NextDueDate: nextDue, Description: "Encomendo, " + planLabel(price.Ref),
	}
	w.create = w.id == "" && paidPeriod(st, sub.PeriodStart()) != nil
	return w, nil
}

// nextPrice is the price the next period takes: the pending change that
// applies at the period's end, else the current version of the plan.
func nextPrice(st *state) (billing.PlanPrice, error) {
	if p, ok := st.sub.PendingChange(); ok && p.EffectiveOn == st.sub.PeriodEnd() {
		return st.cat.Price(p.Plan)
	}
	return st.cat.Current(st.sub.Plan().Key, st.sub.Plan().Cycle)
}

// paidPeriod returns the paid invoice of the period starting on start; nil
// for none.
func paidPeriod(st *state, start shared.CivilDate) *billing.Invoice {
	for _, inv := range st.invoices {
		if inv.Kind() != billing.InvoiceProration && inv.State() == billing.InvoiceStatePaid && inv.PeriodStart() == start {
			return inv
		}
	}
	return nil
}

// syncSubscription makes the Asaas subscription what w says, with no
// transaction open, and records its id.
func (s *System) syncSubscription(ctx context.Context, tenant shared.TenantID, w wantedSubscription) (SubscriptionAction, error) {
	switch {
	case w.delete:
		if err := s.d.Provider.DeleteSubscription(ctx, w.id); err != nil && !isNotFound(err) {
			return SubscriptionKept, fmt.Errorf("delete the Asaas subscription: %w", err)
		}
		return SubscriptionDeleted, s.recordSubscription(ctx, tenant, w.id, "")
	case w.create:
		id, err := s.createSubscription(ctx, w.in)
		if err != nil {
			return SubscriptionKept, err
		}
		return SubscriptionCreated, s.recordSubscription(ctx, tenant, "", id)
	case w.id != "" && w.in.CustomerID != "":
		return s.updateSubscription(ctx, tenant, w)
	}
	return SubscriptionKept, nil
}

// createSubscription finds the subscription a crash lost the id of, or
// makes it.
func (s *System) createSubscription(ctx context.Context, in SubscriptionInput) (string, error) {
	found, err := s.d.Provider.FindSubscription(ctx, in.ExternalReference)
	if err == nil {
		return found.ID, nil
	}
	if !isNotFound(err) {
		return "", fmt.Errorf("look the Asaas subscription up: %w", err)
	}
	id, err := s.d.Provider.CreateSubscription(ctx, in)
	if err != nil {
		return "", fmt.Errorf("create the Asaas subscription: %w", err)
	}
	return id, nil
}

// updateSubscription changes the Asaas subscription's price or cycle when
// they differ, keeping the next due date Asaas has: it may already have
// generated the next payment. One deleted at Asaas is forgotten, and made
// again when the current period is paid.
func (s *System) updateSubscription(ctx context.Context, tenant shared.TenantID, w wantedSubscription) (SubscriptionAction, error) {
	ps, err := s.d.Provider.GetSubscription(ctx, w.id)
	if isNotFound(err) {
		return SubscriptionDeleted, s.recordSubscription(ctx, tenant, w.id, "")
	}
	if err != nil {
		return SubscriptionKept, fmt.Errorf("read the Asaas subscription: %w", err)
	}
	if ps.Cycle == w.in.Cycle && ps.AmountCents == w.in.AmountCents {
		return SubscriptionKept, nil
	}
	in := w.in
	if !ps.NextDueDate.IsZero() {
		in.NextDueDate = ps.NextDueDate
	}
	if err := s.d.Provider.UpdateSubscription(ctx, w.id, in); err != nil {
		return SubscriptionKept, fmt.Errorf("update the Asaas subscription: %w", err)
	}
	return SubscriptionUpdated, nil
}

// recordSubscription replaces the Asaas subscription id from with to, in
// the store's system scope (staff never write it, C22). Another id
// recorded meanwhile is left alone.
func (s *System) recordSubscription(ctx context.Context, tenant shared.TenantID, from, to string) error {
	return s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		st, err := s.load(ctx, tenant)
		if err != nil || st.sub.AsaasSubscription() != from {
			return err
		}
		st.sub.SetAsaasSubscription(to)
		return s.d.Repo.SaveSubscription(ctx, st.sub, st.sub.NextActionAt(st.invoices))
	})
}
