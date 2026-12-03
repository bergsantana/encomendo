package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/postgres"
	appcharge "github.com/bergsantana/encomendo/backend/internal/app/charge"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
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
	return appcharge.ApplyResult{Outcome: appcharge.OutcomeRecorded}, r.record(ctx, "apply", tenant, id)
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

func (r *recorder) CancelOpenCharges(ctx context.Context, tenant shared.TenantID, id shared.OrderID) (int, error) {
	return 1, r.record(ctx, "cancel", tenant, id.String())
}

func (r *recorder) MarkKeyRejected(ctx context.Context, tenant shared.TenantID) error {
	return r.record(ctx, "key", tenant, "")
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
	for _, want := range []string{"asaas inbox panicked", "type=PAYMENT_RECEIVED", "event=" + storeC.String(), "processed=1"} {
		if !strings.Contains(logs.String(), want) {
			t.Errorf("the logs lack %q: %s", want, logs.String())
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
	for _, want := range []string{"payment=pay_2", "outcome=recorded", "asaas read-back panicked", "expired=1"} {
		if !strings.Contains(logs.String(), want) {
			t.Errorf("the logs lack %q: %s", want, logs.String())
		}
	}
}

func TestRefresh_TheCheckedStoresWithAnAccount(t *testing.T) {
	t.Parallel()
	r := newRecorder()
	r.fail[storeA.String()] = true
	jobs := newJobs(paymentStores{accounts: []postgres.PaymentStore{{Tenant: storeA}, {Tenant: storeC, Approved: true}}}, r, io.Discard)
	jobs.refresh(context.Background(), []shared.TenantID{storeA, storeB, storeC})
	if got := tenantsOf(r.seen("refresh")); !slices.Equal(got, []shared.TenantID{storeA, storeC}) {
		t.Errorf("refreshed %v, want a (failing) and c; b has no account", got)
	}
	r2 := newRecorder()
	newJobs(paymentStores{fail: errors.New("down")}, r2, io.Discard).refresh(context.Background(), nil)
	if len(r2.calls) != 0 {
		t.Errorf("no store was checked, yet %v ran", r2.calls)
	}
}

// TestRound_RefreshesTheAccountsOfTheCheckedStores: with Asaas on, the daily
// round refreshes the account of each store it checked, and only those.
func TestRound_RefreshesTheAccountsOfTheCheckedStores(t *testing.T) {
	t.Parallel()
	r := newRecorder()
	w := worker{
		stores: stores{
			{Tenant: storeA, TimeZone: "America/Sao_Paulo"},
			{Tenant: storeB, TimeZone: "America/Sao_Paulo", CheckedOn: day(t, "2026-12-02")},
		},
		checker:  &checks{},
		payments: newJobs(paymentStores{accounts: []postgres.PaymentStore{{Tenant: storeA}, {Tenant: storeB}}}, r, io.Discard),
		clock:    fixedClock(noon), log: slog.New(slog.DiscardHandler),
	}
	w.round(context.Background())
	if got := tenantsOf(r.seen("refresh")); !slices.Equal(got, []shared.TenantID{storeA}) {
		t.Errorf("refreshed %v, want a only (b was checked today)", got)
	}
}

// TestRelayRound_ProcessesTheInboxWhenAsaasIsOn: the inbox runs beside the
// relay with Asaas on, and the relay alone with it off.
func TestRelayRound_ProcessesTheInboxWhenAsaasIsOn(t *testing.T) {
	t.Parallel()
	r := newRecorder()
	w := worker{stores: stores{{Tenant: storeA}}, relay: &scoped{}, clock: fixedClock(noon), log: slog.New(slog.DiscardHandler),
		payments: newJobs(paymentStores{due: []shared.TenantID{storeB}}, r, io.Discard)}
	w.relayRound(context.Background())
	if got := tenantsOf(r.seen("inbox")); !slices.Equal(got, []shared.TenantID{storeB}) {
		t.Errorf("inbox ran for %v", got)
	}
	w.payments = nil
	w.relayRound(context.Background()) // no inbox: nothing to call, nothing panics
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

func TestHandlers_AsaasOffLeavesTheReleaseOnly(t *testing.T) {
	t.Parallel()
	h := handlers(&notifier{}, newReleaser(), nil)
	var names []string
	for name := range h {
		names = append(names, name)
	}
	slices.Sort(names)
	if want := []string{"order.created", "order.placed_without_deposit"}; !slices.Equal(names, want) {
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
		"charge.key_rejected":          {`{"account":"z"}`, "key", ""},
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

// accountless is a recorder whose store has no account to mark.
type accountless struct{ *recorder }

func (accountless) MarkKeyRejected(context.Context, shared.TenantID) error {
	return appcharge.ErrAccountNotFound
}

func TestHandlers_KeyRejectedWithoutAnAccountIsDone(t *testing.T) {
	t.Parallel()
	h := handlers(&notifier{}, newReleaser(), accountless{newRecorder()})["charge.key_rejected"]
	if err := h(inSystem(t, storeA), []byte(`{}`)); err != nil {
		t.Errorf("a store without an account: %v", err)
	}
	r := newRecorder()
	r.fail[storeA.String()] = true
	if err := handlers(&notifier{}, newReleaser(), r)["charge.key_rejected"](inSystem(t, storeA), []byte(`{}`)); err == nil {
		t.Error("a failing mark was no error, so the relay would not retry it")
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
