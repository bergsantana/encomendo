package billing_test

import (
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/domain/billing"
	"github.com/bergsantana/encomendo/backend/internal/testkit"
)

func TestRequestCancel_InEachState(t *testing.T) {
	t.Parallel()

	type build func(t *testing.T) (*billing.Subscription, []*billing.Invoice)
	cases := []struct {
		name   string
		build  build
		on     string
		want   string
		atOnce bool
		err    error
	}{
		{"trialing: at the trial's end", func(t *testing.T) (*billing.Subscription, []*billing.Invoice) {
			return trialing(t, "2026-12-01"), nil
		}, "2026-12-05", "2026-12-15", false, nil},
		{"the trial not started", func(t *testing.T) (*billing.Subscription, []*billing.Invoice) {
			return newSub(t), nil
		}, "2026-12-05", "", false, billing.ErrTrialNotStarted},
		{"active, paid: at the period's end", func(t *testing.T) (*billing.Subscription, []*billing.Invoice) {
			return paidApril(t, basicoMensal)
		}, "2027-04-10", "2027-05-01", false, nil},
		{"active, the next period prepaid: at its end", func(t *testing.T) (*billing.Subscription, []*billing.Invoice) {
			s, invs := paidApril(t, basicoMensal)
			return s, append(invs, invoice(t, s, billing.InvoiceRenewal, basicoMensal, "2027-05-01", "2027-06-01", "2027-04-25"))
		}, "2027-04-26", "2027-06-01", false, nil},
		{"active, the invoice due today: at once", func(t *testing.T) (*billing.Subscription, []*billing.Invoice) {
			s := active(t, basicoMensal, "2027-04-01", "2027-05-01")
			return s, []*billing.Invoice{invoice(t, s, billing.InvoiceRenewal, basicoMensal, "2027-04-01", "2027-05-01", "")}
		}, "2027-04-01", "2027-04-01", true, nil},
		{"past due: at once", func(t *testing.T) (*billing.Subscription, []*billing.Invoice) {
			s := restore(t, billing.SubscriptionRecord{
				State: billing.StatePastDue, Plan: basicoMensal, PeriodStart: day(t, "2027-04-01"), PeriodEnd: day(t, "2027-05-01"),
				GraceEndsOn: day(t, "2027-04-09"),
			})
			return s, []*billing.Invoice{invoice(t, s, billing.InvoiceRenewal, basicoMensal, "2027-04-01", "2027-05-01", "")}
		}, "2027-04-04", "2027-04-04", true, nil},
		{"suspended: refused", func(t *testing.T) (*billing.Subscription, []*billing.Invoice) {
			return restore(t, billing.SubscriptionRecord{
				State: billing.StateSuspended, Plan: basicoMensal, PeriodStart: day(t, "2027-04-01"), PeriodEnd: day(t, "2027-05-01"),
				GraceEndsOn: day(t, "2027-04-09"), SuspendedAt: at(t, "2027-04-09"),
			}), nil
		}, "2027-04-10", "", false, billing.ErrNotCancellable},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			s, invs := c.build(t)
			co, err := s.CancelOutcome(invs, at(t, c.on))
			if c.err != nil {
				wantErr(t, err, c.err)
				_, err = s.RequestCancel(invs, dono, at(t, c.on))
				wantErr(t, err, c.err)
				return
			}
			if err != nil || co.EffectiveOn.String() != c.want || co.AtOnce != c.atOnce {
				t.Fatalf("CancelOutcome = %+v, %v; want %s at once %v", co, err, c.want, c.atOnce)
			}
			out := must(t)(s.RequestCancel(invs, dono, at(t, c.on)))
			fact, ok := s.Cancel()
			if !ok || fact.EffectiveOn.String() != c.want || fact.By != dono || !fact.At.Equal(at(t, c.on)) {
				t.Errorf("cancel fact = %+v", fact)
			}
			if e := event[billing.CancelRequested](t, out); e.EffectiveOn.String() != c.want || e.AtOnce != c.atOnce || e.By != dono {
				t.Errorf("CancelRequested = %+v", e)
			}
			if c.atOnce {
				if s.State() != billing.StateCancelled || s.CancelPending() || !s.GraceEndsOn().IsZero() {
					t.Errorf("at once: %s, pending %v", s.State(), s.CancelPending())
				}
				wantEvents(t, out, "billing.cancel_requested", "billing.store_suspended", "billing.subscription_changed")
				return
			}
			if !s.CancelPending() {
				t.Error("the cancel is not pending")
			}
			wantEvents(t, out, "billing.cancel_requested", "billing.subscription_changed")
			if again := must(t)(s.RequestCancel(invs, dono, at(t, c.on))); again.Changed() {
				t.Error("a repeat changed something")
			}
			if co, err := s.CancelOutcome(invs, at(t, c.on)); err != nil || co.EffectiveOn.String() != c.want {
				t.Errorf("CancelOutcome while pending = %+v, %v", co, err)
			}
		})
	}
}

