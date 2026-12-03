package chargeports

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	appcharge "github.com/bergsantana/encomendo/backend/internal/app/charge"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

var inboxCases = []reposCase{
	{"pending events come oldest first and closing one drops it from the list", inboxFlow},
	{"a failed try is counted and the event waits for its retry time", inboxFailed},
	{"an event given up on is closed and its body dropped", inboxGaveUp},
	{"a postponed event waits without a try counted", inboxPostponed},
	{"a store sees only its own events", inboxIsolation},
}

// later is the suites' "now" for Pending: an event never tried is due
// whatever the time, and the retry times the suites set are around it.
var later = when.Add(24 * time.Hour)

func (h ReposHarness) pending(t *testing.T, s Store, limit int) []appcharge.InboxEvent {
	t.Helper()
	return h.pendingAt(t, s, later, limit)
}

func (h ReposHarness) pendingAt(t *testing.T, s Store, now time.Time, limit int) []appcharge.InboxEvent {
	t.Helper()
	var got []appcharge.InboxEvent
	h.must(t, s.System(), func(ctx context.Context) error {
		var err error
		got, err = h.Inbox.Pending(ctx, s.Tenant, now, limit)
		return err
	})
	return got
}

func inboxFlow(t *testing.T, h ReposHarness) {
	s := h.NewStore(t)
	h.newAccount(t, s, false)
	for _, id := range []string{"evt_1&a", "evt_2&b", "evt_3&c"} {
		if !h.Deliver(t, s, id, `{"event":"PAYMENT_RECEIVED","id":"`+id+`"}`) {
			t.Fatalf("event %s was not stored", id)
		}
	}
	if h.Deliver(t, s, "evt_2&b", `{"again":true}`) {
		t.Error("a replayed event id was stored again")
	}
	got := h.pending(t, s, 0)
	if len(got) != 3 || got[0].ProviderEventID != "evt_1&a" || got[2].ProviderEventID != "evt_3&c" || got[0].Type == "" ||
		!strings.Contains(string(got[0].Body), "PAYMENT_RECEIVED") {
		t.Fatalf("pending = %+v", got)
	}
	if n := len(h.pending(t, s, 2)); n != 2 {
		t.Errorf("limit 2 gave %d events", n)
	}
	h.must(t, s.System(), func(ctx context.Context) error { return h.Inbox.Processed(ctx, s.Tenant, got[0].ID, when) })
	left := h.pending(t, s, 0)
	if len(left) != 2 || left[0].ProviderEventID != "evt_2&b" {
		t.Errorf("after closing the first: %+v", left)
	}
	// A replay of a processed event is still not stored again, and its body
	// stays dropped.
	if h.Deliver(t, s, "evt_1&a", `{"again":true}`) {
		t.Error("a processed event was stored again")
	}
	err := h.in(t, s.System(), func(ctx context.Context) error {
		return h.Inbox.Processed(ctx, s.Tenant, h.NewID(), when)
	})
	if !errors.Is(err, shared.ErrNotFound) {
		t.Errorf("closing an unknown event: %v", err)
	}
	// A closed event is no longer the worker's: closing it again, failing
	// it or giving it up finds nothing.
	for name, call := range map[string]func(ctx context.Context) error{
		"Processed": func(ctx context.Context) error { return h.Inbox.Processed(ctx, s.Tenant, got[0].ID, when) },
		"Failed":    func(ctx context.Context) error { return h.Inbox.Failed(ctx, s.Tenant, got[0].ID, "x", when) },
		"GaveUp":    func(ctx context.Context) error { return h.Inbox.GaveUp(ctx, s.Tenant, got[0].ID, "x", when) },
	} {
		if err := h.in(t, s.System(), call); !errors.Is(err, shared.ErrNotFound) {
			t.Errorf("%s on a processed event: %v", name, err)
		}
	}
}

