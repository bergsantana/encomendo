//go:build integration

package postgres_test

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/postgres"
	"github.com/bergsantana/encomendo/backend/internal/adapter/system"
	appbilling "github.com/bergsantana/encomendo/backend/internal/app/billing"
	"github.com/bergsantana/encomendo/backend/internal/app/billing/fake"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/billing"
	"github.com/bergsantana/encomendo/backend/internal/domain/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/test/contract/billingports"
)

// billingStore seeds a store with a staff member and no subscription (the
// worker makes it, C26), and reads back when it was made.
func billingStore(t *testing.T, w *orderWorld) billingports.Store {
	t.Helper()
	tenant, user := w.store(t)
	var created time.Time
	if err := w.seed.DB().QueryRowContext(t.Context(), `SELECT created_at FROM tenants WHERE id = $1`, tenant.String()).Scan(&created); err != nil {
		t.Fatal(err)
	}
	return billingports.Store{Tenant: tenant, User: user, CreatedAt: created.UTC()}
}

// The billing repository's contract, the same suite the fake passes, as
// encomendo_app against 0045's RLS, grants and triggers.
func TestBillingRepository_Contract(t *testing.T) {
	w := newOrderWorld(t)
	billingports.RunContract(t, func(*testing.T) billingports.Harness {
		return billingports.Harness{
			Repo: postgres.NewBillingRepo(), Inbox: postgres.NewBillingInbox(), Tx: w.tx, NewID: orderedID,
			NewStore: func(t *testing.T) billingports.Store { return billingStore(t, w) },
			Deliver: func(t *testing.T, s billingports.Store, asaasID, body string) bool {
				// asaas_billing_event (0046) writes the row; here it is
				// written as that function would.
				res, err := w.seed.DB().ExecContext(t.Context(), `INSERT INTO billing_events (tenant_id, id, asaas_event_id, event_type, body)
					VALUES ($1, $2, $3, 'PAYMENT_RECEIVED', $4::jsonb) ON CONFLICT (tenant_id, asaas_event_id) DO NOTHING`,
					s.Tenant.String(), orderedID().String(), asaasID, body)
				if err != nil {
					t.Fatalf("deliver an event: %v", err)
				}
				n, _ := res.RowsAffected()
				return n == 1
			},
			NextAction: func(t *testing.T, s billingports.Store) time.Time {
				var next sql.NullTime
				if err := w.seed.DB().QueryRowContext(t.Context(), `SELECT next_action_at FROM subscriptions WHERE tenant_id = $1`,
					s.Tenant.String()).Scan(&next); err != nil {
					t.Fatal(err)
				}
				if !next.Valid {
					return time.Time{}
				}
				return next.Time.UTC()
			},
		}
	})
}

// billingWorld is the billing use cases over Postgres, with Asaas faked and
// the system clock: subscriptions_staff_guard dates staff moves by the
// database's today, so the clock must be the real one.
type billingWorld struct {
	*orderWorld
	svc   *appbilling.Service
	sys   *appbilling.System
	asaas *fake.Provider
	store billingports.Store
	owner shared.Principal
}

func newBillingWorld(t *testing.T) *billingWorld {
	t.Helper()
	return newBillingWorldLive(t, billing.Today(time.Now()).AddDays(-60))
}

// newBillingWorldLive is newBillingWorld with billing live since liveSince.
func newBillingWorldLive(t *testing.T, liveSince shared.CivilDate) *billingWorld {
	t.Helper()
	w := &billingWorld{orderWorld: newOrderWorld(t), asaas: fake.NewProvider().WithPrefix(orderedID().String() + "_")}
	rates, err := charge.NewRates([]charge.RateBand{{UpTo: 1, BasisPoints: 299}, {UpTo: 6, BasisPoints: 349}, {UpTo: 12, BasisPoints: 399}}, 49)
	if err != nil {
		t.Fatal(err)
	}
	d := appbilling.Deps{
		Repo: postgres.NewBillingRepo(), Provider: w.asaas, Idempotency: postgres.NewIdempotency(), Tx: w.tx,
		Clock: system.NewClock(), IDs: system.NewIDs(), Events: postgres.NewOutbox(), FallbackRates: rates, Enabled: true,
		Inbox: postgres.NewBillingInbox(), Parse: func([]byte) (appbilling.WebhookEvent, error) { return appbilling.WebhookEvent{}, nil },
		LiveSince: liveSince,
	}
	if w.svc, err = appbilling.NewService(d); err != nil {
		t.Fatal(err)
	}
	if w.sys, err = appbilling.NewSystem(d); err != nil {
		t.Fatal(err)
	}
	w.store = billingStore(t, w.orderWorld)
	if w.owner, err = shared.NewBackofficePrincipal(w.store.User, w.store.Tenant, shared.RoleOwner); err != nil {
		t.Fatal(err)
	}
	return w
}

