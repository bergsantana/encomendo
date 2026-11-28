package purchasing

import (
	"context"
	"errors"
	"fmt"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/purchasing"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// errStockNotWired is what a restock call answers while Deps.Stock is nil.
var errStockNotWired = fmt.Errorf("purchasing: Estoque is not wired: %w", shared.ErrUnavailable)

// AddRestockLine is "Repor estoque" (purchase:write): it adds a pending
// restock line for the stock item to "A comprar", bought from the catalog
// item's main supplier, with the quantity asked (1 to 9999; 0 takes the
// stock's suggestion). The unit cost is copied by the repository from the
// supplier's item, so an admin's line keeps the owner's cost (ADR 0032).
//
// The Idempotency-Key is checked after the permission. A replay answers the
// line as it is now while it is pending, and purchasing.ErrLineClosed once it
// was removed or sent.
//
// It returns ErrIdempotencyKeyRequired, appshared.ErrIdempotencyKeyReused,
// ErrNoMainSupplier for an item with no main supplier, ErrRestockPending when
// the stock item already has a pending line, an error matching
// shared.ErrNotFound for an unknown stock item, and a ValidationError on
// "quantity".
func (s *Service) AddRestockLine(ctx context.Context, in RestockInput) (RestockLineView, error) {
	by, err := authz.Require(ctx, identity.PermPurchaseWrite)
	if err != nil {
		return RestockLineView{}, err
	}
	if in.Idempotency.IsZero() {
		return RestockLineView{}, ErrIdempotencyKeyRequired
	}
	if s.d.Stock == nil {
		return RestockLineView{}, errStockNotWired
	}
	var out RestockLineView
	err = s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		replayed, ok, err := s.replayRestock(ctx, by, in.Idempotency)
		if err != nil || ok {
			out = replayed
			return err
		}
		out, err = s.addRestock(ctx, by, in)
		return err
	})
	return out, err
}

// addRestock is the write of AddRestockLine, inside its transaction.
func (s *Service) addRestock(ctx context.Context, by shared.Principal, in RestockInput) (RestockLineView, error) {
	si, err := s.d.Stock.Item(ctx, in.StockItem)
	if err != nil {
		return RestockLineView{}, fmt.Errorf("read stock item %s: %w", in.StockItem, err)
	}
	if si.Supplier.IsZero() {
		return RestockLineView{}, fmt.Errorf("stock item %s: %w", in.StockItem, ErrNoMainSupplier)
	}
	qty := in.Quantity
	if qty == 0 {
		if qty, err = s.d.Stock.Suggest(ctx, in.StockItem); err != nil {
			return RestockLineView{}, fmt.Errorf("suggest the quantity of %s: %w", in.StockItem, err)
		}
	}
	l, err := purchasing.NewRestockLine(purchasing.RestockSpec{
		ID: shared.PurchaseLineID(s.d.IDs.NewID()), Supplier: si.Supplier,
		Item: purchasing.Item{StockItem: si.ID, CatalogItem: si.CatalogItem, Name: si.Name, Quantity: qty, Choices: si.Choices},
	})
	if err != nil {
		return RestockLineView{}, err
	}
	if err := s.d.Repo.InsertRestockLine(ctx, by.TenantID(), l); err != nil {
		return RestockLineView{}, fmt.Errorf("save restock line %s: %w", l.ID(), err)
	}
	if err := s.d.Idempotency.Remember(ctx, in.Idempotency, l.ID().String(), idempotencyTTL); err != nil {
		return RestockLineView{}, fmt.Errorf("remember idempotency key: %w", err)
	}
	// Read it back: the repository copied the cost the aggregate lacks.
	sl, err := s.d.Repo.RestockLine(ctx, by.TenantID(), l.ID())
	if err != nil {
		return RestockLineView{}, fmt.Errorf("read restock line %s: %w", l.ID(), err)
	}
	return s.restockLineView(ctx, by, sl, si.SupplierName)
}

