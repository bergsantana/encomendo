package billing

import (
	"fmt"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// State is where a subscription stands. The values are part of the API
// contract and of subscriptions.state.
type State string

// The states (ADR 0049 section 2).
const (
	// StateTrialing: the one trial of Profissional, started or not yet.
	StateTrialing State = "trialing"
	// StateActive: in good standing; no invoice is past its due date. An
	// invoice due today is still active.
	StateActive State = "active"
	// StatePastDue: an invoice is unpaid since the day after its due date,
	// and the grace runs.
	StatePastDue State = "past_due"
	// StateSuspended: the grace ended unpaid; the store is unpaid.
	StateSuspended State = "suspended"
	// StateCancelled: the Dono's cancel took effect; the store is unpaid.
	StateCancelled State = "cancelled"
)

// Valid reports whether s is a known state.
func (s State) Valid() bool {
	switch s {
	case StateTrialing, StateActive, StatePastDue, StateSuspended, StateCancelled:
		return true
	}
	return false
}

// StoreUnpaid reports whether the state makes the store unpaid
// (tenants.status, C4): suspended or cancelled. The billing_sync_tenant
// trigger applies the same rule.
func (s State) StoreUnpaid() bool { return s == StateSuspended || s == StateCancelled }

// PendingChange is a plan change marked for later: a downgrade or a cycle
// change at the end of the paid period, any choice during the trial (at
// its end), or the plan chosen to reactivate a cancelled subscription,
// which applies when its invoice is paid (EffectiveOn unset).
type PendingChange struct {
	Plan        PlanRef
	EffectiveOn shared.CivilDate
}

// CancelFact is the Dono's cancel: the day it takes effect, who asked and
// when. It is pending while the subscription is trialing or active, and
// stays on a cancelled one as the day it was cancelled.
type CancelFact struct {
	EffectiveOn shared.CivilDate
	By          shared.UserID
	At          time.Time
}

// Subscription is a store's one subscription to Encomendo (ADR 0049): its
// plan, trial, period, grace, pending change or cancel, Dados de cobrança
// and Asaas ids. It changes only through its methods.
type Subscription struct {
	tenant            shared.TenantID
	id                shared.ID
	state             State
	plan              PlanRef
	trialEndsOn       shared.CivilDate
	periodStart       shared.CivilDate
	periodEnd         shared.CivilDate
	pending           *PendingChange
	cancel            *CancelFact
	graceEndsOn       shared.CivilDate
	suspendedAt       time.Time
	details           MaskedDetails
	terms             Terms
	asaasCustomer     string
	asaasSubscription string
	version           int
}

// New returns a store's subscription, trialing on the trial plan with the
// trial not started, at version 1: the row every store gets, made once
// (Q4). Nothing changes for the store until StartTrial. It returns
// shared.ErrInvalid for a zero tenant or id or a nil catalogue.
func New(tenant shared.TenantID, id shared.ID, cat *Catalogue) (*Subscription, error) {
	if tenant.IsZero() || id.IsZero() || cat == nil {
		return nil, fmt.Errorf("billing: new subscription %v: %w", id, shared.ErrInvalid)
	}
	return &Subscription{tenant: tenant, id: id, state: StateTrialing, plan: cat.TrialPlan().Ref, version: 1}, nil
}

// SubscriptionRecord is a subscription as a repository stores it.
type SubscriptionRecord struct {
	Tenant            shared.TenantID
	ID                shared.ID
	State             State
	Plan              PlanRef
	TrialEndsOn       shared.CivilDate
	PeriodStart       shared.CivilDate
	PeriodEnd         shared.CivilDate
	Pending           *PendingChange
	Cancel            *CancelFact
	GraceEndsOn       shared.CivilDate
	SuspendedAt       time.Time
	Details           MaskedDetails
	Terms             Terms
	AsaasCustomer     string
	AsaasSubscription string
	Version           int
}

// RestoreSubscription rebuilds a stored subscription. It returns
// ErrInvalidRecord for a record that breaks a rule of its state.
func RestoreSubscription(r SubscriptionRecord) (*Subscription, error) {
	s := &Subscription{
		tenant: r.Tenant, id: r.ID, state: r.State, plan: r.Plan, trialEndsOn: r.TrialEndsOn,
		periodStart: r.PeriodStart, periodEnd: r.PeriodEnd, graceEndsOn: r.GraceEndsOn, suspendedAt: r.SuspendedAt,
		details: r.Details, terms: r.Terms, asaasCustomer: r.AsaasCustomer,
		asaasSubscription: r.AsaasSubscription, version: r.Version,
	}
	if r.Pending != nil {
		p := *r.Pending
		s.pending = &p
	}
	if r.Cancel != nil {
		c := *r.Cancel
		s.cancel = &c
	}
	if !s.restorable() {
		return nil, fmt.Errorf("restore subscription %v: %w", r.ID, ErrInvalidRecord)
	}
	return s, nil
}

func (s *Subscription) restorable() bool {
	base := !s.tenant.IsZero() && !s.id.IsZero() && s.version >= 1 && s.plan.valid() &&
		(s.details.IsZero() || s.details.complete()) && (s.terms.IsZero() || s.terms.complete()) &&
		(s.pending == nil || s.pending.Plan.valid()) && (s.cancel == nil || s.cancel.complete())
	return base && s.stateRestorable()
}

func (c *CancelFact) complete() bool {
	return !c.EffectiveOn.IsZero() && !c.By.IsZero() && !c.At.IsZero()
}

func (s *Subscription) stateRestorable() bool {
	hasPeriod := !s.periodStart.IsZero() && s.periodEnd.After(s.periodStart)
	switch s.state {
	case StateTrialing:
		started := !s.trialEndsOn.IsZero()
		return s.periodStart.IsZero() && s.graceEndsOn.IsZero() && s.suspendedAt.IsZero() &&
			(started || (s.pending == nil && s.cancel == nil)) && (s.pending == nil || s.cancel == nil) &&
			(s.pending == nil || s.pending.EffectiveOn == s.trialEndsOn) &&
			(s.cancel == nil || s.cancel.EffectiveOn == s.trialEndsOn)
	case StateActive:
		return hasPeriod && s.graceEndsOn.IsZero() && s.suspendedAt.IsZero() && (s.pending == nil || s.cancel == nil) &&
			s.pendingAtPeriodEnd() && (s.cancel == nil || s.cancel.EffectiveOn.After(s.periodStart))
	case StatePastDue:
		return hasPeriod && !s.graceEndsOn.IsZero() && s.suspendedAt.IsZero() && s.cancel == nil && s.pendingAtPeriodEnd()
	case StateSuspended:
		return hasPeriod && !s.suspendedAt.IsZero() && s.cancel == nil && s.pendingAtPeriodEnd()
	case StateCancelled:
		return s.cancel != nil && s.graceEndsOn.IsZero() && (s.pending == nil || s.pending.EffectiveOn.IsZero())
	}
	return false
}

// pendingAtPeriodEnd reports whether a pending change, if any, applies at
// the end of a paid period: the current one's end or later. Only the
// reactivation choice of a cancelled subscription has no day.
func (s *Subscription) pendingAtPeriodEnd() bool {
	return s.pending == nil || onOrAfter(s.pending.EffectiveOn, s.periodEnd)
}

// TenantID returns the store.
func (s *Subscription) TenantID() shared.TenantID { return s.tenant }

// ID returns the subscription's id.
func (s *Subscription) ID() shared.ID { return s.id }

// State returns where the subscription stands.
func (s *Subscription) State() State { return s.state }

// Plan returns the catalogue row the store is on: the trial plan during
// the trial, and the last plan after a cancel.
func (s *Subscription) Plan() PlanRef { return s.plan }

// TrialEndsOn returns the day the trial ends, which is the first period's
// first day; unset until the trial starts.
func (s *Subscription) TrialEndsOn() shared.CivilDate { return s.trialEndsOn }

// PeriodStart returns the current period's first day; unset during the
// trial.
func (s *Subscription) PeriodStart() shared.CivilDate { return s.periodStart }

// PeriodEnd returns the current period's end, the next period's first day.
func (s *Subscription) PeriodEnd() shared.CivilDate { return s.periodEnd }

// PendingChange returns the plan change marked for later, if any.
func (s *Subscription) PendingChange() (PendingChange, bool) {
	if s.pending == nil {
		return PendingChange{}, false
	}
	return *s.pending, true
}

// Cancel returns the Dono's cancel, pending or taken effect, if any.
func (s *Subscription) Cancel() (CancelFact, bool) {
	if s.cancel == nil {
		return CancelFact{}, false
	}
	return *s.cancel, true
}

// CancelPending reports whether a cancel is marked and has not taken
// effect yet.
func (s *Subscription) CancelPending() bool {
	return s.cancel != nil && (s.state == StateTrialing || s.state == StateActive)
}

// GraceEndsOn returns the day a past due subscription is suspended; unset
// unless past due.
func (s *Subscription) GraceEndsOn() shared.CivilDate { return s.graceEndsOn }

// SuspendedAt returns when the subscription was suspended; zero unless
// suspended.
func (s *Subscription) SuspendedAt() time.Time { return s.suspendedAt }

// Details returns the Dados de cobrança, the document masked, and false
// when none were given.
func (s *Subscription) Details() (MaskedDetails, bool) { return s.details, !s.details.IsZero() }

// Terms returns the terms accepted with the Dados de cobrança.
func (s *Subscription) Terms() Terms { return s.terms }

// AsaasCustomer returns the store's customer id on Encomendo's Asaas
// account; "" until the Dados de cobrança reach Asaas.
func (s *Subscription) AsaasCustomer() string { return s.asaasCustomer }

// AsaasSubscription returns the id of the Asaas subscription that renews
// the plan; "" while there is none.
func (s *Subscription) AsaasSubscription() string { return s.asaasSubscription }

// Version returns the version the subscription was read or created at.
func (s *Subscription) Version() int { return s.version }

// SetAsaasCustomer records the store's customer at Asaas. It returns
// shared.ErrInvalid for an empty id, and for another id than the one
// recorded: a customer is created once and then updated.
func (s *Subscription) SetAsaasCustomer(id string) error {
	if id == "" || (s.asaasCustomer != "" && s.asaasCustomer != id) {
		return fmt.Errorf("billing: Asaas customer %q of %v: %w", id, s.id, shared.ErrInvalid)
	}
	s.asaasCustomer = id
	return nil
}

// SetAsaasSubscription records the Asaas subscription that renews the
// plan, or clears it with "" once deleted.
func (s *Subscription) SetAsaasSubscription(id string) { s.asaasSubscription = id }

// Features returns what the store's plan includes now: the plan's
// features while trialing, active or past due, and none while the store is
// unpaid.
func (s *Subscription) Features(cat *Catalogue) []Feature {
	if s.state.StoreUnpaid() {
		return nil
	}
	p, err := cat.Price(s.plan)
	if err != nil {
		return nil
	}
	return p.Features
}

// Includes reports whether the store's plan includes f now; see Features.
// A use case answers ErrFeatureNotInPlan when it does not.
func (s *Subscription) Includes(cat *Catalogue, f Feature) bool {
	for _, g := range s.Features(cat) {
		if g == f {
			return true
		}
	}
	return false
}
