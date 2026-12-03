package purchasing

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/purchasing"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// supplierGroup is the items to buy from one supplier.
type supplierGroup struct {
	id      shared.SupplierID
	name    string
	items   []ToBuyItem
	restock []StoredLine // pending restock lines
}

// groupBySupplier groups items by supplier, suppliers by name (then id),
// each keeping the order the order context gave its items: earliest
// delivery first.
func groupBySupplier(items []ToBuyItem) []supplierGroup {
	var groups []supplierGroup
	at := map[shared.SupplierID]int{}
	for _, it := range items {
		i, ok := at[it.Supplier]
		if !ok {
			i = len(groups)
			at[it.Supplier] = i
			groups = append(groups, supplierGroup{id: it.Supplier, name: it.SupplierName})
		}
		groups[i].items = append(groups[i].items, it)
	}
	sortGroups(groups)
	return groups
}

// sortGroups puts suppliers by name in pt-BR order (ADR 0034), then id.
func sortGroups(groups []supplierGroup) {
	slices.SortStableFunc(groups, func(a, b supplierGroup) int {
		return cmp.Or(
			appshared.ComparePtBR(a.name, b.name),
			strings.Compare(a.id.String(), b.id.String()),
		)
	})
}

// withRestock adds the pending restock lines to their supplier's group,
// making a group, named as the supplier is, for a supplier with no item to
// buy, and sorts the groups again.
func (s *Service) withRestock(ctx context.Context, groups []supplierGroup, pending []StoredLine) ([]supplierGroup, error) {
	for _, l := range pending {
		i := slices.IndexFunc(groups, func(g supplierGroup) bool { return g.id == l.Supplier })
		if i < 0 {
			c, err := s.d.Suppliers.Contact(ctx, l.Supplier)
			if err != nil {
				return nil, fmt.Errorf("supplier %s: %w", l.Supplier, err)
			}
			groups = append(groups, supplierGroup{id: l.Supplier, name: c.Name})
			i = len(groups) - 1
		}
		groups[i].restock = append(groups[i].restock, l)
	}
	if len(pending) > 0 {
		sortGroups(groups)
	}
	return groups, nil
}

// ToBuy returns "A comprar", the bought items still to buy by supplier
// (purchase:write). An item received defective shows as a replacement
// ("Reposição"). The unit cost is set only for the owner.
func (s *Service) ToBuy(ctx context.Context) (ToBuyView, error) {
	by, err := authz.Require(ctx, identity.PermPurchaseWrite)
	if err != nil {
		return ToBuyView{}, err
	}
	var out ToBuyView
	err = s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		tb, err := s.d.Orders.ToBuy(ctx)
		if err != nil {
			return fmt.Errorf("read items to buy: %w", err)
		}
		ids := make([]shared.OrderItemID, len(tb.Items))
		for i, it := range tb.Items {
			ids[i] = it.Item.OrderItem
		}
		defective, err := s.d.Repo.DefectiveItems(ctx, by.TenantID(), ids)
		if err != nil {
			return fmt.Errorf("read defective items: %w", err)
		}
		pending, err := s.d.Repo.PendingRestockLines(ctx, by.TenantID())
		if err != nil {
			return fmt.Errorf("read pending restock lines: %w", err)
		}
		groups, err := s.withRestock(ctx, groupBySupplier(tb.Items), pending)
		if err != nil {
			return err
		}
		out = ToBuyView{Truncated: tb.Truncated}
		for _, g := range groups {
			sv, err := s.supplierToBuy(ctx, g, defective, owner(by))
			if err != nil {
				return err
			}
			out.Suppliers = append(out.Suppliers, sv)
		}
		return nil
	})
	return out, err
}

