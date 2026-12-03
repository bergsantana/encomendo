package order

import (
	"context"
	"fmt"
	"slices"

	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
)

// msgCEP is the design document's refusal of a CEP (the frete calculator).
const msgCEP = "Confira o CEP: use 8 dígitos."

// ShippingOptionView is one quoted way to ship, as staff see it. Carrier and
// CarrierName are empty for a table option (the store's own delivery), whose
// ServiceName is the rule's label. NeedsRecipientDocument says the carrier
// asks for the recipient's CPF on its label, so "Comprar etiqueta" can ask
// up front.
type ShippingOptionView struct {
	ID                     shipping.OptionID
	Source                 shipping.Source
	Carrier                shipping.Carrier
	CarrierName            string
	ServiceName            string
	Price                  shared.Money
	Days                   int
	Free                   bool
	NeedsRecipientDocument bool
}

// ShippingQuoteView is the frete calculator: the options by price, why Melhor
// Envio gave none when it did not, and, with missing_packages, the names of
// the products without "Peso e medidas".
type ShippingQuoteView struct {
	Options  []ShippingOptionView
	Provider shipping.ProviderState
	Missing  []string
	HasTable bool
}

// ShippingQuote answers the frete calculator for the lines and the CEP
// (order:write): the store's table and Melhor Envio, merged and sorted by
// price. Nothing is saved. With Order set the lines are priced as Change
// would price them. It returns a *shared.ValidationError for a bad CEP or
// lines, and the catalog's refusals. A store with no shipping source answers
// no option, never an error.
func (s *Service) ShippingQuote(ctx context.Context, in ShippingQuoteInput) (ShippingQuoteView, error) {
	by, err := authz.Require(ctx, identity.PermOrderWrite)
	if err != nil {
		return ShippingQuoteView{}, err
	}
	cep, ok := shared.NormalizeCEP(in.PostalCode)
	if !ok {
		return ShippingQuoteView{}, shared.NewValidationError(shared.FieldError{Field: "postalCode", Message: msgCEP})
	}
	var out ShippingQuoteView
	err = s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		specs, err := s.quoteSpecs(ctx, by, in)
		if err != nil {
			return err
		}
		cart, err := s.cartOf(ctx, specs, false)
		if err != nil {
			return err
		}
		res, err := s.quoteCart(ctx, cart, cep, false)
		if err != nil {
			return err
		}
		out = shippingQuoteView(res)
		return nil
	})
	return out, err
}

// quoteSpecs resolves the lines of a shipping quote: through the catalog for
// a new order, and as Change resolves them for an existing one.
func (s *Service) quoteSpecs(ctx context.Context, by shared.Principal, in ShippingQuoteInput) ([]order.LineSpec, error) {
	if in.Order.IsZero() {
		return s.newLines(ctx, in.Lines)
	}
	o, err := s.load(ctx, by.TenantID(), in.Order)
	if err != nil {
		return nil, err
	}
	return s.changeLines(ctx, o, in.Lines)
}

// quoteCart asks the shipping context for the options of cart, or answers
// none (Melhor Envio "off") when it is not wired.
func (s *Service) quoteCart(ctx context.Context, cart shipping.Cart, cep string, store bool) (shipping.QuoteResult, error) {
	if s.d.Shipping == nil {
		return shipping.QuoteResult{Provider: shipping.ProviderOff}, nil
	}
	res, err := s.d.Shipping.Quote(ctx, ShippingRequest{Cart: cart, PostalCode: cep, Store: store})
	if err != nil {
		return shipping.QuoteResult{}, fmt.Errorf("quote the frete: %w", err)
	}
	return res, nil
}

// optionOf returns the option id of a quote of cart: the cached one or a
// fresh quote. Without a shipping context no option exists.
func (s *Service) optionOf(ctx context.Context, cart shipping.Cart, cep string, store bool, id shipping.OptionID) (shipping.Option, error) {
	if s.d.Shipping == nil {
		return shipping.Option{}, ErrShippingOptionGone
	}
	opt, err := s.d.Shipping.Option(ctx, ShippingRequest{Cart: cart, PostalCode: cep, Store: store}, id)
	if err != nil {
		return shipping.Option{}, fmt.Errorf("read the freight option %s: %w", id, err)
	}
	return opt, nil
}

func shippingQuoteView(res shipping.QuoteResult) ShippingQuoteView {
	v := ShippingQuoteView{Provider: res.Provider, Missing: slices.Clone(res.Missing), HasTable: res.HasTable}
	for _, o := range res.Options {
		ov := ShippingOptionView{
			ID: o.ID, Source: o.Source, Carrier: o.Carrier, CarrierName: o.CarrierName, ServiceName: o.ServiceName,
			Price: o.Price, Days: o.Days, Free: o.Free,
		}
		ov.NeedsRecipientDocument = o.Carrier != "" && o.Carrier.NeedsRecipientDocument()
		v.Options = append(v.Options, ov)
	}
	return v
}

// cartOf builds the cart a quote prices from resolved lines: every line's
// parcels, shaped by the catalog's current packages, and the items' total.
// The store page reads the packages of the published catalog only.
func (s *Service) cartOf(ctx context.Context, specs []order.LineSpec, store bool) (shipping.Cart, error) {
	items, kits := productIDs(specs)
	read := s.d.Catalog.Packages
	if store {
		read = s.d.Catalog.StorePackages
	}
	pk, err := read(ctx, items, kits)
	if err != nil {
		return shipping.Cart{}, fmt.Errorf("read the packages: %w", err)
	}
	return cartFrom(specs, pk)
}

// cartFrom turns specs into a cart with LineParcels, so a label packs what
// the quote priced (ADR 0038 answer 14).
func cartFrom(specs []order.LineSpec, pk Packages) (shipping.Cart, error) {
	var cart shipping.Cart
	for i, sp := range specs {
		if i == 0 {
			cart.Value = sp.Price
		} else {
			sum, err := cart.Value.Add(sp.Price)
			if err != nil {
				return shipping.Cart{}, fmt.Errorf("sum the cart: %w", err)
			}
			cart.Value = sum
		}
		cart.Parcels = append(cart.Parcels, shipping.LineParcels(lineShape(sp, pk))...)
	}
	return cart, nil
}

// lineShape is what LineParcels needs of one resolved line.
func lineShape(sp order.LineSpec, pk Packages) shipping.LineShape {
	shape := shipping.LineShape{Price: sp.Price}
	if k := sp.Kit; k != nil {
		shape.KitRef, shape.KitName, shape.KitPackage = "kit:"+k.Kit.String(), k.Name, pk.kit(k.Kit)
	}
	for _, it := range sp.Items {
		snap := it.Snapshot
		shape.Items = append(shape.Items, shipping.ItemShape{
			Ref: "item:" + snap.CatalogItem.String(), Name: snap.Name, Package: pk.item(snap.CatalogItem),
			Quantity: snap.Quantity, UnitPrice: snap.UnitPrice,
		})
	}
	return shape
}

// productIDs lists, once each, the catalog items and kits of specs.
func productIDs(specs []order.LineSpec) ([]shared.ItemID, []shared.KitID) {
	var items []shared.ItemID
	var kits []shared.KitID
	for _, sp := range specs {
		if sp.Kit != nil && !slices.Contains(kits, sp.Kit.Kit) {
			kits = append(kits, sp.Kit.Kit)
		}
		for _, it := range sp.Items {
			if id := it.Snapshot.CatalogItem; !slices.Contains(items, id) {
				items = append(items, id)
			}
		}
	}
	return items, kits
}
