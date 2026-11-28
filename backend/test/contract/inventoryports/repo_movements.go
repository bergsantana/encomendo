package inventoryports

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/inventory"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

var movementCases = []repoCase{
	{"a level is the sum of the movements", levelIsTheSum},
	{"a level counts active reservations only", levelCountsActiveOnly},
	{"LockLevels answers what Levels does, and leaves unknown ids out", lockLevelsMatchLevels},
	{"a movement keeps every field", movementRoundTrip},
	{"InsertMovements raises the version once per stock item and call", insertRaisesVersion},
	{"InsertMovements is all or none", insertIsAllOrNone},
	{"a taken movement id is a conflict", movementIDTaken},
	{"Movements pages newest first and resumes from the cursor", movementsPage},
	{"MovementsOfCount returns what one Contagem wrote, in order", movementsOfCount},
	{"a rolled back transaction keeps no movement", movementRollback},
}

func levelIsTheSum(t *testing.T, h RepositoryHarness) {
	s := h.NewStore(t)
	si := h.stockItem(t, s)
	if l := h.level(t, s, si.ID()); l != (inventory.Level{}) {
		t.Errorf("a stock item with nothing moved has level %+v, want zero", l)
	}
	h.entry(t, s, si.ID(), 5, epoch)
	h.entry(t, s, si.ID(), 2, epoch.Add(time.Minute))
	adj, err := inventory.NewAdjustment(inventory.AdjustmentSpec{
		MovementSpec: h.spec(s, si.ID(), epoch.Add(2*time.Minute)), Level: inventory.Level{OnHand: 7}, NewOnHand: 4, Reason: inventory.ReasonLoss,
	})
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := inventory.NewReceipt(h.spec(s, si.ID(), epoch.Add(3*time.Minute)), 10)
	if err != nil {
		t.Fatal(err)
	}
	h.in(t, s, func(ctx context.Context) error {
		return h.Repo.InsertMovements(ctx, s.Tenant, []inventory.Movement{adj, receipt})
	})
	if l := h.level(t, s, si.ID()); l.OnHand != 14 || l.Reserved != 0 {
		t.Errorf("level = %+v, want 5 + 2 - 3 + 10 = 14 on hand", l)
	}
	// Another stock item's movements do not count.
	other := h.stockItem(t, s)
	h.entry(t, s, other.ID(), 100, epoch)
	if l := h.level(t, s, si.ID()); l.OnHand != 14 {
		t.Errorf("level = %+v after another item's entry", l)
	}
}

