package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/postgres"
	appcharge "github.com/bergsantana/encomendo/backend/internal/app/charge"
	"github.com/bergsantana/encomendo/backend/internal/app/relay"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/platform/config"
)

var (
	storeA = shared.TenantID(shared.NewV7(1, [10]byte{1}))
	storeB = shared.TenantID(shared.NewV7(2, [10]byte{2}))
	storeC = shared.TenantID(shared.NewV7(3, [10]byte{3}))
	noon   = time.Date(2026, 12, 2, 15, 0, 0, 0, time.UTC)
)

// call is one use case call as the fakes saw it: the store of the scope it
// ran in, the store it was asked for, and its argument.
type call struct {
	scope, tenant shared.TenantID
	what, arg     string
}

// recorder is a fake of every port the payment jobs and the handlers call.
// Each call checks it runs in a system scope and records it; it fails for
// the stores and payments in fail and panics for the store in panics.
type recorder struct {
	mu        sync.Mutex
	calls     []call
	fail      map[string]bool // a tenant id or a payment id
	panics    shared.TenantID
	unsettled []string
	holding   []string
	run       appcharge.InboxRun
}

func newRecorder() *recorder { return &recorder{fail: map[string]bool{}} }

func (r *recorder) record(ctx context.Context, what string, tenant shared.TenantID, arg string) error {
	p, err := authz.RequireSystem(ctx)
	if err != nil {
		return err
	}
	r.mu.Lock()
	r.calls = append(r.calls, call{scope: p.TenantID(), tenant: tenant, what: what, arg: arg})
	r.mu.Unlock()
	if tenant == r.panics && !tenant.IsZero() {
		panic("a payment of R$ 300,00 for maria@example.com")
	}
	if r.fail[tenant.String()] || r.fail[arg] {
		return errors.New("boom")
	}
	return nil
}

func (r *recorder) seen(what string) []call {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []call
	for _, c := range r.calls {
		if c.what == what {
			out = append(out, c)
		}
	}
	return out
}

func (r *recorder) ApplyPayment(ctx context.Context, tenant shared.TenantID, id string) (appcharge.ApplyResult, error) {
	err := r.record(ctx, "apply", tenant, id)
	if id == "pay_down" {
		return appcharge.ApplyResult{}, fmt.Errorf("read the payment: %w", appcharge.ErrProviderUnavailable)
	}
	return appcharge.ApplyResult{Outcome: appcharge.OutcomeRecorded}, err
}

func (r *recorder) Holding(ctx context.Context, tenant shared.TenantID, since time.Time, limit int) ([]string, error) {
	if !since.Equal(noon.Add(-HoldingAge)) || limit != HoldingBatch {
		return nil, errors.New("unexpected bounds")
	}
	return r.holding, r.record(ctx, "holding", tenant, "")
}

func (r *recorder) RefreshStore(ctx context.Context, tenant shared.TenantID) error {
	return r.record(ctx, "refresh", tenant, "")
}

func (r *recorder) Unsettled(ctx context.Context, tenant shared.TenantID, olderThan time.Time, limit int) ([]string, error) {
	if !olderThan.Equal(noon.Add(-ReadBackAge)) || limit != ReadBackBatch {
		return nil, errors.New("unexpected bounds")
	}
	return r.unsettled, r.record(ctx, "unsettled", tenant, "")
}

func (r *recorder) ExpireCharges(ctx context.Context, tenant shared.TenantID, limit int) (int, error) {
	if limit != ExpireBatch {
		return 0, errors.New("unexpected bound")
	}
	return 1, r.record(ctx, "expire", tenant, "")
}

func (r *recorder) ExpireCheckouts(ctx context.Context, tenant shared.TenantID, limit int) (int, error) {
	if limit != ExpireBatch && limit != CheckoutBatch {
		return 0, errors.New("unexpected bound")
	}
	return 1, r.record(ctx, "checkouts", tenant, "")
}

func (r *recorder) CancelOpenCharges(ctx context.Context, tenant shared.TenantID, id shared.OrderID) (int, error) {
	return 1, r.record(ctx, "cancel", tenant, id.String())
}

func (r *recorder) Process(ctx context.Context, tenant shared.TenantID) (appcharge.InboxRun, error) {
	return r.run, r.record(ctx, "inbox", tenant, "")
}

// releaser is a fake orderReleaser.
type releaser struct{ *recorder }

