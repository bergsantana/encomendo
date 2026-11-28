package fake

import (
	"context"
	"fmt"
	"slices"
	"sync"

	apppurchasing "github.com/bergsantana/encomendo/backend/internal/app/purchasing"
	sharedfake "github.com/bergsantana/encomendo/backend/internal/app/shared/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Stock is an in-memory apppurchasing.Stock. It checks no permission: that
// is the inventory context's, tested there. Like it, Item, Suggest and
// Accepts answer with Estoque off, and Receive is refused.
type Stock struct {
	mu       sync.Mutex
	newID    func() shared.ID
	items    map[shared.StockItemID]apppurchasing.StockItem
	suggest  map[shared.StockItemID]int
	accepted map[shared.ItemID]bool
	received []apppurchasing.StockReceipt
	off      bool
	fail     error
}

var _ apppurchasing.Stock = (*Stock)(nil)

// NewStock returns a stock with Estoque on and no item; newID makes the id
// of a stock item that Receive creates.
func NewStock(newID func() shared.ID) *Stock {
	return &Stock{
		newID: newID, items: map[shared.StockItemID]apppurchasing.StockItem{},
		suggest: map[shared.StockItemID]int{}, accepted: map[shared.ItemID]bool{},
	}
}

// Add stores a stock item. Receive finds it by its catalog item and choices.
func (f *Stock) Add(it apppurchasing.StockItem) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.items[it.ID] = it
}

// Suggestion sets the quantity Suggest answers for a stock item (default 1).
func (f *Stock) Suggestion(id shared.StockItemID, n int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.suggest[id] = n
}

// Accept says whether Accepts takes a catalog item (whatever its choices).
func (f *Stock) Accept(item shared.ItemID, ok bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.accepted[item] = ok
}

// SetEnabled turns Estoque on or off: off, Accepts says no and Receive
// returns an error matching shared.ErrConflict.
func (f *Stock) SetEnabled(on bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.off = !on
}

// Fail makes every later call return err; nil heals it.
func (f *Stock) Fail(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.fail = err
}

// Received returns the receipts written and not rolled back, oldest first.
func (f *Stock) Received() []apppurchasing.StockReceipt {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.received)
}

// Item implements apppurchasing.Stock.
func (f *Stock) Item(_ context.Context, id shared.StockItemID) (apppurchasing.StockItem, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail != nil {
		return apppurchasing.StockItem{}, f.fail
	}
	it, ok := f.items[id]
	if !ok {
		return apppurchasing.StockItem{}, fmt.Errorf("fake: stock item %s: %w", id, shared.ErrNotFound)
	}
	it.Choices = slices.Clone(it.Choices)
	return it, nil
}

// Suggest implements apppurchasing.Stock.
func (f *Stock) Suggest(_ context.Context, id shared.StockItemID) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail != nil {
		return 0, f.fail
	}
	if _, ok := f.items[id]; !ok {
		return 0, fmt.Errorf("fake: stock item %s: %w", id, shared.ErrNotFound)
	}
	if n, ok := f.suggest[id]; ok {
		return n, nil
	}
	return 1, nil
}

// Accepts implements apppurchasing.Stock.
func (f *Stock) Accepts(_ context.Context, item shared.ItemID, _ []shared.ChoiceID) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail != nil {
		return false, f.fail
	}
	return !f.off && f.accepted[item], nil
}

// Receive implements apppurchasing.Stock. A rolled back transaction takes
// the receipt back.
func (f *Stock) Receive(ctx context.Context, in apppurchasing.StockReceipt) (shared.StockItemID, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail != nil {
		return shared.StockItemID{}, f.fail
	}
	if f.off {
		return shared.StockItemID{}, fmt.Errorf("fake: Estoque is off: %w", shared.ErrConflict)
	}
	if in.Quantity < 1 || in.Quantity > 9999 {
		return shared.StockItemID{}, fmt.Errorf("fake: quantity %d: %w", in.Quantity, shared.ErrInvalid)
	}
	id := f.stockItemOf(in)
	n := len(f.received)
	f.received = append(f.received, in)
	sharedfake.OnRollback(ctx, func() {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.received = f.received[:n]
	})
	return id, nil
}

// stockItemOf finds the stock item of a receipt by catalog item and choices,
// or makes one. The caller holds the lock.
func (f *Stock) stockItemOf(in apppurchasing.StockReceipt) shared.StockItemID {
	for id, it := range f.items {
		if it.CatalogItem != in.CatalogItem {
			continue
		}
		have := make([]shared.ChoiceID, len(it.Choices))
		for i, c := range it.Choices {
			have[i] = c.ChoiceID
		}
		if sameChoices(have, in.Choices) {
			return id
		}
	}
	id := shared.StockItemID(f.newID())
	f.items[id] = apppurchasing.StockItem{ID: id, CatalogItem: in.CatalogItem}
	return id
}

// sameChoices reports whether every choice of have is among want: a stock
// item's choices are those that split its stock, a subset of the line's.
func sameChoices(have, want []shared.ChoiceID) bool {
	for _, c := range have {
		if !slices.Contains(want, c) {
			return false
		}
	}
	return true
}
