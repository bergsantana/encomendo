package billing_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/domain/billing"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/testkit"
)

func TestCatalogue_TheSeedOfADR0049(t *testing.T) {
	t.Parallel()

	c := cat(t)
	want := []struct {
		ref   billing.PlanRef
		cents int64
		bp    int
		rank  int
		ads   bool
	}{
		{basicoMensal, 5_000, 100, 1, false},
		{basicoAnual, 50_000, 85, 1, false},
		{profissionalMensal, 11_000, 70, 2, true},
		{profissionalAnual, 80_000, 60, 2, true},
		{avancadoMensal, 22_000, 25, 3, true},
		{avancadoAnual, 180_000, 21, 3, true},
	}
	plans := c.Plans()
	if len(plans) != len(want) {
		t.Fatalf("Plans() has %d rows, want %d", len(plans), len(want))
	}
	for i, w := range want {
		p := plans[i]
		if p.Ref != w.ref || p.Price.Cents() != w.cents || p.Price.Currency() != "BRL" || p.FeeBasisPoints != w.bp || p.Rank != w.rank {
			t.Errorf("row %d = %+v, want %+v", i, p, w)
		}
		for _, f := range billing.AllFeatures() {
			if p.Includes(f) != w.ads || c.Includes(w.ref, f) != w.ads {
				t.Errorf("%v includes %s: %v, want %v", w.ref, f, p.Includes(f), w.ads)
			}
		}
	}
	if c.TrialPlan().Ref != profissionalMensal || c.TrialPlan().FeeBasisPoints != 70 {
		t.Errorf("TrialPlan = %+v, want Profissional mensal at 70 bp", c.TrialPlan())
	}
	if c.FallbackPlan().Ref != basicoMensal {
		t.Errorf("FallbackPlan = %+v, want Básico mensal (Q1)", c.FallbackPlan())
	}
}

func TestCatalogue_CompareRemovedAndLookups(t *testing.T) {
	t.Parallel()

	c := cat(t)
	if c.Compare(billing.PlanBasico, billing.PlanProfissional) >= 0 || c.Compare(billing.PlanAvancado, billing.PlanProfissional) <= 0 ||
		c.Compare(billing.PlanBasico, billing.PlanBasico) != 0 || c.Compare("ouro", billing.PlanBasico) >= 0 {
		t.Error("Compare does not order Básico < Profissional < Avançado")
	}
	if got := c.Removed(profissionalMensal, basicoAnual); !reflect.DeepEqual(got, billing.AllFeatures()) {
		t.Errorf("Removed(Profissional → Básico) = %v", got)
	}
	if got := c.Removed(basicoMensal, avancadoAnual); got != nil {
		t.Errorf("Removed(Básico → Avançado) = %v, want none", got)
	}
	if got := c.Removed(profissionalAnual, avancadoMensal); got != nil {
		t.Errorf("Removed(Profissional → Avançado) = %v, want none", got)
	}
	if _, err := c.Price(billing.PlanRef{Key: billing.PlanBasico, Cycle: billing.CycleMonthly, Version: 2}); !errors.Is(err, billing.ErrPlanNotFound) {
		t.Errorf("Price(v2) err = %v", err)
	}
	if _, err := c.Current("ouro", billing.CycleMonthly); !errors.Is(err, billing.ErrPlanNotFound) || !errors.Is(err, shared.ErrNotFound) {
		t.Errorf("Current(ouro) err = %v", err)
	}
	if c.Includes(billing.PlanRef{Key: "ouro", Cycle: billing.CycleMonthly, Version: 1}, billing.FeatureAds) {
		t.Error("an unknown row includes ads")
	}
	// The rows handed out are copies.
	p := c.Plans()[2]
	p.Features[0] = "x"
	if !c.Includes(profissionalMensal, billing.FeatureAds) {
		t.Error("changing a returned row changed the catalogue")
	}
}

func TestCatalogue_ANewVersionIsCurrentAndTheOldOneStays(t *testing.T) {
	t.Parallel()

	rows := testkit.BillingPlanSeed(t)
	v2 := rows[0]
	v2.Ref.Version, v2.Price = 2, testkit.BRL(t, 5_500)
	c, err := billing.NewCatalogue(append(rows, v2))
	if err != nil {
		t.Fatal(err)
	}
	cur, err := c.Current(billing.PlanBasico, billing.CycleMonthly)
	if err != nil || cur.Ref.Version != 2 || cur.Price.Cents() != 5_500 {
		t.Errorf("Current = %+v, %v; want version 2", cur, err)
	}
	if old, err := c.Price(basicoMensal); err != nil || old.Price.Cents() != 5_000 {
		t.Errorf("Price(v1) = %+v, %v", old, err)
	}
	if c.Plans()[0].Ref.Version != 2 || c.FallbackPlan().Ref.Version != 2 {
		t.Error("Plans and FallbackPlan do not offer the current version")
	}
}

