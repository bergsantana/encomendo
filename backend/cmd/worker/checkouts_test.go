package main

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/postgres"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// storeD is a suspended store whose account is still approved.
var storeD = shared.TenantID(shared.NewV7(4, [10]byte{4}))

// checkoutStores is a fake checkoutStoreList.
type checkoutStores struct {
	list []postgres.CheckoutStore
	fail error
}

func (s checkoutStores) WithExpiredCheckouts(context.Context, time.Time) ([]postgres.CheckoutStore, error) {
	return s.list, s.fail
}

func newCheckoutJobs(stores checkoutStoreList, r *recorder, asaas bool, logs *bytes.Buffer) *checkoutJobs {
	c := &checkoutJobs{stores: stores, orders: r, clock: fixedClock(noon), log: slog.New(slog.NewTextHandler(logs, nil))}
	if asaas {
		c.charges = chargeSide{r}
	}
	return c
}

// chargeSide records the charge context's expiry apart from the order's.
type chargeSide struct{ r *recorder }

func (c chargeSide) ExpireCheckouts(ctx context.Context, tenant shared.TenantID, _ int) (int, error) {
	return 1, c.r.record(ctx, "charge checkouts", tenant, "")
}

func TestCheckoutRound_StoresAsaasCannotCheck(t *testing.T) {
	t.Parallel()
	list := checkoutStores{list: []postgres.CheckoutStore{
		{Tenant: storeA, ByAsaas: true, Approved: true}, {Tenant: storeB}, {Tenant: storeC},
		{Tenant: storeD, Approved: true}, // suspended, account still approved
	}}
	var logs bytes.Buffer
	r := newRecorder()
	r.panics = storeB
	newCheckoutJobs(list, r, true, &logs).round(context.Background())
	// Asaas on: store a's are the Asaas jobs'; b panics, c still runs.
	if got := tenantsOf(r.seen("checkouts")); !slices.Equal(got, []shared.TenantID{storeB, storeC}) {
		t.Errorf("expired in %v, want b and c", got)
	}
	// The suspended store's payments are cancelled at Asaas first.
	if got := tenantsOf(r.seen("charge checkouts")); !slices.Equal(got, []shared.TenantID{storeD}) {
		t.Errorf("expired through the charges in %v, want d", got)
	}
	if !strings.Contains(logs.String(), "expire checkouts panicked") || !strings.Contains(logs.String(), "expired=1") {
		t.Errorf("logs: %s", logs.String())
	}

	off := newRecorder()
	newCheckoutJobs(list, off, false, &logs).round(context.Background())
	if got := tenantsOf(off.seen("checkouts")); len(got) != 4 {
		t.Errorf("Asaas off: expired in %v, want every store", got)
	}
}

func TestCheckoutRound_AFailingListIsLogged(t *testing.T) {
	t.Parallel()
	var logs bytes.Buffer
	r := newRecorder()
	newCheckoutJobs(checkoutStores{fail: errors.New("platform down")}, r, false, &logs).round(context.Background())
	if len(r.calls) != 0 || !strings.Contains(logs.String(), "unpaid checkouts") {
		t.Errorf("calls %v, logs %s", r.calls, logs.String())
	}
}

func TestWorker_CheckoutRoundRunsOnlyWhenBuilt(t *testing.T) {
	t.Parallel()
	worker{}.checkoutRound(context.Background()) // nil jobs: nothing, no panic
	var logs bytes.Buffer
	r := newRecorder()
	w := worker{checkouts: newCheckoutJobs(checkoutStores{list: []postgres.CheckoutStore{{Tenant: storeA}}}, r, false, &logs)}
	w.checkoutRound(context.Background())
	if len(r.seen("checkouts")) != 1 {
		t.Errorf("calls %v", r.calls)
	}
}

func TestCheckoutPaid_SendsTheStaffNotice(t *testing.T) {
	t.Parallel()
	n := &notifier{}
	h := handlers(n, newReleaser(), nil)["order.checkout_paid"]
	id := shared.OrderID(shared.NewV7(1, [10]byte{5}))
	if err := h(inSystem(t, storeA), []byte(`{"order":"`+id.String()+`"}`)); err != nil {
		t.Fatal(err)
	}
	if len(n.paid) != 1 || n.paid[0] != id || len(n.got) != 0 {
		t.Errorf("paid %v placed %v, want the paid notice only", n.paid, n.got)
	}
}
