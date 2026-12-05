package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/postgres"
	"github.com/bergsantana/encomendo/backend/internal/app/relay"
	appschedule "github.com/bergsantana/encomendo/backend/internal/app/schedule"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

func day(t *testing.T, s string) shared.CivilDate {
	t.Helper()
	d, err := shared.ParseCivilDate(s)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestDue(t *testing.T) {
	t.Parallel()
	// 10:30 UTC on 12-02 is 06:30 in Manaus and 07:30 in São Paulo; 09:30 UTC
	// is 05:30 in Manaus.
	at, early := time.Date(2026, 12, 2, 10, 30, 0, 0, time.UTC), time.Date(2026, 12, 2, 9, 30, 0, 0, time.UTC)
	for name, c := range map[string]struct {
		s    postgres.DueStore
		now  time.Time
		want bool
	}{
		"never checked":      {postgres.DueStore{TimeZone: "America/Manaus"}, at, true},
		"checked yesterday":  {postgres.DueStore{TimeZone: "America/Manaus", CheckedOn: day(t, "2026-12-01")}, at, true},
		"checked today":      {postgres.DueStore{TimeZone: "America/Manaus", CheckedOn: day(t, "2026-12-02")}, at, false},
		"before 06:00 there": {postgres.DueStore{TimeZone: "America/Manaus"}, early, false},
		"an unknown zone":    {postgres.DueStore{TimeZone: "Mars/Olympus"}, at, true},
	} {
		if got := due(c.s, c.now); got != c.want {
			t.Errorf("%s: due = %v, want %v", name, got, c.want)
		}
	}
}

type stores []postgres.DueStore

func (s stores) Active(context.Context) ([]postgres.DueStore, error) { return s, nil }

// WithPendingEvents lists every store of s, for the relay tests.
func (s stores) WithPendingEvents(context.Context, time.Time) ([]shared.TenantID, error) {
	out := make([]shared.TenantID, 0, len(s))
	for _, d := range s {
		out = append(out, d.Tenant)
	}
	return out, nil
}

// scoped records the system scope each call ran in, and fails or panics for
// one store.
type scoped struct {
	seen  []shared.TenantID
	fail  shared.TenantID
	panic shared.TenantID
}

func (c *scoped) run(ctx context.Context) error {
	p, err := authz.RequireSystem(ctx)
	if err != nil {
		return err
	}
	c.seen = append(c.seen, p.TenantID())
	if p.TenantID() == c.panic {
		panic("a stored record no restore expected")
	}
	if p.TenantID() == c.fail {
		return errors.New("boom")
	}
	return nil
}

func (c *scoped) Drain(ctx context.Context) (relay.Drained, error) {
	if err := c.run(ctx); err != nil {
		return relay.Drained{}, err
	}
	return relay.Drained{Published: 1, Errors: []relay.HandlerError{{Event: 7, Name: "order.created", Err: errors.New("smtp down")}}}, nil
}

func (c *scoped) Purge(ctx context.Context) (int64, error) { return 1, c.run(ctx) }

type checks struct {
	seen  []shared.TenantID
	fail  shared.TenantID
	panic shared.TenantID
}

func (c *checks) CheckStore(ctx context.Context) (appschedule.CheckResult, error) {
	p, err := authz.RequireSystem(ctx)
	if err != nil {
		return appschedule.CheckResult{}, err
	}
	c.seen = append(c.seen, p.TenantID())
	if p.TenantID() == c.panic {
		panic("a stored record no restore expected")
	}
	if p.TenantID() == c.fail {
		return appschedule.CheckResult{}, errors.New("boom")
	}
	return appschedule.CheckResult{Ran: true}, nil
}

type fixedClock time.Time

func (c fixedClock) Now() time.Time { return time.Time(c) }

// TestRound_ChecksEachDueStoreInItsOwnScope: each store is checked as its
// own system principal, and one failing never stops the others.
func TestRound_ChecksEachDueStoreInItsOwnScope(t *testing.T) {
	t.Parallel()
	a, b, c := shared.TenantID(shared.NewV7(1, [10]byte{1})), shared.TenantID(shared.NewV7(2, [10]byte{2})), shared.TenantID(shared.NewV7(3, [10]byte{3}))
	list := stores{
		{Tenant: a, TimeZone: "America/Sao_Paulo"},
		{Tenant: b, TimeZone: "America/Sao_Paulo", CheckedOn: day(t, "2026-12-02")},
		{Tenant: c, TimeZone: "America/Sao_Paulo"},
	}
	ck := &checks{fail: a}
	w := worker{stores: list, checker: ck, clock: fixedClock(time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)),
		log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	w.round(context.Background())
	if len(ck.seen) != 2 || ck.seen[0] != a || ck.seen[1] != c {
		t.Errorf("checked %v, want a then c (b was checked today, a's failure stops nothing)", ck.seen)
	}
}

// TestRound_APanicInOneStoreChecksTheRest: a panicking check is logged and
// the stores after it are still checked.
func TestRound_APanicInOneStoreChecksTheRest(t *testing.T) {
	t.Parallel()
	a, b := shared.TenantID(shared.NewV7(1, [10]byte{1})), shared.TenantID(shared.NewV7(2, [10]byte{2}))
	var logs bytes.Buffer
	ck := &checks{panic: a}
	w := worker{stores: stores{{Tenant: a, TimeZone: "America/Sao_Paulo"}, {Tenant: b, TimeZone: "America/Sao_Paulo"}},
		checker: ck, clock: fixedClock(time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)), log: slog.New(slog.NewTextHandler(&logs, nil))}
	w.round(context.Background())
	if len(ck.seen) != 2 || ck.seen[1] != b {
		t.Errorf("checked %v, want a then b", ck.seen)
	}
	if !strings.Contains(logs.String(), "daily check panicked") {
		t.Errorf("the panic was not logged: %s", logs.String())
	}
}

