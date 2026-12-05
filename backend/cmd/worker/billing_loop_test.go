package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	appbilling "github.com/bergsantana/encomendo/backend/internal/app/billing"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/billing"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// brt is day and clock time in Brazil's time (UTC−3).
func brt(day string, hour, minute int) time.Time {
	t, err := time.ParseInLocation(time.DateOnly, day, billing.Zone())
	if err != nil {
		panic(err)
	}
	return t.Add(time.Duration(hour)*time.Hour + time.Duration(minute)*time.Minute)
}

func TestNextRemind_NineInBrazil(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		now, want time.Time
		due       bool
	}{
		"before nine":          {brt("2027-03-10", 8, 59), brt("2027-03-10", 9, 0), false},
		"at nine":              {brt("2027-03-10", 9, 0), brt("2027-03-11", 9, 0), true},
		"late at night":        {brt("2027-03-10", 23, 30), brt("2027-03-11", 9, 0), true},
		"past midnight in UTC": {time.Date(2027, 3, 11, 1, 0, 0, 0, time.UTC), brt("2027-03-11", 9, 0), true},
		"the month's last day": {brt("2027-02-28", 10, 0), brt("2027-03-01", 9, 0), true},
	} {
		if got := nextRemind(c.now); !got.Equal(c.want) {
			t.Errorf("%s: nextRemind = %v, want %v", name, got, c.want)
		}
		if got := untilRemind(c.now); got <= 0 || got > 24*time.Hour {
			t.Errorf("%s: untilRemind = %v", name, got)
		}
		if got := remindDue(c.now); got != c.due {
			t.Errorf("%s: remindDue = %v, want %v", name, got, c.due)
		}
	}
}

// billingStores is a fake billingStoreList.
type billingStores struct {
	events, due, remind []shared.TenantID
	fail                error
}

func (s billingStores) WithDueBillingEvents(context.Context, time.Time) ([]shared.TenantID, error) {
	return s.events, s.fail
}

func (s billingStores) WithBillingDue(context.Context, time.Time) ([]shared.TenantID, error) {
	return s.due, s.fail
}

func (s billingStores) WithBillingReminders(context.Context) ([]shared.TenantID, error) {
	return s.remind, s.fail
}

// billingRecorder is a fake of the billing System: it checks each step
// runs in its store's system scope within a deadline, records it, fails
// for the stores in fail and panics for the store in panics.
type billingRecorder struct {
	mu        sync.Mutex
	calls     []call
	deadlines []time.Duration
	fail      map[shared.TenantID]bool
	panics    shared.TenantID
	webhook   []error // EnsureWebhook's answers, in turn
	ran       chan string
}

func newBillingRecorder() *billingRecorder {
	return &billingRecorder{fail: map[shared.TenantID]bool{}, ran: make(chan string, 64)}
}

func (r *billingRecorder) record(ctx context.Context, what string, tenant shared.TenantID) error {
	p, err := authz.RequireSystem(ctx)
	if err != nil {
		return err
	}
	dl, ok := ctx.Deadline()
	r.mu.Lock()
	r.calls = append(r.calls, call{scope: p.TenantID(), tenant: tenant, what: what})
	if ok {
		r.deadlines = append(r.deadlines, time.Until(dl))
	} else {
		r.deadlines = append(r.deadlines, -1)
	}
	r.mu.Unlock()
	select {
	case r.ran <- what:
	default:
	}
	if tenant == r.panics {
		panic("Dados de cobrança 529.982.247-25")
	}
	if r.fail[tenant] {
		return errors.New("asaas said 529.982.247-25 is wrong")
	}
	return nil
}

func (r *billingRecorder) seen(what string) []shared.TenantID {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []shared.TenantID
	for _, c := range r.calls {
		if c.what == what {
			if c.scope != c.tenant {
				panic("a step for another store than its scope's")
			}
			out = append(out, c.tenant)
		}
	}
	return out
}

func (r *billingRecorder) ApplyEvents(ctx context.Context, tenant shared.TenantID) (appbilling.InboxRun, error) {
	return appbilling.InboxRun{Processed: 1, Errors: []appbilling.InboxError{
		{Event: shared.ID(storeC), Type: "PAYMENT_CONFIRMED", Err: fmt.Errorf("read it back: %w", appbilling.ErrProviderUnavailable)},
	}}, r.record(ctx, "inbox", tenant)
}