func levelCountsActiveOnly(t *testing.T, h RepositoryHarness) {
	s := h.NewStore(t)
	si := h.stockItem(t, s)
	h.entry(t, s, si.ID(), 9, epoch)
	order := h.NewOrder(t, s.Tenant)
	a, b, c := shared.OrderItemID(h.NewID()), shared.OrderItemID(h.NewID()), shared.OrderItemID(h.NewID())
	h.reserve(t, s, si.ID(), order, a, 2)
	released := h.reserve(t, s, si.ID(), order, b, 3)
	consumed := h.reserve(t, s, si.ID(), order, c, 4)
	if l := h.level(t, s, si.ID()); l != (inventory.Level{OnHand: 9, Reserved: 9}) {
		t.Fatalf("level = %+v, want 9 on hand and 2 + 3 + 4 reserved", l)
	}
	if err := released.Release(epoch.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	m, err := consumed.Consume(9, h.spec(s, si.ID(), epoch.Add(time.Minute)))
	if err != nil {
		t.Fatal(err)
	}
	h.in(t, s, func(ctx context.Context) error {
		if err := h.Repo.UpdateReservation(ctx, released); err != nil {
			return err
		}
		if err := h.Repo.UpdateReservation(ctx, consumed); err != nil {
			return err
		}
		return h.Repo.InsertMovements(ctx, s.Tenant, []inventory.Movement{m})
	})
	if l := h.level(t, s, si.ID()); l != (inventory.Level{OnHand: 5, Reserved: 2}) {
		t.Errorf("level = %+v, want 5 on hand (9 - 4 consumed) and 2 reserved: closed reservations do not count", l)
	}
}

func lockLevelsMatchLevels(t *testing.T, h RepositoryHarness) {
	s := h.NewStore(t)
	a, b := h.stockItem(t, s), h.stockItem(t, s)
	h.entry(t, s, a.ID(), 3, epoch)
	ghost := shared.StockItemID(h.NewID())
	ids := []shared.StockItemID{a.ID(), b.ID(), ghost}
	h.in(t, s, func(ctx context.Context) error {
		plain, err := h.Repo.Levels(ctx, s.Tenant, ids)
		if err != nil {
			return err
		}
		locked, err := h.Repo.LockLevels(ctx, s.Tenant, ids)
		if err != nil {
			return err
		}
		sameRecord(t, "LockLevels", locked, plain)
		if _, ok := locked[ghost]; ok || len(locked) != 2 || locked[a.ID()].OnHand != 3 {
			t.Errorf("LockLevels = %+v, want the two stock items that exist", locked)
		}
		return nil
	})
}

func movementRoundTrip(t *testing.T, h RepositoryHarness) {
	s := h.NewStore(t)
	si := h.stockItem(t, s)
	order := h.NewOrder(t, s.Tenant)
	orderItem := shared.OrderItemID(h.NewID())
	h.entry(t, s, si.ID(), 5, epoch)
	r := h.reserve(t, s, si.ID(), order, orderItem, 2)
	count := h.NewID()
	spec := h.spec(s, si.ID(), epoch.Add(time.Minute))
	spec.Note, spec.Ref, spec.Count = "contado na estante", "P-0231", count
	adj, err := inventory.NewAdjustment(inventory.AdjustmentSpec{MovementSpec: spec, Level: inventory.Level{OnHand: 5, Reserved: 2}, NewOnHand: 3, Reason: inventory.ReasonCount})
	if err != nil {
		t.Fatal(err)
	}
	cons, err := r.Consume(5, func() inventory.MovementSpec {
		sp := h.spec(s, si.ID(), epoch.Add(2*time.Minute))
		sp.Ref = "P-0231"
		return sp
	}())
	if err != nil {
		t.Fatal(err)
	}
	h.in(t, s, func(ctx context.Context) error {
		return h.Repo.InsertMovements(ctx, s.Tenant, []inventory.Movement{adj, cons})
	})
	var got []inventory.Movement
	h.in(t, s, func(ctx context.Context) error {
		page, err := h.Repo.Movements(ctx, s.Tenant, si.ID(), shared.PageRequest{})
		got = page.Items
		return err
	})
	if len(got) != 3 {
		t.Fatalf("Movements = %d, want 3", len(got))
	}
	sameRecord(t, "the consumption", got[0].Record(), cons.Record())
	sameRecord(t, "the adjustment", got[1].Record(), adj.Record())
	if rec := got[1].Record(); rec.Count != count || rec.Reason != inventory.ReasonCount || rec.Quantity != -2 || rec.By != s.User {
		t.Errorf("adjustment record = %+v", rec)
	}
	if rec := got[0].Record(); rec.Order != order || rec.OrderItem != orderItem {
		t.Errorf("consumption record = %+v, want the order and order item it consumed", rec)
	}
}

func insertRaisesVersion(t *testing.T, h RepositoryHarness) {
	s := h.NewStore(t)
	a, b := h.stockItem(t, s), h.stockItem(t, s)
	m1, err := inventory.NewEntry(h.spec(s, a.ID(), epoch), 1)
	if err != nil {
		t.Fatal(err)
	}
	m2, err := inventory.NewEntry(h.spec(s, a.ID(), epoch.Add(time.Second)), 1)
	if err != nil {
		t.Fatal(err)
	}
	h.in(t, s, func(ctx context.Context) error {
		return h.Repo.InsertMovements(ctx, s.Tenant, []inventory.Movement{m1, m2})
	})
	if got := h.stored(t, s, a.ID()).Version(); got != 2 {
		t.Errorf("version after one call of two movements = %d, want 2: once per call", got)
	}
	if got := h.stored(t, s, b.ID()).Version(); got != 1 {
		t.Errorf("the other stock item's version = %d, want 1", got)
	}
	// A reservation never raises it: only the count and its movements do.
	h.reserve(t, s, a.ID(), h.NewOrder(t, s.Tenant), shared.OrderItemID(h.NewID()), 1)
	if got := h.stored(t, s, a.ID()).Version(); got != 2 {
		t.Errorf("version after a reservation = %d, want 2", got)
	}
}

func insertIsAllOrNone(t *testing.T, h RepositoryHarness) {
	s := h.NewStore(t)
	a := h.stockItem(t, s)
	good, err := inventory.NewEntry(h.spec(s, a.ID(), epoch), 4)
	if err != nil {
		t.Fatal(err)
	}
	bad, err := inventory.NewEntry(h.spec(s, shared.StockItemID(h.NewID()), epoch), 4)
	if err != nil {
		t.Fatal(err)
	}
	err = h.try(s.Scope(), func(ctx context.Context) error {
		return h.Repo.InsertMovements(ctx, s.Tenant, []inventory.Movement{good, bad})
	})
	if !errors.Is(err, inventory.ErrStockItemNotFound) {
		t.Errorf("a movement of an unknown stock item = %v, want ErrStockItemNotFound", err)
	}
	if l := h.level(t, s, a.ID()); l.OnHand != 0 {
		t.Errorf("level = %+v: the good movement was stored without the bad one", l)
	}
	if got := h.stored(t, s, a.ID()).Version(); got != 1 {
		t.Errorf("version = %d, want 1: a refused call raises nothing", got)
	}
}

func movementIDTaken(t *testing.T, h RepositoryHarness) {
	s := h.NewStore(t)
	a := h.stockItem(t, s)
	m := h.entry(t, s, a.ID(), 1, epoch)
	err := h.try(s.Scope(), func(ctx context.Context) error {
		return h.Repo.InsertMovements(ctx, s.Tenant, []inventory.Movement{m})
	})
	if !errors.Is(err, shared.ErrConflict) {
		t.Errorf("a taken movement id = %v, want a conflict", err)
	}
	if l := h.level(t, s, a.ID()); l.OnHand != 1 {
		t.Errorf("level = %+v, want 1", l)
	}
}

func movementsPage(t *testing.T, h RepositoryHarness) {
	s := h.NewStore(t)
	a := h.stockItem(t, s)
	other := h.stockItem(t, s)
	var want []shared.MovementID
	for i := range 4 {
		want = append([]shared.MovementID{h.entry(t, s, a.ID(), 1, epoch.Add(time.Duration(i)*time.Minute)).ID()}, want...)
	}
	// Two movements at the same instant: ties go by id, newest first.
	tie1 := h.entry(t, s, a.ID(), 1, epoch.Add(10*time.Minute)).ID()
	tie2 := h.entry(t, s, a.ID(), 1, epoch.Add(10*time.Minute)).ID()
	want = append([]shared.MovementID{tie2, tie1}, want...)
	h.entry(t, s, other.ID(), 1, epoch.Add(20*time.Minute))

	var got []shared.MovementID
	cursor, pages := "", 0
	for {
		p, err := shared.NewPageRequest(cursor, 2)
		if err != nil {
			t.Fatal(err)
		}
		h.in(t, s, func(ctx context.Context) error {
			page, err := h.Repo.Movements(ctx, s.Tenant, a.ID(), p)
			for _, m := range page.Items {
				got = append(got, m.ID())
			}
			cursor = page.NextCursor
			return err
		})
		if pages++; cursor == "" || pages > 5 {
			break
		}
	}
	if pages != 3 || len(got) != len(want) {
		t.Fatalf("read %d movements in %d pages, want %d in 3", len(got), pages, len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("movement %d = %s, want %s: newest first, ties by id descending", i, got[i], want[i])
		}
	}
	bad, err := shared.NewPageRequest("not a cursor", 2)
	if err != nil {
		t.Fatal(err)
	}
	err = h.try(s.Scope(), func(ctx context.Context) error {
		_, err := h.Repo.Movements(ctx, s.Tenant, a.ID(), bad)
		return err
	})
	var v *shared.ValidationError
	if !errors.As(err, &v) || v.Fields[0].Field != "cursor" {
		t.Errorf("a cursor the repository did not issue = %v, want a validation error on cursor", err)
	}
}

func movementsOfCount(t *testing.T, h RepositoryHarness) {
	s := h.NewStore(t)
	a, b := h.stockItem(t, s), h.stockItem(t, s)
	count, otherCount := h.NewID(), h.NewID()
	adjust := func(item shared.StockItemID, from, to int, id shared.ID, at time.Time) inventory.Movement {
		spec := h.spec(s, item, at)
		spec.Count = id
		m, err := inventory.NewAdjustment(inventory.AdjustmentSpec{MovementSpec: spec, Level: inventory.Level{OnHand: from}, NewOnHand: to, Reason: inventory.ReasonCount})
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	first, second, elsewhere := adjust(a.ID(), 5, 3, count, epoch), adjust(b.ID(), 1, 4, count, epoch.Add(time.Second)), adjust(a.ID(), 3, 1, otherCount, epoch.Add(2*time.Second))
	h.entry(t, s, a.ID(), 5, epoch) // an entry carries no count
	h.in(t, s, func(ctx context.Context) error {
		return h.Repo.InsertMovements(ctx, s.Tenant, []inventory.Movement{first, second})
	})
	h.in(t, s, func(ctx context.Context) error {
		return h.Repo.InsertMovements(ctx, s.Tenant, []inventory.Movement{elsewhere})
	})
	h.in(t, s, func(ctx context.Context) error {
		got, err := h.Repo.MovementsOfCount(ctx, s.Tenant, count)
		if err != nil || len(got) != 2 || got[0].ID() != first.ID() || got[1].ID() != second.ID() {
			t.Errorf("MovementsOfCount = %v, %v, want the two it wrote, in order", got, err)
		}
		if none, err := h.Repo.MovementsOfCount(ctx, s.Tenant, h.NewID()); err != nil || len(none) != 0 {
			t.Errorf("MovementsOfCount of a count that wrote nothing = %v, %v", none, err)
		}
		if none, err := h.Repo.MovementsOfCount(ctx, s.Tenant, shared.ID{}); err != nil || len(none) != 0 {
			t.Errorf("MovementsOfCount of the zero id = %v, %v, want none: an entry has no count", none, err)
		}
		return nil
	})
}

func movementRollback(t *testing.T, h RepositoryHarness) {
	s := h.NewStore(t)
	a := h.stockItem(t, s)
	m, err := inventory.NewEntry(h.spec(s, a.ID(), epoch), 3)
	if err != nil {
		t.Fatal(err)
	}
	boom := errors.New("boom")
	err = h.try(s.Scope(), func(ctx context.Context) error {
		if err := h.Repo.InsertMovements(ctx, s.Tenant, []inventory.Movement{m}); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("the transaction answered %v, want the rollback's error", err)
	}
	if l := h.level(t, s, a.ID()); l.OnHand != 0 {
		t.Errorf("level = %+v: a rolled back movement was kept", l)
	}
	if got := h.stored(t, s, a.ID()).Version(); got != 1 {
		t.Errorf("version = %d, want 1", got)
	}
}