func (w *billingWorld) ownerCtx() context.Context {
	return authz.WithPrincipal(context.Background(), w.owner)
}

func (w *billingWorld) systemCtx(t *testing.T) context.Context {
	t.Helper()
	p, err := shared.NewSystemPrincipal(w.store.Tenant)
	if err != nil {
		t.Fatal(err)
	}
	return authz.WithPrincipal(context.Background(), p)
}

// activePaid stores, as the system, an active Básico mensal subscription
// whose current period started 9 days ago and is paid, with a customer at
// the fake Asaas.
func (w *billingWorld) activePaid(t *testing.T) shared.CivilDate {
	t.Helper()
	start := billing.Today(time.Now()).AddDays(-9)
	plan := billing.PlanRef{Key: billing.PlanBasico, Cycle: billing.CycleMonthly, Version: 1}
	customer, err := w.asaas.CreateCustomer(context.Background(), appbilling.CustomerInput{Name: "Alta RPM"})
	if err != nil {
		t.Fatal(err)
	}
	sub, err := billing.RestoreSubscription(billing.SubscriptionRecord{
		Tenant: w.store.Tenant, ID: orderedID(), State: billing.StateActive, Plan: plan, TrialEndsOn: start,
		PeriodStart: start, PeriodEnd: plan.Cycle.End(start), Version: 1, AsaasCustomer: customer,
		Details: billing.MaskedDetails{Name: "Alta RPM", Email: "dono@altarpm.example", Document: "***.982.247-**"},
		Terms:   billing.Terms{Version: 1, By: w.store.User, At: time.Now().UTC().Truncate(time.Microsecond)},
	})
	if err != nil {
		t.Fatal(err)
	}
	price, _ := shared.NewMoney(5000, "BRL")
	first, err := billing.RestoreInvoice(billing.InvoiceRecord{
		Tenant: w.store.Tenant, ID: orderedID(), Subscription: sub.ID(), Kind: billing.InvoiceFirst, Plan: plan,
		PeriodStart: start, PeriodEnd: plan.Cycle.End(start), Amount: price, Due: start, State: billing.InvoiceStatePaid,
		PaidAt: billing.StartOf(start).UTC(), IssuedAt: billing.StartOf(start).UTC(), Version: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	repo := postgres.NewBillingRepo()
	err = w.tx.WithinTx(appshared.WithScope(context.Background(), w.store.System()), func(ctx context.Context) error {
		if err := repo.CreateSubscription(ctx, sub, time.Time{}); err != nil {
			return err
		}
		return repo.InsertInvoice(ctx, first)
	})
	if err != nil {
		t.Fatal(err)
	}
	return start
}

func (w *billingWorld) fee(t *testing.T) int {
	t.Helper()
	var fee int
	if err := w.seed.DB().QueryRowContext(t.Context(), `SELECT fee_basis_points FROM tenants WHERE id = $1`, w.store.Tenant.String()).Scan(&fee); err != nil {
		t.Fatal(err)
	}
	return fee
}

// The Dono's writes pass 0045 as staff: an upgrade writes the subscription
// before its proration (the guard refuses a plan change while one is open),
// the fee follows the plan, Pay inserts its payment as staff and records
// Asaas's answer as the system, and a cancel is refused while the
// proration is open.
func TestBillingService_TheDonosWritesPassTheGuard(t *testing.T) {
	w := newBillingWorld(t)
	w.activePaid(t)
	if fee := w.fee(t); fee != 100 {
		t.Fatalf("fee on Básico = %d", fee)
	}
	to := billing.PlanRef{Key: billing.PlanProfissional, Cycle: billing.CycleMonthly, Version: 1}
	v, err := w.svc.ChangePlan(w.ownerCtx(), appbilling.ChangeRequest{To: to, Key: appshared.IdempotencyKey{Key: "up", RequestHash: [32]byte{1}}})
	if err != nil {
		t.Fatalf("upgrade: %v", err)
	}
	if v.Plan != to || len(v.OpenInvoices) != 1 || v.OpenInvoices[0].Kind != billing.InvoiceProration {
		t.Fatalf("after the upgrade = %+v", v)
	}
	if fee := w.fee(t); fee != 70 {
		t.Errorf("fee on Profissional = %d, want 70 (C3)", fee)
	}
	pv, err := w.svc.Pay(w.ownerCtx(), appbilling.PayRequest{Invoice: v.OpenInvoices[0].ID, Mode: appbilling.PayAny, Key: appshared.IdempotencyKey{Key: "pay", RequestHash: [32]byte{2}}})
	if err != nil || pv.InvoiceURL == "" {
		t.Fatalf("pay: %+v, %v", pv, err)
	}
	if _, err := w.svc.RequestCancel(w.ownerCtx(), v.Version); !errors.Is(err, billing.ErrProrationOpen) {
		t.Errorf("cancel with the proration open: %v", err)
	}
	var state string
	if err := w.seed.DB().QueryRowContext(t.Context(), `SELECT state FROM billing_payments WHERE tenant_id = $1`, w.store.Tenant.String()).Scan(&state); err != nil || state != "pending" {
		t.Errorf("payment state = %q, %v", state, err)
	}
}

// The worker's steps over Postgres: the paid proration reaches the
// invoice, the Asaas subscription is made, and a replay changes nothing.
func TestBillingSystem_SettlesAndReconcilesOverPostgres(t *testing.T) {
	w := newBillingWorld(t)
	w.activePaid(t)
	to := billing.PlanRef{Key: billing.PlanAvancado, Cycle: billing.CycleMonthly, Version: 1}
	v, err := w.svc.ChangePlan(w.ownerCtx(), appbilling.ChangeRequest{To: to, Key: appshared.IdempotencyKey{Key: "up", RequestHash: [32]byte{1}}})
	if err != nil {
		t.Fatal(err)
	}
	pv, err := w.svc.Pay(w.ownerCtx(), appbilling.PayRequest{Invoice: v.OpenInvoices[0].ID, Mode: appbilling.PayAny, Key: appshared.IdempotencyKey{Key: "pay", RequestHash: [32]byte{2}}})
	if err != nil {
		t.Fatal(err)
	}
	var asaasID string
	for _, p := range w.asaas.Payments() {
		if p.InvoiceURL == pv.InvoiceURL {
			asaasID = p.ID
		}
	}
	w.asaas.Pay(asaasID, billing.MethodPix, time.Now())
	out, err := w.sys.ApplyPayment(w.systemCtx(t), w.store.Tenant, asaasID)
	if err != nil || out != appbilling.OutcomePaid {
		t.Fatalf("apply: %s, %v", out, err)
	}
	for i := range 2 {
		run, err := w.sys.Reconcile(w.systemCtx(t), w.store.Tenant)
		if err != nil {
			t.Fatalf("reconcile %d: %v", i, err)
		}
		if i == 0 && run.Subscription != appbilling.SubscriptionCreated || i == 1 && (run.Subscription != appbilling.SubscriptionKept || run.Issued+run.Voided != 0) {
			t.Errorf("reconcile %d = %+v", i, run)
		}
		if _, err := w.sys.Advance(w.systemCtx(t), w.store.Tenant); err != nil {
			t.Fatalf("advance %d: %v", i, err)
		}
	}
	var asaasSub sql.NullString
	var next sql.NullTime
	if err := w.seed.DB().QueryRowContext(t.Context(), `SELECT asaas_subscription_id, next_action_at FROM subscriptions WHERE tenant_id = $1`,
		w.store.Tenant.String()).Scan(&asaasSub, &next); err != nil || !asaasSub.Valid || !next.Valid {
		t.Errorf("subscription: Asaas %v, next %v, %v", asaasSub, next, err)
	}
	if fee := w.fee(t); fee != 25 {
		t.Errorf("fee on Avançado = %d, want 25", fee)
	}
}

// The worker's billing lists, as encomendo_platform: a trial not started
// and a step past due are listed, a step to come is not, an unpaid store
// is (C19), a store the platform suspended is not, and a store with an
// open inbox event is listed for it.
func TestPlatformStores_BillingLists(t *testing.T) {
	w := newOrderWorld(t)
	now := time.Now().UTC()
	mk := func(state string, next any, status string) shared.TenantID {
		s := billingStore(t, w)
		if _, err := w.seed.DB().ExecContext(t.Context(), `INSERT INTO subscriptions (tenant_id, id, state, plan_key, plan_cycle, plan_version,
				trial_ends_on, period_start, period_end, grace_ends_on, suspended_at, cancel_effective_on, cancel_requested_by,
				cancel_requested_at, next_action_at)
			VALUES ($1, $2, $3, 'profissional', 'monthly', 1,
				CASE WHEN $3 = 'trialing' AND $4::timestamptz IS NULL THEN NULL ELSE current_date - 40 END,
				CASE WHEN $3 = 'trialing' THEN NULL ELSE current_date - 10 END,
				CASE WHEN $3 = 'trialing' THEN NULL ELSE current_date + 20 END,
				CASE WHEN $3 = 'past_due' THEN current_date + 3 END,
				CASE WHEN $3 = 'suspended' THEN now() END,
				CASE WHEN $3 = 'cancelled' THEN current_date END, CASE WHEN $3 = 'cancelled' THEN $5::uuid END,
				CASE WHEN $3 = 'cancelled' THEN now() END, $4)`,
			s.Tenant.String(), orderedID().String(), state, next, s.User.String()); err != nil {
			t.Fatalf("seed a %s subscription: %v", state, err)
		}
		if status != "" {
			if _, err := w.seed.DB().ExecContext(t.Context(), `UPDATE tenants SET status = $2 WHERE id = $1`, s.Tenant.String(), status); err != nil {
				t.Fatal(err)
			}
		}
		return s.Tenant
	}
	notStarted := mk("trialing", nil, "")
	due := mk("active", now.Add(-time.Minute), "")
	later := mk("active", now.Add(time.Hour), "")
	pastDue := mk("past_due", now.Add(time.Hour), "")
	unpaid := mk("suspended", now.Add(-time.Minute), "")
	platformSuspended := mk("active", now.Add(-time.Minute), "suspended")
	if _, err := w.seed.DB().ExecContext(t.Context(), `INSERT INTO billing_events (tenant_id, id, asaas_event_id, event_type, body)
		VALUES ($1, $2, 'evt_list', 'PAYMENT_RECEIVED', '{}')`, later.String(), orderedID().String()); err != nil {
		t.Fatal(err)
	}
	stores := postgres.NewPlatformStores(openPlatform(t))
	got, err := stores.WithBillingDue(t.Context(), now)
	if err != nil {
		t.Fatal(err)
	}
	for id, want := range map[shared.TenantID]bool{notStarted: true, due: true, later: false, pastDue: false, unpaid: true, platformSuspended: false} {
		if slices.Contains(got, id) != want {
			t.Errorf("WithBillingDue lists %s: %v, want %v", id, !want, want)
		}
	}
	reminders, err := stores.WithBillingReminders(t.Context())
	if err != nil || !slices.Contains(reminders, pastDue) || !slices.Contains(reminders, notStarted) || slices.Contains(reminders, due) {
		t.Errorf("WithBillingReminders = %v, %v", reminders, err)
	}
	events, err := stores.WithDueBillingEvents(t.Context(), now)
	if err != nil || !slices.Contains(events, later) || slices.Contains(events, due) {
		t.Errorf("WithDueBillingEvents = %v, %v; want %s and not %s", events, err, later, due)
	}
}

// A trial that cannot start yet, billing going live later, is scheduled
// by Advance, as the system, for its first day: the worker's list leaves
// the store out until then instead of reading it every round.
func TestPlatformStores_ATrialNotDueIsListedOnItsDay(t *testing.T) {
	live := billing.Today(time.Now()).AddDays(10)
	w := newBillingWorldLive(t, live)
	if err := w.sys.CreateSubscription(w.systemCtx(t), w.store.Tenant); err != nil {
		t.Fatal(err)
	}
	stores := postgres.NewPlatformStores(openPlatform(t))
	listed := func(at time.Time) bool {
		t.Helper()
		got, err := stores.WithBillingDue(t.Context(), at)
		if err != nil {
			t.Fatal(err)
		}
		return slices.Contains(got, w.store.Tenant)
	}
	if !listed(time.Now()) {
		t.Fatal("a trial never looked at is not listed")
	}
	run, err := w.sys.Advance(w.systemCtx(t), w.store.Tenant)
	if err != nil || len(run.Steps) != 0 {
		t.Fatalf("advance before the live day: %+v, %v", run, err)
	}
	if listed(time.Now()) {
		t.Error("a trial not due is listed every round")
	}
	if !listed(billing.StartOf(live).Add(time.Minute)) {
		t.Error("the trial is not listed on its first day")
	}
}

func (w *billingWorld) status(t *testing.T) string {
	t.Helper()
	var status string
	if err := w.seed.DB().QueryRowContext(t.Context(), `SELECT status FROM tenants WHERE id = $1`, w.store.Tenant.String()).Scan(&status); err != nil {
		t.Fatal(err)
	}
	return status
}

// The trial over Postgres: the worker makes the row and starts the trial,
// the Dono saves the Dados de cobrança, marks a cancel for the trial's end
// and withdraws it, all as staff under subscriptions_staff_guard.
func TestBillingService_TheTrialOverPostgres(t *testing.T) {
	w := newBillingWorld(t)
	if err := w.sys.CreateSubscription(w.systemCtx(t), w.store.Tenant); err != nil {
		t.Fatal(err)
	}
	run, err := w.sys.Advance(w.systemCtx(t), w.store.Tenant)
	if err != nil || len(run.Steps) != 1 || run.Steps[0] != billing.StepStartTrial {
		t.Fatalf("advance: %+v, %v", run, err)
	}
	if fee := w.fee(t); fee != 70 {
		t.Errorf("fee during the trial = %d, want 70", fee)
	}
	v, err := w.svc.SetDetails(w.ownerCtx(), appbilling.DetailsRequest{
		Details:       billing.DetailsInput{Name: "Alta RPM Ltda", DocumentKind: "cpf", DocumentValue: "529.982.247-25", Email: "dono@altarpm.example"},
		AcceptedTerms: true, Key: appshared.IdempotencyKey{Key: "d", RequestHash: [32]byte{3}},
	})
	if err != nil || v.Details == nil || v.Details.Document != "***.982.247-**" {
		t.Fatalf("details: %+v, %v", v, err)
	}
	trialEnd := billing.Today(time.Now()).AddDays(billing.TrialDays)
	v, err = w.svc.RequestCancel(w.ownerCtx(), v.Version)
	if err != nil || v.CancelOn != trialEnd {
		t.Fatalf("cancel: %+v, %v", v, err)
	}
	v, err = w.svc.WithdrawCancel(w.ownerCtx(), v.Version)
	if err != nil || !v.CancelOn.IsZero() {
		t.Fatalf("keep: %+v, %v", v, err)
	}
	if _, err := w.svc.ChangePlan(w.ownerCtx(), appbilling.ChangeRequest{
		To: billing.PlanRef{Key: billing.PlanBasico, Cycle: billing.CycleYearly, Version: 1}, Key: appshared.IdempotencyKey{Key: "c", RequestHash: [32]byte{4}},
	}); err != nil {
		t.Errorf("choose a plan for after the trial: %v", err)
	}
}

// A cancel with the current period unpaid takes effect at once (C21): the
// guard's one staff state move, and the store becomes unpaid.
func TestBillingService_CancelAtOnceOverPostgres(t *testing.T) {
	w := newBillingWorld(t)
	start := billing.Today(time.Now())
	plan := billing.PlanRef{Key: billing.PlanBasico, Cycle: billing.CycleMonthly, Version: 1}
	sub, err := billing.RestoreSubscription(billing.SubscriptionRecord{
		Tenant: w.store.Tenant, ID: orderedID(), State: billing.StateActive, Plan: plan, TrialEndsOn: start,
		PeriodStart: start, PeriodEnd: plan.Cycle.End(start), Version: 1,
		Details: billing.MaskedDetails{Name: "Alta RPM", Email: "dono@altarpm.example", Document: "***.982.247-**"},
		Terms:   billing.Terms{Version: 1, By: w.store.User, At: time.Now().UTC().Truncate(time.Microsecond)},
	})
	if err != nil {
		t.Fatal(err)
	}
	price, _ := shared.NewMoney(5000, "BRL")
	first, err := billing.RestoreInvoice(billing.InvoiceRecord{
		Tenant: w.store.Tenant, ID: orderedID(), Subscription: sub.ID(), Kind: billing.InvoiceFirst, Plan: plan, PeriodStart: start,
		PeriodEnd: plan.Cycle.End(start), Amount: price, Due: start, State: billing.InvoiceStateOpen,
		IssuedAt: time.Now().UTC().Truncate(time.Microsecond), Version: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	repo := postgres.NewBillingRepo()
	if err := w.tx.WithinTx(appshared.WithScope(context.Background(), w.store.System()), func(ctx context.Context) error {
		if err := repo.CreateSubscription(ctx, sub, time.Time{}); err != nil {
			return err
		}
		return repo.InsertInvoice(ctx, first)
	}); err != nil {
		t.Fatal(err)
	}
	v, err := w.svc.RequestCancel(w.ownerCtx(), 1)
	if err != nil || v.State != billing.StateCancelled {
		t.Fatalf("cancel at once: %+v, %v", v, err)
	}
	if status := w.status(t); status != "unpaid" {
		t.Errorf("store status = %s, want unpaid (C4)", status)
	}
	run, err := w.sys.Reconcile(w.systemCtx(t), w.store.Tenant)
	if err != nil || run.Voided != 1 {
		t.Errorf("reconcile after the cancel: %+v, %v", run, err)
	}
}
