package billing

import (
	"cmp"
	"fmt"
	"slices"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// PlanKey names a plan. The values are part of the API contract and of
// billing_plans.key.
type PlanKey string

// The plans, from the lowest rank to the highest (ADR 0049 section 1).
const (
	PlanBasico       PlanKey = "basico"
	PlanProfissional PlanKey = "profissional"
	PlanAvancado     PlanKey = "avancado"
)

// planKeys lists the plans in rank order.
func planKeys() []PlanKey { return []PlanKey{PlanBasico, PlanProfissional, PlanAvancado} }

// Valid reports whether k is one of the three plans.
func (k PlanKey) Valid() bool { return slices.Contains(planKeys(), k) }

// Cycle is how often a plan is paid. The values are part of the API
// contract.
type Cycle string

// The cycles.
const (
	CycleMonthly Cycle = "monthly"
	CycleYearly  Cycle = "yearly"
)

// Valid reports whether c is monthly or yearly.
func (c Cycle) Valid() bool { return c == CycleMonthly || c == CycleYearly }

// Feature is something only some plans include. Every plan includes orders,
// purchasing, stock, production, the store page, online payment and
// shipping; those are not features. The values are part of the API
// contract and of billing_plans.features.
type Feature string

// The features (ADR 0049 answer 2). Básico has none.
const (
	FeatureAds       Feature = "ads"
	FeatureLeads     Feature = "leads"
	FeatureCampaigns Feature = "campaigns"
)

// AllFeatures returns every feature, in a fixed order.
func AllFeatures() []Feature { return []Feature{FeatureAds, FeatureLeads, FeatureCampaigns} }

// Valid reports whether f is a known feature.
func (f Feature) Valid() bool { return slices.Contains(AllFeatures(), f) }

// PlanRef names one row of the catalogue: a plan, a cycle and the version
// of its price. Subscriptions and invoices point to the exact row (C2).
type PlanRef struct {
	Key     PlanKey `json:"plan"`
	Cycle   Cycle   `json:"cycle"`
	Version int     `json:"version"`
}

// valid reports whether r could name a row.
func (r PlanRef) valid() bool { return r.Key.Valid() && r.Cycle.Valid() && r.Version >= 1 }

// sameOffer reports whether r and o are the same plan and cycle, whatever
// their versions.
func (r PlanRef) sameOffer(o PlanRef) bool { return r.Key == o.Key && r.Cycle == o.Cycle }

// Limits of a catalogue row.
const (
	// MinFeeBasisPoints and MaxFeeBasisPoints bound a plan's rate per sale,
	// as billing_plans.fee_basis_points and tenants.fee_basis_points do.
	MinFeeBasisPoints = 1
	MaxFeeBasisPoints = 1000
	// maxPriceCents bounds a plan's price, R$ 1.000.000,00, so every
	// proration product stays far inside int64.
	maxPriceCents int64 = 100_000_000
)

// PlanPrice is one row of the catalogue: the price of a plan for one cycle,
// at one version, with its rate per sale, its rank and its features.
// Profissional and Avançado differ only in price and rate.
type PlanPrice struct {
	Ref            PlanRef
	Price          shared.Money
	FeeBasisPoints int
	// Rank orders the plans: an upgrade is a higher rank. Every row of a
	// plan has the same rank.
	Rank     int
	Features []Feature
}

// Includes reports whether the plan includes f.
func (p PlanPrice) Includes(f Feature) bool { return slices.Contains(p.Features, f) }

func (p PlanPrice) clone() PlanPrice {
	p.Features = slices.Clone(p.Features)
	return p
}

func (p PlanPrice) check() error {
	switch {
	case !p.Ref.valid():
		return fmt.Errorf("%w: row %+v", ErrInvalidCatalogue, p.Ref)
	case p.Price.Currency() != "BRL" || p.Price.Cents() < MinInvoiceCents || p.Price.Cents() > maxPriceCents:
		return fmt.Errorf("%w: %v price %v", ErrInvalidCatalogue, p.Ref, p.Price)
	case p.FeeBasisPoints < MinFeeBasisPoints || p.FeeBasisPoints > MaxFeeBasisPoints:
		return fmt.Errorf("%w: %v rate %d", ErrInvalidCatalogue, p.Ref, p.FeeBasisPoints)
	case p.Rank < 1:
		return fmt.Errorf("%w: %v rank %d", ErrInvalidCatalogue, p.Ref, p.Rank)
	}
	for i, f := range p.Features {
		if !f.Valid() || slices.Contains(p.Features[:i], f) {
			return fmt.Errorf("%w: %v feature %q", ErrInvalidCatalogue, p.Ref, f)
		}
	}
	return nil
}

// Catalogue is the plan catalogue, checked when built: every row valid (a
// price from MinInvoiceCents, the least Asaas takes, to R$ 1.000.000,00),
// each (plan, cycle, version) once, all three plans in both cycles, one
// rank per plan, and the ranks strictly rising from Básico to Avançado. A
// price change is a new version of a row; the old one stays, because
// subscriptions and invoices keep pointing to it (C2).
type Catalogue struct {
	rows  []PlanPrice
	ranks map[PlanKey]int
}

// NewCatalogue checks rows and returns the catalogue. It returns
// ErrInvalidCatalogue for any broken rule: the seed is a migration's, so a
// broken one is a bug.
func NewCatalogue(rows []PlanPrice) (*Catalogue, error) {
	c := &Catalogue{ranks: map[PlanKey]int{}}
	for _, r := range rows {
		if err := r.check(); err != nil {
			return nil, err
		}
		if _, dup := c.find(r.Ref); dup {
			return nil, fmt.Errorf("%w: %v twice", ErrInvalidCatalogue, r.Ref)
		}
		if rank, seen := c.ranks[r.Ref.Key]; seen && rank != r.Rank {
			return nil, fmt.Errorf("%w: plan %s has ranks %d and %d", ErrInvalidCatalogue, r.Ref.Key, rank, r.Rank)
		}
		c.ranks[r.Ref.Key] = r.Rank
		c.rows = append(c.rows, r.clone())
	}
	if err := c.checkComplete(); err != nil {
		return nil, err
	}
	slices.SortFunc(c.rows, func(a, b PlanPrice) int {
		return cmp.Or(cmp.Compare(a.Rank, b.Rank), cmp.Compare(cycleOrder(a.Ref.Cycle), cycleOrder(b.Ref.Cycle)),
			cmp.Compare(a.Ref.Version, b.Ref.Version))
	})
	return c, nil
}

func (c *Catalogue) checkComplete() error {
	prev := 0
	for _, k := range planKeys() {
		for _, cy := range []Cycle{CycleMonthly, CycleYearly} {
			if _, err := c.Current(k, cy); err != nil {
				return fmt.Errorf("%w: no %s %s", ErrInvalidCatalogue, k, cy)
			}
		}
		if c.ranks[k] <= prev {
			return fmt.Errorf("%w: plan %s does not rank above the one before", ErrInvalidCatalogue, k)
		}
		prev = c.ranks[k]
	}
	return nil
}

func cycleOrder(c Cycle) int {
	if c == CycleMonthly {
		return 0
	}
	return 1
}

func (c *Catalogue) find(ref PlanRef) (PlanPrice, bool) {
	for _, r := range c.rows {
		if r.Ref == ref {
			return r.clone(), true
		}
	}
	return PlanPrice{}, false
}

// Price returns the row ref names, at any version: the price an existing
// subscription or invoice keeps. It returns ErrPlanNotFound for no such
// row.
func (c *Catalogue) Price(ref PlanRef) (PlanPrice, error) {
	p, ok := c.find(ref)
	if !ok {
		return PlanPrice{}, fmt.Errorf("%w: %v", ErrPlanNotFound, ref)
	}
	return p, nil
}

// Current returns the latest version of a plan and cycle: the price a new
// choice or a new period takes. It returns ErrPlanNotFound for an unknown
// plan or cycle.
func (c *Catalogue) Current(key PlanKey, cycle Cycle) (PlanPrice, error) {
	var out PlanPrice
	found := false
	for _, r := range c.rows {
		if r.Ref.Key == key && r.Ref.Cycle == cycle && (!found || r.Ref.Version > out.Ref.Version) {
			out, found = r, true
		}
	}
	if !found {
		return PlanPrice{}, fmt.Errorf("%w: %s %s", ErrPlanNotFound, key, cycle)
	}
	return out.clone(), nil
}

// current returns the latest version of ref's plan and cycle. The
// catalogue holds every plan and cycle, so only a ref no catalogue could
// hold fails.
func (c *Catalogue) current(ref PlanRef) (PlanPrice, error) { return c.Current(ref.Key, ref.Cycle) }

// Plans returns the current version of every plan and cycle, by rank and
// monthly first: what the plan cards offer.
func (c *Catalogue) Plans() []PlanPrice {
	out := make([]PlanPrice, 0, len(planKeys())*2)
	for _, k := range planKeys() {
		for _, cy := range []Cycle{CycleMonthly, CycleYearly} {
			p, _ := c.Current(k, cy) // NewCatalogue checked that both exist
			out = append(out, p)
		}
	}
	return out
}

// Includes reports whether the row ref names includes f; false for an
// unknown row.
func (c *Catalogue) Includes(ref PlanRef, f Feature) bool {
	p, ok := c.find(ref)
	return ok && p.Includes(f)
}

// Compare orders two plans by rank: negative when a ranks below b, zero
// when they rank the same, positive above. An unknown plan ranks below
// every plan.
func (c *Catalogue) Compare(a, b PlanKey) int { return cmp.Compare(c.ranks[a], c.ranks[b]) }

// TrialPlan returns the plan of the trial: the current Profissional
// mensal, whose rate the store pays during the trial (ADR 0049 section 2).
func (c *Catalogue) TrialPlan() PlanPrice {
	p, _ := c.Current(PlanProfissional, CycleMonthly) // NewCatalogue checked it exists
	return p
}

// FallbackPlan returns the plan a trial ends on when nothing was chosen:
// the current Básico mensal (Q1, C7).
func (c *Catalogue) FallbackPlan() PlanPrice {
	p, _ := c.Current(PlanBasico, CycleMonthly) // NewCatalogue checked it exists
	return p
}

// Removed returns the features from includes and to does not, in
// AllFeatures order: what a change from one row to the other turns off
// (C13). An unknown row includes nothing.
func (c *Catalogue) Removed(from, to PlanRef) []Feature {
	var out []Feature
	for _, f := range AllFeatures() {
		if c.Includes(from, f) && !c.Includes(to, f) {
			out = append(out, f)
		}
	}
	return out
}
