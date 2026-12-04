package melhorenvio

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"

	appshipping "github.com/bergsantana/encomendo/backend/internal/app/shipping"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
)

// Balance reads GET /api/v2/me/balance: what the account can spend on labels.
func (cl *Client) Balance(ctx context.Context, access appshipping.Secret) (shared.Money, error) {
	var out balanceResponse
	if err := cl.do(ctx, call{method: http.MethodGet, path: "/api/v2/me/balance", token: access, out: &out, read: true}); err != nil {
		return shared.Money{}, err
	}
	cents, err := out.Balance.Cents()
	if err != nil {
		return shared.Money{}, fmt.Errorf("melhorenvio GET /api/v2/me/balance: %w: unreadable balance", appshipping.ErrProviderUnavailable)
	}
	return brl(cents)
}

// brl wraps cents of Melhor Envio's currency.
func brl(cents int64) (shared.Money, error) {
	m, err := shared.NewMoney(cents, shipping.Currency)
	if err != nil {
		return shared.Money{}, fmt.Errorf("melhorenvio: money %d: %w", cents, err)
	}
	return m, nil
}

// Calculate quotes the parcels with POST /api/v2/me/shipment/calculate. It
// keeps the options Melhor Envio priced and drops those that carry an error
// (a service that does not reach the CEP, a package too large), using the
// account's own price and days (custom_price, custom_delivery_*): what the
// store would pay. Every option has its packing, so a label can be bought
// with the boxes the quote assumed. An answer that is neither a list nor one
// option is ErrProviderUnavailable.
func (cl *Client) Calculate(ctx context.Context, access appshipping.Secret, in appshipping.CalcInput) ([]shipping.Option, error) {
	req, err := calcRequestOf(in)
	if err != nil {
		return nil, err
	}
	var raw json.RawMessage
	err = cl.do(ctx, call{method: http.MethodPost, path: "/api/v2/me/shipment/calculate", token: access, body: req, out: &raw, read: true})
	if err != nil {
		return nil, err
	}
	entries, err := calcOptionsOf(raw)
	if err != nil {
		return nil, err
	}
	out := make([]shipping.Option, 0, len(entries))
	for _, o := range entries {
		if opt, ok := optionOf(o); ok {
			out = append(out, opt)
		}
	}
	return out, nil
}

// calcOptionsOf reads the answer's options. Melhor Envio answers a list, but
// a quote for one service (services "2", as BuyLabel asks) is answered with
// that option alone, as an object (seen on the sandbox, 2026-12-04).
func calcOptionsOf(raw json.RawMessage) ([]calcOption, error) {
	unreadable := fmt.Errorf("melhorenvio POST /api/v2/me/shipment/calculate: %w: unreadable answer", appshipping.ErrProviderUnavailable)
	switch t := bytes.TrimSpace(raw); {
	case len(t) > 0 && t[0] == '[':
		var list []calcOption
		if json.Unmarshal(t, &list) != nil {
			return nil, unreadable
		}
		return list, nil
	case len(t) > 0 && t[0] == '{':
		var one calcOption
		if json.Unmarshal(t, &one) != nil {
			return nil, unreadable
		}
		return []calcOption{one}, nil
	}
	return nil, unreadable
}

// calcRequestOf builds the request. Weights go out as decimal kilograms and
// the declared value as reais strings, from integers. A parcel with no
// package cannot be quoted: the caller checks Cart.Quotable first.
func calcRequestOf(in appshipping.CalcInput) (calcRequest, error) {
	req := calcRequest{From: address{in.From}, To: address{in.To}, Services: in.ServiceID}
	for _, p := range in.Parcels {
		if p.Package == nil || p.Package.IsZero() || p.Quantity < 1 {
			return calcRequest{}, fmt.Errorf("melhorenvio: parcel %s has no package: %w", p.Ref, shipping.ErrInvalidPackage)
		}
		insurance := int64(0)
		if in.Declare {
			insurance = unitValue(p.Value.Cents(), p.Quantity)
		}
		req.Products = append(req.Products, calcProduct{
			ID: p.Ref, Quantity: p.Quantity,
			Width: json.Number(strconv.Itoa(p.Package.WidthCm())), Height: json.Number(strconv.Itoa(p.Package.HeightCm())),
			Length: json.Number(strconv.Itoa(p.Package.LengthCm())), Weight: json.Number(GramsToKg(p.Package.WeightGrams())),
			InsuranceValue: json.Number(FormatReais(insurance)),
		})
	}
	return req, nil
}

