package fake

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
)

// Packages implements apporder.Catalog: the "Peso e medidas" of the items
// and kits that have one, for staff (order:write).
func (c *Catalog) Packages(ctx context.Context, items []shared.ItemID, kits []shared.KitID) (apporder.Packages, error) {
	if _, err := authz.Require(ctx, identity.PermOrderWrite); err != nil {
		return apporder.Packages{}, err
	}
	return c.packages(items, kits), nil
}

// StorePackages implements apporder.Catalog in a store page scope.
func (c *Catalog) StorePackages(ctx context.Context, items []shared.ItemID, kits []shared.KitID) (apporder.Packages, error) {
	if !appshared.ScopeFrom(ctx).Store {
		return apporder.Packages{}, errNotStoreScope
	}
	return c.packages(items, kits), nil
}

func (c *Catalog) packages(items []shared.ItemID, kits []shared.KitID) apporder.Packages {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := apporder.Packages{Items: map[shared.ItemID]shipping.Package{}, Kits: map[shared.KitID]shipping.Package{}}
	for _, id := range items {
		if p := c.items[id].Package; p != nil {
			out.Items[id] = *p
		}
	}
	for _, id := range kits {
		if p := c.kits[id].Package; p != nil {
			out.Kits[id] = *p
		}
	}
	return out
}

// Shipping is an apporder.Shipping with canned answers. Like the real one it
// authorizes: a staff quote needs order:write, a store request a store page
// scope, a label shipping:buy.
type Shipping struct {
	mu    sync.Mutex
	next  func() shared.ID
	quote shipping.QuoteResult
	// QuoteErr, when set, is returned by Quote and Option.
	QuoteErr error
	// LabelErr, when set, is returned by BuyLabel.
	LabelErr error
	// TypedErr, when set, is returned by RecordTyped, ClientErr by
	// ClientShipments and TrackingErr by Tracking.
	TypedErr, ClientErr, TrackingErr error

	quotes    []apporder.ShippingRequest
	typed     []Typed
	labels    []shipping.LabelRequest
	shipments map[shared.ShipmentID]shipping.ShipmentRecord
	clients   map[shared.OrderID][]apporder.ClientShipmentRecord
	cost      shared.Money
}

// Typed is a code RecordTyped stored.
type Typed struct {
	Order shared.OrderID
	Ref   shipping.TrackingRef
}

var _ apporder.Shipping = (*Shipping)(nil)

// NewShipping returns a shipping fake with no option; next makes ids.
func NewShipping(next func() shared.ID) *Shipping {
	return &Shipping{
		next: next, shipments: map[shared.ShipmentID]shipping.ShipmentRecord{},
		clients: map[shared.OrderID][]apporder.ClientShipmentRecord{},
	}
}

// SetQuote sets what Quote answers and Option reads from.
func (f *Shipping) SetQuote(q shipping.QuoteResult) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.quote = q
}

// SetLabelCost sets the cost every label of BuyLabel carries.
func (f *Shipping) SetLabelCost(c shared.Money) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cost = c
}

// SetClientShipments sets the client view of order's shipments.
func (f *Shipping) SetClientShipments(id shared.OrderID, list ...apporder.ClientShipmentRecord) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.clients[id] = list
}

// Quotes returns the requests Quote and Option received.
func (f *Shipping) Quotes() []apporder.ShippingRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.quotes)
}

// TypedCodes returns the codes RecordTyped stored.
func (f *Shipping) TypedCodes() []Typed {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.typed)
}

// LabelRequests returns the requests BuyLabel received.
func (f *Shipping) LabelRequests() []shipping.LabelRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.labels)
}

// AddShipment stores a shipment Shipment can read.
func (f *Shipping) AddShipment(rec shipping.ShipmentRecord) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.shipments[rec.ID] = rec
}

func (f *Shipping) authorize(ctx context.Context, store bool) error {
	if store {
		_, err := authz.RequireStore(ctx)
		return err
	}
	_, err := authz.Require(ctx, identity.PermOrderWrite)
	return err
}

