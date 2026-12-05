package billing_test

import (
	"context"
	"errors"
	"testing"
	"time"

	appbilling "github.com/bergsantana/encomendo/backend/internal/app/billing"
	"github.com/bergsantana/encomendo/backend/internal/app/billing/fake"
	sharedfake "github.com/bergsantana/encomendo/backend/internal/app/shared/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/billing"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

func TestInboxBackoffAndFailureKind(t *testing.T) {
	t.Parallel()
	for tries, want := range map[int]time.Duration{1: time.Minute, 2: 2 * time.Minute, 4: 8 * time.Minute, 9: time.Hour} {
		if got := appbilling.InboxBackoff(tries); got != want {
			t.Errorf("InboxBackoff(%d) = %v, want %v", tries, got, want)
		}
	}
	for err, want := range map[error]string{
		appbilling.ErrPaymentMismatch:     "the provider's payment does not match its row",
		appbilling.ErrProviderRefused:     "the provider refused the request",
		appbilling.ErrProviderNotFound:    "the provider has no such payment",
		appbilling.ErrProviderUnavailable: "the provider was unavailable",
		shared.ErrVersionConflict:         "a conflict with another write",
		context.DeadlineExceeded:          "it ran out of time",
		context.Canceled:                  "it was cancelled",
		errors.New("x"):                   "processing failed",
	} {
		if got := appbilling.FailureKind(err); got != want {
			t.Errorf("FailureKind(%v) = %q, want %q", err, got, want)
		}
	}
}

// failing is a Repository whose Catalogue fails.
type failing struct{ appbilling.Repository }

var errDown = errors.New("database down")

func (failing) Catalogue(context.Context) (*billing.Catalogue, error) { return nil, errDown }

func TestService_PassesRepositoryFailuresOn(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.activePaid(basicoMensal, "2027-03-01", "2027-04-01")
	d := appbilling.Deps{
		Repo: failing{w.store}, Provider: w.asaas, Idempotency: nil, Tx: w.tx, Clock: w.clock, IDs: w.ids, Events: w.events,
		FallbackRates: w.rates, Enabled: true, Inbox: w.store, Parse: parseBody,
	}
	sys, err := appbilling.NewSystem(d)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sys.Advance(w.sysCtx(), w.tenant); !errors.Is(err, errDown) {
		t.Errorf("Advance: %v", err)
	}
	if _, err := sys.Reconcile(w.sysCtx(), w.tenant); !errors.Is(err, errDown) {
		t.Errorf("Reconcile: %v", err)
	}
	if err := sys.CreateSubscription(w.sysCtx(), shared.TenantID(w.ids.NewID())); err == nil {
		t.Error("CreateSubscription for a store outside the scope answered")
	}
	if _, err := appbilling.NewService(d); err == nil {
		t.Error("NewService with no Idempotency")
	}
}

func TestEnsureWebhook_Failures(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.asaas.Fail("EnsureWebhook", appbilling.ErrProviderUnavailable)
	if err := w.sys.EnsureWebhook(context.Background()); !errors.Is(err, appbilling.ErrProviderUnavailable) {
		t.Errorf("err = %v", err)
	}
}

// A payment deleted at Asaas is cancelled; one whose invoice is no longer
// open is deleted there by the read-back.
func TestApplyPayment_DeletedAndStray(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	s, inv := w.dueToday(profissionalMensal)
	must[appbilling.PayView](t)(w.pay(inv, appbilling.PayAny, 0, "p1"))
	p := w.paymentFor(inv, billing.PaymentOneOff)
	if err := w.asaas.CancelPayment(context.Background(), p.Asaas.PaymentID); err != nil {
		t.Fatal(err)
	}
	if out := must[appbilling.Outcome](t)(w.sys.ApplyPayment(w.sysCtx(), w.tenant, p.Asaas.PaymentID)); out != appbilling.OutcomeCancelled {
		t.Errorf("outcome = %s", out)
	}

	must[appbilling.PayView](t)(w.pay(inv, appbilling.PayAny, 0, "p2"))
	pending := w.payments()[1]
	r := w.invoiceRec(inv.ID())
	r.State, r.VoidReason = billing.InvoiceStateVoid, billing.VoidCancelled
	w.store.Seed(s, time.Time{}, must[*billing.Invoice](t)(billing.RestoreInvoice(r)))
	w.clock.Advance(20 * time.Minute)
	w.advance()
	if got := w.payments()[1]; got.ID != pending.ID || got.State != billing.PaymentCancelled {
		t.Errorf("stray payment = %+v, want cancelled", got)
	}
	if at, _ := w.asaas.Payment(pending.Asaas.PaymentID); at.Status != appbilling.StatusDeleted {
		t.Errorf("at Asaas = %+v", at)
	}
}

// A refund Asaas did not take stays due, and the worker's next read-back
// makes it.
func TestRefund_RetriedByTheReadBack(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	_, inv := w.dueToday(profissionalAnual)
	first := w.paidOnce(inv)
	must[appbilling.PayView](t)(w.pay(inv, appbilling.PayCardInstallments, 2, "second"))
	w.deliver(first)
	w.applyEvents()
	second := w.payments()[1]
	w.asaas.Pay(second.Asaas.PaymentID, billing.MethodCard, w.clock.Now())
	w.asaas.Fail("RefundInstallment", appbilling.ErrProviderUnavailable)
	if _, err := w.sys.ApplyPayment(w.sysCtx(), w.tenant, second.Asaas.PaymentID); !errors.Is(err, appbilling.ErrProviderUnavailable) {
		t.Fatalf("err = %v", err)
	}
	if got := w.payments()[1]; got.State != billing.PaymentRefundDue {
		t.Fatalf("payment = %+v, want refund_due", got)
	}
	w.asaas.Fail("RefundInstallment", nil)
	w.clock.Advance(20 * time.Minute)
	if run := w.advance(); run.Settled == 0 {
		t.Errorf("run = %+v", run)
	}
	if got := w.payments()[1]; got.State != billing.PaymentRefunded {
		t.Errorf("payment = %+v, want refunded", got)
	}
}

// A pending downgrade sets the Asaas subscription's value to the next
// period's plan; one deleted at Asaas is forgotten and made again.
func TestReconcile_TheAsaasSubscriptionFollows(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	s, _ := w.activeWithAsaas(avancadoMensal, false)
	w.clock.Set(at(t, "2027-03-20"))
	must[appbilling.View](t)(w.svc.ChangePlan(w.as(w.owner), appbilling.ChangeRequest{To: basicoMensal, Key: key("down")}))
	if run := w.reconcile(); run.Subscription != appbilling.SubscriptionUpdated {
		t.Fatalf("run = %+v", run)
	}
	if in, _ := w.asaas.Subscription(s.AsaasSubscription()); in.AmountCents != 5000 {
		t.Errorf("Asaas value = %d, want Básico's", in.AmountCents)
	}
	if err := w.asaas.DeleteSubscription(context.Background(), s.AsaasSubscription()); err != nil {
		t.Fatal(err)
	}
	if run := w.reconcile(); run.Subscription != appbilling.SubscriptionDeleted || w.sub().AsaasSubscription != "" {
		t.Fatalf("after Asaas lost it: %+v, %+v", run, w.sub())
	}
	if run := w.reconcile(); run.Subscription != appbilling.SubscriptionCreated {
		t.Errorf("made again: %+v", run)
	}
}

func TestReconcile_AsaasFailures(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.activeWithAsaas(profissionalMensal, false)
	must[appbilling.View](t)(w.svc.RequestCancel(w.as(w.owner), 1))
	w.asaas.Fail("DeleteSubscription", appbilling.ErrProviderUnavailable)
	if _, err := w.sys.Reconcile(w.sysCtx(), w.tenant); !errors.Is(err, appbilling.ErrProviderUnavailable) {
		t.Errorf("delete: %v", err)
	}
	if w.sub().AsaasSubscription == "" {
		t.Error("the id was forgotten though Asaas still has the subscription")
	}

	x := newWorld(t)
	_, inv := x.dueToday(profissionalMensal)
	id := x.paidOnce(inv)
	x.deliver(id)
	x.applyEvents()
	x.asaas.Fail("CreateSubscription", &appbilling.RefusedError{Reasons: []string{"no"}})
	if _, err := x.sys.Reconcile(x.sysCtx(), x.tenant); !errors.Is(err, appbilling.ErrProviderRefused) {
		t.Errorf("create: %v", err)
	}
	x.asaas.Fail("FindSubscription", appbilling.ErrProviderUnavailable)
	if _, err := x.sys.Reconcile(x.sysCtx(), x.tenant); !errors.Is(err, appbilling.ErrProviderUnavailable) {
		t.Errorf("find: %v", err)
	}
}

// flaky is the fake Store with one method failing.
type flaky struct {
	*fake.Store
	fail string
}

func (f flaky) err(m string) error {
	if f.fail == m {
		return errDown
	}
	return nil
}

func (f flaky) Subscription(ctx context.Context, t shared.TenantID) (*billing.Subscription, error) {
	if err := f.err("Subscription"); err != nil {
		return nil, err
	}
	return f.Store.Subscription(ctx, t)
}

func (f flaky) Ledger(ctx context.Context, s *billing.Subscription) ([]*billing.Invoice, error) {
	if err := f.err("Ledger"); err != nil {
		return nil, err
	}
	return f.Store.Ledger(ctx, s)
}

func (f flaky) SaveSubscription(ctx context.Context, s *billing.Subscription, next time.Time) error {
	if err := f.err("SaveSubscription"); err != nil {
		return err
	}
	return f.Store.SaveSubscription(ctx, s, next)
}

func (f flaky) ScheduleNext(ctx context.Context, t shared.TenantID, next time.Time) error {
	if err := f.err("ScheduleNext"); err != nil {
		return err
	}
	return f.Store.ScheduleNext(ctx, t, next)
}

func (f flaky) Invoice(ctx context.Context, t shared.TenantID, id shared.ID) (*billing.Invoice, error) {
	if err := f.err("Invoice"); err != nil {
		return nil, err
	}
	return f.Store.Invoice(ctx, t, id)
}

func (f flaky) InsertInvoice(ctx context.Context, inv *billing.Invoice) error {
	if err := f.err("InsertInvoice"); err != nil {
		return err
	}
	return f.Store.InsertInvoice(ctx, inv)
}

func (f flaky) SaveInvoice(ctx context.Context, inv *billing.Invoice) error {
	if err := f.err("SaveInvoice"); err != nil {
		return err
	}
	return f.Store.SaveInvoice(ctx, inv)
}

func (f flaky) Payment(ctx context.Context, t shared.TenantID, id shared.ID) (*billing.Payment, error) {
	if err := f.err("Payment"); err != nil {
		return nil, err
	}
	return f.Store.Payment(ctx, t, id)
}

func (f flaky) PaymentByAsaas(ctx context.Context, t shared.TenantID, id string) (*billing.Payment, error) {
	if err := f.err("PaymentByAsaas"); err != nil {
		return nil, err
	}
	return f.Store.PaymentByAsaas(ctx, t, id)
}

func (f flaky) InvoicePayments(ctx context.Context, t shared.TenantID, id shared.ID) ([]*billing.Payment, error) {
	if err := f.err("InvoicePayments"); err != nil {
		return nil, err
	}
	return f.Store.InvoicePayments(ctx, t, id)
}

func (f flaky) InsertPayment(ctx context.Context, p *billing.Payment) error {
	if err := f.err("InsertPayment"); err != nil {
		return err
	}
	return f.Store.InsertPayment(ctx, p)
}

func (f flaky) SavePayment(ctx context.Context, p *billing.Payment) error {
	if err := f.err("SavePayment"); err != nil {
		return err
	}
	return f.Store.SavePayment(ctx, p)
}

func (f flaky) Unsettled(ctx context.Context, t shared.TenantID, before time.Time, limit int) ([]*billing.Payment, error) {
	if err := f.err("Unsettled"); err != nil {
		return nil, err
	}
	return f.Store.Unsettled(ctx, t, before, limit)
}

func (f flaky) StoreCreatedAt(ctx context.Context, t shared.TenantID) (time.Time, error) {
	if err := f.err("StoreCreatedAt"); err != nil {
		return time.Time{}, err
	}
	return f.Store.StoreCreatedAt(ctx, t)
}

func (f flaky) RecordNotice(ctx context.Context, t shared.TenantID, id shared.ID, k appbilling.NoticeKind, d shared.CivilDate) (bool, error) {
	if err := f.err("RecordNotice"); err != nil {
		return false, err
	}
	return f.Store.RecordNotice(ctx, t, id, k, d)
}

func (f flaky) Pending(ctx context.Context, t shared.TenantID, now time.Time, limit int) ([]appbilling.InboxEvent, error) {
	if err := f.err("Pending"); err != nil {
		return nil, err
	}
	return f.Store.Pending(ctx, t, now, limit)
}

// Every repository failure reaches the caller: no use case or worker step
// swallows one or answers as if it had succeeded.
func TestRepositoryFailuresReachTheCaller(t *testing.T) {
	t.Parallel()
	for _, method := range []string{
		"Subscription", "Ledger", "SaveSubscription", "ScheduleNext", "Invoice", "InsertInvoice", "SaveInvoice", "Payment",
		"PaymentByAsaas", "InvoicePayments", "InsertPayment", "SavePayment", "Unsettled", "StoreCreatedAt", "RecordNotice", "Pending",
	} {
		t.Run(method, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			_, inv := w.dueToday(profissionalAnual)
			must[appbilling.PayView](t)(w.pay(inv, appbilling.PayAny, 0, "seed"))
			asaasID := w.paymentFor(inv, billing.PaymentOneOff).Asaas.PaymentID
			w.asaas.Pay(asaasID, billing.MethodPix, w.clock.Now())
			w.deliver(asaasID)
			trial := shared.TenantID(w.ids.NewID())
			w.store.AddStore(trial, at(t, "2027-02-27")) // its trial ends on 03-13: three days from today
			f := flaky{Store: w.store, fail: method}
			d := appbilling.Deps{
				Repo: f, Provider: w.asaas, Idempotency: sharedfake.NewIdempotency(w.clock), Tx: w.tx, Clock: w.clock, IDs: w.ids, Events: w.events,
				FallbackRates: w.rates, Enabled: true, Inbox: f, Parse: parseBody, LiveSince: day(t, "2027-02-01"),
			}
			svc := must[*appbilling.Service](t)(appbilling.NewService(d))
			sys := must[*appbilling.System](t)(appbilling.NewSystem(d))
			trialCtx := w.as(must[shared.Principal](t)(shared.NewSystemPrincipal(trial)))
			type call struct {
				name string
				run  func() error
			}
			calls := []call{
				{"Plan", func() error { _, err := svc.Plan(w.as(w.owner)); return err }},
				{"Billing", func() error { _, err := svc.Billing(w.as(w.owner)); return err }},
				{"Lines", func() error { _, err := svc.InstallmentLines(w.as(w.owner), inv.ID()); return err }},
				{"List", func() error { _, err := svc.ListInvoices(w.as(w.owner), "", 0); return err }},
				{"Details", func() error { _, err := svc.SetDetails(w.as(w.owner), detailsRequest("d")); return err }},
				{"Pay12x", func() error { _, err := w.payWith(svc, inv, "p12"); return err }},
				{"Change", func() error {
					_, err := svc.ChangePlan(w.as(w.owner), appbilling.ChangeRequest{To: avancadoMensal, Key: key("c")})
					return err
				}},
				{"Reconcile", func() error { _, err := sys.Reconcile(w.sysCtx(), w.tenant); return err }},
				{"Apply", func() error { _, err := sys.ApplyEvents(w.sysCtx(), w.tenant); return err }},
				{"Settle", func() error { _, err := sys.ApplyPayment(w.sysCtx(), w.tenant, asaasID); return err }},
				{"Advance", func() error { _, err := sys.Advance(w.sysCtx(), w.tenant); return err }},
				{"Remind", func() error { _, err := sys.Remind(w.sysCtx(), w.tenant); return err }},
				{"Create", func() error { return sys.CreateSubscription(trialCtx, trial) }},
				{"Start", func() error { _, err := sys.Advance(trialCtx, trial); return err }},
				{"RemindTrial", func() error { _, err := sys.Remind(trialCtx, trial); return err }},
			}
			hit := false
			for _, c := range calls {
				name, err := c.name, c.run()
				if errors.Is(err, errDown) {
					hit = true
				}
				if err != nil && !errors.Is(err, errDown) && !errors.Is(err, shared.ErrConflict) && !errors.Is(err, shared.ErrNotFound) &&
					!errors.Is(err, shared.ErrInvalid) {
					t.Errorf("%s with %s failing: %v", name, method, err)
				}
			}
			if !hit {
				t.Errorf("no call reported %s failing", method)
			}
		})
	}
}

func (w *world) payWith(svc *appbilling.Service, inv *billing.Invoice, k string) (appbilling.PayView, error) {
	return svc.Pay(w.as(w.owner), appbilling.PayRequest{Invoice: inv.ID(), Mode: appbilling.PayCardInstallments, Installments: 12, Key: key(k)})
}
