//go:build integration

package postgres_test

import (
	"context"
	"testing"
	"time"

	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/catalog"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/workflow"
	"github.com/bergsantana/encomendo/backend/internal/testkit"
	"github.com/bergsantana/encomendo/backend/test/integration/pgtest"
)

// insertInHouse stores an order numbered n with one in-house item per
// quantity, changed by change (nil for none): the number is the caller's, so
// a test can insert out of order.
func (e *orderEnv) insertInHouse(n order.Number, quantities []int, change func(*order.Record)) *order.Order {
	e.t.Helper()
	b := testkit.NewOrder()
	for _, q := range quantities {
		b = b.WithItem(testkit.ItemOpts{Mode: catalog.ModeInHouse, Quantity: q, LeadDays: 3})
	}
	spec := b.Spec(e.t)
	spec.Tenant, spec.Customer, spec.Workflow, spec.Number = e.tenant, e.customer, e.wf, n
	spec.Tracking = shared.SecretHash(pgtest.RandomHash())
	by, err := shared.NewBackofficePrincipal(e.user, e.tenant, shared.RoleOwner)
	if err != nil {
		e.t.Fatal(err)
	}
	spec.By = by
	o, err := order.New(spec)
	if err != nil {
		e.t.Fatal(err)
	}
	if change != nil {
		r := o.Record()
		change(&r)
		if o, err = order.Restore(r, e.wf); err != nil {
			e.t.Fatal(err)
		}
	}
	e.must(e.staff(), func(ctx context.Context) error { return e.repo.Insert(ctx, o) })
	return o
}

func (e *orderEnv) releasedOn(day string) func(*order.Record) {
	return func(r *order.Record) {
		d, err := shared.ParseCivilDate(day)
		if err != nil {
			e.t.Fatal(err)
		}
		r.ReleaseDate, r.ReleasedBy = d, e.user
		r.StatusKey = e.statusIn(workflow.PhaseSourcing).Key
	}
}

func (e *orderEnv) statusIn(p workflow.Phase) workflow.Status {
	for _, s := range e.wf.Statuses() {
		if s.Phase == p {
			return s
		}
	}
	e.t.Fatalf("the workflow has no status in phase %s", p)
	return workflow.Status{}
}

func (e *orderEnv) queue(beforeDeposit bool) []apporder.QueuedItem {
	e.t.Helper()
	var got []apporder.QueuedItem
	e.must(e.staff(), func(ctx context.Context) error {
		var err error
		got, err = e.repo.InHouseQueue(ctx, e.tenant, beforeDeposit)
		return err
	})
	return got
}

func queuedItems(o *order.Order) []apporder.QueuedItem {
	var out []apporder.QueuedItem
	for _, l := range o.Record().Lines {
		for _, it := range l.Items {
			out = append(out, apporder.QueuedItem{Order: o.ID(), Item: it.ID, Units: it.Snapshot.Quantity})
		}
	}
	return out
}

// Orders released on the same day queue by order number, then by the item's
// position in the order, whatever the order they were stored in.
func TestOrdersRepository_InHouseQueueSortsEqualReleaseDatesByNumberThenPosition(t *testing.T) {
	e := newOrderEnv(t)
	third := e.insertInHouse(3, []int{1}, e.releasedOn("2026-12-02"))
	first := e.insertInHouse(1, []int{2, 4, 6}, e.releasedOn("2026-12-02"))
	second := e.insertInHouse(2, []int{3, 5}, e.releasedOn("2026-12-02"))
	earlier := e.insertInHouse(4, []int{7}, e.releasedOn("2026-12-01"))

	var want []apporder.QueuedItem
	for _, o := range []*order.Order{earlier, first, second, third} {
		want = append(want, queuedItems(o)...)
	}
	got := e.queue(false)
	if len(got) != len(want) {
		t.Fatalf("queue = %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("queue[%d] = %+v, want %+v", i, got[i], want[i])
		}
	}
}

// An order not released counts from its creation day in the store's time
// zone (America/Sao_Paulo by default), not in UTC: 02:00 UTC on the 2nd is
// still the 1st at the store.
func TestOrdersRepository_InHouseQueueCountsAnUnreleasedOrderFromItsDayInTheStoresZone(t *testing.T) {
	e := newOrderEnv(t)
	released := e.insertInHouse(2, []int{1}, e.releasedOn("2026-12-01"))
	unreleased := e.insertInHouse(1, []int{1}, func(r *order.Record) {
		r.StatusKey = e.statusIn(workflow.PhaseSourcing).Key
		r.CreatedAt = time.Date(2026, 12, 2, 2, 0, 0, 0, time.UTC)
	})

	got := e.queue(true)
	want := append(queuedItems(unreleased), queuedItems(released)...)
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("queue = %+v, want %+v", got, want)
	}
	if only := e.queue(false); len(only) != 1 || only[0] != queuedItems(released)[0] {
		t.Errorf("queue without purchases before the deposit = %+v, want the released order only", only)
	}
}