func newReleaser() *releaser { return &releaser{newRecorder()} }

func (r *releaser) ReleaseWithoutDeposit(ctx context.Context, tenant shared.TenantID, id shared.OrderID) error {
	return r.record(ctx, "release", tenant, id.String())
}

// paymentStores is a fake paymentStoreList.
type paymentStores struct {
	due      []shared.TenantID
	accounts []postgres.PaymentStore
	fail     error
}

func (s paymentStores) WithDueChargeEvents(context.Context, time.Time) ([]shared.TenantID, error) {
	return s.due, s.fail
}

func (s paymentStores) WithPaymentAccount(context.Context) ([]postgres.PaymentStore, error) {
	return s.accounts, s.fail
}

func newJobs(stores paymentStores, r *recorder, logs io.Writer) *paymentJobs {
	return &paymentJobs{stores: stores, inbox: r, charges: r, clock: fixedClock(noon), log: slog.New(slog.NewTextHandler(logs, nil))}
}

func tenantsOf(calls []call) []shared.TenantID {
	out := make([]shared.TenantID, len(calls))
	for i, c := range calls {
		if c.scope != c.tenant {
			panic("a call for another store than its scope's")
		}
		out[i] = c.tenant
	}
	return out
}

func TestInboxRound_ProcessesEachStoreInItsOwnScope(t *testing.T) {
	t.Parallel()
	var logs bytes.Buffer
	r := newRecorder()
	r.fail[storeA.String()] = true
	r.panics = storeB
	r.run = appcharge.InboxRun{Processed: 1, Errors: []appcharge.InboxError{
		{Event: shared.ID(storeC), Type: "PAYMENT_RECEIVED", Err: errors.New("asaas down")},
	}}
	newJobs(paymentStores{due: []shared.TenantID{storeA, storeB, storeC}}, r, &logs).inboxRound(context.Background())
	if got := tenantsOf(r.seen("inbox")); !slices.Equal(got, []shared.TenantID{storeA, storeB, storeC}) {
		t.Errorf("processed %v, want a, b and c: a failure or a panic stops no other store", got)
	}
	for _, want := range []string{"asaas inbox panicked", "type=PAYMENT_RECEIVED", "event=" + storeC.String(), "processed=1",
		`failure="processing failed"`} {
		if !strings.Contains(logs.String(), want) {
			t.Errorf("the logs lack %q: %s", want, logs.String())
		}
	}
	// A failure is logged by its kind, never its text (security review of
	// step 10.6, L4).
	for _, text := range []string{"asaas down", "boom"} {
		if strings.Contains(logs.String(), text) {
			t.Errorf("an error's text %q was logged: %s", text, logs.String())
		}
	}
	if strings.Contains(logs.String(), "maria@example.com") {
		t.Errorf("a panic's value was logged: %s", logs.String())
	}
}

func TestInboxRound_AFailingListIsLogged(t *testing.T) {
	t.Parallel()
	var logs bytes.Buffer
	r := newRecorder()
	newJobs(paymentStores{fail: errors.New("platform down")}, r, &logs).inboxRound(context.Background())
	if len(r.calls) != 0 || !strings.Contains(logs.String(), "webhook events due") {
		t.Errorf("calls %v, logs %s", r.calls, logs.String())
	}
}

func TestReadBackRound_ApprovedStoresOnly(t *testing.T) {
	t.Parallel()
	var logs bytes.Buffer
	r := newRecorder()
	r.unsettled = []string{"pay_1", "pay_2", "pay_3"}
	r.fail["pay_2"] = true
	r.panics = storeC
	jobs := newJobs(paymentStores{accounts: []postgres.PaymentStore{
		{Tenant: storeA, Approved: true}, {Tenant: storeB, Approved: false}, {Tenant: storeC, Approved: true},
	}}, r, &logs)
	jobs.readBackRound(context.Background())
	if got := tenantsOf(r.seen("unsettled")); !slices.Equal(got, []shared.TenantID{storeA, storeC}) {
		t.Errorf("read back %v, want the approved stores a and c", got)
	}
	var applied []string
	for _, c := range r.seen("apply") {
		applied = append(applied, c.arg)
	}
	// Store a's three payments, one failing in between; store c panicked
	// before it read any.
	if !slices.Equal(applied, []string{"pay_1", "pay_2", "pay_3"}) {
		t.Errorf("applied %v, want every payment of store a", applied)
	}
	// The expiry runs for both approved stores, store c's too after its
	// read-back panicked.
	if got := tenantsOf(r.seen("expire")); !slices.Equal(got, []shared.TenantID{storeA, storeC}) {
		t.Errorf("expired in %v", got)
	}
	// The unpaid checkouts of the approved stores expire there, their
	// payments cancelled at Asaas first (ADR 0046).
	if got := tenantsOf(r.seen("checkouts")); !slices.Equal(got, []shared.TenantID{storeA, storeC}) {
		t.Errorf("checkouts expired in %v", got)
	}
	for _, want := range []string{"payment=pay_2", "outcome=recorded", "asaas read-back panicked", "expired=1"} {
		if !strings.Contains(logs.String(), want) {
			t.Errorf("the logs lack %q: %s", want, logs.String())
		}
	}
}