type role string

func (r role) CurrentUser(context.Context) (string, error) {
	if r == "" {
		return "", errors.New("down")
	}
	return string(r), nil
}

func TestCheckRoles(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		app, platform role
		ok            bool
	}{
		"each pool as its role":   {"encomendo_app", "encomendo_platform", true},
		"the URLs swapped":        {"encomendo_platform", "encomendo_app", false},
		"a superuser as the app":  {"postgres", "encomendo_platform", false},
		"the app as the platform": {"encomendo_app", "encomendo_app", false},
		"a pool that fails":       {"encomendo_app", "", false},
	} {
		if err := checkRoles(context.Background(), c.app, c.platform); (err == nil) != c.ok {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

// TestRelayRound_DrainsEachStoreInItsOwnScope: every store with due events
// is drained as its own system principal; a failure or a panic in one
// stops none of the others; handler errors are logged by event, not payload.
func TestRelayRound_DrainsEachStoreInItsOwnScope(t *testing.T) {
	t.Parallel()
	a, b, c := shared.TenantID(shared.NewV7(1, [10]byte{1})), shared.TenantID(shared.NewV7(2, [10]byte{2})), shared.TenantID(shared.NewV7(3, [10]byte{3}))
	var logs bytes.Buffer
	r := &scoped{fail: a, panic: b}
	w := worker{stores: stores{{Tenant: a}, {Tenant: b}, {Tenant: c}}, relay: r,
		clock: fixedClock(time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)), log: slog.New(slog.NewTextHandler(&logs, nil))}
	w.relayRound(context.Background())
	if len(r.seen) != 3 || r.seen[2] != c {
		t.Errorf("drained %v, want a, b and c", r.seen)
	}
	for _, want := range []string{"outbox relay panicked", "event=7", "name=order.created"} {
		if !strings.Contains(logs.String(), want) {
			t.Errorf("the logs lack %q: %s", want, logs.String())
		}
	}
	if strings.Contains(logs.String(), "a stored record") {
		t.Errorf("the panic's value was logged: %s", logs.String())
	}
}

// TestRound_PurgesEachCheckedStore: after its daily check, each due store
// runs every purge in its own scope.
func TestRound_PurgesEachCheckedStore(t *testing.T) {
	t.Parallel()
	a, b := shared.TenantID(shared.NewV7(1, [10]byte{1})), shared.TenantID(shared.NewV7(2, [10]byte{2}))
	audit, outbox := &scoped{}, &scoped{fail: a}
	w := worker{stores: stores{{Tenant: a, TimeZone: "America/Sao_Paulo"}, {Tenant: b, TimeZone: "America/Sao_Paulo", CheckedOn: day(t, "2026-12-02")}},
		checker: &checks{}, purgers: map[string]purger{"audit": audit, "outbox": outbox},
		clock: fixedClock(time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)), log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	w.round(context.Background())
	if len(audit.seen) != 1 || audit.seen[0] != a || len(outbox.seen) != 1 {
		t.Errorf("purged audit %v and outbox %v, want store a only (b was checked today)", audit.seen, outbox.seen)
	}
}

// TestRound_APanickingPurgeStopsNoOtherPurge: a purge's panic is logged by
// its type only, and the store's other purge still runs.
func TestRound_APanickingPurgeStopsNoOtherPurge(t *testing.T) {
	t.Parallel()
	a := shared.TenantID(shared.NewV7(1, [10]byte{1}))
	var logs bytes.Buffer
	audit, outbox := &scoped{panic: a}, &scoped{}
	w := worker{stores: stores{{Tenant: a, TimeZone: "America/Sao_Paulo"}},
		checker: &checks{}, purgers: map[string]purger{"audit": audit, "outbox": outbox},
		clock: fixedClock(time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)), log: slog.New(slog.NewTextHandler(&logs, nil))}
	w.round(context.Background())
	if len(audit.seen) != 1 || len(outbox.seen) != 1 {
		t.Errorf("purged audit %v and outbox %v, want both once", audit.seen, outbox.seen)
	}
	if !strings.Contains(logs.String(), "purge panicked") || strings.Contains(logs.String(), "a stored record") {
		t.Errorf("want the panic logged by its type only: %s", logs.String())
	}
}

type notifier struct{ got, paid []shared.OrderID }

func (n *notifier) StoreOrderPlaced(_ context.Context, id shared.OrderID) error {
	n.got = append(n.got, id)
	return nil
}

func (n *notifier) StoreOrderPaid(_ context.Context, id shared.OrderID) error {
	n.paid = append(n.paid, id)
	return nil
}

func TestOrderCreated_OnlyStorePageOrdersAreNoticed(t *testing.T) {
	t.Parallel()
	n := &notifier{}
	h := handlers(n, newReleaser(), nil)["order.created"]
	id := shared.OrderID(shared.NewV7(1, [10]byte{4}))
	for name, payload := range map[string]string{
		"a staff order":      `{"order":"` + id.String() + `","origin":"admin"}`,
		"an event before M8": `{"order":"` + id.String() + `"}`,
		"a store page order": `{"order":"` + id.String() + `","origin":"store"}`,
	} {
		if err := h(context.Background(), []byte(payload)); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	if len(n.got) != 1 || n.got[0] != id {
		t.Errorf("noticed %v, want only the store page order", n.got)
	}
	for _, bad := range []string{`not json`, `{"order":"nope","origin":"store"}`} {
		if err := h(context.Background(), []byte(bad)); err == nil {
			t.Errorf("payload %s: no error", bad)
		}
	}
}
