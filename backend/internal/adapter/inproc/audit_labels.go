package inproc

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"

	appaudit "github.com/bergsantana/encomendo/backend/internal/app/audit"
	appcatalog "github.com/bergsantana/encomendo/backend/internal/app/catalog"
	appcustomer "github.com/bergsantana/encomendo/backend/internal/app/customer"
	appinventory "github.com/bergsantana/encomendo/backend/internal/app/inventory"
	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	appproduction "github.com/bergsantana/encomendo/backend/internal/app/production"
	apppurchasing "github.com/bergsantana/encomendo/backend/internal/app/purchasing"
	"github.com/bergsantana/encomendo/backend/internal/domain/audit"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// The read use cases AuditLabels asks, one small interface each. The
// services they stand for are *apporder.Service, *appcatalog.Service,
// *appsupplier.Service, *appcustomer.Service, *apppurchasing.Service and
// *appinventory.Service.
type (
	// LabelOrders reads one order.
	LabelOrders interface {
		Get(ctx context.Context, id shared.OrderID) (apporder.View, error)
	}
	// LabelCatalog reads one item or kit.
	LabelCatalog interface {
		GetItem(ctx context.Context, id shared.ItemID) (appcatalog.ItemView, error)
		GetKit(ctx context.Context, id shared.KitID) (appcatalog.KitView, error)
	}
	// LabelSuppliers names suppliers.
	LabelSuppliers interface {
		Names(ctx context.Context, ids []shared.SupplierID) (map[shared.SupplierID]string, error)
	}
	// LabelCustomers reads one customer.
	LabelCustomers interface {
		Get(ctx context.Context, id shared.CustomerID) (appcustomer.View, error)
	}
	// LabelPurchasing reads one pedido de compra.
	LabelPurchasing interface {
		SupplierOrder(ctx context.Context, id shared.SupplierOrderID) (apppurchasing.SupplierOrderView, error)
	}
	// LabelStock lists the stock items.
	LabelStock interface {
		Stock(ctx context.Context, f appinventory.StockFilter) (appinventory.StockView, error)
	}
)

// AuditLabels implements appaudit.Labels. Each label comes through the read
// use case of the context that owns the subject, in the reader's own staff
// transaction and with that use case's normal permission, so a reader who
// may not read orders gets no order number and one who may not read
// suppliers gets no supplier name. It never opens a system scope: only the
// worker makes system principals, and suppliers and customers are staff-only
// (ADR 0034). A subject the reader may not read, that is gone, or whose
// context is switched off is left out; the screen then shows the kind's
// generic word.
//
// A label is a nicety, never a reason to fail Atividade da loja: any other
// error from a read use case also leaves that subject without a label, and
// is counted (Failed) without recording the subject, so no label or id is
// logged. Only a canceled or expired context fails the call.
//
// Not labelled, because no read use case answers by that id: production jobs
// and purchase lines (the job and line ids are not in any view), and the
// membership of a team member.
type AuditLabels struct {
	orders     LabelOrders
	catalog    LabelCatalog
	suppliers  LabelSuppliers
	customers  LabelCustomers
	purchasing LabelPurchasing
	stock      LabelStock
	failed     atomic.Int64
}

var _ appaudit.Labels = (*AuditLabels)(nil)

// AuditLabelSources are the contexts AuditLabels reads.
type AuditLabelSources struct {
	Orders     LabelOrders
	Catalog    LabelCatalog
	Suppliers  LabelSuppliers
	Customers  LabelCustomers
	Purchasing LabelPurchasing
	Stock      LabelStock
}

// NewAuditLabels returns the adapter over s, or an error naming the first
// source that is missing.
func NewAuditLabels(s AuditLabelSources) (*AuditLabels, error) {
	switch {
	case s.Orders == nil:
		return nil, errors.New("audit labels: Orders is required")
	case s.Catalog == nil:
		return nil, errors.New("audit labels: Catalog is required")
	case s.Suppliers == nil:
		return nil, errors.New("audit labels: Suppliers is required")
	case s.Customers == nil:
		return nil, errors.New("audit labels: Customers is required")
	case s.Purchasing == nil:
		return nil, errors.New("audit labels: Purchasing is required")
	case s.Stock == nil:
		return nil, errors.New("audit labels: Stock is required")
	}
	return &AuditLabels{
		orders: s.Orders, catalog: s.Catalog, suppliers: s.Suppliers, customers: s.Customers,
		purchasing: s.Purchasing, stock: s.Stock,
	}, nil
}