// TestDailyRound_RefreshesEveryAccountAndReadsBackWhatHoldsMoney: each
// account is refreshed, a failure stops no other, and the approved stores'
// payments that hold money are read back.
func TestDailyRound_RefreshesEveryAccountAndReadsBackWhatHoldsMoney(t *testing.T) {
	t.Parallel()
	r := newRecorder()
	r.fail[storeA.String()] = true
	r.holding = []string{"pay_7", "pay_8"}
	jobs := newJobs(paymentStores{accounts: []postgres.PaymentStore{{Tenant: storeA}, {Tenant: storeC, Approved: true}}}, r, io.Discard)
	jobs.dailyRound(context.Background())
	if got := tenantsOf(r.seen("refresh")); !slices.Equal(got, []shared.TenantID{storeA, storeC}) {
		t.Errorf("refreshed %v, want a (failing) and c", got)
	}
	if got := tenantsOf(r.seen("holding")); !slices.Equal(got, []shared.TenantID{storeC}) {
		t.Errorf("read back what holds money in %v, want the approved store c", got)
	}
	var applied []string
	for _, c := range r.seen("apply") {
		applied = append(applied, c.arg)
	}
	if !slices.Equal(applied, []string{"pay_7", "pay_8"}) {
		t.Errorf("applied %v", applied)
	}
	r2 := newRecorder()
	newJobs(paymentStores{fail: errors.New("down")}, r2, io.Discard).dailyRound(context.Background())
	if len(r2.calls) != 0 {
		t.Errorf("the list failed, yet %v ran", r2.calls)
	}
}

// TestReadBack_AnOutageEndsTheStoresRun: once Asaas is unavailable, the
// store's later payments are left for the next run instead of each meeting
// the outage; the next store still runs.
func TestReadBack_AnOutageEndsTheStoresRun(t *testing.T) {
	t.Parallel()
	var logs bytes.Buffer
	r := newRecorder()
	r.unsettled = []string{"pay_1", "pay_down", "pay_3"}
	jobs := newJobs(paymentStores{accounts: []postgres.PaymentStore{{Tenant: storeA, Approved: true}, {Tenant: storeC, Approved: true}}}, r, &logs)
	jobs.readBackRound(context.Background())
	var applied []string
	for _, c := range r.seen("apply") {
		applied = append(applied, c.tenant.String()+" "+c.arg)
	}
	want := []string{storeA.String() + " pay_1", storeA.String() + " pay_down", storeC.String() + " pay_1", storeC.String() + " pay_down"}
	if !slices.Equal(applied, want) {
		t.Errorf("applied %v, want %v", applied, want)
	}
	if !strings.Contains(logs.String(), "failure=\"the provider was unavailable\"") {
		t.Errorf("the outage is not logged by its kind: %s", logs.String())
	}
}

