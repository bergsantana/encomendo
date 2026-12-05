package charge_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	appcharge "github.com/bergsantana/encomendo/backend/internal/app/charge"
	"github.com/bergsantana/encomendo/backend/internal/app/charge/fake"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	sharedfake "github.com/bergsantana/encomendo/backend/internal/app/shared/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// systemCalls is a ForSystem that records what the inbox asks and answers
// with the error set for a payment.
type systemCalls struct {
	mu        sync.Mutex
	applied   []string
	refreshed int
	fail      map[string]error // by payment id, "refresh" for RefreshStore, "giveup" for GiveUpLateRefund
	gaveUp    []string
}

func (s *systemCalls) ApplyPayment(_ context.Context, _ shared.TenantID, id string) (appcharge.ApplyResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.applied = append(s.applied, id)
	return appcharge.ApplyResult{Outcome: appcharge.OutcomeRecorded}, s.fail[id]
}

func (s *systemCalls) RefreshStore(context.Context, shared.TenantID) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refreshed++
	return s.fail["refresh"]
}

func (s *systemCalls) CancelOpenCharges(context.Context, shared.TenantID, shared.OrderID) (int, error) {
	return 0, errors.New("not the inbox's")
}

func (s *systemCalls) Unsettled(context.Context, shared.TenantID, time.Time, int) ([]string, error) {
	return nil, errors.New("not the inbox's")
}

func (s *systemCalls) ExpireCharges(context.Context, shared.TenantID, int) (int, error) {
	return 0, errors.New("not the inbox's")
}

func (s *systemCalls) Holding(context.Context, shared.TenantID, time.Time, int) ([]string, error) {
	return nil, errors.New("not the inbox's")
}

func (s *systemCalls) ExpireCheckouts(context.Context, shared.TenantID, int) (int, error) {
	return 0, errors.New("not the inbox's")
}

func (s *systemCalls) GiveUpLateRefund(_ context.Context, _ shared.TenantID, ev appcharge.WebhookEvent) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.gaveUp = append(s.gaveUp, ev.PaymentID)
	return s.fail["giveup"]
}

// parseTest reads the test bodies: {"kind": "payment"|"account"|"", "payment": id}.
func parseTest(body []byte) (appcharge.WebhookEvent, error) {
	var in struct {
		Kind    string `json:"kind"`
		Payment string `json:"payment"`
	}
	if err := json.Unmarshal(body, &in); err != nil {
		return appcharge.WebhookEvent{}, err
	}
	return appcharge.WebhookEvent{ID: "evt", Type: "T", Kind: appcharge.WebhookKind(in.Kind), PaymentID: in.Payment}, nil
}

type inboxWorld struct {
	t      *testing.T
	clock  *sharedfake.Clock
	ids    *sharedfake.IDs
	ledger *fake.Ledger
	tenant shared.TenantID
	sys    *systemCalls
	proc   *appcharge.InboxProcessor
	ctx    context.Context
}

func newInboxWorld(t *testing.T) *inboxWorld {
	t.Helper()
	clock := sharedfake.NewClock(start)
	ids := sharedfake.NewIDs(clock)
	w := &inboxWorld{
		t: t, clock: clock, ids: ids, ledger: fake.NewLedger().WithClock(clock), tenant: shared.TenantID(ids.NewID()),
		sys: &systemCalls{fail: map[string]error{}},
	}
	var err error
	w.proc, err = appcharge.NewInboxProcessor(appcharge.InboxDeps{
		Inbox: w.ledger.Inbox(), Parse: parseTest, System: w.sys, Tx: sharedfake.NewTxManager(), Clock: clock,
	})
	if err != nil {
		t.Fatal(err)
	}
	p, err := shared.NewSystemPrincipal(w.tenant)
	if err != nil {
		t.Fatal(err)
	}
	w.ctx = authz.WithPrincipal(context.Background(), p)
	return w
}