// Failed returns how many label reads failed since the adapter was built
// with an error that is not just "may not read" or "gone", for a metric or a
// log line that names no subject.
func (a *AuditLabels) Failed() int64 { return a.failed.Load() }

// Labels implements appaudit.Labels. It returns an error only when ctx has
// ended.
func (a *AuditLabels) Labels(ctx context.Context, subjects []audit.Subject) (map[audit.Subject]string, error) {
	out := make(map[audit.Subject]string, len(subjects))
	var stock []audit.Subject
	for _, s := range subjects {
		if s.Kind == audit.SubjectStockItem {
			stock = append(stock, s)
			continue
		}
		label, err := a.labelOf(ctx, s)
		if err != nil {
			if ctx.Err() != nil {
				return nil, fmt.Errorf("label of a %s: %w", s.Kind, ctx.Err())
			}
			a.failed.Add(1)
			continue
		}
		if label != "" {
			out[s] = label
		}
	}
	if len(stock) == 0 {
		return out, nil
	}
	if err := a.stockLabels(ctx, stock, out); err != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("labels of stock items: %w", ctx.Err())
		}
		a.failed.Add(1)
	}
	return out, nil
}

// unreadable reports whether err only means the reader may not see the
// subject: no permission, gone, or the context switched off (Estoque or
// Produção). Those are not counted as failures.
func unreadable(err error) bool {
	return errors.Is(err, shared.ErrForbidden) || errors.Is(err, shared.ErrNotFound) ||
		errors.Is(err, appinventory.ErrStockDisabled) || errors.Is(err, appproduction.ErrProductionDisabled)
}

// labelOf reads the label of one subject; "" with no error means it has none
// to show. An id that is not a uuid, which the log never holds, has none.
func (a *AuditLabels) labelOf(ctx context.Context, s audit.Subject) (string, error) {
	id, err := shared.ParseID(s.ID)
	if err != nil {
		return "", nil //nolint:nilerr // an unparseable id has no label; the entry still shows
	}
	label, err := a.read(ctx, s.Kind, id)
	if unreadable(err) {
		return "", nil
	}
	return label, err
}

func (a *AuditLabels) read(ctx context.Context, kind audit.SubjectKind, id shared.ID) (string, error) {
	switch kind {
	case audit.SubjectOrder:
		v, err := a.orders.Get(ctx, shared.OrderID(id))
		return v.Number, err
	case audit.SubjectItem:
		v, err := a.catalog.GetItem(ctx, shared.ItemID(id))
		return v.Name, err
	case audit.SubjectKit:
		v, err := a.catalog.GetKit(ctx, shared.KitID(id))
		return v.Name, err
	case audit.SubjectSupplier:
		names, err := a.suppliers.Names(ctx, []shared.SupplierID{shared.SupplierID(id)})
		return names[shared.SupplierID(id)], err
	case audit.SubjectCustomer:
		v, err := a.customers.Get(ctx, shared.CustomerID(id))
		return v.Name, err
	case audit.SubjectSupplierOrder:
		v, err := a.purchasing.SupplierOrder(ctx, shared.SupplierOrderID(id))
		if err != nil {
			return "", err
		}
		return v.Number.String(), nil
	default:
		return "", nil
	}
}

// stockLabels names stock items from one read of the stock list: the item's
// name with the choices that split its stock, as the Estoque screen shows
// it. A stock item the list does not hold (archived, off) is left out.
func (a *AuditLabels) stockLabels(ctx context.Context, subjects []audit.Subject, out map[audit.Subject]string) error {
	view, err := a.stock.Stock(ctx, appinventory.StockFilter{})
	if unreadable(err) {
		return nil
	}
	if err != nil {
		return err
	}
	byID := make(map[string]string, len(view.Items))
	for _, it := range view.Items {
		byID[shared.ID(it.ID).String()] = stockLabel(it)
	}
	for _, s := range subjects {
		if label, ok := byID[s.ID]; ok {
			out[s] = label
		}
	}
	return nil
}

func stockLabel(it appinventory.StockItemView) string {
	if len(it.Choices) == 0 {
		return it.Name
	}
	parts := make([]string, len(it.Choices))
	for i, c := range it.Choices {
		parts[i] = c.Label
	}
	return it.Name + " (" + strings.Join(parts, ", ") + ")"
}