// replayRestock answers a key already used: the pending line it made. A key
// that made anything else was reused for another request.
func (s *Service) replayRestock(ctx context.Context, by shared.Principal, k appshared.IdempotencyKey) (RestockLineView, bool, error) {
	resource, ok, err := s.d.Idempotency.Recall(ctx, k)
	if err != nil || !ok {
		return RestockLineView{}, false, err
	}
	id, err := shared.ParsePurchaseLineID(resource)
	if err != nil {
		return RestockLineView{}, false, appshared.ErrIdempotencyKeyReused
	}
	sl, err := s.d.Repo.RestockLine(ctx, by.TenantID(), id)
	if errors.Is(err, purchasing.ErrLineNotFound) {
		return RestockLineView{}, false, appshared.ErrIdempotencyKeyReused
	}
	if err != nil {
		return RestockLineView{}, false, fmt.Errorf("read restock line %s: %w", id, err)
	}
	if sl.Status != purchasing.LinePending {
		return RestockLineView{}, false, fmt.Errorf("restock line %s: %w", id, purchasing.ErrLineClosed)
	}
	v, err := s.restockLineView(ctx, by, sl, "")
	return v, true, err
}

// restockLineView is the view of a pending line. The supplier's name is
// read when name is empty. The cost is the owner's only.
func (s *Service) restockLineView(ctx context.Context, by shared.Principal, sl StoredLine, name string) (RestockLineView, error) {
	if name == "" {
		c, err := s.d.Suppliers.Contact(ctx, sl.Supplier)
		if err != nil {
			return RestockLineView{}, fmt.Errorf("supplier %s: %w", sl.Supplier, err)
		}
		name = c.Name
	}
	return restockView(sl, name, owner(by)), nil
}

func restockView(sl StoredLine, supplierName string, costs bool) RestockLineView {
	v := RestockLineView{
		Line: sl.ID, StockItem: sl.Item.StockItem, CatalogItem: sl.Item.CatalogItem, Name: sl.Item.Name,
		Quantity: sl.Item.Quantity, Choices: choiceViews(sl.Item.Choices), Supplier: sl.Supplier, SupplierName: supplierName,
	}
	if costs {
		v.Cost = sl.Cost
	}
	return v
}

// RemoveRestockLine cancels a restock line still pending, with the reason
// "removed" (purchase:write). Nothing is deleted. It returns
// purchasing.ErrLineNotFound for an unknown line and for a line that buys for
// an order, and purchasing.ErrLineClosed for a line already sent, received
// or removed.
func (s *Service) RemoveRestockLine(ctx context.Context, line shared.PurchaseLineID) error {
	by, err := authz.Require(ctx, identity.PermPurchaseWrite)
	if err != nil {
		return err
	}
	return s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		sl, err := s.d.Repo.RestockLine(ctx, by.TenantID(), line)
		if err != nil {
			return fmt.Errorf("read restock line %s: %w", line, err)
		}
		l, err := purchasing.RestoreLine(sl.LineRecord)
		if err != nil {
			return fmt.Errorf("restore restock line %s: %w", line, err)
		}
		removed, err := purchasing.RemovePending(l)
		if err != nil {
			return err
		}
		if err := s.d.Repo.UpdateRestockLine(ctx, by.TenantID(), removed); err != nil {
			return fmt.Errorf("remove restock line %s: %w", line, err)
		}
		return nil
	})
}

// choiceIDs returns the choice ids of cs, for Stock.
func choiceIDs(cs []purchasing.Choice) []shared.ChoiceID {
	out := make([]shared.ChoiceID, len(cs))
	for i, c := range cs {
		out[i] = c.ChoiceID
	}
	return out
}

// stockReceipt is the units of l that arrived, for Stock.Receive.
func stockReceipt(l purchasing.Line, ref string) StockReceipt {
	it := l.Item()
	return StockReceipt{CatalogItem: it.CatalogItem, Choices: choiceIDs(it.Choices), Quantity: it.Quantity, Ref: ref}
}