func TestNewCatalogue_RefusesABrokenSeed(t *testing.T) {
	t.Parallel()

	cases := map[string]func(rows []billing.PlanPrice) []billing.PlanPrice{
		"missing row":   func(r []billing.PlanPrice) []billing.PlanPrice { return r[1:] },
		"duplicate row": func(r []billing.PlanPrice) []billing.PlanPrice { return append(r, r[0]) },
		"unknown plan":  func(r []billing.PlanPrice) []billing.PlanPrice { r[0].Ref.Key = "ouro"; return r },
		"unknown cycle": func(r []billing.PlanPrice) []billing.PlanPrice { r[0].Ref.Cycle = "weekly"; return r },
		"version 0":     func(r []billing.PlanPrice) []billing.PlanPrice { r[0].Ref.Version = 0; return r },
		"free":          func(r []billing.PlanPrice) []billing.PlanPrice { r[0].Price = testkit.BRL(t, 0); return r },
		"too dear":      func(r []billing.PlanPrice) []billing.PlanPrice { r[0].Price = testkit.BRL(t, 100_000_001); return r },
		"in dollars": func(r []billing.PlanPrice) []billing.PlanPrice {
			r[0].Price, _ = shared.NewMoney(5000, "USD")
			return r
		},
		"rate 0":             func(r []billing.PlanPrice) []billing.PlanPrice { r[0].FeeBasisPoints = 0; return r },
		"rate above 10%":     func(r []billing.PlanPrice) []billing.PlanPrice { r[0].FeeBasisPoints = 1001; return r },
		"rank 0":             func(r []billing.PlanPrice) []billing.PlanPrice { r[0].Rank, r[1].Rank = 0, 0; return r },
		"two ranks":          func(r []billing.PlanPrice) []billing.PlanPrice { r[1].Rank = 2; return r },
		"ranks out of order": func(r []billing.PlanPrice) []billing.PlanPrice { r[4].Rank, r[5].Rank = 2, 2; return r },
		"unknown feature": func(r []billing.PlanPrice) []billing.PlanPrice {
			r[2].Features = []billing.Feature{"crm"}
			return r
		},
		"feature twice": func(r []billing.PlanPrice) []billing.PlanPrice {
			r[2].Features = []billing.Feature{billing.FeatureAds, billing.FeatureAds}
			return r
		},
	}
	for name, breakIt := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			if _, err := billing.NewCatalogue(breakIt(testkit.BillingPlanSeed(t))); !errors.Is(err, billing.ErrInvalidCatalogue) {
				t.Errorf("err = %v, want ErrInvalidCatalogue", err)
			}
		})
	}
}

func TestEnums_Valid(t *testing.T) {
	t.Parallel()

	valid := []interface{ Valid() bool }{
		billing.PlanBasico, billing.PlanProfissional, billing.PlanAvancado, billing.CycleMonthly, billing.CycleYearly,
		billing.FeatureAds, billing.FeatureLeads, billing.FeatureCampaigns,
		billing.StateTrialing, billing.StateActive, billing.StatePastDue, billing.StateSuspended, billing.StateCancelled,
		billing.InvoiceFirst, billing.InvoiceRenewal, billing.InvoiceProration, billing.InvoiceReactivation,
		billing.InvoiceStateOpen, billing.InvoiceStatePaid, billing.InvoiceStateVoid,
		billing.VoidReissued, billing.VoidCancelled, billing.VoidSuperseded,
		billing.PaymentSubscription, billing.PaymentOneOff, billing.PaymentInstallments,
		billing.PaymentCreating, billing.PaymentPending, billing.PaymentConfirmed, billing.PaymentRefundDue,
		billing.PaymentRefunded, billing.PaymentCancelled, billing.PaymentChargedBack,
		billing.MethodPix, billing.MethodBoleto, billing.MethodCard,
	}
	for _, v := range valid {
		if !v.Valid() {
			t.Errorf("%v is not valid", v)
		}
	}
	invalid := []interface{ Valid() bool }{
		billing.PlanKey(""), billing.Cycle("weekly"), billing.Feature("crm"), billing.State("closed"),
		billing.InvoiceKind("refund"), billing.InvoiceState("draft"), billing.VoidReason("oops"),
		billing.PaymentSource("cash"), billing.PaymentState("lost"), billing.Method("cash"),
	}
	for _, v := range invalid {
		if v.Valid() {
			t.Errorf("%v is valid", v)
		}
	}
	if !billing.StateSuspended.StoreUnpaid() || !billing.StateCancelled.StoreUnpaid() || billing.StatePastDue.StoreUnpaid() {
		t.Error("StoreUnpaid must be true exactly for suspended and cancelled (C4)")
	}
}