// deliver stores an event with body in the store's inbox.
func (w *inboxWorld) deliver(body string) shared.ID {
	w.t.Helper()
	id := w.ids.NewID()
	if !w.ledger.Deliver(w.tenant, id, "evt_"+id.String()+"&1", "PAYMENT_RECEIVED", []byte(body), w.clock.Now()) {
		w.t.Fatal("not stored")
	}
	w.clock.Advance(time.Second)
	return id
}

func (w *inboxWorld) process() appcharge.InboxRun {
	w.t.Helper()
	run, err := w.proc.Process(w.ctx, w.tenant)
	if err != nil {
		w.t.Fatalf("Process: %v", err)
	}
	return run
}

func TestNewInboxProcessor_RefusesAMissingDependency(t *testing.T) {
	t.Parallel()
	if _, err := appcharge.NewInboxProcessor(appcharge.InboxDeps{}); err == nil || !strings.Contains(err.Error(), "Inbox") {
		t.Errorf("error = %v", err)
	}
}

func TestInbox_DoesWhatEachEventAsksAndClosesIt(t *testing.T) {
	t.Parallel()
	w := newInboxWorld(t)
	pay := w.deliver(`{"kind":"payment","payment":"pay_1"}`)
	acc := w.deliver(`{"kind":"account"}`)
	other := w.deliver(`{"kind":""}`)
	run := w.process()
	if run.Processed != 2 || run.Ignored != 1 || run.Retried+run.GaveUp != 0 || len(run.Errors) != 0 {
		t.Errorf("run = %+v", run)
	}
	if len(w.sys.applied) != 1 || w.sys.applied[0] != "pay_1" || w.sys.refreshed != 1 {
		t.Errorf("applied %v, refreshed %d", w.sys.applied, w.sys.refreshed)
	}
	for _, id := range []shared.ID{pay, acc, other} {
		if attempts, processed, failed, _, body := w.ledger.EventState(id); !processed || failed || body || attempts != 1 {
			t.Errorf("event %s: attempts %d processed %v failed %v body %v", id, attempts, processed, failed, body)
		}
	}
	// Nothing is left: a second run does nothing.
	if run := w.process(); run.Processed+run.Ignored != 0 || len(w.sys.applied) != 1 {
		t.Errorf("second run = %+v, applied %v", run, w.sys.applied)
	}
}

func TestInbox_ARetriableFailureWaitsWithBackoff(t *testing.T) {
	t.Parallel()
	w := newInboxWorld(t)
	w.sys.fail["pay_1"] = fmt.Errorf("save the charge: %w", shared.ErrVersionConflict)
	id := w.deliver(`{"kind":"payment","payment":"pay_1"}`)
	run := w.process()
	if run.Retried != 1 || len(run.Errors) != 1 || run.Errors[0].Event != id || !errors.Is(run.Errors[0].Err, shared.ErrConflict) {
		t.Fatalf("run = %+v", run)
	}
	attempts, processed, failed, next, body := w.ledger.EventState(id)
	if attempts != 1 || processed || failed || !body || !next.Equal(w.clock.Now().Add(appcharge.InboxFirstBackoff)) {
		t.Errorf("after one failure: attempts %d processed %v failed %v next %v body %v", attempts, processed, failed, next, body)
	}
	if got := w.ledger.LastError(id); got != "a conflict with another write" {
		t.Errorf("last error = %q", got)
	}
	// Not due before its retry time.
	if run := w.process(); run.Retried+run.Processed != 0 || len(w.sys.applied) != 1 {
		t.Errorf("before the retry: %+v", run)
	}
	w.clock.Advance(appcharge.InboxFirstBackoff)
	delete(w.sys.fail, "pay_1")
	if run := w.process(); run.Processed != 1 {
		t.Errorf("at the retry: %+v", run)
	}
	if attempts, processed, _, _, _ := w.ledger.EventState(id); attempts != 2 || !processed {
		t.Errorf("after the retry: attempts %d processed %v", attempts, processed)
	}
}

