package order

import (
	"context"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
)

// Shipping is what orders ask of the shipping context (ADR 0038):
// adapter/inproc/order_shipping.go implements it over app/shipping's
// ForOrders and adds no power. A nil Shipping in Deps means the shipping
// context is not wired: a quote then has no option at all and no label can
// be bought, but typed tracking codes are still noted in the history.
//
// Every method runs in the caller's context and transaction, with its
// principal; the shipping side authorizes (order:write, shipping:buy, or the
// store page scope for Store requests).
type Shipping interface {
	// Quote merges the store's Tabela de frete and Melhor Envio for req.
	Quote(ctx context.Context, req ShippingRequest) (shipping.QuoteResult, error)
	// Option returns the option id of a quote of req, from the cache or by
	// quoting again. It returns an error matching ErrShippingOptionGone when
	// a fresh quote no longer has it.
	Option(ctx context.Context, req ShippingRequest, id shipping.OptionID) (shipping.Option, error)
	// RecordTyped stores a code staff typed for the order, in the caller's
	// transaction.
	RecordTyped(ctx context.Context, order shared.OrderID, ref shipping.TrackingRef) (shipping.ShipmentRecord, error)
	// BuyLabel buys the order's labels (shipping:buy) and resumes a purchase
	// that stopped half way. Its answer carries the label cost: the caller
	// shows it to the owner only.
	BuyLabel(ctx context.Context, req shipping.LabelRequest) ([]shipping.ShipmentRecord, error)
	// Shipment reads one shipment of the order; another order's shipment is
	// not found.
	Shipment(ctx context.Context, order shared.OrderID, id shared.ShipmentID) (shipping.ShipmentRecord, error)
	// ClientShipments reads the client view of the order's shipments, in a
	// store page or client scope. It has no field for a label cost.
	ClientShipments(ctx context.Context, order shared.OrderID) ([]ClientShipmentRecord, error)
	// Tracking reads what the order's shipments say of its trip (ADR 0041):
	// the order's CarrierFacts, an undelivered label, a code typed with no
	// label (order:read).
	Tracking(ctx context.Context, order shared.OrderID) (shipping.OrderTracking, error)
}

// ShippingRequest is a quote: the cart, the destination CEP (8 digits) and
// whether the store page asks. The UF is never part of it: a table rule
// matches on the CEP's own UF (code design section 11, H1).
type ShippingRequest struct {
	Cart       shipping.Cart
	PostalCode string
	Store      bool
}

// ClientShipmentRecord is one shipment as the client view of the shipping
// context gives it: the carrier, the code, the service, the state and the
// events a client may see. It has no field for a label cost, a Melhor Envio
// id or a supplier code (rule 7).
type ClientShipmentRecord struct {
	Carrier     shipping.Carrier
	CarrierName string
	Code        string // empty until the carrier gives one
	ServiceName string
	State       shipping.ShipmentState
	PostedAt    time.Time
	DeliveredAt time.Time
	Events      []ClientEventRecord
}

// ClientEventRecord is one thing a carrier reported.
type ClientEventRecord struct {
	Kind shipping.EventKind
	At   time.Time
}

// Packages are the catalog's current "Peso e medidas" of some items and
// kits: an entry exists only for a product that has a package.
type Packages struct {
	Items map[shared.ItemID]shipping.Package
	Kits  map[shared.KitID]shipping.Package
}

func (p Packages) item(id shared.ItemID) *shipping.Package {
	if pkg, ok := p.Items[id]; ok {
		return &pkg
	}
	return nil
}

func (p Packages) kit(id shared.KitID) *shipping.Package {
	if pkg, ok := p.Kits[id]; ok {
		return &pkg
	}
	return nil
}
