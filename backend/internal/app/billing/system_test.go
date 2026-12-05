package billing_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	appbilling "github.com/bergsantana/encomendo/backend/internal/app/billing"
	"github.com/bergsantana/encomendo/backend/internal/domain/billing"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

func (w *world) advance() appbilling.AdvanceRun {
	w.t.Helper()
	return must[appbilling.AdvanceRun](w.t)(w.sys.Advance(w.sysCtx(), w.tenant))
}

// advanceTwice runs Advance and then again at the same time: the replay
// takes no step, issues nothing and publishes nothing (the worker and the
// relay deliver at least once).
func (w *world) advanceTwice(want ...billing.Step) {
	w.t.Helper()
	run := w.advance()
	if !slices.Equal(run.Steps, want) {
		w.t.Fatalf("on %s steps = %v, want %v", billing.Today(w.clock.Now()), run.Steps, want)
	}
	invoices, events, sub := len(w.store.InvoicesOf(w.tenant)), len(w.names()), w.sub()
	if again := w.advance(); len(again.Steps) != 0 {
		w.t.Errorf("a replay took %v", again.Steps)
	}
	if len(w.store.InvoicesOf(w.tenant)) != invoices || len(w.names()) != events || w.sub().Version != sub.Version {
		w.t.Errorf("a replay changed something: events %v", w.names()[events:])
	}
}

func TestCreateSubscription_OncePerStore(t *testing.T) {
	t.Parallel()
	w := newWorldWith(t, false) // made whether or not billing is on (C26)
	if err := w.sys.CreateSubscription(w.sysCtx(), w.tenant); err != nil {
		t.Fatal(err)
	}
	first := w.sub()
	if first.State != billing.StateTrialing || !first.TrialEndsOn.IsZero() || first.Plan != profissionalMensal || !w.next().IsZero() {
		t.Errorf("subscription = %+v", first)
	}
	if err := w.sys.CreateSubscription(w.sysCtx(), w.tenant); err != nil || w.sub().ID != first.ID {
		t.Errorf("again: %v, %+v", err, w.sub())
	}
	if err := w.sys.CreateSubscription(w.as(w.owner), w.tenant); !errors.Is(err, shared.ErrForbidden) {
		t.Errorf("as the owner: %v", err)
	}
	if err := w.sys.CreateSubscription(w.sysCtx(), shared.TenantID(w.ids.NewID())); !errors.Is(err, shared.ErrForbidden) {
		t.Errorf("for another store: %v", err)
	}
}

// With billing off the worker builds a System with no Asaas at all, for
// CreateSubscription alone (C26): every other step does nothing, and
// ApplyPayment, which needs Asaas, refuses.
func TestNewSystem_OffNeedsNoAsaas(t *testing.T) {
	t.Parallel()
	w := newWorldWith(t, false)
	sys, err := appbilling.NewSystem(appbilling.Deps{Repo: w.store, Tx: w.tx, Clock: w.clock, IDs: w.ids, Events: w.events})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := appbilling.NewSystem(appbilling.Deps{Repo: w.store, Tx: w.tx, Clock: w.clock, IDs: w.ids, Events: w.events, Enabled: true}); err == nil {
		t.Error("on with no Provider: built")
	}
	if err := sys.CreateSubscription(w.sysCtx(), w.tenant); err != nil {
		t.Fatal(err)
	}
	if run, err := sys.Advance(w.sysCtx(), w.tenant); err != nil || len(run.Steps) != 0 {
		t.Errorf("Advance off = %+v, %v", run, err)
	}
	if _, err := sys.ApplyPayment(w.sysCtx(), w.tenant, "pay_1"); !errors.Is(err, appbilling.ErrBillingOff) {
		t.Errorf("ApplyPayment off: %v", err)
	}
	if err := sys.EnsureWebhook(context.Background()); err != nil {
		t.Errorf("EnsureWebhook off: %v", err)
	}
}

// The trial's whole life, one worker round at a time: it starts once
// billing is live, ends on Básico mensal when nothing was chosen (Q1),
// goes past due the day after, and is suspended when the grace ends. Each
// step happens once on a replay.
func TestAdvance_TheTrialToSuspension(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.store.AddStore(w.tenant, at(t, "2027-03-05"))
	if err := w.sys.CreateSubscription(w.sysCtx(), w.tenant); err != nil {
		t.Fatal(err)
	}
	w.advanceTwice(billing.StepStartTrial)
	if s := w.sub(); s.TrialEndsOn != day(t, "2027-03-19") || !w.next().Equal(billing.StartOf(day(t, "2027-03-19"))) {
		t.Fatalf("after the start: %+v, next %v", s, w.next())
	}

	w.clock.Set(at(t, "2027-03-19"))
	w.advanceTwice(billing.StepEndTrial)
	first := w.invoicesOf(billing.InvoiceFirst)
	if s := w.sub(); s.Plan != basicoMensal || s.State != billing.StateActive || len(first) != 1 || first[0].Amount.Cents() != 5000 {
		t.Fatalf("after the trial: %+v, invoices %+v", s, first)
	}
	w.wantEvents("billing.features_removed", "billing.invoice_issued")

	w.clock.Set(at(t, "2027-03-20"))
	w.advanceTwice(billing.StepPastDue)
	if s := w.sub(); s.GraceEndsOn != day(t, "2027-03-27") {
		t.Fatalf("grace = %v", s.GraceEndsOn)
	}
	w.clock.Set(at(t, "2027-03-27"))
	w.advanceTwice(billing.StepSuspend)
	if s := w.sub(); s.State != billing.StateSuspended || !w.next().IsZero() {
		t.Errorf("after the grace: %+v, next %v", s, w.next())
	}
	w.wantEvents("billing.store_suspended")
}

