package inventory_test

import (
	"context"
	"errors"
	"testing"

	appinventory "github.com/bergsantana/encomendo/backend/internal/app/inventory"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/inventory"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// askStore runs AvailableForStore in ctx's transaction.
func (w *world) askStore(ctx context.Context, reqs ...appinventory.StockRequest) ([]bool, error) {
	var out []bool
	err := w.tx.WithinTx(ctx, func(ctx context.Context) error {
		var err error
		out, err = w.svc.AvailableForStore(ctx, reqs)
		return err
	})
	return out, err
}

func (w *world) storePage() context.Context {
	return appshared.WithScope(context.Background(), appshared.Scope{TenantID: w.tenant, Store: true})
}

func TestAvailableForStore_ScopeAndKey(t *testing.T) {
	w := newWorld(t)
	w.entry(w.capacete, 2, w.m)
	w.entry(w.camiseta, 1, w.m, w.azul)
	_, items := w.orderItems(4)

	// Only a store page scope asks: staff and the platform are refused.
	system, err := shared.NewSystemPrincipal(w.tenant)
	if err != nil {
		t.Fatal(err)
	}
	for name, ctx := range map[string]context.Context{
		"staff": w.ctx(w.owner), "system": authz.WithPrincipal(context.Background(), system),
		"tenant no store": appshared.WithScope(context.Background(), appshared.Scope{TenantID: w.tenant}),
	} {
		if _, err := w.askStore(ctx, req(items[0], w.capacete, 1, w.m)); !errors.Is(err, authz.ErrNotStore) {
			t.Errorf("%s: %v, want ErrNotStore", name, err)
		}
	}

	// The key is the domain's: choices in any order, and Gravação (which
	// does not split the stock) is not in the request at all.
	got, err := w.askStore(w.storePage(),
		req(items[0], w.capacete, 1, w.m),
		req(items[1], w.capacete, 1, w.m), // the second unit
		req(items[2], w.capacete, 1, w.m), // none left for a third line
		req(items[3], w.camiseta, 1, w.azul, w.m),
	)
	if err != nil {
		t.Fatal(err)
	}
	if want := []bool{true, true, false, true}; !equalBools(got, want) {
		t.Errorf("AvailableForStore = %v, want %v", got, want)
	}
	asks := w.repo.StoreAsks()
	if len(asks) != 4 || asks[1].Quantity != 2 || asks[2].Quantity != 3 || asks[3].Key != inventory.KeyOf([]shared.ChoiceID{w.m, w.azul}) {
		t.Errorf("asks = %+v, want cumulative quantities and the domain key", asks)
	}

	// Out of the store function's range, or nothing asked: no.
	if got, err := w.askStore(w.storePage(), req(items[0], w.luva, 0), req(items[1], w.luva, 100)); err != nil || !equalBools(got, []bool{false, false}) {
		t.Errorf("quantities 0 and 100: %v %v", got, err)
	}

	// Hidden from the store page (unpublished, archived or not stock): no.
	w.repo.HideFromStore(w.capacete.ID)
	if got, _ := w.askStore(w.storePage(), req(items[0], w.capacete, 1, w.m)); got[0] {
		t.Error("an item not on the store page read available")
	}

	// Estoque off: every answer is no, and the stock is not asked.
	w.store.SetStockEnabled(false)
	before := len(w.repo.StoreAsks())
	if got, err := w.askStore(w.storePage(), req(items[3], w.camiseta, 1, w.m, w.azul)); err != nil || got[0] || len(w.repo.StoreAsks()) != before {
		t.Errorf("Estoque off: %v %v, asks %d → %d", got, err, before, len(w.repo.StoreAsks()))
	}
}

func TestAvailableForStore_FakeRefusesAStaffScope(t *testing.T) {
	w := newWorld(t)
	_, err := within(w, w.owner, func(ctx context.Context) (bool, error) {
		return w.repo.StoreAvailable(ctx, w.luva.ID, "", 1)
	})
	if err == nil {
		t.Error("the fake answered store_stock_available in a staff scope")
	}
}