// Quote implements apporder.Shipping.
func (f *Shipping) Quote(ctx context.Context, req apporder.ShippingRequest) (shipping.QuoteResult, error) {
	if err := f.authorize(ctx, req.Store); err != nil {
		return shipping.QuoteResult{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.quotes = append(f.quotes, req)
	if f.QuoteErr != nil {
		return shipping.QuoteResult{}, f.QuoteErr
	}
	q := f.quote
	q.Options = slices.Clone(q.Options)
	return q, nil
}

// Option implements apporder.Shipping: the option of the canned quote with
// that id, or apporder.ErrShippingOptionGone.
func (f *Shipping) Option(ctx context.Context, req apporder.ShippingRequest, id shipping.OptionID) (shipping.Option, error) {
	q, err := f.Quote(ctx, req)
	if err != nil {
		return shipping.Option{}, err
	}
	for _, o := range q.Options {
		if o.ID == id {
			return o, nil
		}
	}
	return shipping.Option{}, apporder.ErrShippingOptionGone
}

// RecordTyped implements apporder.Shipping.
func (f *Shipping) RecordTyped(ctx context.Context, id shared.OrderID, ref shipping.TrackingRef) (shipping.ShipmentRecord, error) {
	by, err := authz.Require(ctx, identity.PermOrderWrite)
	if err != nil {
		return shipping.ShipmentRecord{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.TypedErr != nil {
		return shipping.ShipmentRecord{}, f.TypedErr
	}
	rec := shipping.ShipmentRecord{
		Tenant: by.TenantID(), ID: shared.ShipmentID(f.next()), Order: id, Kind: shipping.ShipmentTyped, State: shipping.StatePosted,
		Ref: ref, Volume: 1, Volumes: 1, CreatedBy: by.UserID(), CreatedAt: time.Unix(0, 0).UTC(), Version: 1,
	}
	f.typed = append(f.typed, Typed{Order: id, Ref: ref})
	f.shipments[rec.ID] = rec
	return rec, nil
}

// BuyLabel implements apporder.Shipping: one generated label per request,
// carrying the cost set by SetLabelCost.
func (f *Shipping) BuyLabel(ctx context.Context, req shipping.LabelRequest) ([]shipping.ShipmentRecord, error) {
	by, err := authz.Require(ctx, identity.PermShippingBuy)
	if err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.labels = append(f.labels, req)
	if f.LabelErr != nil {
		return nil, f.LabelErr
	}
	rec := shipping.ShipmentRecord{
		Tenant: by.TenantID(), ID: shared.ShipmentID(f.next()), Order: req.Order, Kind: shipping.ShipmentLabel, State: shipping.StateGenerated,
		Service: req.Choice.Option.Service, ServiceName: req.Choice.Option.ServiceName, Volume: 1, Volumes: 1,
		CreatedBy: by.UserID(), CreatedAt: time.Unix(0, 0).UTC(), Version: 1,
	}
	if !f.cost.IsZero() {
		c := f.cost
		rec.LabelCost = &c
	}
	f.shipments[rec.ID] = rec
	return []shipping.ShipmentRecord{rec}, nil
}

// Shipment implements apporder.Shipping: another order's shipment is not
// found.
func (f *Shipping) Shipment(ctx context.Context, id shared.OrderID, shipment shared.ShipmentID) (shipping.ShipmentRecord, error) {
	if _, err := authz.Require(ctx, identity.PermOrderRead); err != nil {
		return shipping.ShipmentRecord{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	rec, ok := f.shipments[shipment]
	if !ok || rec.Order != id {
		return shipping.ShipmentRecord{}, fmt.Errorf("fake shipping: shipment %s: %w", shipment, shared.ErrNotFound)
	}
	return rec, nil
}

// ClientShipments implements apporder.Shipping for a store page or client
// scope.
func (f *Shipping) ClientShipments(ctx context.Context, id shared.OrderID) ([]apporder.ClientShipmentRecord, error) {
	if _, cerr := authz.RequireClient(ctx); cerr != nil {
		if _, serr := authz.RequireStore(ctx); serr != nil {
			return nil, errors.Join(cerr, serr)
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.ClientErr != nil {
		return nil, f.ClientErr
	}
	return slices.Clone(f.clients[id]), nil
}

// SetShipmentState moves a stored shipment to state, as the carrier's events
// would: posted gives a label a code, delivered every one before.
func (f *Shipping) SetShipmentState(id shared.ShipmentID, state shipping.ShipmentState) {
	f.mu.Lock()
	defer f.mu.Unlock()
	rec := f.shipments[id]
	rec.State = state
	f.shipments[id] = rec
}

// Tracking implements apporder.Shipping: shipping.TrackOrder over the
// order's stored shipments, as the real context reads them (order:read).
func (f *Shipping) Tracking(ctx context.Context, id shared.OrderID) (shipping.OrderTracking, error) {
	if _, err := authz.Require(ctx, identity.PermOrderRead); err != nil {
		return shipping.OrderTracking{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.TrackingErr != nil {
		return shipping.OrderTracking{}, f.TrackingErr
	}
	var list []*shipping.Shipment
	for _, rec := range f.shipments {
		if rec.Order != id {
			continue
		}
		s, err := shipping.RestoreShipment(rec)
		if err != nil {
			return shipping.OrderTracking{}, fmt.Errorf("fake shipping: restore shipment %s: %w", rec.ID, err)
		}
		list = append(list, s)
	}
	return shipping.TrackOrder(list), nil
}