// An Asaas outage counts no try: the event waits InboxOutageWait, the rest
// of the store's batch is left for later, and nothing is given up however
// long the outage lasts within InboxOutageBudget.
func TestInbox_AnOutageWaitsWithoutCountingATry(t *testing.T) {
	t.Parallel()
	w := newInboxWorld(t)
	w.sys.fail["pay_1"] = fmt.Errorf("read the payment: %w", appcharge.ErrProviderUnavailable)
	first := w.deliver(`{"kind":"payment","payment":"pay_1"}`)
	second := w.deliver(`{"kind":"payment","payment":"pay_2"}`)
	for range 3 * appcharge.InboxMaxAttempts {
		run := w.process()
		if run.Postponed != 1 || run.Retried+run.GaveUp+run.Processed != 0 {
			t.Fatalf("during the outage: %+v", run)
		}
		w.clock.Advance(appcharge.InboxOutageWait)
	}
	attempts, processed, failed, _, body := w.ledger.EventState(first)
	if attempts != 0 || processed || failed || !body {
		t.Errorf("after the outage: attempts %d processed %v failed %v body %v", attempts, processed, failed, body)
	}
	if slices.Contains(w.sys.applied, "pay_2") {
		t.Error("the batch went on past the outage")
	}
	delete(w.sys.fail, "pay_1")
	if run := w.process(); run.Processed != 2 {
		t.Errorf("after the outage: %+v", run)
	}
	if _, processed, _, _, _ := w.ledger.EventState(second); !processed {
		t.Error("the event after the outage was not processed")
	}
}

// Past InboxOutageBudget an outage counts as a failed try again, so an event
// Asaas never answers for is given up in the end.
func TestInbox_AnOutagePastItsBudgetCounts(t *testing.T) {
	t.Parallel()
	w := newInboxWorld(t)
	w.sys.fail["pay_1"] = fmt.Errorf("read the payment: %w", appcharge.ErrProviderUnavailable)
	id := w.deliver(`{"kind":"payment","payment":"pay_1"}`)
	w.clock.Advance(appcharge.InboxOutageBudget)
	if run := w.process(); run.Retried != 1 || run.Postponed != 0 {
		t.Fatalf("past the budget: %+v", run)
	}
	if attempts, _, _, _, _ := w.ledger.EventState(id); attempts != 1 {
		t.Errorf("attempts = %d, want the outage counted", attempts)
	}
	if got := w.ledger.LastError(id); got != "the provider was unavailable" {
		t.Errorf("last error = %q", got)
	}
}

func TestInbox_GivesUpAfterTheLastTry(t *testing.T) {
	t.Parallel()
	w := newInboxWorld(t)
	w.sys.fail["refresh"] = errors.New("the database is gone")
	id := w.deliver(`{"kind":"account"}`)
	for i := 1; i < appcharge.InboxMaxAttempts; i++ {
		if run := w.process(); run.Retried != 1 {
			t.Fatalf("try %d: %+v", i, run)
		}
		w.clock.Advance(appcharge.InboxMaxBackoff)
	}
	if run := w.process(); run.GaveUp != 1 {
		t.Fatalf("last try: %+v", run)
	}
	attempts, processed, failed, _, body := w.ledger.EventState(id)
	if attempts != appcharge.InboxMaxAttempts || processed || !failed || body {
		t.Errorf("given up: attempts %d processed %v failed %v body %v", attempts, processed, failed, body)
	}
	// The error's own text is never kept: it could carry a value.
	if got := w.ledger.LastError(id); got != "processing failed" {
		t.Errorf("last error = %q", got)
	}
}

func TestInbox_APermanentFailureGivesUpAtOnce(t *testing.T) {
	t.Parallel()
	for name, err := range map[string]error{
		"mismatch":     appcharge.ErrPaymentMismatch,
		"key refused":  fmt.Errorf("read: %w", appcharge.ErrProviderUnauthorized),
		"no account":   appcharge.ErrAccountNotFound,
		"installments": charge.ErrPartialInstallmentRefund,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := newInboxWorld(t)
			w.sys.fail["pay_1"] = err
			id := w.deliver(`{"kind":"payment","payment":"pay_1"}`)
			next := w.deliver(`{"kind":"payment","payment":"pay_2"}`)
			run := w.process()
			if run.GaveUp != 1 || run.Processed != 1 {
				t.Fatalf("run = %+v", run)
			}
			if _, _, failed, _, body := w.ledger.EventState(id); !failed || body {
				t.Errorf("failed %v body %v", failed, body)
			}
			if _, processed, _, _, _ := w.ledger.EventState(next); !processed {
				t.Error("the event after a failure was not processed")
			}
		})
	}
}

