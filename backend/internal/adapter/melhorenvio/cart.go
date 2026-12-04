package melhorenvio

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"

	appshipping "github.com/bergsantana/encomendo/backend/internal/app/shipping"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
)

// AddToCart puts one label in the account's cart (POST /api/v2/me/cart). The
// write is sent once: after a lost answer the caller looks the item up by its
// tag (FindInCart) before adding again, because Melhor Envio does not
// deduplicate. The label's content is the invoice when CartInput.InvoiceKey
// is set, else a declaração de conteúdo that lists each parcel's value
// whether or not the value is insured (docs/plans/m11-code-design.md, A9).
func (cl *Client) AddToCart(ctx context.Context, access appshipping.Secret, in appshipping.CartInput) (appshipping.CartItem, error) {
	var out cartEntry
	err := cl.do(ctx, call{method: http.MethodPost, path: "/api/v2/me/cart", token: access, body: cartRequestOf(in), out: &out})
	if err != nil {
		return appshipping.CartItem{}, err
	}
	return cartItemOf("POST /api/v2/me/cart", out)
}

func cartItemOf(where string, e cartEntry) (appshipping.CartItem, error) {
	cents, err := e.Price.Cents()
	if err != nil || e.ID == "" {
		return appshipping.CartItem{}, fmt.Errorf("melhorenvio %s: %w: the cart item has no id or price", where, appshipping.ErrProviderUnavailable)
	}
	price, err := brl(cents)
	if err != nil {
		return appshipping.CartItem{}, err
	}
	return appshipping.CartItem{ID: e.ID, Protocol: e.Protocol, Price: price}, nil
}

func cartRequestOf(in appshipping.CartInput) cartRequest {
	var insured, value int64
	req := cartRequest{Service: json.Number(in.ServiceID), From: senderOf(in.From), To: recipientOf(in.To)}
	for _, p := range in.Plan.Parcels {
		value += p.Value.Cents()
		req.Products = append(req.Products, productOf(p))
	}
	if in.Declare {
		insured = value
	}
	for _, v := range in.Plan.Volumes {
		req.Volumes = append(req.Volumes, cartVolume{
			Height: v.Package.HeightCm(), Width: v.Package.WidthCm(), Length: v.Package.LengthCm(),
			Weight: json.Number(GramsToKg(v.Package.WeightGrams())),
		})
	}
	req.Options = cartOptions{InsuranceValue: json.Number(FormatReais(insured)), NonCommercial: in.InvoiceKey == "", Tags: tagsOf(in)}
	if in.InvoiceKey != "" {
		req.Options.Invoice = &cartInvoice{Key: in.InvoiceKey}
	}
	return req
}

// productOf is a line of the content declaration. The unit value is exact
// when the quantity divides the parcel's value; otherwise the parcel goes as
// one line of quantity 1 and the quantity moves to the name, so the declared
// total never drifts by a cent.
func productOf(p shipping.Parcel) cartProduct {
	total := p.Value.Cents()
	q := int64(max(p.Quantity, 1))
	if total%q == 0 {
		return cartProduct{Name: p.Name, Quantity: int(q), UnitaryValue: json.Number(FormatReais(total / q))}
	}
	return cartProduct{Name: strconv.FormatInt(q, 10) + "x " + p.Name, Quantity: 1, UnitaryValue: json.Number(FormatReais(total))}
}

func senderOf(o shipping.Origin) cartPerson {
	p := cartPerson{
		Name: o.Name, Phone: o.Phone, Email: o.Email, Address: o.Street, Complement: o.Complement, Number: o.Number,
		District: o.District, City: o.City, CountryID: "BR", PostalCode: o.PostalCode, StateAbbr: o.State,
	}
	if o.DocumentKind == shipping.DocumentCNPJ {
		p.CompanyDocument = o.Document
	} else {
		p.Document = o.Document
	}
	return p
}

// recipientOf is the label's recipient. A CNPJ goes as company_document,
// as the sender's does; a CPF, or none, as document (ADR 0042).
func recipientOf(r shipping.Recipient) cartPerson {
	p := cartPerson{
		Name: r.Name, Phone: shared.Digits(r.Phone), Email: r.Email,
		Address: r.Address.Street, Complement: r.Address.Complement, Number: r.Address.Number, District: r.Address.District,
		City: r.Address.City, CountryID: "BR", PostalCode: r.Address.PostalCode, StateAbbr: r.Address.State,
	}
	if r.Document.Kind() == shipping.DocumentCNPJ {
		p.CompanyDocument = r.Document.Reveal()
	} else {
		p.Document = r.Document.Reveal()
	}
	return p
}

// tagsOf is the tag that finds the item again (the shipment id) and, for the
// store's own screens at Melhor Envio, the order number.
func tagsOf(in appshipping.CartInput) []cartTag {
	tags := []cartTag{{Tag: in.Tag}}
	if in.OrderNumber != "" {
		tags = append(tags, cartTag{Tag: in.OrderNumber})
	}
	return tags
}

// FindInCart looks a cart item up by its tag (GET /api/v2/me/cart, a few
// pages at most), so a retry after a lost answer finds what the first try
// made instead of adding a second label.
func (cl *Client) FindInCart(ctx context.Context, access appshipping.Secret, tag string) (appshipping.CartItem, bool, error) {
	for page := 1; page <= maxCartPages; page++ {
		var out cartPage
		err := cl.do(ctx, call{
			method: http.MethodGet, path: "/api/v2/me/cart", token: access, out: &out, read: true,
			query: url.Values{"page": {strconv.Itoa(page)}},
		})
		if err != nil {
			return appshipping.CartItem{}, false, err
		}
		for _, e := range out.Data {
			if hasTag(e, tag) && e.Status != statusCanceled {
				item, err := cartItemOf("GET /api/v2/me/cart", e)
				return item, err == nil, err
			}
		}
		if page >= out.LastPage {
			break
		}
	}
	return appshipping.CartItem{}, false, nil
}

func hasTag(e cartEntry, tag string) bool {
	for _, t := range e.Tags {
		if t.Tag == tag {
			return true
		}
	}
	return false
}

// RemoveFromCart takes an unpaid label out of the cart (DELETE
// /api/v2/me/cart/{id}); a label already paid is refused by Melhor Envio.
func (cl *Client) RemoveFromCart(ctx context.Context, access appshipping.Secret, providerOrderID string) error {
	return cl.do(ctx, call{method: http.MethodDelete, path: "/api/v2/me/cart/" + url.PathEscape(providerOrderID), token: access})
}

// OrderStatus reads one label back (GET /api/v2/me/orders/{id}): the source
// of truth for webhook events and for whether a checkout already happened.
func (cl *Client) OrderStatus(ctx context.Context, access appshipping.Secret, providerOrderID string) (appshipping.ProviderOrder, error) {
	var out orderResponse
	err := cl.do(ctx, call{method: http.MethodGet, path: "/api/v2/me/orders/" + url.PathEscape(providerOrderID), token: access, out: &out, read: true})
	if err != nil {
		return appshipping.ProviderOrder{}, err
	}
	return providerOrderOf(out), nil
}

func providerOrderOf(o orderResponse) appshipping.ProviderOrder {
	return appshipping.ProviderOrder{
		Status: o.Status, Tracking: o.Tracking, PaidAt: o.PaidAt.Time(), GeneratedAt: o.GeneratedAt.Time(),
		PostedAt: o.PostedAt.Time(), DeliveredAt: o.DeliveredAt.Time(), CanceledAt: o.CanceledAt.Time(),
	}
}

// statusCanceled is Melhor Envio's word for a cancelled label.
const statusCanceled = "canceled"