func (s *Service) supplierToBuy(ctx context.Context, g supplierGroup, defective map[shared.OrderItemID]bool, costs bool) (ToBuySupplierView, error) {
	contact, err := s.d.Suppliers.Contact(ctx, g.id)
	if err != nil {
		return ToBuySupplierView{}, fmt.Errorf("supplier %s: %w", g.id, err)
	}
	sv := ToBuySupplierView{Supplier: g.id, Name: g.name, Phone: contact.Phone}
	for _, it := range g.items {
		v := ToBuyItemView{
			Order: it.Item.Order, OrderNumber: it.Number, OrderItem: it.Item.OrderItem, CatalogItem: it.Item.CatalogItem,
			Name: it.Item.Name, Quantity: it.Item.Quantity, Choices: choiceViews(it.Item.Choices),
			ArrivalLimit: it.ArrivalLimit, Replacement: defective[it.Item.OrderItem], OutOfStock: it.OutOfStock,
		}
		if costs {
			v.Cost = it.Cost
		}
		sv.Items = append(sv.Items, v)
	}
	for _, l := range g.restock {
		sv.RestockLines = append(sv.RestockLines, restockView(l, g.name, costs))
	}
	return sv, nil
}

// SupplierOrders lists the store's pedidos de compra, newest first
// (purchase:write); with open, only those with a line still sent or in
// transit. It returns a ValidationError for a cursor the repository did not
// issue.
func (s *Service) SupplierOrders(ctx context.Context, open bool, p shared.PageRequest) (shared.Page[SupplierOrderSummary], error) {
	by, err := authz.Require(ctx, identity.PermPurchaseWrite)
	if err != nil {
		return shared.Page[SupplierOrderSummary]{}, err
	}
	var out shared.Page[SupplierOrderSummary]
	err = s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		page, err := s.d.Repo.SupplierOrders(ctx, by.TenantID(), open, p)
		if err != nil {
			return fmt.Errorf("list supplier orders: %w", err)
		}
		out.NextCursor = page.NextCursor
		for _, rec := range page.Items {
			so, err := restore(rec)
			if err != nil {
				return err
			}
			out.Items = append(out.Items, summaryOf(so))
		}
		return nil
	})
	return out, err
}

// SupplierOrder returns one pedido de compra with its lines
// (purchase:write). Costs and prices paid are set only for the owner. It
// returns purchasing.ErrSupplierOrderNotFound.
func (s *Service) SupplierOrder(ctx context.Context, id shared.SupplierOrderID) (SupplierOrderView, error) {
	by, err := authz.Require(ctx, identity.PermPurchaseWrite)
	if err != nil {
		return SupplierOrderView{}, err
	}
	var out SupplierOrderView
	err = s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		so, err := s.loadSupplierOrder(ctx, by.TenantID(), id)
		if err != nil {
			return err
		}
		out, err = s.supplierOrderView(ctx, by, so, so.Version())
		return err
	})
	return out, err
}

// ToReceive lists what Receber itens can check (receiving:write): the
// open lines by pedido de compra, oldest send first, then the items still
// in "A comprar", which can be received as bought at the counter. It
// carries no cost.
func (s *Service) ToReceive(ctx context.Context) (ToReceiveView, error) {
	by, err := authz.Require(ctx, identity.PermReceivingWrite)
	if err != nil {
		return ToReceiveView{}, err
	}
	var out ToReceiveView
	err = s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		open, err := s.d.Repo.OpenLines(ctx, by.TenantID())
		if err != nil {
			return fmt.Errorf("read open lines: %w", err)
		}
		tb, err := s.d.Orders.ToBuy(ctx)
		if err != nil {
			return fmt.Errorf("read items to buy: %w", err)
		}
		ids := make([]shared.OrderID, len(open))
		for i, l := range open {
			ids[i] = l.Item.Order
		}
		f, err := s.facts(ctx, ids...)
		if err != nil {
			return err
		}
		groups, err := s.receiveGroups(ctx, open, f)
		if err != nil {
			return err
		}
		out = ToReceiveView{Groups: groups, Truncated: tb.Truncated}
		pending, err := s.d.Repo.PendingRestockLines(ctx, by.TenantID())
		if err != nil {
			return fmt.Errorf("read pending restock lines: %w", err)
		}
		for _, l := range pending {
			out.RestockToBuy = append(out.RestockToBuy, receiveRestockLine(l.LineRecord))
		}
		for _, it := range tb.Items {
			out.ToBuy = append(out.ToBuy, ToReceiveLineView{
				Order: it.Item.Order, OrderNumber: it.Number, OrderItem: it.Item.OrderItem,
				Name: it.Item.Name, Quantity: it.Item.Quantity, Choices: choiceViews(it.Item.Choices),
			})
		}
		return nil
	})
	return out, err
}