func TestInbox_AnUnreadableBodyIsGivenUp(t *testing.T) {
	t.Parallel()
	w := newInboxWorld(t)
	id := w.deliver(`not json`)
	if run := w.process(); run.GaveUp != 1 || len(w.sys.applied) != 0 {
		t.Errorf("run = %+v", run)
	}
	if got := w.ledger.LastError(id); got != "the stored body is no webhook event" {
		t.Errorf("last error = %q", got)
	}
}

func TestInbox_ABatchIsBounded(t *testing.T) {
	t.Parallel()
	w := newInboxWorld(t)
	for i := range appcharge.InboxBatch + 3 {
		w.deliver(fmt.Sprintf(`{"kind":"payment","payment":"pay_%d"}`, i))
	}
	if run := w.process(); run.Processed != appcharge.InboxBatch {
		t.Errorf("first batch: %+v", run)
	}
	if run := w.process(); run.Processed != 3 || w.sys.applied[0] != "pay_0" {
		t.Errorf("second batch: %+v", run)
	}
}

func TestInbox_OnlyTheStoresSystemPrincipal(t *testing.T) {
	t.Parallel()
	w := newInboxWorld(t)
	w.deliver(`{"kind":"account"}`)
	other, err := shared.NewSystemPrincipal(shared.TenantID(w.ids.NewID()))
	if err != nil {
		t.Fatal(err)
	}
	owner, err := shared.NewBackofficePrincipal(shared.UserID(w.ids.NewID()), w.tenant, shared.RoleOwner)
	if err != nil {
		t.Fatal(err)
	}
	for name, ctx := range map[string]context.Context{
		"no principal":           context.Background(),
		"the owner":              authz.WithPrincipal(context.Background(), owner),
		"another store's system": authz.WithPrincipal(context.Background(), other),
	} {
		if _, err := w.proc.Process(ctx, w.tenant); err == nil {
			t.Errorf("%s was served", name)
		}
	}
	if w.sys.refreshed != 0 {
		t.Error("an event ran for a refused caller")
	}
}

func TestInbox_AFailingInboxIsProcessError(t *testing.T) {
	t.Parallel()
	w := newInboxWorld(t)
	w.deliver(`{"kind":"account"}`)
	w.ledger.Fail(errors.New("the database is gone"))
	if _, err := w.proc.Process(w.ctx, w.tenant); err == nil {
		t.Error("a failing inbox read was no error")
	}
}

func TestInboxBackoff(t *testing.T) {
	t.Parallel()
	for tries, want := range map[int]time.Duration{
		1: time.Minute, 2: 2 * time.Minute, 3: 4 * time.Minute, 6: 32 * time.Minute, 7: time.Hour, 50: time.Hour,
	} {
		if got := appcharge.InboxBackoff(tries); got != want {
			t.Errorf("InboxBackoff(%d) = %v, want %v", tries, got, want)
		}
	}
}

// A payment event given up on leaves a late payment the system was still
// refunding to the owner (ADR 0046); an account event asks nothing of it,
// and its failure is reported, never returned.
func TestInbox_GivingUpAPaymentFallsBackToTheOwner(t *testing.T) {
	t.Parallel()
	w := newInboxWorld(t)
	w.sys.fail["pay_late"] = appcharge.ErrPaymentMismatch
	w.sys.fail["giveup"] = errors.New("the database is gone")
	w.deliver(`{"kind":"payment","payment":"pay_late"}`)
	run := w.process()
	if run.GaveUp != 1 || len(w.sys.gaveUp) != 1 || w.sys.gaveUp[0] != "pay_late" || len(run.Errors) != 2 {
		t.Errorf("run %+v, gave up %v; want the fallback asked and its failure reported", run, w.sys.gaveUp)
	}
}