// TestLoop_AsaasNeverHoldsUpTheRelay: the Asaas jobs run on their own loop,
// so an inbox that hangs (Asaas slow or down) leaves the outbox relay, with
// its releases and staff emails, running (security review of step 10.6, M2).
func TestLoop_AsaasNeverHoldsUpTheRelay(t *testing.T) {
	t.Parallel()
	hang := &hangingInbox{entered: make(chan struct{}, 1)}
	drained := make(chan struct{}, 1)
	relay := &signalRelay{drained: drained}
	w := worker{
		stores: stores{{Tenant: storeA}}, checker: &checks{}, relay: relay, clock: fixedClock(noon), log: slog.New(slog.DiscardHandler),
		payments: &paymentJobs{
			stores: paymentStores{due: []shared.TenantID{storeB}}, inbox: hang, charges: newRecorder(), clock: fixedClock(noon),
			log: slog.New(slog.DiscardHandler),
		},
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- w.loop(ctx, time.Hour, time.Hour) }()
	for _, c := range []chan struct{}{hang.entered, drained} {
		select {
		case <-c:
		case <-time.After(5 * time.Second):
			cancel()
			t.Fatal("the relay waited on the Asaas inbox, or the inbox never ran")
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
}

// hangingInbox blocks until its context ends, as an inbox waiting on Asaas.
type hangingInbox struct{ entered chan struct{} }

func (h *hangingInbox) Process(ctx context.Context, _ shared.TenantID) (appcharge.InboxRun, error) {
	select {
	case h.entered <- struct{}{}:
	default:
	}
	<-ctx.Done()
	return appcharge.InboxRun{}, ctx.Err()
}

// signalRelay says when it drained.
type signalRelay struct{ drained chan struct{} }

func (s *signalRelay) Drain(context.Context) (relay.Drained, error) {
	select {
	case s.drained <- struct{}{}:
	default:
	}
	return relay.Drained{}, nil
}

// inSystem returns a context in store's system scope.
func inSystem(t *testing.T, store shared.TenantID) context.Context {
	t.Helper()
	ctx, ok := systemContext(context.Background(), slog.New(slog.DiscardHandler), store)
	if !ok {
		t.Fatal("no system principal")
	}
	return ctx
}

func TestHandlers_AsaasOffLeavesTheReleaseAndTheCarrierHandOverOnly(t *testing.T) {
	t.Parallel()
	h := handlers(&notifier{}, newReleaser(), nil)
	var names []string
	for name := range h {
		names = append(names, name)
	}
	slices.Sort(names)
	// The staff e-mail of an order paid at checkout runs whatever the switch
	// says, as the store page order's own (ADR 0046).
	if want := []string{"order.checkout_paid", "order.created", "order.placed_without_deposit", "shipping.shipment_delivered", "shipping.shipment_posted"}; !slices.Equal(names, want) {
		t.Errorf("handlers with Asaas off = %v, want %v", names, want)
	}
	on := handlers(&notifier{}, newReleaser(), newRecorder())
	for _, name := range []string{"order.amount_due_changed", "order.cancelled", "charge.payment_seen", "charge.key_rejected", "order.placed_without_deposit"} {
		if on[name] == nil {
			t.Errorf("with Asaas on, %s has no handler", name)
		}
	}
}

func TestHandlers_EachCallsItsUseCaseForTheScopesStore(t *testing.T) {
	t.Parallel()
	id := shared.OrderID(shared.NewV7(9, [10]byte{9}))
	for name, c := range map[string]struct {
		payload, what, arg string
	}{
		"order.amount_due_changed":     {`{"order":"` + id.String() + `"}`, "cancel", id.String()},
		"order.cancelled":              {`{"order":"` + id.String() + `"}`, "cancel", id.String()},
		"order.placed_without_deposit": {`{"order":"` + id.String() + `"}`, "release", id.String()},
		"charge.payment_seen":          {`{"charge":"x","attempt":"y","providerPayment":"pay_9"}`, "apply", "pay_9"},
		"charge.key_rejected":          {`{"account":"z"}`, "refresh", ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r, rel := newRecorder(), newReleaser()
			h := handlers(&notifier{}, rel, r)[name]
			if err := h(inSystem(t, storeA), []byte(c.payload)); err != nil {
				t.Fatalf("handler: %v", err)
			}
			got := append(r.seen(c.what), rel.seen(c.what)...)
			if len(got) != 1 || got[0].tenant != storeA || got[0].scope != storeA || got[0].arg != c.arg {
				t.Errorf("calls = %+v", got)
			}
			// Without the store's system scope, nothing runs.
			if err := h(context.Background(), []byte(c.payload)); err == nil {
				t.Error("a handler ran outside a system scope")
			}
		})
	}
}

func TestHandlers_BadPayloadsAreErrors(t *testing.T) {
	t.Parallel()
	h := handlers(&notifier{}, newReleaser(), newRecorder())
	for name, payloads := range map[string][]string{
		"order.amount_due_changed":     {`not json`, `{"order":"nope"}`, `{}`},
		"order.placed_without_deposit": {`not json`, `{"order":"nope"}`},
		"charge.payment_seen":          {`not json`, `{"charge":"x"}`},
	} {
		for _, p := range payloads {
			if err := h[name](inSystem(t, storeA), []byte(p)); err == nil {
				t.Errorf("%s with %s: no error", name, p)
			}
		}
	}
}

// refreshing is a recorder whose RefreshStore answers err, as the charge
// service does after it asked Asaas with the store's key.
type refreshing struct {
	*recorder
	err error
}

func (r refreshing) RefreshStore(ctx context.Context, tenant shared.TenantID) error {
	if err := r.record(ctx, "refresh", tenant, ""); err != nil {
		return err
	}
	return r.err
}

// TestHandlers_KeyRejectedAsksAsaasFirst: a key Asaas refused during a store
// page call is only a report, since one 403 there (a permission of one
// endpoint, an edge refusing a request) is no proof the key is gone. The
// handler reads the account back from Asaas (RefreshStore), which marks it
// rejected only when Asaas refuses the key again, and records the state
// Asaas gives otherwise. Security review of step 10.11.
func TestHandlers_KeyRejectedAsksAsaasFirst(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		err  error
		done bool
	}{
		"Asaas still takes the key":               {nil, true},
		"Asaas refuses it: the account is marked": {fmt.Errorf("read the account state: %w", appcharge.ErrProviderUnauthorized), true},
		"the store has no account left":           {appcharge.ErrAccountNotFound, true},
		"Asaas is down: the relay tries again":    {fmt.Errorf("read the account state: %w", appcharge.ErrProviderUnavailable), false},
	} {
		r := refreshing{newRecorder(), c.err}
		err := handlers(&notifier{}, newReleaser(), r)["charge.key_rejected"](inSystem(t, storeA), []byte(`{"account":"z"}`))
		if (err == nil) != c.done {
			t.Errorf("%s: err = %v, want done %v", name, err, c.done)
		}
		if got := r.seen("refresh"); len(got) != 1 || got[0].tenant != storeA {
			t.Errorf("%s: refresh calls = %+v, want one for the scope's store", name, got)
		}
		if got := r.seen("key"); len(got) != 0 {
			t.Errorf("%s: the account was marked without asking Asaas: %+v", name, got)
		}
	}
}