// receiveGroups groups open lines by supplier order, in the order the
// repository gave them (oldest send first). A line flagged "Avisar o
// fornecedor" is offered "Guardar no estoque" when the stock takes its item.
func (s *Service) receiveGroups(ctx context.Context, open []StoredLine, f orderFacts) ([]ToReceiveGroupView, error) {
	var groups []ToReceiveGroupView
	at := map[shared.SupplierOrderID]int{}
	for _, l := range open {
		i, ok := at[l.SupplierOrder]
		if !ok {
			i = len(groups)
			at[l.SupplierOrder] = i
			groups = append(groups, ToReceiveGroupView{
				SupplierOrder: l.SupplierOrder, Number: l.Number, SupplierName: l.SupplierName, Tracking: trackingView(l.Tracking),
			})
		}
		if l.Item.Restock() {
			groups[i].RestockLines = append(groups[i].RestockLines, receiveRestockLine(l.LineRecord))
			continue
		}
		v := ToReceiveLineView{
			Line: l.ID, Order: l.Item.Order, OrderNumber: f[l.Item.Order].Number, OrderItem: l.Item.OrderItem,
			Name: l.Item.Name, Quantity: l.Item.Quantity, Choices: choiceViews(l.Item.Choices),
		}
		reason, flagged, err := noticeReason(l, f)
		if err != nil {
			return nil, err
		}
		if flagged {
			v.Notice = reason
			if v.KeepInStockAllowed, err = s.stockAccepts(ctx, l.Item); err != nil {
				return nil, err
			}
		}
		groups[i].Lines = append(groups[i].Lines, v)
	}
	return groups, nil
}

func receiveRestockLine(l purchasing.LineRecord) ToReceiveRestockLineView {
	return ToReceiveRestockLineView{
		Line: l.ID, StockItem: l.Item.StockItem, Name: l.Item.Name, Quantity: l.Item.Quantity, Choices: choiceViews(l.Item.Choices),
	}
}

// stockAccepts reports whether the stock takes the units of it now. With no
// Stock wired it takes none.
func (s *Service) stockAccepts(ctx context.Context, it purchasing.Item) (bool, error) {
	if s.d.Stock == nil {
		return false, nil
	}
	ok, err := s.d.Stock.Accepts(ctx, it.CatalogItem, choiceIDs(it.Choices))
	if err != nil {
		return false, fmt.Errorf("ask the stock about %s: %w", it.CatalogItem, err)
	}
	return ok, nil
}

// OrderLines returns what purchasing knows of the bought items of order id
// (order:read), so the order screen can show each item's pedido de compra
// and promised date. An item still in "A comprar" shows as that; any other
// shows its open line, or else its latest. With purchase:write each item
// also carries "Falar com o fornecedor", a wa.me link whose text never names
// the client (docs/product/design-document.md, System rules); other roles
// get no link. It returns an error matching shared.ErrNotFound for an
// unknown order.
func (s *Service) OrderLines(ctx context.Context, id shared.OrderID) ([]OrderLineView, error) {
	by, err := authz.Require(ctx, identity.PermOrderRead)
	if err != nil {
		return nil, err
	}
	var out []OrderLineView
	err = s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		f, err := s.facts(ctx, id)
		if err != nil {
			return err
		}
		lines, err := s.d.Repo.LinesOfOrder(ctx, by.TenantID(), id)
		if err != nil {
			return fmt.Errorf("read lines of order %s: %w", id, err)
		}
		chat := identity.Allows(by.Role(), identity.PermPurchaseWrite)
		talk := talker{s: s, chat: chat}
		for _, it := range f[id].Items {
			if !it.Bought {
				continue
			}
			v, ok, err := talk.orderLine(ctx, it, lineOfItem(lines, it))
			if err != nil {
				return err
			}
			if ok {
				out = append(out, v)
			}
		}
		return nil
	})
	return out, err
}

// lineOfItem picks the line that speaks for an order item: its open line,
// else its latest one that was not cancelled (lines come oldest first).
func lineOfItem(lines []StoredLine, it OrderItemFacts) *StoredLine {
	var latest *StoredLine
	for i := range lines {
		l := &lines[i]
		if l.Item.OrderItem != it.Item || l.Status == purchasing.LineCancelled {
			continue
		}
		if l.Status.Open() {
			return l
		}
		latest = l
	}
	return latest
}
