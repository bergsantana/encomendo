package billing

import (
	"context"
	"fmt"

	"github.com/bergsantana/encomendo/backend/internal/domain/billing"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// SetDetails saves the Dados de cobrança and the terms accepted with them
// (setBillingDetails, C15, C18), creating the store's customer on
// Encomendo's Asaas account the first time and updating it afterwards. The
// document goes to Asaas and is kept masked only. Asaas is called with no
// transaction open, between a read and the write (the ADR 0039 rule); a
// retry with the same Idempotency-Key answers the view without calling
// Asaas again. A customer Asaas made whose id the save then lost is made
// again by the retry, an unused one left at Asaas: a known gap until the
// port can find a customer by its reference (ADR 0049 section 10).
//
// It returns ErrIdempotencyKeyRequired, billing.ParseDetails's
// ValidationError, a ValidationError on "acceptedTerms" when the terms were
// not accepted, a *RefusedError when Asaas refused the data, and
// ErrProviderUnavailable.
func (s *Service) SetDetails(ctx context.Context, in DetailsRequest) (View, error) {
	by, err := s.staff(ctx, identity.PermBillingManage)
	if err != nil {
		return View{}, err
	}
	if in.Key.IsZero() {
		return View{}, ErrIdempotencyKeyRequired
	}
	details, err := billing.ParseDetails(in.Details)
	if err != nil {
		return View{}, err
	}
	if !in.AcceptedTerms {
		return View{}, invalid("acceptedTerms", "Aceite os termos para continuar.")
	}
	tenant := by.TenantID()
	sub, replay, err := s.readForDetails(ctx, tenant, in)
	if err != nil || replay {
		return s.viewOrErr(ctx, tenant, err)
	}
	customerID, err := s.sendCustomer(ctx, sub, details)
	if err != nil {
		return View{}, err
	}
	err = s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		if _, done, err := s.d.Idempotency.Recall(ctx, in.Key); err != nil || done {
			return err
		}
		st, err := s.load(ctx, tenant)
		if err != nil {
			return err
		}
		if err := st.sub.SetDetails(details, billing.Terms{Version: TermsVersion, By: by.UserID(), At: s.d.Clock.Now()}); err != nil {
			return err
		}
		if err := st.sub.SetAsaasCustomer(customerID); err != nil {
			return err
		}
		if err := s.d.Repo.SaveSubscription(ctx, st.sub, st.sub.NextActionAt(st.invoices)); err != nil {
			return fmt.Errorf("save the billing details: %w", err)
		}
		return s.d.Idempotency.Remember(ctx, in.Key, st.sub.ID().String(), idempotencyTTL)
	})
	return s.viewOrErr(ctx, tenant, err)
}

// readForDetails reads the subscription, or reports that the key already
// saved these details.
func (s *Service) readForDetails(ctx context.Context, tenant shared.TenantID, in DetailsRequest) (*billing.Subscription, bool, error) {
	var (
		sub    *billing.Subscription
		replay bool
	)
	err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		_, done, err := s.d.Idempotency.Recall(ctx, in.Key)
		if err != nil || done {
			replay = done
			return err
		}
		sub, err = s.d.Repo.Subscription(ctx, tenant)
		return err
	})
	return sub, replay, err
}

// sendCustomer creates or updates the store's customer at Asaas and
// returns its id. The document only passes through.
func (s *Service) sendCustomer(ctx context.Context, sub *billing.Subscription, d billing.Details) (string, error) {
	in := CustomerInput{ExternalReference: sub.ID().String(), Name: d.Name(), Document: d.Document(), Email: d.Email().String()}
	id := sub.AsaasCustomer()
	if id == "" {
		created, err := s.d.Provider.CreateCustomer(ctx, in)
		if err != nil {
			return "", fmt.Errorf("create the customer at Asaas: %w", err)
		}
		return created, nil
	}
	if err := s.d.Provider.UpdateCustomer(ctx, id, in); err != nil {
		return "", fmt.Errorf("update the customer at Asaas: %w", err)
	}
	return id, nil
}

// viewOrErr answers err, or the view read after the write.
func (s *Service) viewOrErr(ctx context.Context, tenant shared.TenantID, err error) (View, error) {
	if err != nil {
		return View{}, err
	}
	return s.billingView(ctx, tenant)
}

// PreviewChange says what ChangePlan(to) would do now (previewPlanChange):
// when it applies, what it charges or whether the proration is waived, the
// rate the store would pay and the features it would turn off. It returns
// billing.Subscription.PreviewChange's errors.
func (s *Service) PreviewChange(ctx context.Context, to billing.PlanRef) (ChangePreviewView, error) {
	by, err := s.staff(ctx, identity.PermBillingManage)
	if err != nil {
		return ChangePreviewView{}, err
	}
	var out ChangePreviewView
	err = s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		st, err := s.load(ctx, by.TenantID())
		if err != nil {
			return err
		}
		pv, err := st.sub.PreviewChange(st.cat, to, st.invoices, s.d.Clock.Now())
		if err != nil {
			return err
		}
		out = ChangePreviewView{
			To: pv.To.Ref, Effective: pv.Effective, EffectiveOn: pv.EffectiveOn, Charge: pv.Amount, Waived: pv.Waived,
			FeeBasisPoints: pv.To.FeeBasisPoints, RemovesFeatures: pv.RemovesFeatures, Reissues: pv.Reissues,
			DaysLeft: pv.DaysLeft, Until: pv.Until,
		}
		return nil
	})
	return out, err
}