func (r *billingRecorder) Advance(ctx context.Context, tenant shared.TenantID) (appbilling.AdvanceRun, error) {
	return appbilling.AdvanceRun{Steps: []billing.Step{billing.StepStartTrial}, Settled: 1}, r.record(ctx, "advance", tenant)
}

func (r *billingRecorder) Remind(ctx context.Context, tenant shared.TenantID) (int, error) {
	return 1, r.record(ctx, "remind", tenant)
}

func (r *billingRecorder) EnsureWebhook(ctx context.Context) error {
	if _, ok := ctx.Deadline(); !ok {
		return errors.New("no deadline")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls = append(r.calls, call{what: "webhook"})
	select {
	case r.ran <- "webhook":
	default:
	}
	if len(r.webhook) == 0 {
		return nil
	}
	err := r.webhook[0]
	r.webhook = r.webhook[1:]
	return err
}

func newBillingJobs(stores billingStores, r *billingRecorder, now time.Time, logs io.Writer) *billingJobs {
	return &billingJobs{stores: stores, system: r, clock: fixedClock(now), log: slog.New(slog.NewTextHandler(logs, nil))}
}

// Each round runs every listed store in its own system scope, within the
// round's deadline; a failure or a panic in one stops no other, and is
// logged by its kind or type, never its text.
func TestBillingRounds_EachStoreInItsOwnScopeWithADeadline(t *testing.T) {
	t.Parallel()
	all := []shared.TenantID{storeA, storeB, storeC}
	for _, c := range []struct {
		what     string
		deadline time.Duration
		round    func(*billingJobs, context.Context)
		logged   []string
	}{
		{"inbox", BillingInboxDeadline, (*billingJobs).inboxRound,
			[]string{"billing inbox panicked", "type=PAYMENT_CONFIRMED", `failure="the provider was unavailable"`, "processed=1"}},
		{"advance", BillingAdvanceDeadline, (*billingJobs).advanceRound,
			[]string{"billing advance panicked", "steps=[start_trial]", "settled=1"}},
		{"remind", BillingRemindDeadline, (*billingJobs).remindRound, []string{"billing remind panicked", "notices=1"}},
	} {
		t.Run(c.what, func(t *testing.T) {
			t.Parallel()
			var logs bytes.Buffer
			r := newBillingRecorder()
			r.fail[storeA], r.panics = true, storeB
			c.round(newBillingJobs(billingStores{events: all, due: all, remind: all}, r, noon, &logs), context.Background())
			if got := r.seen(c.what); !slices.Equal(got, all) {
				t.Errorf("ran %v, want a, b and c", got)
			}
			for _, d := range r.deadlines {
				if d <= 0 || d > c.deadline {
					t.Errorf("a step ran with %v left, want within %v", d, c.deadline)
				}
			}
			for _, want := range append(c.logged, `failure="processing failed"`, "tenant="+storeA.String()) {
				if !strings.Contains(logs.String(), want) {
					t.Errorf("the logs lack %q: %s", want, logs.String())
				}
			}
			if strings.Contains(logs.String(), "529.982") {
				t.Errorf("an error's text or a panic's value was logged: %s", logs.String())
			}
		})
	}
}

func TestBillingRounds_AFailingListIsLogged(t *testing.T) {
	t.Parallel()
	var logs bytes.Buffer
	r := newBillingRecorder()
	jobs := newBillingJobs(billingStores{fail: errors.New("platform down")}, r, noon, &logs)
	jobs.inboxRound(context.Background())
	jobs.advanceRound(context.Background())
	jobs.remindRound(context.Background())
	if len(r.calls) != 0 || strings.Count(logs.String(), "list the stores for billing") != 3 {
		t.Errorf("calls %v, logs %s", r.calls, logs.String())
	}
}

// The parent's webhook is registered at start and asked again until it
// succeeds once; a failure is logged by its kind.
func TestEnsureWebhook_UntilItSucceeds(t *testing.T) {
	t.Parallel()
	var logs bytes.Buffer
	r := newBillingRecorder()
	r.webhook = []error{fmt.Errorf("register: %w", appbilling.ErrProviderUnavailable)}
	jobs := newBillingJobs(billingStores{}, r, noon, &logs)
	for range 3 {
		jobs.ensureWebhook(context.Background())
	}
	r.mu.Lock()
	calls := len(r.calls)
	r.mu.Unlock()
	if calls != 2 || !jobs.webhook {
		t.Errorf("EnsureWebhook ran %d times (want 2: a failure, then a success), registered %v", calls, jobs.webhook)
	}
	if !strings.Contains(logs.String(), `failure="the provider was unavailable"`) || !strings.Contains(logs.String(), "billing webhook registered") {
		t.Errorf("logs = %s", logs.String())
	}
}

// The loop registers the webhook and runs the inbox and Advance at once,
// Remind too when 09:00 has passed in Brazil, and stops with its context.
func TestBillingLoop_RunsAtStartAndStops(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		now    time.Time
		remind bool
	}{
		"after nine":  {brt("2027-03-10", 10, 0), true},
		"before nine": {brt("2027-03-10", 6, 0), false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := newBillingRecorder()
			jobs := newBillingJobs(billingStores{events: []shared.TenantID{storeA}, due: []shared.TenantID{storeA}, remind: []shared.TenantID{storeA}},
				r, c.now, io.Discard)
			ctx, cancel := context.WithCancel(context.Background())
			done := make(chan error, 1)
			go func() { done <- jobs.loop(ctx, time.Hour) }()
			want := []string{"webhook", "inbox", "advance"}
			if c.remind {
				want = append(want, "remind")
			}
			for _, w := range want {
				select {
				case got := <-r.ran:
					if got != w {
						t.Errorf("ran %s, want %s", got, w)
					}
				case <-time.After(5 * time.Second):
					t.Fatalf("%s never ran", w)
				}
			}
			cancel()
			select {
			case err := <-done:
				if err != nil {
					t.Errorf("loop: %v", err)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("the loop did not stop with its context")
			}
			if !c.remind && len(r.seen("remind")) != 0 {
				t.Error("Remind ran before nine")
			}
		})
	}
}

