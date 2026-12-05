package inproc

import (
	"context"
	"errors"
	"fmt"

	appcatalog "github.com/bergsantana/encomendo/backend/internal/app/catalog"
	appcustomer "github.com/bergsantana/encomendo/backend/internal/app/customer"
	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/customer"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// The order context's ports onto the catalog, customer and tenancy
// contexts. Each adapter maps types and nothing more; the use cases on the
// other side check their own permissions.

var _ apporder.Workflows = (*OrderWorkflows)(nil)

// CatalogOrderLines is what OrderCatalog needs of app/catalog: the order
// reads of *appcatalog.Service, and its packages for a frete (ADR 0038).
type CatalogOrderLines interface {
	OrderLines(ctx context.Context, reqs []appcatalog.OrderLineRequest) ([]appcatalog.OrderLine, error)
	StoreLines(ctx context.Context, reqs []appcatalog.OrderLineRequest) ([]appcatalog.OrderLine, error)
	Sourcing(ctx context.Context, ids []shared.ItemID) (map[shared.ItemID]appcatalog.SupplierSnapshot, error)
	Packages(ctx context.Context, items []shared.ItemID, kits []shared.KitID) (appcatalog.Packages, error)
	StorePackages(ctx context.Context, items []shared.ItemID, kits []shared.KitID) (appcatalog.Packages, error)
}

// OrderCatalog implements apporder.Catalog over app/catalog.
type OrderCatalog struct{ catalog CatalogOrderLines }

var _ apporder.Catalog = (*OrderCatalog)(nil)

// NewOrderCatalog returns the order's catalog port.
func NewOrderCatalog(c CatalogOrderLines) *OrderCatalog { return &OrderCatalog{catalog: c} }

// OrderLines resolves the lines through the catalog (order:write there) and
// maps them to the order's line specs, ids left zero.
func (c *OrderCatalog) OrderLines(ctx context.Context, reqs []apporder.LineRequest) ([]order.LineSpec, error) {
	return lineSpecs(ctx, reqs, c.catalog.OrderLines)
}

// StoreLines resolves a store page order's lines through the catalog, which
// answers only in a store page scope and leaves every supplier and cost
// empty. The mapping is the one of OrderLines.
func (c *OrderCatalog) StoreLines(ctx context.Context, reqs []apporder.LineRequest) ([]order.LineSpec, error) {
	return lineSpecs(ctx, reqs, c.catalog.StoreLines)
}

// Sourcing returns the staff-only sourcing of the catalog items of ids,
// which the catalog reads for order:write callers only. An item it does not
// answer for is absent from the map.
func (c *OrderCatalog) Sourcing(ctx context.Context, ids []shared.ItemID) (map[shared.ItemID]order.Sourcing, error) {
	snaps, err := c.catalog.Sourcing(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make(map[shared.ItemID]order.Sourcing, len(snaps))
	for id, s := range snaps {
		out[id] = sourcingOf(s.MainSupplier, s.BackupSupplier, s.Cost)
	}
	return out, nil
}

// Packages returns the current "Peso e medidas" of the items and kits that
// have one, through the catalog (order:write there), for a quote or a label.
func (c *OrderCatalog) Packages(ctx context.Context, items []shared.ItemID, kits []shared.KitID) (apporder.Packages, error) {
	p, err := c.catalog.Packages(ctx, items, kits)
	if err != nil {
		return apporder.Packages{}, err
	}
	return apporder.Packages(p), nil
}

// StorePackages is Packages for the store page's scope, through the
// published catalog only; the packages never reach the client.
func (c *OrderCatalog) StorePackages(ctx context.Context, items []shared.ItemID, kits []shared.KitID) (apporder.Packages, error) {
	p, err := c.catalog.StorePackages(ctx, items, kits)
	if err != nil {
		return apporder.Packages{}, err
	}
	return apporder.Packages(p), nil
}

// lineSpecs maps reqs to the catalog's request type, resolves them with
// resolve and maps the lines back.
func lineSpecs(
	ctx context.Context, reqs []apporder.LineRequest,
	resolve func(context.Context, []appcatalog.OrderLineRequest) ([]appcatalog.OrderLine, error),
) ([]order.LineSpec, error) {
	in := make([]appcatalog.OrderLineRequest, len(reqs))
	for i, r := range reqs {
		in[i] = appcatalog.OrderLineRequest{Kit: r.Kit, Item: r.Item, Quantity: r.Quantity, Swaps: r.Swaps}
		for _, o := range r.Options {
			in[i].Options = append(in[i].Options, appcatalog.OptionChoice{Item: o.Item, Option: o.Option, Choice: o.Choice})
		}
	}
	lines, err := resolve(ctx, in)
	if err != nil {
		return nil, err
	}
	out := make([]order.LineSpec, len(lines))
	for i, l := range lines {
		out[i] = lineSpec(l)
	}
	return out, nil
}

func lineSpec(l appcatalog.OrderLine) order.LineSpec {
	spec := order.LineSpec{Price: l.Price, AssemblyDays: l.AssemblyDays, SafetyMarginDays: l.SafetyMarginDays, AsksDeposit: l.AsksDeposit}
	if k := l.Kit; k != nil {
		snap := order.KitSnapshot{Kit: k.ID, Name: k.Name}
		for _, sw := range k.Swaps {
			snap.Swaps = append(snap.Swaps, order.SwapSnapshot{Removed: sw.Removed, Added: sw.Added, RemovedName: sw.RemovedName, AddedName: sw.AddedName})
		}
		spec.Kit = &snap
	}
	for _, it := range l.Items {
		spec.Items = append(spec.Items, order.ItemSpec{Snapshot: itemSnapshot(it), Sourcing: sourcing(it)})
	}
	return spec
}

func itemSnapshot(it appcatalog.OrderItem) order.ItemSnapshot {
	snap := order.ItemSnapshot{
		CatalogItem: it.Item, Name: it.Name, SourcingMode: it.SourcingMode, UnitPrice: it.UnitPrice,
		Quantity: it.Quantity, LeadDays: it.ReadyDays,
	}
	for _, o := range it.Options {
		snap.Options = append(snap.Options, order.ChosenOption{
			Option: o.Option, Choice: o.Choice, Name: o.Name, Label: o.Label, ExtraPrice: o.ExtraPrice, ExtraDays: o.ExtraDays,
			SplitsStock: o.SplitsStock,
		})
	}
	return snap
}

// sourcing is the staff-only half of a resolved item.
func sourcing(it appcatalog.OrderItem) order.Sourcing {
	return sourcingOf(it.MainSupplier, it.BackupSupplier, it.Cost)
}

// sourcingOf maps the main supplier, the backup and the cost of an item.
func sourcingOf(main, backup *appcatalog.SupplierFact, cost *shared.Money) order.Sourcing {
	src := order.Sourcing{Cost: cost}
	if main != nil {
		src.Supplier, src.SupplierName = main.ID, main.Name
	}
	if backup != nil {
		src.Backup = &order.BackupSource{Supplier: backup.ID, Name: backup.Name, LeadDays: backup.LeadDays, Cost: backup.Cost}
	}
	return src
}

// OrderCustomers implements apporder.Customers over app/customer.
type OrderCustomers struct {
	customers appcustomer.UseCases
	store     StoreCustomers
}

var _ apporder.Customers = (*OrderCustomers)(nil)

// NewOrderCustomers returns the order's customer port.
func NewOrderCustomers(c appcustomer.UseCases) *OrderCustomers { return &OrderCustomers{customers: c} }

// Get returns the customer's facts (order:read on the customer side).
func (c *OrderCustomers) Get(ctx context.Context, id shared.CustomerID) (apporder.CustomerFacts, error) {
	v, err := c.customers.Get(ctx, id)
	if err != nil {
		return apporder.CustomerFacts{}, err
	}
	return customerFacts(v), nil
}

// FindOrCreate returns the store's customer with phone, unchanged, or
// creates one with name and phone (order:write on the customer side). When
// a concurrent order created the customer first, it finds that one.
//
// Milestone 7: on the public store page a phone proves nothing, so the
// store page must answer no facts (name, addresses) of a customer matched
// only by phone, and use no stored address (docs/plans/m4-code-design.md
// section 8).
//
// doc, the CPF or CNPJ typed in Novo pedido, goes to a new customer, and to
// a found one only when it had none (ADR 0042).
func (c *OrderCustomers) FindOrCreate(ctx context.Context, name, phone string, doc customer.Document) (apporder.CustomerFacts, error) {
	v, err := c.customers.ByPhone(ctx, phone)
	if err == nil {
		return c.FillDocument(ctx, v.ID, doc)
	}
	if !errors.Is(err, customer.ErrNotFound) {
		return apporder.CustomerFacts{}, fmt.Errorf("find customer by phone: %w", err)
	}
	spec := customer.Spec{Name: name, Phone: phone, Document: customer.DocumentSpec{Kind: string(doc.Kind()), Value: doc.Reveal()}}
	v, err = c.customers.Create(ctx, appcustomer.CreateInput{Spec: spec})
	if errors.Is(err, appcustomer.ErrPhoneTaken) {
		v, err = c.customers.ByPhone(ctx, phone)
		if err == nil {
			return c.FillDocument(ctx, v.ID, doc)
		}
	}
	if err != nil {
		return apporder.CustomerFacts{}, err
	}
	return customerFacts(v), nil
}

// FillDocument gives the customer doc when it has none, through the
// customer use case (order:write), and answers the customer as it is now.
func (c *OrderCustomers) FillDocument(ctx context.Context, id shared.CustomerID, doc customer.Document) (apporder.CustomerFacts, error) {
	v, err := c.customers.FillDocument(ctx, id, doc)
	if err != nil {
		return apporder.CustomerFacts{}, err
	}
	return customerFacts(v), nil
}

// AddAddress adds a to the customer through the customer use case (order:write
// there, so staff may add an address from an order and never edit one). The
// returned address carries the id the customer gave it.
func (c *OrderCustomers) AddAddress(ctx context.Context, id shared.CustomerID, a order.DeliveryAddress) (order.DeliveryAddress, error) {
	added, err := c.customers.AddAddress(ctx, id, customer.AddressSpec(a))
	if err != nil {
		return order.DeliveryAddress{}, err
	}
	return order.DeliveryAddress(added), nil
}

func customerFacts(v appcustomer.View) apporder.CustomerFacts {
	f := apporder.CustomerFacts{ID: v.ID, Name: v.Name, Phone: v.Phone, Document: v.Document}
	for _, a := range v.Addresses {
		f.Addresses = append(f.Addresses, order.DeliveryAddress{
			ID: a.ID, Label: a.Label, CEP: a.CEP, Street: a.Street, Number: a.Number,
			Complement: a.Complement, District: a.District, City: a.City, State: a.State,
		})
	}
	return f
}

// OrderStore implements apporder.Store over tenancy's StoreDefaults.
type OrderStore struct{ tenancy TenancyDefaults }

var _ apporder.Store = (*OrderStore)(nil)

// NewOrderStore returns the order's store port.
func NewOrderStore(t TenancyDefaults) *OrderStore { return &OrderStore{tenancy: t} }

// Facts returns the store's identity, defaults and time zone.
func (s *OrderStore) Facts(ctx context.Context) (apporder.StoreFacts, error) {
	v, err := s.tenancy.StoreDefaults(ctx)
	if err != nil {
		return apporder.StoreFacts{}, err
	}
	loc, err := v.TimeZone.Location()
	if err != nil {
		return apporder.StoreFacts{}, fmt.Errorf("store time zone %q: %w", v.TimeZone, err)
	}
	return apporder.StoreFacts{
		Name: v.StoreName, Slug: v.Slug, WhatsApp: v.WhatsAppPhone, Currency: v.Currency,
		AsksDeposit: v.AsksDeposit, DepositPercent: v.DepositPercent, AssemblyDays: v.AssemblyDays, SafetyMarginDays: v.SafetyMarginDays,
		Location: loc, PurchaseBeforeDeposit: v.PurchaseBeforeDeposit,
		StockEnabled: v.StockEnabled, ProductionEnabled: v.ProductionEnabled, WeeklyCapacity: v.WeeklyCapacity,
		PaysAtCheckout: v.PaysAtCheckout,
	}, nil
}
