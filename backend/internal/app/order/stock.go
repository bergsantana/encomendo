package order

import (
	"context"
	"fmt"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/catalog"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/workflow"
)

// stockSync holds and releases o's stock before o is saved, in the same
// transaction (ADR 0032):
//   - a cancelled order releases every reservation;
//   - an item installed from stock, and once handed over every item still
//     reserved, is consumed: it left the shelf;
//   - every other reserved item is held again, so a change of quantity or
//     choices is reserved again or bought whole;
//   - the undecided stock items of an order whose purchases may start are
//     held now, or with Estoque off marked as not using it.
//
// Nothing happens without a reserver (Estoque not wired yet) or for an
// order that has no stock item.
func (s *Service) stockSync(ctx context.Context, o *order.Order, w writeCtx) error {
	if s.d.Stock == nil || !hasStockItem(o) {
		return nil
	}
	if o.Phase() == workflow.PhaseCancelled {
		if _, err := s.d.Stock.Hold(ctx, o.ID(), nil); err != nil {
			return fmt.Errorf("release the stock of order %s: %w", o.ID(), err)
		}
		return nil
	}
	if err := s.consume(ctx, o); err != nil {
		return err
	}
	holds, items, err := s.holds(o, w)
	if err != nil {
		return err
	}
	held, err := s.d.Stock.Hold(ctx, o.ID(), holds)
	if err != nil {
		return fmt.Errorf("hold the stock of order %s: %w", o.ID(), err)
	}
	for i, it := range items {
		if it.Status() == order.ItemReserved && held[i] {
			continue
		}
		if err := o.SettleStock(it.ID(), held[i], w.today, w.now); err != nil {
			return fmt.Errorf("settle the stock of item %s: %w", it.ID(), err)
		}
	}
	return nil
}

// consume takes out of the stock what left the shelf: items installed from
// stock and, once the order was handed over, every item still reserved.
func (s *Service) consume(ctx context.Context, o *order.Order) error {
	handedOver := o.Phase() == workflow.PhaseHandedOver
	var ids []shared.OrderItemID
	for _, it := range o.Items() {
		fromStock := it.Stock() == order.StockReserved
		if fromStock && (it.Status() == order.ItemInstalled || handedOver) {
			ids = append(ids, it.ID())
		}
	}
	if len(ids) == 0 {
		return nil
	}
	if err := s.d.Stock.Consume(ctx, o.ID(), ids, o.Number().String()); err != nil {
		return fmt.Errorf("consume the stock of order %s: %w", o.ID(), err)
	}
	return nil
}

// holds returns what o asks the stock to hold, and the items asked, in
// order: every item still reserved, then the candidates. With Estoque off
// the candidates are marked as not using it instead of asked.
func (s *Service) holds(o *order.Order, w writeCtx) ([]StockRequest, []order.Item, error) {
	var items []order.Item
	for _, it := range o.Items() {
		if it.Status() == order.ItemReserved {
			items = append(items, it)
		}
	}
	for _, it := range o.StockCandidates(w.facts.PurchaseBeforeDeposit) {
		if !w.facts.StockEnabled {
			if err := o.SkipStock(it.ID()); err != nil {
				return nil, nil, fmt.Errorf("skip the stock of item %s: %w", it.ID(), err)
			}
			continue
		}
		items = append(items, it)
	}
	reqs := make([]StockRequest, len(items))
	for i, it := range items {
		reqs[i] = stockRequest(it)
	}
	return reqs, items, nil
}

func stockRequest(it order.Item) StockRequest {
	snap := it.Snapshot()
	return StockRequest{Item: it.ID(), CatalogItem: snap.CatalogItem, Choices: snap.StockChoices(), Quantity: snap.Quantity}
}

func hasStockItem(o *order.Order) bool {
	for _, it := range o.Items() {
		if it.Snapshot().SourcingMode == catalog.ModeStock {
			return true
		}
	}
	return false
}

// RecordStockDefect is "Com defeito" on an item reserved from stock
// (order:manage; ADR 0032): one unit is written off with the note; another
// takes its place when there is one, else the item is bought whole. The
// write-off and the order change commit together, or neither does. It
// returns order.ErrInvalidItemMove for an item that is not reserved, a
// ValidationError on "note", and the order's usual refusals.
func (s *Service) RecordStockDefect(ctx context.Context, in ItemNoteInput) (View, error) {
	return s.write(ctx, write{perm: identity.PermOrderManage, order: in.Order, version: in.Version,
		change: func(ctx context.Context, o *order.Order, w writeCtx) ([]appshared.Event, error) {
			if s.d.Stock == nil || statusOf(o, in.Item) != order.ItemReserved {
				return nil, order.ErrInvalidItemMove
			}
			held, err := s.d.Stock.WriteOff(ctx, o.ID(), in.Item, in.Note, o.Number().String())
			if err != nil {
				return nil, fmt.Errorf("write off item %s: %w", in.Item, err)
			}
			if err := o.WriteOffStock(in.Item, in.Note, held, w.today, w.now, w.by); err != nil {
				return nil, err
			}
			return []appshared.Event{order.ItemMoved{Order: o.ID(), Item: in.Item, To: statusOf(o, in.Item)}}, nil
		}})
}

// itemByID returns o's item id.
func itemByID(o *order.Order, id shared.OrderItemID) (order.Item, bool) {
	for _, it := range o.Items() {
		if it.ID() == id {
			return it, true
		}
	}
	return order.Item{}, false
}