// ChangePlan changes the plan as PreviewChange says (changePlan), the
// reactivation choice of a cancelled subscription included: an upgrade at
// once with its proration invoice, a downgrade or a cycle change at the end
// of the paid period, any choice during the trial at its end. The
// subscription is written before the invoice it issues. The worker voids
// and re-issues what no longer fits (billing.subscription_changed, C22). A
// retry with the same Idempotency-Key answers the view and changes nothing.
//
// It returns ErrIdempotencyKeyRequired and billing.Subscription.ChangePlan's
// errors (billing.ErrDetailsRequired among them).
func (s *Service) ChangePlan(ctx context.Context, in ChangeRequest) (View, error) {
	by, err := s.staff(ctx, identity.PermBillingManage)
	if err != nil {
		return View{}, err
	}
	if in.Key.IsZero() {
		return View{}, ErrIdempotencyKeyRequired
	}
	tenant := by.TenantID()
	err = s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		if _, done, err := s.d.Idempotency.Recall(ctx, in.Key); err != nil || done {
			return err
		}
		st, err := s.load(ctx, tenant)
		if err != nil {
			return err
		}
		out, err := st.sub.ChangePlan(st.cat, billing.ChangeInput{
			To: in.To, Invoices: st.invoices, InvoiceID: s.newID(), By: by.UserID(), Now: s.d.Clock.Now(),
		})
		if err != nil {
			return err
		}
		var ch changes
		ch.take(st, out)
		if err := s.save(ctx, st, &ch); err != nil {
			return err
		}
		return s.d.Idempotency.Remember(ctx, in.Key, st.sub.ID().String(), idempotencyTTL)
	})
	return s.viewOrErr(ctx, tenant, err)
}

// CancelChange withdraws the pending plan change, or the plan chosen for
// after the trial ("Manter o plano atual", cancelPlanChange). With none
// marked it answers the view unchanged. version is the subscription's
// version the Dono saw: a change since is shared.ErrVersionConflict. It
// returns billing.ErrInvalidMove once cancelled.
func (s *Service) CancelChange(ctx context.Context, version int) (View, error) {
	return s.mutate(ctx, version, func(st *state, _ shared.Principal) (billing.Outcome, error) {
		return st.sub.CancelChange()
	})
}

// RequestCancel cancels the subscription ("Cancelar assinatura",
// cancelSubscription, Q3, C21): at the trial's end, at the end of the last
// paid period, or at once when the current period is unpaid, which makes
// the store unpaid in the same transaction. A repeat while a cancel is
// pending answers the view unchanged, whatever its version. It returns
// billing.Subscription.RequestCancel's errors and shared.ErrVersionConflict.
func (s *Service) RequestCancel(ctx context.Context, version int) (View, error) {
	return s.mutate(ctx, version, func(st *state, by shared.Principal) (billing.Outcome, error) {
		return st.sub.RequestCancel(st.invoices, by.UserID(), s.d.Clock.Now())
	})
}

// WithdrawCancel withdraws a pending cancel ("Manter a assinatura",
// keepSubscription) until the day it takes effect; the worker creates the
// Asaas subscription again. With none pending it answers the view
// unchanged. It returns billing.ErrNotCancellable on or after the cancel's
// day, and shared.ErrVersionConflict.
func (s *Service) WithdrawCancel(ctx context.Context, version int) (View, error) {
	return s.mutate(ctx, version, func(st *state, by shared.Principal) (billing.Outcome, error) {
		return st.sub.WithdrawCancel(by.UserID(), s.d.Clock.Now())
	})
}

// mutate runs one of the Dono's changes that take the subscription's
// version: a change that changes nothing answers the view whatever the
// version, so a repeat is harmless; one that changes something needs the
// version the Dono saw.
func (s *Service) mutate(ctx context.Context, version int, fn func(*state, shared.Principal) (billing.Outcome, error)) (View, error) {
	by, err := s.staff(ctx, identity.PermBillingManage)
	if err != nil {
		return View{}, err
	}
	tenant := by.TenantID()
	err = s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		st, err := s.load(ctx, tenant)
		if err != nil {
			return err
		}
		stored := st.sub.Version()
		out, err := fn(st, by)
		if err != nil || !out.Changed() {
			return err
		}
		if stored != version {
			return fmt.Errorf("subscription at version %d, asked at %d: %w", stored, version, shared.ErrVersionConflict)
		}
		var ch changes
		ch.take(st, out)
		return s.save(ctx, st, &ch)
	})
	return s.viewOrErr(ctx, tenant, err)
}
