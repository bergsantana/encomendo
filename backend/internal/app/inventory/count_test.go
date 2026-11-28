package inventory_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	appinventory "github.com/bergsantana/encomendo/backend/internal/app/inventory"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/inventory"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// line is a counted row at the version the view was read.
func line(s appinventory.StockItemView, counted int) appinventory.CountLineInput {
	return appinventory.CountLineInput{StockItem: s.ID, Counted: counted, Version: s.Version}
}

func TestCount_WritesOneAdjustmentPerDifference(t *testing.T) {
	w := newWorld(t)
	a, b, c := w.entry(w.luva, 5), w.entry(w.capacete, 4, w.m), w.entry(w.capacete, 2, w.g)
	got, err := w.svc.Count(w.ctx(w.admin), appinventory.CountInput{
		Lines: []appinventory.CountLineInput{line(a, 3), line(b, 4), line(c, 6)}, Idempotency: w.key(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Items) != 2 || got.Items[0].ID != a.ID || got.Items[0].OnHand != 3 || got.Items[1].ID != c.ID || got.Items[1].OnHand != 6 {
		t.Errorf("answer = %+v, want the two rows that differed, as counted", got.Items)
	}
	if n := len(w.movements(b.ID)); n != 1 {
		t.Errorf("the row with no difference got %d movements, want only its entry", n)
	}
	m := w.movements(a.ID)[0]
	if m.Kind != inventory.MoveAdjustment || m.Reason != inventory.ReasonCount || m.Quantity != -2 {
		t.Errorf("movement = %+v, want a count adjustment of -2", m)
	}
}

func TestCount_ConflictWhenMoved(t *testing.T) {
	w := newWorld(t)
	a, b := w.entry(w.luva, 5), w.entry(w.capacete, 4, w.m)
	// The caller read both; then a sale of b moves it.
	w.entry(w.capacete, 1, w.m)
	_, err := w.svc.Count(w.ctx(w.owner), appinventory.CountInput{
		Lines: []appinventory.CountLineInput{line(a, 1), line(b, 1)}, Idempotency: w.key(),
	})
	if !errors.Is(err, appinventory.ErrStockMoved) || !errors.Is(err, shared.ErrConflict) {
		t.Fatalf("Count = %v, want ErrStockMoved, a conflict", err)
	}
	var moved *appinventory.StockMoved
	if !errors.As(err, &moved) || !slices.Equal(moved.IDs, []shared.StockItemID{b.ID}) {
		t.Errorf("moved ids = %+v, want only %s", moved, b.ID)
	}
	if got := w.view(a.ID); got.OnHand != 5 {
		t.Errorf("the row that did not move was counted anyway: %d on hand", got.OnHand)
	}
	// Reading again makes it work.
	b = w.view(b.ID)
	if _, err := w.svc.Count(w.ctx(w.owner), appinventory.CountInput{Lines: []appinventory.CountLineInput{line(a, 1), line(b, 1)}, Idempotency: w.key()}); err != nil {
		t.Errorf("Count after reading again = %v", err)
	}
}

func TestCount_Refusals(t *testing.T) {
	w := newWorld(t)
	a := w.entry(w.luva, 5)
	order, items := w.orderItems(1)
	w.hold(order, req(items[0], w.luva, 4))
	a = w.view(a.ID)
	ctx := w.ctx(w.owner)

	_, err := w.svc.Count(ctx, appinventory.CountInput{Lines: []appinventory.CountLineInput{line(a, 3)}, Idempotency: w.key()})
	var v *shared.ValidationError
	if !isValidation(err, "lines[0].counted") || !errors.As(err, &v) || !strings.Contains(v.Fields[0].Message, "Luva tem 4 reservado para pedidos") {
		t.Errorf("a count below the reserved = %v, want the row's message naming Luva", err)
	}
	if _, err := w.svc.Count(ctx, appinventory.CountInput{Lines: []appinventory.CountLineInput{line(a, 5), line(a, 5)}, Idempotency: w.key()}); !isValidation(err, "lines[1].stockItemId") {
		t.Errorf("a row twice = %v", err)
	}
	if _, err := w.svc.Count(ctx, appinventory.CountInput{Idempotency: w.key()}); !isValidation(err, "lines") {
		t.Errorf("no rows = %v", err)
	}
	unknown := appinventory.CountLineInput{StockItem: shared.StockItemID(w.id()), Counted: 1}
	if _, err := w.svc.Count(ctx, appinventory.CountInput{Lines: []appinventory.CountLineInput{unknown}, Idempotency: w.key()}); !errors.Is(err, inventory.ErrStockItemNotFound) {
		t.Errorf("an unknown stock item = %v", err)
	}
	if _, err := w.svc.Count(ctx, appinventory.CountInput{Lines: []appinventory.CountLineInput{line(a, 3)}}); !errors.Is(err, appinventory.ErrIdempotencyKeyRequired) {
		t.Errorf("no key = %v", err)
	}
	if got := w.view(a.ID); got.OnHand != 5 {
		t.Errorf("a refused count changed the stock to %d", got.OnHand)
	}
}

func TestCount_Replay(t *testing.T) {
	w := newWorld(t)
	a, b := w.entry(w.luva, 5), w.entry(w.capacete, 4, w.m)
	k := w.key()
	in := appinventory.CountInput{Lines: []appinventory.CountLineInput{line(a, 3), line(b, 4)}, Idempotency: k}
	first, err := w.svc.Count(w.ctx(w.owner), in)
	if err != nil || len(first.Items) != 1 {
		t.Fatalf("Count = %+v, %v", first, err)
	}
	// The stock moves on; the retry answers the items the count adjusted, as they are now.
	if _, err := w.svc.Entry(w.ctx(w.owner), appinventory.EntryInput{Item: w.luva.ID, Quantity: 10, Idempotency: w.key()}); err != nil {
		t.Fatal(err)
	}
	again, err := w.svc.Count(w.ctx(w.owner), in)
	if err != nil {
		t.Fatalf("replay: %v", err)
	}
	if len(again.Items) != 1 || again.Items[0].ID != a.ID || again.Items[0].OnHand != 13 {
		t.Errorf("replay = %+v, want the adjusted item as it is now (13 on hand)", again.Items)
	}
	if n := len(w.movements(a.ID)); n != 3 {
		t.Errorf("movements = %d, want the entry, the adjustment and the later entry only", n)
	}
	other := in
	other.Idempotency.RequestHash = [32]byte{77}
	if _, err := w.svc.Count(w.ctx(w.owner), other); !errors.Is(err, appshared.ErrIdempotencyKeyReused) {
		t.Errorf("the same key with another request = %v", err)
	}
	if _, err := w.svc.Count(w.ctx(w.staff), in); !errors.Is(err, shared.ErrForbidden) {
		t.Errorf("replay by someone without inventory:adjust = %v, want a refusal", err)
	}
}

func TestCount_ReplayOfACountThatChangedNothing(t *testing.T) {
	w := newWorld(t)
	a := w.entry(w.luva, 5)
	in := appinventory.CountInput{Lines: []appinventory.CountLineInput{line(a, 5)}, Idempotency: w.key()}
	for range 2 {
		got, err := w.svc.Count(w.ctx(w.owner), in)
		if err != nil || len(got.Items) != 0 {
			t.Fatalf("Count = %+v, %v, want no items", got, err)
		}
	}
	// The key is remembered, so a different request under it is refused.
	other := in
	other.Idempotency.RequestHash = [32]byte{5}
	if _, err := w.svc.Count(w.ctx(w.owner), other); !errors.Is(err, appshared.ErrIdempotencyKeyReused) {
		t.Errorf("another request under the key = %v", err)
	}
}

func TestStockMoved_NamesHowManyMoved(t *testing.T) {
	err := &appinventory.StockMoved{IDs: []shared.StockItemID{{1}, {2}}}
	if !errors.Is(err, appinventory.ErrStockMoved) || !strings.Contains(err.Error(), "2 stock item(s)") {
		t.Errorf("error = %q", err)
	}
}

func TestCount_LocksInIDOrder(t *testing.T) {
	w := newWorld(t)
	a, b := w.entry(w.luva, 5), w.entry(w.capacete, 4, w.m)
	// Rows asked in the reverse order of the ids still lock in id order.
	rows := []appinventory.CountLineInput{line(b, 1), line(a, 1)}
	if _, err := w.svc.Count(w.ctx(w.owner), appinventory.CountInput{Lines: rows, Idempotency: w.key()}); err != nil {
		t.Fatal(err)
	}
	locks := w.repo.Locks()
	last := locks[len(locks)-1]
	if len(last) != 2 || last[0].String() > last[1].String() {
		t.Errorf("locked %v, want ids in ascending order", last)
	}
}
