package billing_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/domain/billing"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/testkit"
)

func TestNew_TrialingWithTheTrialNotStarted(t *testing.T) {
	t.Parallel()

	s, err := billing.New(tenantID, testkit.NextID(), cat(t))
	if err != nil {
		t.Fatal(err)
	}
	if s.State() != billing.StateTrialing || s.Plan() != profissionalMensal || !s.TrialEndsOn().IsZero() || s.Version() != 1 {
		t.Errorf("new = %s %v trial %s v%d", s.State(), s.Plan(), s.TrialEndsOn(), s.Version())
	}
	if !s.NextActionAt(nil).IsZero() {
		t.Error("a trial not started has a next action")
	}
	if out, err := s.Advance(cat(t), nil, testkit.NextID(), at(t, "2027-06-01")); err != nil || out.Changed() {
		t.Errorf("Advance on a trial not started = %+v, %v", out, err)
	}
	for name, build := range map[string]func() (*billing.Subscription, error){
		"zero tenant": func() (*billing.Subscription, error) { return billing.New(shared.TenantID{}, testkit.NextID(), cat(t)) },
		"zero id":     func() (*billing.Subscription, error) { return billing.New(tenantID, shared.ID{}, cat(t)) },
		"no catalogue": func() (*billing.Subscription, error) {
			return billing.New(tenantID, testkit.NextID(), nil)
		},
	} {
		if _, err := build(); !errors.Is(err, shared.ErrInvalid) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

func TestStartTrial(t *testing.T) {
	t.Parallel()

	t.Run("the later of creation and billing's start, 14 days", func(t *testing.T) {
		t.Parallel()

		s := newSub(t)
		out := must(t)(s.StartTrial(at(t, "2026-11-01"), day(t, "2026-12-01"), at(t, "2026-12-01")))
		if s.TrialEndsOn().String() != "2026-12-15" || out.Step != billing.StepStartTrial {
			t.Errorf("trial ends %s, step %q", s.TrialEndsOn(), out.Step)
		}
		if e := event[billing.TrialStarted](t, out); e.EndsOn.String() != "2026-12-15" {
			t.Errorf("TrialStarted = %+v", e)
		}
		if !s.NextActionAt(nil).Equal(billing.StartOf(day(t, "2026-12-15"))) {
			t.Errorf("NextActionAt = %v", s.NextActionAt(nil))
		}
		s2 := newSub(t)
		must(t)(s2.StartTrial(at(t, "2026-12-20"), day(t, "2026-12-01"), at(t, "2026-12-20")))
		if s2.TrialEndsOn().String() != "2027-01-03" {
			t.Errorf("a store made after billing's start ends its trial %s", s2.TrialEndsOn())
		}
	})
	t.Run("one trial per store (Q4)", func(t *testing.T) {
		t.Parallel()

		s := trialing(t, "2026-12-01")
		_, err := s.StartTrial(at(t, "2026-12-01"), day(t, "2026-12-01"), at(t, "2026-12-05"))
		wantErr(t, err, billing.ErrInvalidMove)
	})
	t.Run("refusals", func(t *testing.T) {
		t.Parallel()

		s := newSub(t)
		_, err := s.StartTrial(at(t, "2026-12-01"), shared.CivilDate{}, at(t, "2026-12-01"))
		wantErr(t, err, shared.ErrInvalid)
		_, err = s.StartTrial(at(t, "2026-12-01"), day(t, "2026-12-10"), at(t, "2026-12-09"))
		wantErr(t, err, billing.ErrNotDue)
	})
}

func TestEndTrial(t *testing.T) {
	t.Parallel()

	t.Run("nothing chosen: Básico mensal and the features go (Q1)", func(t *testing.T) {
		t.Parallel()

		s := trialing(t, "2026-12-01")
		id := testkit.NextID()
		out := must(t)(s.EndTrial(cat(t), id, at(t, "2026-12-15")))
		if s.State() != billing.StateActive || s.Plan() != basicoMensal ||
			s.PeriodStart().String() != "2026-12-15" || s.PeriodEnd().String() != "2027-01-15" {
			t.Errorf("after the trial: %s %v [%s, %s)", s.State(), s.Plan(), s.PeriodStart(), s.PeriodEnd())
		}
		wantEvents(t, out, "billing.plan_changed", "billing.features_removed", "billing.invoice_issued")
		if got := event[billing.FeaturesRemoved](t, out).Features; !reflect.DeepEqual(got, billing.AllFeatures()) {
			t.Errorf("FeaturesRemoved = %v", got)
		}
		inv := out.Issued
		if inv.ID() != id || inv.Kind() != billing.InvoiceFirst || inv.Plan() != basicoMensal || inv.Amount().Cents() != 5_000 ||
			inv.Due().String() != "2026-12-15" || inv.PeriodStart().String() != "2026-12-15" || inv.PeriodEnd().String() != "2027-01-15" ||
			!inv.Open() || inv.Subscription() != s.ID() || inv.TenantID() != tenantID || inv.Version() != 1 ||
			!inv.IssuedAt().Equal(at(t, "2026-12-15")) {
			t.Errorf("first invoice = %+v", inv)
		}
		if e := event[billing.InvoiceIssued](t, out); e.InvoiceID != id || e.AmountCents != 5_000 || e.Kind != billing.InvoiceFirst {
			t.Errorf("InvoiceIssued = %+v", e)
		}
	})
	t.Run("a choice applies, at its cycle", func(t *testing.T) {
		t.Parallel()

		s := trialing(t, "2026-12-01")
		must(t)(s.ChangePlan(cat(t), billing.ChangeInput{To: avancadoAnual, InvoiceID: testkit.NextID(), By: dono, Now: at(t, "2026-12-03")}))
		out := must(t)(s.EndTrial(cat(t), testkit.NextID(), at(t, "2026-12-15")))
		if s.Plan() != avancadoAnual || s.PeriodEnd().String() != "2027-12-15" || out.Issued.Amount().Cents() != 180_000 {
			t.Errorf("after the trial: %v until %s, invoice %v", s.Plan(), s.PeriodEnd(), out.Issued.Amount())
		}
		if _, pending := s.PendingChange(); pending {
			t.Error("the choice is still pending")
		}
		wantEvents(t, out, "billing.plan_changed", "billing.invoice_issued")
	})
	t.Run("choosing the trial's own plan changes no plan", func(t *testing.T) {
		t.Parallel()

		s := trialing(t, "2026-12-01")
		must(t)(s.ChangePlan(cat(t), billing.ChangeInput{To: profissionalMensal, InvoiceID: testkit.NextID(), By: dono, Now: at(t, "2026-12-03")}))
		out := must(t)(s.EndTrial(cat(t), testkit.NextID(), at(t, "2026-12-15")))
		wantEvents(t, out, "billing.invoice_issued")
	})
	t.Run("a cancel pending: cancelled, no invoice", func(t *testing.T) {
		t.Parallel()

		s := trialing(t, "2026-12-01")
		must(t)(s.RequestCancel(nil, dono, at(t, "2026-12-05")))
		out := must(t)(s.EndTrial(cat(t), testkit.NextID(), at(t, "2026-12-15")))
		if s.State() != billing.StateCancelled || out.Issued != nil || out.Step != billing.StepCancel {
			t.Errorf("state %s, issued %v", s.State(), out.Issued)
		}
		if e := event[billing.StoreSuspended](t, out); e.Reason != billing.SuspendCancelled {
			t.Errorf("StoreSuspended = %+v", e)
		}
	})
	t.Run("refusals", func(t *testing.T) {
		t.Parallel()

		s := trialing(t, "2026-12-01")
		_, err := s.EndTrial(cat(t), testkit.NextID(), at(t, "2026-12-14"))
		wantErr(t, err, billing.ErrNotDue)
		_, err = newSub(t).EndTrial(cat(t), testkit.NextID(), at(t, "2026-12-15"))
		wantErr(t, err, billing.ErrInvalidMove)
		_, err = s.EndTrial(cat(t), shared.ID{}, at(t, "2026-12-15"))
		wantErr(t, err, shared.ErrInvalid)
	})
}

// TestTimings walks one subscription through ADR 0049 section 2 with a
// fixed clock: the trial, the first invoice, the renewal 7 days before the
// period ends, the roll, past due the day after the due date, the grace
// and the suspension on D + 8.
func TestTimings(t *testing.T) {
	t.Parallel()

	c := cat(t)
	s := trialing(t, "2026-12-01")
	first := must(t)(s.Advance(c, nil, testkit.NextID(), at(t, "2026-12-15"))).Issued
	invs := []*billing.Invoice{first}
	if got := s.NextActionAt(invs); !got.Equal(billing.StartOf(day(t, "2026-12-16"))) {
		t.Errorf("with the first invoice open, next action %v, want the day after it is due", got)
	}
	out := must(t)(s.ApplyPaid(c, first, invs, at(t, "2026-12-15")))
	wantEvents(t, out, "billing.invoice_paid", "billing.subscription_changed")
	if first.State() != billing.InvoiceStatePaid || !first.PaidAt().Equal(at(t, "2026-12-15")) {
		t.Errorf("first invoice %s at %v", first.State(), first.PaidAt())
	}
	if got := s.NextActionAt(invs); !got.Equal(billing.StartOf(day(t, "2027-01-08"))) {
		t.Errorf("next action %v, want the renewal on 2027-01-08", got)
	}
	if out, _ := s.Advance(c, invs, testkit.NextID(), at(t, "2027-01-07")); out.Changed() {
		t.Errorf("something ran a day before the renewal: %q", out.Step)
	}
	_, err := s.IssueRenewal(c, invs, testkit.NextID(), at(t, "2027-01-07"))
	wantErr(t, err, billing.ErrNotDue)
	renewal := must(t)(s.Advance(c, invs, testkit.NextID(), at(t, "2027-01-08"))).Issued
	if renewal.Kind() != billing.InvoiceRenewal || renewal.Due().String() != "2027-01-15" ||
		renewal.PeriodStart().String() != "2027-01-15" || renewal.PeriodEnd().String() != "2027-02-15" {
		t.Errorf("renewal = %s due %s [%s, %s)", renewal.Kind(), renewal.Due(), renewal.PeriodStart(), renewal.PeriodEnd())
	}
	invs = append(invs, renewal)
	if out := must(t)(s.IssueRenewal(c, invs, testkit.NextID(), at(t, "2027-01-09"))); out.Changed() {
		t.Error("a second renewal was issued")
	}
	if got := s.NextActionAt(invs); !got.Equal(billing.StartOf(day(t, "2027-01-15"))) {
		t.Errorf("next action %v, want the roll", got)
	}
	roll := must(t)(s.Advance(c, invs, testkit.NextID(), at(t, "2027-01-15")))
	if roll.Step != billing.StepRoll || s.PeriodStart().String() != "2027-01-15" || s.PeriodEnd().String() != "2027-02-15" || s.State() != billing.StateActive {
		t.Errorf("roll: %q [%s, %s) %s", roll.Step, s.PeriodStart(), s.PeriodEnd(), s.State())
	}
	wantEvents(t, roll)
	if out, _ := s.Advance(c, invs, testkit.NextID(), at(t, "2027-01-15")); out.Changed() {
		t.Errorf("the due day itself ran %q; past due is the day after", out.Step)
	}
	pastDue := must(t)(s.Advance(c, invs, testkit.NextID(), at(t, "2027-01-16")))
	if pastDue.Step != billing.StepPastDue || s.State() != billing.StatePastDue || s.GraceEndsOn().String() != "2027-01-23" {
		t.Errorf("past due: %q %s grace %s", pastDue.Step, s.State(), s.GraceEndsOn())
	}
	if got := s.NextActionAt(invs); !got.Equal(billing.StartOf(day(t, "2027-01-23"))) {
		t.Errorf("next action %v, want the grace's end", got)
	}
	_, err = s.Suspend(at(t, "2027-01-22"))
	wantErr(t, err, billing.ErrNotDue)
	suspend := must(t)(s.Advance(c, invs, testkit.NextID(), at(t, "2027-01-23")))
	if s.State() != billing.StateSuspended || !s.SuspendedAt().Equal(at(t, "2027-01-23")) {
		t.Errorf("suspended: %s at %v", s.State(), s.SuspendedAt())
	}
	wantEvents(t, suspend, "billing.store_suspended", "billing.subscription_changed")
	if event[billing.StoreSuspended](t, suspend).Reason != billing.SuspendUnpaid {
		t.Error("the suspension's reason is not unpaid")
	}
	if !s.NextActionAt(invs).IsZero() || len(s.Features(c)) != 0 || s.Includes(c, billing.FeatureAds) {
		t.Error("a suspended subscription has a next action or features")
	}
	if out, _ := s.Advance(c, invs, testkit.NextID(), at(t, "2027-06-01")); out.Changed() {
		t.Error("a suspended subscription's periods went on")
	}
}

// TestAdvance_CatchesUpOneStepAtATime runs Advance from a trial's end 40
// days late, as a worker that was down would.
func TestAdvance_CatchesUpOneStepAtATime(t *testing.T) {
	t.Parallel()

	c := cat(t)
	s := trialing(t, "2026-12-01")
	now := at(t, "2027-01-24")
	var invs []*billing.Invoice
	var steps []billing.Step
	for range 10 {
		out := must(t)(s.Advance(c, invs, testkit.NextID(), now))
		if !out.Changed() {
			break
		}
		steps = append(steps, out.Step)
		if out.Issued != nil {
			invs = append(invs, out.Issued)
		}
	}
	want := []billing.Step{billing.StepEndTrial, billing.StepPastDue, billing.StepSuspend}
	if !reflect.DeepEqual(steps, want) {
		t.Errorf("steps = %v, want %v", steps, want)
	}
}

func TestAdvance_RenewalBeforeTheRoll(t *testing.T) {
	t.Parallel()

	c := cat(t)
	s := active(t, basicoMensal, "2027-03-01", "2027-04-01")
	invs := []*billing.Invoice{invoice(t, s, billing.InvoiceRenewal, basicoMensal, "2027-03-01", "2027-04-01", "2027-03-01")}
	var steps []billing.Step
	for range 10 {
		out := must(t)(s.Advance(c, invs, testkit.NextID(), at(t, "2027-04-03")))
		if !out.Changed() {
			break
		}
		steps = append(steps, out.Step)
		if out.Issued != nil {
			invs = append(invs, out.Issued)
		}
	}
	want := []billing.Step{billing.StepRenewal, billing.StepPastDue, billing.StepRoll}
	if !reflect.DeepEqual(steps, want) {
		t.Errorf("steps = %v, want %v", steps, want)
	}
	if s.PeriodStart().String() != "2027-04-01" || s.GraceEndsOn().String() != "2027-04-09" {
		t.Errorf("period from %s, grace %s", s.PeriodStart(), s.GraceEndsOn())
	}
}

func TestRollPeriod_AppliesThePendingChange(t *testing.T) {
	t.Parallel()

	c := cat(t)
	s := active(t, profissionalMensal, "2027-03-01", "2027-04-01")
	invs := []*billing.Invoice{invoice(t, s, billing.InvoiceRenewal, profissionalMensal, "2027-03-01", "2027-04-01", "2027-03-01")}
	pv := must(t)(s.ChangePlan(c, billing.ChangeInput{To: basicoAnual, Invoices: invs, InvoiceID: testkit.NextID(), By: dono, Now: at(t, "2027-03-10")}))
	if pv.Issued != nil {
		t.Error("a downgrade issued an invoice")
	}
	renewal := must(t)(s.IssueRenewal(c, invs, testkit.NextID(), at(t, "2027-03-25"))).Issued
	if renewal.Plan() != basicoAnual || renewal.Amount().Cents() != 50_000 || renewal.PeriodEnd().String() != "2028-04-01" {
		t.Errorf("renewal %v %v until %s, want Básico anual", renewal.Plan(), renewal.Amount(), renewal.PeriodEnd())
	}
	invs = append(invs, renewal)
	out := must(t)(s.RollPeriod(c, invs, at(t, "2027-04-01")))
	if s.Plan() != basicoAnual || s.PeriodEnd().String() != "2028-04-01" {
		t.Errorf("rolled to %v until %s", s.Plan(), s.PeriodEnd())
	}
	if _, pending := s.PendingChange(); pending {
		t.Error("the change is still pending")
	}
	wantEvents(t, out, "billing.plan_changed", "billing.features_removed", "billing.subscription_changed")
	_, err := s.RollPeriod(c, invs, at(t, "2027-04-02"))
	wantErr(t, err, billing.ErrNotDue)
	_, err = trialing(t, "2026-12-01").RollPeriod(c, nil, at(t, "2027-04-02"))
	wantErr(t, err, billing.ErrInvalidMove)
}

func TestRollPeriod_TakesTheNewestPriceWithNoRenewal(t *testing.T) {
	t.Parallel()

	rows := testkit.BillingPlanSeed(t)
	v2 := rows[0]
	v2.Ref.Version, v2.Price = 2, testkit.BRL(t, 5_500)
	c, err := billing.NewCatalogue(append(rows, v2))
	if err != nil {
		t.Fatal(err)
	}
	s := active(t, basicoMensal, "2027-03-01", "2027-04-01")
	out := must(t)(s.RollPeriod(c, nil, at(t, "2027-04-01")))
	if s.Plan().Version != 2 {
		t.Errorf("rolled onto version %d, want 2", s.Plan().Version)
	}
	wantEvents(t, out, "billing.plan_changed", "billing.subscription_changed")
}

func TestStateGuards(t *testing.T) {
	t.Parallel()

	c := cat(t)
	tr := trialing(t, "2026-12-01")
	if _, err := tr.IssueRenewal(c, nil, testkit.NextID(), at(t, "2027-01-01")); !errors.Is(err, billing.ErrInvalidMove) {
		t.Errorf("IssueRenewal in trial: %v", err)
	}
	if _, err := tr.MarkPastDue(nil, at(t, "2027-01-01")); !errors.Is(err, billing.ErrInvalidMove) {
		t.Errorf("MarkPastDue in trial: %v", err)
	}
	if _, err := tr.Suspend(at(t, "2027-01-01")); !errors.Is(err, billing.ErrInvalidMove) {
		t.Errorf("Suspend in trial: %v", err)
	}
	s := active(t, basicoMensal, "2027-03-01", "2027-04-01")
	paid := invoice(t, s, billing.InvoiceRenewal, basicoMensal, "2027-03-01", "2027-04-01", "2027-03-01")
	if _, err := s.MarkPastDue([]*billing.Invoice{paid}, at(t, "2027-03-20")); !errors.Is(err, billing.ErrNotDue) {
		t.Errorf("MarkPastDue with nothing overdue: %v", err)
	}
	if _, err := s.EndTrial(c, testkit.NextID(), at(t, "2027-03-20")); !errors.Is(err, billing.ErrInvalidMove) {
		t.Errorf("EndTrial when active: %v", err)
	}
}

func TestNextActionAt(t *testing.T) {
	t.Parallel()

	s := active(t, basicoMensal, "2027-03-01", "2027-04-01")
	paid := invoice(t, s, billing.InvoiceRenewal, basicoMensal, "2027-03-01", "2027-04-01", "2027-03-01")
	next := invoice(t, s, billing.InvoiceRenewal, basicoMensal, "2027-04-01", "2027-05-01", "")
	cases := []struct {
		name string
		invs []*billing.Invoice
		want string
	}{
		{"the renewal missing", []*billing.Invoice{paid}, "2027-03-25"},
		{"the renewal issued", []*billing.Invoice{paid, next}, "2027-04-01"},
		{"another store's invoices are ignored", []*billing.Invoice{paid, invoice(t, active(t, basicoMensal, "2027-03-01", "2027-04-01"), billing.InvoiceRenewal, basicoMensal, "2027-04-01", "2027-05-01", "")}, "2027-03-25"},
	}
	for _, c := range cases {
		if got := s.NextActionAt(c.invs); !got.Equal(billing.StartOf(day(t, c.want))) {
			t.Errorf("%s: %v, want %s", c.name, got, c.want)
		}
	}
	must(t)(s.RequestCancel([]*billing.Invoice{paid}, dono, at(t, "2027-03-10")))
	if got := s.NextActionAt([]*billing.Invoice{paid}); !got.Equal(billing.StartOf(day(t, "2027-04-01"))) {
		t.Errorf("with a cancel pending: %v", got)
	}
}