// billingRelay records the System's relay steps and the e-mails.
type billingRelay struct {
	mu   sync.Mutex
	got  []string
	fail bool
}

func (b *billingRelay) note(ctx context.Context, what string) error {
	p, err := authz.RequireSystem(ctx)
	if err != nil {
		return err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.got = append(b.got, what+"@"+p.TenantID().String())
	if b.fail {
		return errors.New("smtp down")
	}
	return nil
}

func (b *billingRelay) CreateSubscription(ctx context.Context, tenant shared.TenantID) error {
	return b.note(ctx, "create:"+tenant.String())
}

func (b *billingRelay) Reconcile(ctx context.Context, tenant shared.TenantID) (appbilling.ReconcileRun, error) {
	return appbilling.ReconcileRun{}, b.note(ctx, "reconcile:"+tenant.String())
}

func (b *billingRelay) TrialStarted(ctx context.Context, e billing.TrialStarted) error {
	return b.note(ctx, "trial:"+e.EndsOn.String())
}

func (b *billingRelay) Reminder(ctx context.Context, e appbilling.ReminderDue) error {
	chosen := "none"
	if e.Chosen != nil {
		chosen = string(e.Chosen.Key)
	}
	return b.note(ctx, "reminder:"+string(e.Kind)+":"+e.On.String()+":"+chosen)
}

func (b *billingRelay) InvoiceIssued(ctx context.Context, e billing.InvoiceIssued) error {
	return b.note(ctx, fmt.Sprintf("issued:%s:%d:%s", e.InvoiceID, e.AmountCents, e.Due))
}

func (b *billingRelay) InvoicePaid(ctx context.Context, e billing.InvoicePaid) error {
	return b.note(ctx, "paid:"+e.InvoiceID.String())
}

func (b *billingRelay) PaymentRefunded(ctx context.Context, e appbilling.PaymentRefundDue) error {
	return b.note(ctx, "refund:"+e.Payment.String())
}

func (b *billingRelay) StoreSuspended(ctx context.Context, e billing.StoreSuspended) error {
	return b.note(ctx, "suspended:"+string(e.Reason))
}

func (b *billingRelay) CancelRequested(ctx context.Context, e billing.CancelRequested) error {
	return b.note(ctx, "cancel:"+e.EffectiveOn.String())
}

// Each billing consumer acts on the relay's store, never a payload's, and
// reads its event as app/billing and the domain wrote it.
func TestBillingHandlers_EachForTheScopesStore(t *testing.T) {
	t.Parallel()
	b := &billingRelay{}
	h := billingHandlers(b, b)
	ctx := inSystem(t, storeA)
	at := "@" + storeA.String()
	inv, pay := shared.ID(storeB), shared.ID(storeC)
	d := shared.DateOf(noon, time.UTC)
	chosen := billing.PlanRef{Key: billing.PlanAvancado, Cycle: billing.CycleYearly, Version: 1}
	for _, c := range []struct {
		event string
		body  any
		want  string
	}{
		{"tenancy.tenant_created", map[string]string{"owner": storeC.String(), "slug": "altarpm"}, "create:" + storeA.String()},
		{"billing.subscription_changed", billing.SubscriptionChanged{}, "reconcile:" + storeA.String()},
		{"billing.trial_started", billing.TrialStarted{EndsOn: d}, "trial:" + d.String()},
		{"billing.reminder_due", appbilling.ReminderDue{Kind: appbilling.NoticeTrialEndsTomorrow, On: d, Chosen: &chosen},
			"reminder:trial_ends_tomorrow:" + d.String() + ":avancado"},
		{"billing.reminder_due", appbilling.ReminderDue{Kind: appbilling.NoticePastDue, On: d}, "reminder:past_due:" + d.String() + ":none"},
		{"billing.invoice_issued", billing.InvoiceIssued{InvoiceID: inv, Kind: billing.InvoiceFirst, AmountCents: 5000, Due: d},
			fmt.Sprintf("issued:%s:5000:%s", inv, d)},
		{"billing.invoice_paid", billing.InvoicePaid{InvoiceID: inv}, "paid:" + inv.String()},
		{"billing.payment_refund_due", appbilling.PaymentRefundDue{Payment: pay, Invoice: inv}, "refund:" + pay.String()},
		{"billing.store_suspended", billing.StoreSuspended{Reason: billing.SuspendCancelled}, "suspended:cancelled"},
		{"billing.cancel_requested", billing.CancelRequested{EffectiveOn: d, By: shared.UserID(storeC)}, "cancel:" + d.String()},
	} {
		raw, err := json.Marshal(c.body)
		if err != nil {
			t.Fatal(err)
		}
		b.got = nil
		if err := h[c.event](ctx, raw); err != nil {
			t.Fatalf("%s: %v", c.event, err)
		}
		if len(b.got) != 1 || b.got[0] != c.want+at {
			t.Errorf("%s: ran %v, want %s", c.event, b.got, c.want+at)
		}
		if err := h[c.event](context.Background(), raw); !errors.Is(err, shared.ErrForbidden) && !errors.Is(err, shared.ErrUnauthenticated) {
			t.Errorf("%s with no system scope: %v", c.event, err)
		}
	}
	for _, name := range []string{"billing.trial_started", "billing.invoice_issued", "billing.reminder_due"} {
		if err := h[name](ctx, []byte(`not json`)); err == nil {
			t.Errorf("%s: a bad payload is no error", name)
		}
	}
}

// billing.store_suspended pauses the ads and cancels the campaign (the
// plan's consumer) and e-mails the Dono: both run when one fails, and the
// event fails so the relay retries it.
func TestChain_StoreSuspendedRunsTheEffectsAndTheEmail(t *testing.T) {
	t.Parallel()
	plan := &planRecorder{err: errors.New("meta down")}
	mail := &billingRelay{}
	consumers := planHandlers(plan, plan)
	for name, h := range billingHandlers(mail, mail) {
		consumers[name] = chain(consumers[name], h)
	}
	raw, _ := json.Marshal(billing.StoreSuspended{Reason: billing.SuspendUnpaid})
	err := consumers["billing.store_suspended"](inSystem(t, storeA), raw)
	if err == nil {
		t.Error("a failed pause is no error")
	}
	if len(plan.calls) != 2 || len(mail.got) != 1 || mail.got[0] != "suspended:unpaid@"+storeA.String() {
		t.Errorf("effects %v, e-mails %v; want both", plan.calls, mail.got)
	}
	if consumers["tenancy.tenant_created"] == nil || consumers["billing.features_removed"] == nil {
		t.Error("a consumer went missing in the merge")
	}
}