func inboxFailed(t *testing.T, h ReposHarness) {
	s := h.NewStore(t)
	h.newAccount(t, s, false)
	h.Deliver(t, s, "evt_x", `{"event":"PAYMENT_RECEIVED"}`)
	ev := h.pending(t, s, 0)[0]
	retry := later.Add(time.Minute)
	h.must(t, s.System(), func(ctx context.Context) error {
		return h.Inbox.Failed(ctx, s.Tenant, ev.ID, strings.Repeat("é", 600), later)
	})
	h.must(t, s.System(), func(ctx context.Context) error { return h.Inbox.Failed(ctx, s.Tenant, ev.ID, "second try", retry) })
	if got := h.pendingAt(t, s, retry.Add(-time.Second), 0); len(got) != 0 {
		t.Errorf("an event waiting for its retry is pending: %+v", got)
	}
	got := h.pendingAt(t, s, retry, 0)
	if len(got) != 1 || got[0].Attempts != 2 || len(got[0].Body) == 0 {
		t.Errorf("pending at its retry time = %+v", got)
	}
	err := h.in(t, s.System(), func(ctx context.Context) error { return h.Inbox.Failed(ctx, s.Tenant, h.NewID(), "x", later) })
	if !errors.Is(err, shared.ErrNotFound) {
		t.Errorf("failing an unknown event: %v", err)
	}
	// Closing it after its failures clears the retry.
	h.must(t, s.System(), func(ctx context.Context) error { return h.Inbox.Processed(ctx, s.Tenant, ev.ID, when) })
	if got := h.pendingAt(t, s, retry.Add(time.Hour), 0); len(got) != 0 {
		t.Errorf("a processed event is still pending: %+v", got)
	}
}

func inboxPostponed(t *testing.T, h ReposHarness) {
	s := h.NewStore(t)
	h.newAccount(t, s, false)
	h.Deliver(t, s, "evt_wait", `{"event":"PAYMENT_RECEIVED"}`)
	ev := h.pending(t, s, 0)[0]
	h.must(t, s.System(), func(ctx context.Context) error { return h.Inbox.Postpone(ctx, s.Tenant, ev.ID, later) })
	if got := h.pendingAt(t, s, later.Add(-time.Second), 0); len(got) != 0 {
		t.Errorf("a postponed event is pending before its time: %+v", got)
	}
	got := h.pendingAt(t, s, later, 0)
	if len(got) != 1 || got[0].Attempts != 0 || len(got[0].Body) == 0 {
		t.Errorf("at its time = %+v, want it pending with no try counted", got)
	}
	err := h.in(t, s.System(), func(ctx context.Context) error { return h.Inbox.Postpone(ctx, s.Tenant, h.NewID(), later) })
	if !errors.Is(err, shared.ErrNotFound) {
		t.Errorf("postponing an unknown event: %v", err)
	}
}

func inboxGaveUp(t *testing.T, h ReposHarness) {
	s := h.NewStore(t)
	h.newAccount(t, s, false)
	h.Deliver(t, s, "evt_gone", `{"event":"PAYMENT_RECEIVED"}`)
	h.Deliver(t, s, "evt_next", `{"event":"PAYMENT_RECEIVED"}`)
	ev := h.pending(t, s, 0)[0]
	h.must(t, s.System(), func(ctx context.Context) error {
		return h.Inbox.GaveUp(ctx, s.Tenant, ev.ID, strings.Repeat("x", 700), when)
	})
	got := h.pending(t, s, 0)
	if len(got) != 1 || got[0].ProviderEventID != "evt_next" {
		t.Errorf("pending after giving one up = %+v", got)
	}
	if h.Deliver(t, s, "evt_gone", `{"again":true}`) {
		t.Error("an event given up on was stored again")
	}
	err := h.in(t, s.System(), func(ctx context.Context) error { return h.Inbox.GaveUp(ctx, s.Tenant, h.NewID(), "x", when) })
	if !errors.Is(err, shared.ErrNotFound) {
		t.Errorf("giving up an unknown event: %v", err)
	}
}

