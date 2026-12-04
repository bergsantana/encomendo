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
//   - an item installed from stock is consumed: it left the shelf; once the
//     order left the shelf whole (leftShelf: shipped, or handed over for an
//     order that skips shipped; ADR 0041), every item still reserved is
//     consumed and nothing is held any more, so cancelling it afterwards
//     puts nothing back (a returned package is an "Entrada" by hand);
//   - every other reserved item is held again, so a change of quantity or
//     choices is reserved again or bought whole;
//   - the undecided stock items of an order whose purchases may start are
//     held now, or with Estoque off marked as not using it.
//
// Nothing happens without a reserver (Estoque not wired yet), for an order
// that has and had no stock item, or when nothing is held or asked.
func (s *Service) stockSync(ctx context.Context, o *order.Order, w writeCtx) error {
	if s.d.Stock == nil || (!hasStockItem(o) && !w.stockBefore) {
		return nil
	}
	switch {
	case o.Phase() == workflow.PhaseCancelled:
		return s.release(ctx, o)
	case leftShelf(o):
		// Consumed, the reservations are closed: holding them again would
		// reserve units already gone (review of PR D).
		if err := s.consume(ctx, o); err != nil {
			return err
		}
		return s.release(ctx, o)
	}
	if err := s.consume(ctx, o); err != nil {
		return err
	}
	if err := s.skipUnusedStock(o, w); err != nil {
		return err
	}
	items := s.holdItems(o, w)
	if len(items) == 0 && !w.stockBefore && !o.Purchasable(w.facts.PurchaseBeforeDeposit) {
		return nil // a draft holds nothing and had nothing to release
	}
	reqs := make([]StockRequest, len(items))
	for i, it := range items {
		reqs[i] = stockRequest(it)
	}
	held, err := s.d.Stock.Hold(ctx, o.ID(), reqs)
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

// release ends every reservation of o.
func (s *Service) release(ctx context.Context, o *order.Order) error {
	if _, err := s.d.Stock.Hold(ctx, o.ID(), nil); err != nil {
		return fmt.Errorf("release the stock of order %s: %w", o.ID(), err)
	}
	return nil
}

// skipUnusedStock marks the candidates as not using stock while the store
// has Estoque off (ADR 0032).
func (s *Service) skipUnusedStock(o *order.Order, w writeCtx) error {
	if w.facts.StockEnabled {
		return nil
	}
	for _, it := range o.StockCandidates(w.facts.PurchaseBeforeDeposit) {
		if err := o.SkipStock(it.ID()); err != nil {
			return fmt.Errorf("skip the stock of item %s: %w", it.ID(), err)
		}
	}
	return nil
}

// leftShelf reports an order that left the shelf whole: shipped, or handed
// over (ADR 0041). Its phase says so, never a status key (rule 9).
func leftShelf(o *order.Order) bool {
	p := o.Phase()
	return p == workflow.PhaseShipped || p == workflow.PhaseHandedOver
}

// consume takes out of the stock what left the shelf: items installed from
// stock and, once the order left the shelf whole, every item still
// reserved.
func (s *Service) consume(ctx context.Context, o *order.Order) error {
	whole := leftShelf(o)
	var ids []shared.OrderItemID
	for _, it := range o.Items() {
		fromStock := it.Stock() == order.StockReserved
		if fromStock && (it.Status() == order.ItemInstalled || whole) {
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

// holdItems returns the items o asks the stock to hold, in order: every
// item still reserved, then the candidates (with Estoque on; with it off
// skipUnusedStock already marked them).
func (s *Service) holdItems(o *order.Order, w writeCtx) []order.Item {
	var items []order.Item
	for _, it := range o.Items() {
		if it.Status() == order.ItemReserved {
			items = append(items, it)
		}
	}
	return append(items, o.StockCandidates(w.facts.PurchaseBeforeDeposit)...)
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
