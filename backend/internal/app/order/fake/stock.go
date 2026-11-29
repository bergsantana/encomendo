package fake

import (
	"context"
	"slices"
	"strings"
	"sync"

	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	sharedfake "github.com/bergsantana/encomendo/backend/internal/app/shared/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// StockReserver is an in-memory apporder.StockReserver. Each item de
// estoque is a catalog item plus its choices, with units on hand; an active
// reservation holds an order item's whole quantity of one. A failed
// transaction undoes its holds and movements, as Postgres would.
type StockReserver struct {
	mu       sync.Mutex
	onHand   map[stockKey]int
	reserved map[shared.OrderItemID]hold
	// Consumed and WrittenOff count the units each order item took out.
	consumed   map[shared.OrderItemID]int
	writtenOff map[shared.OrderItemID]int
	fail       error
	hidden     map[shared.ItemID]bool // not on the store page
	storeAsks  int
}

type stockKey string

type hold struct {
	key   stockKey
	order shared.OrderID
	qty   int
}

var _ apporder.StockReserver = (*StockReserver)(nil)

// NewStockReserver returns a reserver with nothing on hand.
func NewStockReserver() *StockReserver {
	return &StockReserver{
		onHand: map[stockKey]int{}, reserved: map[shared.OrderItemID]hold{},
		consumed: map[shared.OrderItemID]int{}, writtenOff: map[shared.OrderItemID]int{},
		hidden: map[shared.ItemID]bool{},
	}
}

func keyOf(item shared.ItemID, choices []shared.ChoiceID) stockKey {
	ids := make([]string, len(choices))
	for i, c := range choices {
		ids[i] = c.String()
	}
	slices.Sort(ids)
	return stockKey(item.String() + "|" + strings.Join(ids, ","))
}

// Stock puts units of item with choices on hand (an Entrada).
func (f *StockReserver) Stock(item shared.ItemID, choices []shared.ChoiceID, units int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.onHand[keyOf(item, choices)] += units
}

// Fail makes every later call return err; nil heals it.
func (f *StockReserver) Fail(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.fail = err
}

// Held returns the quantity order item item holds, and false with none.
func (f *StockReserver) Held(item shared.OrderItemID) (int, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	h, ok := f.reserved[item]
	return h.qty, ok
}

// Consumed returns the units item took out of the stock when installed or
// handed over, and the units written off as defective.
func (f *StockReserver) Consumed(item shared.OrderItemID) (consumed, writtenOff int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.consumed[item], f.writtenOff[item]
}

// enter checks the call runs in a transaction and takes the lock.
// enter checks the call as the real reserver does (app/inventory): in a
// transaction, by a caller with perm. Available is order:read, since every
// role's order reads ask it; the rest are order writes.
func (f *StockReserver) enter(ctx context.Context, perm identity.Permission) error {
	if !sharedfake.InTx(ctx) {
		return appshared.ErrNoTransaction
	}
	if _, err := authz.Require(ctx, perm); err != nil {
		return err
	}
	f.mu.Lock()
	if f.fail != nil {
		f.mu.Unlock()
		return f.fail
	}
	return nil
}

func (f *StockReserver) availableLocked(k stockKey) int {
	n := f.onHand[k]
	for _, h := range f.reserved {
		if h.key == k {
			n -= h.qty
		}
	}
	return n
}

// Available implements apporder.StockReserver.
func (f *StockReserver) Available(ctx context.Context, reqs []apporder.StockRequest) ([]bool, error) {
	if err := f.enter(ctx, identity.PermOrderRead); err != nil {
		return nil, err
	}
	defer f.mu.Unlock()
	left := map[stockKey]int{}
	out := make([]bool, len(reqs))
	for i, r := range reqs {
		k := keyOf(r.CatalogItem, r.Choices)
		if _, seen := left[k]; !seen {
			left[k] = f.availableLocked(k)
			if h, ok := f.reserved[r.Item]; ok && h.key == k {
				left[k] += h.qty // the item's own hold counts for it
			}
		}
		if left[k] >= r.Quantity {
			out[i] = true
			left[k] -= r.Quantity
		}
	}
	return out, nil
}

// AvailableForStore implements apporder.StockReserver as app/inventory's
// does: a store page scope only (authz.RequireStore), yes or no per
// request, requests of one stock item counting together, and nothing an
// order item already holds counted for it (a new order holds nothing). An
// item hidden with HideFromStore answers false, as one not published or of
// another origin does.
func (f *StockReserver) AvailableForStore(ctx context.Context, reqs []apporder.StockRequest) ([]bool, error) {
	if !sharedfake.InTx(ctx) {
		return nil, appshared.ErrNoTransaction
	}
	if _, err := authz.RequireStore(ctx); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail != nil {
		return nil, f.fail
	}
	f.storeAsks++
	left, taken := map[stockKey]int{}, map[stockKey]int{}
	out := make([]bool, len(reqs))
	for i, r := range reqs {
		k := keyOf(r.CatalogItem, r.Choices)
		if _, seen := left[k]; !seen {
			left[k] = f.availableLocked(k)
		}
		// store_stock_available answers 1 to 99 units at once.
		if !f.hidden[r.CatalogItem] && r.Quantity >= 1 && left[k] >= r.Quantity && taken[k]+r.Quantity <= 99 {
			out[i] = true
			left[k] -= r.Quantity
			taken[k] += r.Quantity
		}
	}
	return out, nil
}

// HideFromStore makes item answer false on the store page, as an item that
// is not published does.
func (f *StockReserver) HideFromStore(item shared.ItemID) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.hidden[item] = true
}