func inboxIsolation(t *testing.T, h ReposHarness) {
	a, b := h.NewStore(t), h.NewStore(t)
	h.newAccount(t, a, false)
	h.newAccount(t, b, false)
	h.Deliver(t, a, "evt_a", `{"event":"PAYMENT_RECEIVED"}`)
	ev := h.pending(t, a, 0)[0]
	if n := len(h.pending(t, b, 0)); n != 0 {
		t.Errorf("another store's inbox shows %d events", n)
	}
	calls := map[string]func(ctx context.Context) error{
		"Pending":   func(ctx context.Context) error { _, err := h.Inbox.Pending(ctx, a.Tenant, later, 0); return err },
		"Processed": func(ctx context.Context) error { return h.Inbox.Processed(ctx, a.Tenant, ev.ID, when) },
		"Failed":    func(ctx context.Context) error { return h.Inbox.Failed(ctx, a.Tenant, ev.ID, "x", when) },
		"GaveUp":    func(ctx context.Context) error { return h.Inbox.GaveUp(ctx, a.Tenant, ev.ID, "x", when) },
		"Postpone":  func(ctx context.Context) error { return h.Inbox.Postpone(ctx, a.Tenant, ev.ID, when) },
	}
	for name, call := range calls {
		if err := h.in(t, b.System(), call); err == nil {
			t.Errorf("%s: another store's system scope was served", name)
		}
		if err := h.in(t, a.Page(), call); err == nil {
			t.Errorf("%s: the store page was served", name)
		}
		if err := call(context.Background()); !errors.Is(err, appshared.ErrNoTransaction) {
			t.Errorf("%s outside a transaction: %v", name, err)
		}
	}
}

var reportCases = []reposCase{
	{"the monthly report sums the money accepted per month in the store's zone", reportMonths},
	{"the report is the store's alone and for staff", reportScopes},
}

func reportMonths(t *testing.T, h ReposHarness) {
	s := h.NewStore(t)
	zone := time.FixedZone("BRT", -3*3600)
	ord := h.NewOrder(t, s.Tenant)
	// Three payments and one pending attempt. The first is made at 02:30 UTC
	// on December 1, which is November 30, 23:30 in the store's zone, so it
	// counts in November.
	cases := []struct {
		at      time.Time
		pending bool
		cents   int64
	}{
		{time.Date(2026, 12, 1, 2, 30, 0, 0, time.UTC), false, 40000}, // November 30 in the store's zone
		{time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC), false, 20000}, // December
		{time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC), false, 10000}, // December
		{time.Date(2026, 12, 2, 13, 0, 0, 0, time.UTC), true, 500000}, // pending: not a payment
	}
	for i, c := range cases {
		ch := h.newCharge(t, s, ord, c.cents, c.at)
		a := h.addPix(t, ch, "pay_"+string(rune('a'+i)), c.at)
		if !c.pending {
			if err := ch.MarkToRefund(a.ID()); err != nil {
				t.Fatal(err)
			}
		}
		h.must(t, s.Staff(), func(ctx context.Context) error { return h.Charges.Create(ctx, ch) })
	}
	h.must(t, s.Staff(), func(ctx context.Context) error {
		rows, err := h.Reports.MonthFees(ctx, s.Tenant, time.Date(2026, 11, 1, 0, 0, 0, 0, zone), zone)
		if err != nil {
			return err
		}
		if len(rows) != 2 {
			t.Fatalf("rows = %+v", rows)
		}
		dec, nov := rows[0], rows[1]
		if dec.Month.String() != "2026-12-01" || dec.Payments != 2 || dec.Fee.Cents() != 300 || dec.Received.Cents() != 29700 || dec.FeeReturned.Cents() != 0 {
			t.Errorf("December = %+v", dec)
		}
		if nov.Month.String() != "2026-11-01" || nov.Payments != 1 || nov.Fee.Cents() != 400 || nov.Received.Cents() != 39600 {
			t.Errorf("November = %+v", nov)
		}
		later, err := h.Reports.MonthFees(ctx, s.Tenant, time.Date(2026, 12, 1, 0, 0, 0, 0, zone), zone)
		if err != nil || len(later) != 1 {
			t.Errorf("since December = %d rows, %v", len(later), err)
		}
		return nil
	})
}

func reportScopes(t *testing.T, h ReposHarness) {
	a, b := h.NewStore(t), h.NewStore(t)
	call := func(ctx context.Context) error {
		_, err := h.Reports.MonthFees(ctx, a.Tenant, when, time.UTC)
		return err
	}
	if err := h.in(t, b.Staff(), call); err == nil {
		t.Error("another store's staff was served")
	}
	if err := h.in(t, a.Page(), call); err == nil {
		t.Error("the store page was served")
	}
	if err := call(context.Background()); !errors.Is(err, appshared.ErrNoTransaction) {
		t.Errorf("outside a transaction: %v", err)
	}
	if err := h.in(t, a.Staff(), call); err != nil {
		t.Errorf("staff of the store: %v", err)
	}
}