func TestRequestCancel_DropsThePendingChange(t *testing.T) {
	t.Parallel()

	s, invs := paidApril(t, avancadoMensal)
	must(t)(change(t, s, basicoMensal, invs, "2027-04-05"))
	must(t)(s.RequestCancel(invs, dono, at(t, "2027-04-06")))
	if _, ok := s.PendingChange(); ok {
		t.Error("the change survived the cancel")
	}
	tr := trialing(t, "2026-12-01")
	must(t)(change(t, tr, avancadoAnual, nil, "2026-12-02"))
	must(t)(tr.RequestCancel(nil, dono, at(t, "2026-12-03")))
	if _, ok := tr.PendingChange(); ok {
		t.Error("the trial's choice survived the cancel")
	}
}

func TestCancel_TakesEffectAtThePeriodsEnd(t *testing.T) {
	t.Parallel()

	s, invs := paidApril(t, profissionalMensal)
	must(t)(s.RequestCancel(invs, dono, at(t, "2027-04-10")))
	if got := s.NextActionAt(invs); !got.Equal(billing.StartOf(day(t, "2027-05-01"))) {
		t.Errorf("next action %v", got)
	}
	if out := must(t)(s.Advance(cat(t), invs, testkit.NextID(), at(t, "2027-04-28"))); out.Changed() {
		t.Errorf("a renewal or step ran while the cancel is pending: %q", out.Step)
	}
	out := must(t)(s.RollPeriod(cat(t), invs, at(t, "2027-05-01")))
	if s.State() != billing.StateCancelled || out.Step != billing.StepCancel {
		t.Errorf("state %s, step %q", s.State(), out.Step)
	}
	wantEvents(t, out, "billing.store_suspended", "billing.subscription_changed")
	if fact, ok := s.Cancel(); !ok || fact.EffectiveOn.String() != "2027-05-01" {
		t.Errorf("the cancelled subscription lost its date: %+v", fact)
	}
	_, err := s.RequestCancel(invs, dono, at(t, "2027-05-02"))
	wantErr(t, err, billing.ErrNotCancellable)
	if out := must(t)(s.WithdrawCancel(dono, at(t, "2027-05-02"))); out.Changed() {
		t.Error("withdrawing a cancel that took effect changed something")
	}
	if !s.NextActionAt(invs).IsZero() {
		t.Error("a cancelled subscription has a next action")
	}
}

func TestCancel_WithThePrepaidPeriodRollsFirst(t *testing.T) {
	t.Parallel()

	s, invs := paidApril(t, basicoMensal)
	invs = append(invs, invoice(t, s, billing.InvoiceRenewal, basicoMensal, "2027-05-01", "2027-06-01", "2027-04-25"))
	must(t)(s.RequestCancel(invs, dono, at(t, "2027-04-26")))
	roll := must(t)(s.Advance(cat(t), invs, testkit.NextID(), at(t, "2027-05-01")))
	if roll.Step != billing.StepRoll || s.State() != billing.StateActive || !s.CancelPending() {
		t.Errorf("on May 1st: %q %s", roll.Step, s.State())
	}
	if out := must(t)(s.Advance(cat(t), invs, testkit.NextID(), at(t, "2027-05-26"))); out.Changed() {
		t.Errorf("a renewal was issued with a cancel pending: %q", out.Step)
	}
	cancel := must(t)(s.Advance(cat(t), invs, testkit.NextID(), at(t, "2027-06-01")))
	if cancel.Step != billing.StepCancel || s.State() != billing.StateCancelled {
		t.Errorf("on June 1st: %q %s", cancel.Step, s.State())
	}
}

func TestWithdrawCancel(t *testing.T) {
	t.Parallel()

	s, invs := paidApril(t, basicoMensal)
	if out := must(t)(s.WithdrawCancel(dono, at(t, "2027-04-09"))); out.Changed() {
		t.Error("withdrawing no cancel changed something")
	}
	must(t)(s.RequestCancel(invs, dono, at(t, "2027-04-10")))
	out := must(t)(s.WithdrawCancel(dono, at(t, "2027-04-30")))
	if s.CancelPending() {
		t.Error("still pending")
	}
	wantEvents(t, out, "billing.cancel_withdrawn", "billing.subscription_changed")
	if e := event[billing.CancelWithdrawn](t, out); e.By != dono {
		t.Errorf("CancelWithdrawn = %+v", e)
	}
	must(t)(change(t, s, avancadoMensal, invs, "2027-04-30"))

	late, lateInvs := paidApril(t, basicoMensal)
	must(t)(late.RequestCancel(lateInvs, dono, at(t, "2027-04-10")))
	_, err := late.WithdrawCancel(dono, at(t, "2027-05-01"))
	wantErr(t, err, billing.ErrNotCancellable)

	tr := trialing(t, "2026-12-01")
	must(t)(tr.RequestCancel(nil, dono, at(t, "2026-12-02")))
	must(t)(tr.WithdrawCancel(dono, at(t, "2026-12-03")))
	end := must(t)(tr.EndTrial(cat(t), testkit.NextID(), at(t, "2026-12-15")))
	if tr.State() != billing.StateActive || tr.Plan() != basicoMensal || end.Issued == nil {
		t.Errorf("after withdrawing in the trial: %s %v", tr.State(), tr.Plan())
	}
}