// unitValue is a parcel's whole value as the value of one unit, rounded down
// to the cent (assumptions.go, check 5).
func unitValue(total int64, quantity int) int64 {
	if !insuranceIsPerUnit || quantity < 1 {
		return total
	}
	return total / int64(quantity)
}

// optionOf maps one answer entry. ok is false for an entry with an error,
// without a price or with a price, a time or a box that cannot be read: it is
// not an option, and the others are still offered.
func optionOf(o calcOption) (shipping.Option, bool) {
	if len(o.Error) > 0 && string(o.Error) != "null" {
		return shipping.Option{}, false
	}
	price := o.CustomPrice
	if price.Empty() {
		price = o.Price
	}
	cents, err := price.Cents()
	if err != nil || price.Empty() {
		return shipping.Option{}, false
	}
	money, err := brl(cents)
	if err != nil {
		return shipping.Option{}, false
	}
	service, ok := idText(o.ID)
	if !ok {
		return shipping.Option{}, false
	}
	if _, err := shipping.ParseOptionID("me-" + service); err != nil {
		return shipping.Option{}, false
	}
	opt := shipping.Option{
		ID: shipping.MelhorEnvioOptionID(service), Source: shipping.SourceMelhorEnvio, Service: service,
		Carrier: shipping.CarrierOfCompany(o.Company.Name), CarrierName: o.Company.Name, ServiceName: o.Name,
		Price: money, Days: daysOf(o),
	}
	if opt.Packed, err = volumesOf(o.Packages); err != nil {
		return shipping.Option{}, false
	}
	return opt, true
}

// daysOf is the business days after it is sent: the top of the account's own
// range, else its own days, else Melhor Envio's range and days.
func daysOf(o calcOption) int {
	switch {
	case o.CustomDeliveryRange != nil && o.CustomDeliveryRange.Max > 0:
		return o.CustomDeliveryRange.Max
	case o.CustomDeliveryTime > 0:
		return o.CustomDeliveryTime
	case o.DeliveryRange != nil && o.DeliveryRange.Max > 0:
		return o.DeliveryRange.Max
	}
	return o.DeliveryTime
}

// volumesOf maps Melhor Envio's packing to volumes. A box outside the
// package limits is clamped into them: the quote stays usable, and the
// purchase of the label sends the same box Melhor Envio chose.
func volumesOf(pkgs []calcPackage) ([]shipping.Volume, error) {
	var out []shipping.Volume
	for _, p := range pkgs {
		h, err1 := p.Dimensions.Height.Cm()
		w, err2 := p.Dimensions.Width.Cm()
		l, err3 := p.Dimensions.Length.Cm()
		g, err4 := p.Weight.Grams()
		if err1 != nil || err2 != nil || err3 != nil || err4 != nil {
			return nil, ErrBadNumber
		}
		box, err := shipping.RestorePackage(clamp(g, shipping.MaxWeightGrams), clamp(h, shipping.MaxSideCm),
			clamp(w, shipping.MaxSideCm), clamp(l, shipping.MaxSideCm))
		if err != nil {
			return nil, err
		}
		v := shipping.Volume{Package: box}
		for _, pr := range p.Products {
			ref, ok := idText(pr.ID)
			if !ok || pr.Quantity < 1 {
				continue
			}
			v.Products = append(v.Products, shipping.VolumeProduct{Ref: ref, Quantity: pr.Quantity})
		}
		out = append(out, v)
	}
	return out, nil
}

func clamp(n, maxN int) int { return min(max(n, 1), maxN) }

// idText reads a product id written as a string or a number.
func idText(raw json.RawMessage) (string, bool) {
	var s string
	if json.Unmarshal(raw, &s) == nil && s != "" {
		return s, true
	}
	var n json.Number
	if json.Unmarshal(raw, &n) == nil && n != "" {
		return n.String(), true
	}
	return "", false
}
