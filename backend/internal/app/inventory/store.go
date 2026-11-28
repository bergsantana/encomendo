package inventory

import (
	"context"
	"fmt"

	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/inventory"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// maxStoreQuantity is the most store_stock_available is asked about at
// once: a store page line holds at most 99.
const maxStoreQuantity = 99

// AvailableForStore implements ForOrders for the store page's "Pronta
// entrega" (ADR 0033). It needs a store page scope (authz.RequireStore),
// so a staff or system caller is refused. Each request's stock item is its
// catalog item and the domain's choice key of its splitting choices, as
// Available resolves it. Requests of one stock item count together: each
// asks for its quantity on top of what the earlier ones took, so two
// lines of the last unit never both read yes. With Estoque off every
// answer is false and the stock is not asked. It holds nothing and takes
// no lock.
func (s *Service) AvailableForStore(ctx context.Context, reqs []StockRequest) ([]bool, error) {
	if _, err := authz.RequireStore(ctx); err != nil {
		return nil, err
	}
	out := make([]bool, len(reqs))
	on, err := s.d.Store.StockEnabled(ctx)
	if err != nil {
		return nil, fmt.Errorf("read the Estoque setting: %w", err)
	}
	if !on {
		return out, nil
	}
	type key struct {
		item shared.ItemID
		key  inventory.ChoiceKey
	}
	taken := map[key]int{}
	for i, r := range reqs {
		k := key{r.CatalogItem, inventory.KeyOf(r.Choices)}
		want := taken[k] + r.Quantity
		if r.Quantity < 1 || want > maxStoreQuantity {
			continue
		}
		ok, err := s.d.Repo.StoreAvailable(ctx, k.item, k.key, want)
		if err != nil {
			return nil, fmt.Errorf("stock available for item %s: %w", r.CatalogItem, err)
		}
		if ok {
			taken[k], out[i] = want, true
		}
	}
	return out, nil
}