// StoreAsks returns how many times AvailableForStore was asked.
func (f *StockReserver) StoreAsks() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.storeAsks
}

// Hold implements apporder.StockReserver.
func (f *StockReserver) Hold(ctx context.Context, order shared.OrderID, holds []apporder.StockRequest) ([]bool, error) {
	if err := f.enter(ctx, identity.PermOrderWrite); err != nil {
		return nil, err
	}
	defer f.mu.Unlock()
	f.undoOnRollback(ctx)
	want := map[shared.OrderItemID]bool{}
	for _, r := range holds {
		want[r.Item] = true
	}
	for item, h := range f.reserved {
		if h.order == order && !want[item] {
			delete(f.reserved, item)
		}
	}
	out := make([]bool, len(holds))
	for i, r := range holds {
		k := keyOf(r.CatalogItem, r.Choices)
		if h, ok := f.reserved[r.Item]; ok && h.key == k && h.qty == r.Quantity {
			out[i] = true
			continue
		}
		delete(f.reserved, r.Item)
		if f.availableLocked(k) >= r.Quantity {
			f.reserved[r.Item] = hold{key: k, order: order, qty: r.Quantity}
			out[i] = true
		}
	}
	return out, nil
}

// Consume implements apporder.StockReserver.
func (f *StockReserver) Consume(ctx context.Context, order shared.OrderID, items []shared.OrderItemID, _ string) error {
	if err := f.enter(ctx, identity.PermOrderWrite); err != nil {
		return err
	}
	defer f.mu.Unlock()
	f.undoOnRollback(ctx)
	for _, item := range items {
		h, ok := f.reserved[item]
		if !ok || h.order != order {
			continue
		}
		f.onHand[h.key] -= h.qty
		f.consumed[item] += h.qty
		delete(f.reserved, item)
	}
	return nil
}

// WriteOff implements apporder.StockReserver.
func (f *StockReserver) WriteOff(ctx context.Context, order shared.OrderID, item shared.OrderItemID, _, _ string) (bool, error) {
	if err := f.enter(ctx, identity.PermOrderWrite); err != nil {
		return false, err
	}
	defer f.mu.Unlock()
	f.undoOnRollback(ctx)
	h, ok := f.reserved[item]
	if !ok || h.order != order {
		return false, nil
	}
	f.onHand[h.key]--
	f.writtenOff[item]++
	if f.availableLocked(h.key) >= 0 {
		return true, nil
	}
	delete(f.reserved, item)
	return false, nil
}

// undoOnRollback snapshots the reserver's state for the transaction in ctx.
// The caller holds the lock.
func (f *StockReserver) undoOnRollback(ctx context.Context) {
	onHand, reserved := clone(f.onHand), clone(f.reserved)
	consumed, writtenOff := clone(f.consumed), clone(f.writtenOff)
	sharedfake.OnRollback(ctx, func() {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.onHand, f.reserved, f.consumed, f.writtenOff = onHand, reserved, consumed, writtenOff
	})
}

func clone[K comparable, V any](m map[K]V) map[K]V {
	out := make(map[K]V, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}