// TestCardRates_TheConfiguredTable: ASAAS_CARD_RATES becomes the domain's
// table, and a table the domain refuses stops the worker at start.
func TestCardRates_TheConfiguredTable(t *testing.T) {
	t.Parallel()
	r, err := cardRates(config.DefaultCardRates)
	if err != nil || len(r.Bands()) != 3 {
		t.Fatalf("rates = %+v, %v", r, err)
	}
	if _, err := cardRates(config.CardRates{OneBP: -1}); err == nil {
		t.Error("a negative rate was accepted")
	}
}

// TestSystemOnly_RefusesEveryRead: the worker's order reads outside the
// system scope are a wiring bug and answer forbidden, never a panic.
func TestSystemOnly_RefusesEveryRead(t *testing.T) {
	t.Parallel()
	id := shared.OrderID(shared.NewV7(9, [10]byte{9}))
	if _, err := (systemOnly{}).Get(context.Background(), id); !errors.Is(err, shared.ErrForbidden) {
		t.Errorf("Get: %v", err)
	}
	if _, err := (systemOnly{}).DueFor(context.Background(), id); !errors.Is(err, shared.ErrForbidden) {
		t.Errorf("DueFor: %v", err)
	}
}

// TestAnticipationRates_TheConfiguredTable: ASAAS_ANTICIPATION_RATES
// becomes the domain's table, and one the domain refuses stops the worker at
// start.
func TestAnticipationRates_TheConfiguredTable(t *testing.T) {
	t.Parallel()
	r, err := anticipationRates(config.DefaultAnticipationRates)
	if err != nil || r.OneBP() != 200 || r.InstallmentBP() != 249 || r.Source() != charge.AnticipationFromTable {
		t.Fatalf("rates = %+v, %v", r, err)
	}
	if _, err := anticipationRates(config.AnticipationRates{OneBP: 200, InstallmentBP: 401}); err == nil {
		t.Error("a rate above 4%% ao mês was accepted")
	}
}
