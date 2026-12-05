package billing_test

import (
	"errors"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/domain/billing"
	"github.com/bergsantana/encomendo/backend/internal/testkit"
)

// catWithBasicoV2 is the seed plus a version 2 of Básico mensal at R$ 55,00.
func catWithBasicoV2(t testing.TB) *billing.Catalogue {
	t.Helper()
	rows := testkit.BillingPlanSeed(t)
	v2 := rows[0]
	v2.Ref.Version, v2.Price = 2, testkit.BRL(t, 5_500)
	c, err := billing.NewCatalogue(append(rows, v2))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestRollPeriod_KeepsAnUpgradeWithTheNextPeriodPrepaid(t *testing.T) {
	t.Parallel()

	s, invs := paidApril(t, basicoMensal)
	invs = append(invs, invoice(t, s, billing.InvoiceRenewal, basicoMensal, "2027-05-01", "2027-06-01", "2027-04-25"))
	must(t)(change(t, s, profissionalMensal, invs, "2027-04-26"))
	out := must(t)(s.RollPeriod(cat(t), invs, at(t, "2027-05-01")))
	if s.Plan() != profissionalMensal {
		t.Errorf("rolled onto %v, want the upgraded Profissional mensal", s.Plan())
	}
	wantEvents(t, out)
}

func TestRollPeriod_KeepsTheOlderPriceVersionItsRenewalPaid(t *testing.T) {
	t.Parallel()

	s, invs := paidApril(t, basicoMensal)
	invs = append(invs, invoice(t, s, billing.InvoiceRenewal, basicoMensal, "2027-05-01", "2027-06-01", "2027-04-25"))
	must(t)(s.RollPeriod(catWithBasicoV2(t), invs, at(t, "2027-05-01")))
	if s.Plan() != basicoMensal {
		t.Errorf("rolled onto %v, want version 1, the price paid", s.Plan())
	}
}

func TestRollPeriod_APendingChangeSurvivesAnOldPlanRenewalPaid(t *testing.T) {
	t.Parallel()

	t.Run("paid through ApplyPaid: the change waits for the paid period's end", func(t *testing.T) {
		t.Parallel()

		s, invs := paidApril(t, avancadoMensal)
		renewal := invoice(t, s, billing.InvoiceRenewal, avancadoMensal, "2027-05-01", "2027-06-01", "")
		invs = append(invs, renewal)
		must(t)(change(t, s, basicoMensal, invs, "2027-04-26"))
		must(t)(s.ApplyPaid(cat(t), renewal, invs, at(t, "2027-04-26")))
		if p, _ := s.PendingChange(); p.EffectiveOn.String() != "2027-06-01" {
			t.Errorf("the change applies %s, want the paid May's end", p.EffectiveOn)
		}
		must(t)(s.RollPeriod(cat(t), invs, at(t, "2027-05-01")))
		p, ok := s.PendingChange()
		if s.Plan() != avancadoMensal || !ok || p.Plan != basicoMensal {
			t.Errorf("after the roll: %v, pending %+v (%v)", s.Plan(), p, ok)
		}
	})
	t.Run("paid without ApplyPaid: the change still applies", func(t *testing.T) {
		t.Parallel()

		s, invs := paidApril(t, avancadoMensal)
		must(t)(change(t, s, basicoMensal, invs, "2027-04-26"))
		invs = append(invs, invoice(t, s, billing.InvoiceRenewal, avancadoMensal, "2027-05-01", "2027-06-01", "2027-04-27"))
		must(t)(s.RollPeriod(cat(t), invs, at(t, "2027-05-01")))
		if s.Plan() != basicoMensal {
			t.Errorf("rolled onto %v; the pending change was discarded", s.Plan())
		}
	})
}

func TestChangePlan_TwoUpgradesTheSameDay(t *testing.T) {
	t.Parallel()

	s, invs := paidApril(t, basicoMensal)
	proration := must(t)(change(t, s, profissionalMensal, invs, "2027-04-11")).Issued
	invs = append(invs, proration)
	must(t)(s.ApplyPaid(cat(t), proration, invs, at(t, "2027-04-11")))
	_, err := change(t, s, avancadoMensal, invs, "2027-04-11")
	wantErr(t, err, billing.ErrUpgradedToday)
	if _, err := change(t, s, avancadoMensal, invs, "2027-04-12"); err != nil {
		t.Errorf("the next day: %v", err)
	}
}

func TestPendingChange_IsBilledAtTheVersionConfirmed(t *testing.T) {
	t.Parallel()

	s, invs := paidApril(t, avancadoMensal)
	must(t)(change(t, s, basicoMensal, invs, "2027-04-10"))
	renewal := must(t)(s.IssueRenewal(catWithBasicoV2(t), invs, testkit.NextID(), at(t, "2027-04-24"))).Issued
	if renewal.Plan() != basicoMensal || renewal.Amount().Cents() != 5_000 {
		t.Errorf("renewal %v %v, want version 1 at R$ 50,00, the price confirmed", renewal.Plan(), renewal.Amount())
	}
	if out := must(t)(s.Reconcile(catWithBasicoV2(t), append(invs, renewal), testkit.NextID(), at(t, "2027-04-24"))); out.Changed() {
		t.Error("Reconcile re-issued the renewal at another version")
	}
}

func TestNewCatalogue_RefusesAPriceBelowTheInvoiceMinimum(t *testing.T) {
	t.Parallel()

	rows := testkit.BillingPlanSeed(t)
	rows[0].Price = testkit.BRL(t, billing.MinInvoiceCents-1)
	if _, err := billing.NewCatalogue(rows); !errors.Is(err, billing.ErrInvalidCatalogue) {
		t.Errorf("err = %v", err)
	}
}
