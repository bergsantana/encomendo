package fake

import (
	"context"
	"errors"
	"sync"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/billing"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

var errPlanScope = errors.New("fake plan: the store's plan is read in a scope of the store the call names")

// Plan is the plan billing answers to the contexts it gates (ADR 0049
// section 9), for their use case tests: the PlanFeatures ports of app/ads,
// app/leads and app/campaigns (Includes, in a staff or system scope of the
// store named), and their StorePlan ports (StoreIncludes, in a store page
// scope), as adapter/inproc and store_plan() answer them. Every store
// includes every feature, as with billing off, until Remove says
// otherwise.
type Plan struct {
	mu      sync.Mutex
	removed map[shared.TenantID]map[billing.Feature]bool
	err     error
	calls   int
}

// NewPlan returns a plan that includes every feature for every store.
func NewPlan() *Plan {
	return &Plan{removed: map[shared.TenantID]map[billing.Feature]bool{}}
}

// Remove takes features out of the store's plan, as Básico or an unpaid
// store has them; with none named it takes every one.
func (p *Plan) Remove(tenant shared.TenantID, features ...billing.Feature) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(features) == 0 {
		features = billing.AllFeatures()
	}
	if p.removed[tenant] == nil {
		p.removed[tenant] = map[billing.Feature]bool{}
	}
	for _, f := range features {
		p.removed[tenant][f] = true
	}
}

// Restore puts every feature back in the store's plan, as an upgrade does.
func (p *Plan) Restore(tenant shared.TenantID) {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.removed, tenant)
}

// Fail makes every later call return err; nil heals it.
func (p *Plan) Fail(err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.err = err
}

// Calls returns how many times the plan was asked.
func (p *Plan) Calls() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.calls
}

// Includes implements the PlanFeatures ports: a staff or system scope of
// tenant, as the billing tables' row level security asks.
func (p *Plan) Includes(ctx context.Context, tenant shared.TenantID, f billing.Feature) (bool, error) {
	s := appshared.ScopeFrom(ctx)
	if s.TenantID != tenant || s.Store || !s.ClientAccountID.IsZero() || tenant.IsZero() {
		return false, errPlanScope
	}
	return p.answer(tenant, f)
}

// StoreIncludes implements the StorePlan ports: a store page scope, whose
// store it answers for, as store_plan() does.
func (p *Plan) StoreIncludes(ctx context.Context, f billing.Feature) (bool, error) {
	s := appshared.ScopeFrom(ctx)
	if !s.Store || s.TenantID.IsZero() {
		return false, errPlanScope
	}
	return p.answer(s.TenantID, f)
}

func (p *Plan) answer(tenant shared.TenantID, f billing.Feature) (bool, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.calls++
	if p.err != nil {
		return false, p.err
	}
	return !p.removed[tenant][f], nil
}