// A worker that was down catches up every step due in one run.
func TestAdvance_CatchesUp(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	if err := w.sys.CreateSubscription(w.sysCtx(), w.tenant); err != nil {
		t.Fatal(err)
	}
	// Made on 2027-01-02, live since 2027-02-01: the trial ran 02-01 to
	// 02-15, the first invoice went unpaid, and the grace ended on 02-23.
	w.advanceTwice(billing.StepStartTrial, billing.StepEndTrial, billing.StepPastDue, billing.StepSuspend)
}

// Remind sends each dated e-mail once (billing_notices).
func TestRemind_Once(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.store.AddStore(w.tenant, at(t, "2027-03-05"))
	if err := w.sys.CreateSubscription(w.sysCtx(), w.tenant); err != nil {
		t.Fatal(err)
	}
	w.advance()
	for _, tt := range []struct {
		day  string
		want int
	}{{"2027-03-15", 0}, {"2027-03-16", 1}, {"2027-03-16", 0}, {"2027-03-18", 1}} {
		w.clock.Set(at(t, tt.day))
		if n := must[int](t)(w.sys.Remind(w.sysCtx(), w.tenant)); n != tt.want {
			t.Errorf("on %s Remind sent %d, want %d", tt.day, n, tt.want)
		}
	}
	var kinds []appbilling.NoticeKind
	for _, r := range w.events.Records() {
		if e, ok := r.Event.(appbilling.ReminderDue); ok {
			kinds = append(kinds, e.Kind)
			if e.Chosen != nil || e.On != day(t, "2027-03-19") {
				t.Errorf("reminder = %+v, want no plan chosen, about the trial's end", e)
			}
		}
	}
	if want := []appbilling.NoticeKind{appbilling.NoticeTrialEndsIn3Days, appbilling.NoticeTrialEndsTomorrow}; !slices.Equal(kinds, want) {
		t.Errorf("reminders = %v, want %v", kinds, want)
	}
}

func TestRemind_PastDueAndTheWarning(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.subscription(billing.SubscriptionRecord{
		State: billing.StatePastDue, Plan: basicoMensal, TrialEndsOn: day(t, "2027-03-05"), PeriodStart: day(t, "2027-03-05"),
		PeriodEnd: day(t, "2027-04-05"), GraceEndsOn: day(t, "2027-03-13"),
	})
	if n := must[int](t)(w.sys.Remind(w.sysCtx(), w.tenant)); n != 1 {
		t.Errorf("on 03-10 sent %d, want the past due e-mail", n)
	}
	w.clock.Set(at(t, "2027-03-11"))
	if n := must[int](t)(w.sys.Remind(w.sysCtx(), w.tenant)); n != 1 {
		t.Errorf("on 03-11 sent %d, want the suspension warning only", n)
	}
	w.clock.Set(at(t, "2027-03-12"))
	if n := must[int](t)(w.sys.Remind(w.sysCtx(), w.tenant)); n != 0 {
		t.Errorf("on 03-12 sent %d, want none", n)
	}
}

func TestEnsureWebhook(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	for range 2 {
		if err := w.sys.EnsureWebhook(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if hooks := w.asaas.Webhooks(); len(hooks) != 1 || hooks[0].URL != "https://api.encomendo.test/api/v1/webhooks/asaas-billing" {
		t.Errorf("webhooks = %+v", hooks)
	}
}

func TestSystem_RefusesStaffAndOtherStores(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	other := shared.TenantID(w.ids.NewID())
	for name, call := range map[string]func(context.Context, shared.TenantID) error{
		"Advance":     func(ctx context.Context, s shared.TenantID) error { _, err := w.sys.Advance(ctx, s); return err },
		"Reconcile":   func(ctx context.Context, s shared.TenantID) error { _, err := w.sys.Reconcile(ctx, s); return err },
		"ApplyEvents": func(ctx context.Context, s shared.TenantID) error { _, err := w.sys.ApplyEvents(ctx, s); return err },
		"Remind":      func(ctx context.Context, s shared.TenantID) error { _, err := w.sys.Remind(ctx, s); return err },
		"ApplyPayment": func(ctx context.Context, s shared.TenantID) error {
			_, err := w.sys.ApplyPayment(ctx, s, "pay_x")
			return err
		},
	} {
		if err := call(w.as(w.owner), w.tenant); !errors.Is(err, shared.ErrForbidden) {
			t.Errorf("%s as the owner: %v", name, err)
		}
		if err := call(w.sysCtx(), other); !errors.Is(err, shared.ErrForbidden) {
			t.Errorf("%s for another store: %v", name, err)
		}
	}
}
