package stockports

import (
	"context"
	"errors"
	"testing"

	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Harness is a StockReserver with what the suite needs to drive it.
type Harness struct {
	Reserver apporder.StockReserver
	Tx       appshared.TxManager
	// Context returns a staff caller's context in a fresh store, as an
	// order write runs (order:write).
	Context func(t *testing.T) context.Context
	// NewItem returns a catalog item of origin Estoque in ctx's store.
	NewItem func(t *testing.T, ctx context.Context) shared.ItemID
	// Stock puts units of item with choices on the shelf (an Entrada).
	Stock func(t *testing.T, ctx context.Context, item shared.ItemID, choices []shared.ChoiceID, units int)
	// NewOrderItem returns an order with n items, in ctx's store.
	NewOrderItem func(t *testing.T, ctx context.Context, n int) (shared.OrderID, []shared.OrderItemID)
	// NewChoice returns a choice id of an option that splits stock.
	NewChoice func() shared.ChoiceID
}

func within[T any](ctx context.Context, t *testing.T, h Harness, fn func(context.Context) (T, error)) T {
	t.Helper()
	var out T
	if err := h.Tx.WithinTx(ctx, func(ctx context.Context) error {
		var err error
		out, err = fn(ctx)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

// Run runs the StockReserver contract against the harnesses newHarness
// makes, one per case.
func Run(t *testing.T, newHarness func(t *testing.T) Harness) {
	for _, c := range []struct {
		name string
		run  func(*testing.T, func(*testing.T) Harness)
	}{
		{"Available counts requests of one item together and holds nothing", case1},
		{"Hold is whole or nothing, by item and choices", case2},
		{"Hold keeps what it asks again, releases what it no longer asks", case3},
		{"Consume takes held units off the shelf, once", case4},
		{"WriteOff keeps the hold while the shelf covers it, else releases", case5},
		{"a failed transaction keeps nothing", case6},
		{"a Visualizador reads what is available but holds nothing", case7},
	} {
		t.Run(c.name, func(t *testing.T) { c.run(t, newHarness) })
	}
}

func case1(t *testing.T, newHarness func(t *testing.T) Harness) {
	h := newHarness(t)
	ctx := h.Context(t)
	item := h.NewItem(t, ctx)
	h.Stock(t, ctx, item, nil, 3)
	_, items := h.NewOrderItem(t, ctx, 2)
	got := within(ctx, t, h, func(ctx context.Context) ([]bool, error) {
		return h.Reserver.Available(ctx, []apporder.StockRequest{
			{Item: items[0], CatalogItem: item, Quantity: 2}, {Item: items[1], CatalogItem: item, Quantity: 2},
		})
	})
	if len(got) != 2 || !got[0] || got[1] {
		t.Errorf("Available = %v, want [true false]: 2 + 2 is more than 3", got)
	}
	again := within(ctx, t, h, func(ctx context.Context) ([]bool, error) {
		return h.Reserver.Available(ctx, []apporder.StockRequest{{Item: items[1], CatalogItem: item, Quantity: 3}})
	})
	if !again[0] {
		t.Error("Available held something: 3 are still free")
	}

}

func case2(t *testing.T, newHarness func(t *testing.T) Harness) {
	h := newHarness(t)
	ctx := h.Context(t)
	item, m := h.NewItem(t, ctx), h.NewChoice()
	h.Stock(t, ctx, item, []shared.ChoiceID{m}, 2)
	order, items := h.NewOrderItem(t, ctx, 3)
	got := within(ctx, t, h, func(ctx context.Context) ([]bool, error) {
		return h.Reserver.Hold(ctx, order, []apporder.StockRequest{
			{Item: items[0], CatalogItem: item, Choices: []shared.ChoiceID{m}, Quantity: 2},
			{Item: items[1], CatalogItem: item, Choices: []shared.ChoiceID{m}, Quantity: 1},
			{Item: items[2], CatalogItem: item, Quantity: 1}, // other choices: nothing stocked
		})
	})
	if len(got) != 3 || !got[0] || got[1] || got[2] {
		t.Errorf("Hold = %v, want [true false false]", got)
	}

}

func case3(t *testing.T, newHarness func(t *testing.T) Harness) {
	h := newHarness(t)
	ctx := h.Context(t)
	item := h.NewItem(t, ctx)
	h.Stock(t, ctx, item, nil, 3)
	order, items := h.NewOrderItem(t, ctx, 2)
	a := apporder.StockRequest{Item: items[0], CatalogItem: item, Quantity: 2}
	b := apporder.StockRequest{Item: items[1], CatalogItem: item, Quantity: 1}
	within(ctx, t, h, func(ctx context.Context) ([]bool, error) {
		return h.Reserver.Hold(ctx, order, []apporder.StockRequest{a, b})
	})
	got := within(ctx, t, h, func(ctx context.Context) ([]bool, error) {
		return h.Reserver.Hold(ctx, order, []apporder.StockRequest{a})
	})
	if !got[0] {
		t.Fatal("asking again for the same hold lost it")
	}
	free := within(ctx, t, h, func(ctx context.Context) ([]bool, error) {
		return h.Reserver.Available(ctx, []apporder.StockRequest{{Item: items[1], CatalogItem: item, Quantity: 1}})
	})
	if !free[0] {
		t.Error("a hold no longer asked was not released")
	}
	within(ctx, t, h, func(ctx context.Context) ([]bool, error) { return h.Reserver.Hold(ctx, order, nil) })
	all := within(ctx, t, h, func(ctx context.Context) ([]bool, error) {
		return h.Reserver.Available(ctx, []apporder.StockRequest{{Item: items[0], CatalogItem: item, Quantity: 3}})
	})
	if !all[0] {
		t.Error("Hold with nothing kept a reservation")
	}

}

func case4(t *testing.T, newHarness func(t *testing.T) Harness) {
	h := newHarness(t)
	ctx := h.Context(t)
	item := h.NewItem(t, ctx)
	h.Stock(t, ctx, item, nil, 3)
	order, items := h.NewOrderItem(t, ctx, 2)
	within(ctx, t, h, func(ctx context.Context) ([]bool, error) {
		return h.Reserver.Hold(ctx, order, []apporder.StockRequest{{Item: items[0], CatalogItem: item, Quantity: 2}})
	})
	for range 2 { // the second is a no-op: nothing is held any more
		within(ctx, t, h, func(ctx context.Context) (struct{}, error) {
			return struct{}{}, h.Reserver.Consume(ctx, order, items, "P-0001")
		})
	}
	got := within(ctx, t, h, func(ctx context.Context) ([]bool, error) {
		return h.Reserver.Available(ctx, []apporder.StockRequest{
			{Item: items[1], CatalogItem: item, Quantity: 1}, {Item: items[1], CatalogItem: item, Quantity: 1},
		})
	})
	if !got[0] || got[1] {
		t.Errorf("after consuming 2 of 3: Available = %v, want [true false]", got)
	}

}

func case5(t *testing.T, newHarness func(t *testing.T) Harness) {
	h := newHarness(t)
	ctx := h.Context(t)
	item := h.NewItem(t, ctx)
	h.Stock(t, ctx, item, nil, 3)
	order, items := h.NewOrderItem(t, ctx, 1)
	within(ctx, t, h, func(ctx context.Context) ([]bool, error) {
		return h.Reserver.Hold(ctx, order, []apporder.StockRequest{{Item: items[0], CatalogItem: item, Quantity: 2}})
	})
	held := within(ctx, t, h, func(ctx context.Context) (bool, error) {
		return h.Reserver.WriteOff(ctx, order, items[0], "Veio torta", "P-0001")
	})
	if !held {
		t.Fatal("3 on hand, 2 held, one written off: the hold should still be whole")
	}
	held = within(ctx, t, h, func(ctx context.Context) (bool, error) {
		return h.Reserver.WriteOff(ctx, order, items[0], "Também torta", "P-0001")
	})
	if held {
		t.Error("1 on hand for 2 held: the hold should be released")
	}

}

func case6(t *testing.T, newHarness func(t *testing.T) Harness) {
	h := newHarness(t)
	ctx := h.Context(t)
	item := h.NewItem(t, ctx)
	h.Stock(t, ctx, item, nil, 1)
	order, items := h.NewOrderItem(t, ctx, 1)
	boom := errors.New("boom")
	err := h.Tx.WithinTx(ctx, func(ctx context.Context) error {
		if _, err := h.Reserver.Hold(ctx, order, []apporder.StockRequest{{Item: items[0], CatalogItem: item, Quantity: 1}}); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}
	got := within(ctx, t, h, func(ctx context.Context) ([]bool, error) {
		return h.Reserver.Available(ctx, []apporder.StockRequest{{Item: items[0], CatalogItem: item, Quantity: 1}})
	})
	if !got[0] {
		t.Error("a rolled back hold was kept")
	}

}

// case7: Available serves the reads every role makes (an order, the list,
// Hoje, the board), so a Visualizador may ask it; holding, consuming and
// writing off stay order writes (review of milestone 6).
func case7(t *testing.T, newHarness func(t *testing.T) Harness) {
	h := newHarness(t)
	ctx := h.Context(t)
	item := h.NewItem(t, ctx)
	h.Stock(t, ctx, item, nil, 3)
	order, items := h.NewOrderItem(t, ctx, 1)
	staff, ok := authz.PrincipalFrom(ctx)
	if !ok {
		t.Fatal("the harness context has no principal")
	}
	p, err := shared.NewBackofficePrincipal(staff.UserID(), staff.TenantID(), shared.RoleViewer)
	if err != nil {
		t.Fatal(err)
	}
	viewer := authz.WithPrincipal(ctx, p)
	req := []apporder.StockRequest{{Item: items[0], CatalogItem: item, Quantity: 2}}
	got := within(viewer, t, h, func(ctx context.Context) ([]bool, error) { return h.Reserver.Available(ctx, req) })
	if len(got) != 1 || !got[0] {
		t.Errorf("a Visualizador's Available = %v, want [true]", got)
	}
	err = h.Tx.WithinTx(viewer, func(ctx context.Context) error {
		_, err := h.Reserver.Hold(ctx, order, req)
		return err
	})
	if !errors.Is(err, shared.ErrForbidden) {
		t.Errorf("a Visualizador's Hold: err = %v, want forbidden", err)
	}
}
