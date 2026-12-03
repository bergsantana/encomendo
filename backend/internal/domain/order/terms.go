package order

import (
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
)

// Handover is how an order reaches the client: Entrega or Retirada. The
// values are part of the API contract.
type Handover string

// The handovers.
const (
	HandoverPickup   Handover = "pickup"
	HandoverDelivery Handover = "delivery"
)

// Valid reports whether h is a known handover.
func (h Handover) Valid() bool { return h == HandoverPickup || h == HandoverDelivery }

// DeliveryAddress is the customer's address an order is delivered to, as it
// was when it was chosen. The order keeps its own copy, so editing or
// removing the address on the customer screen never changes where a past
// order went (docs/api/openapi.yaml, replaceCustomer).
type DeliveryAddress struct {
	ID                                                            shared.AddressID
	Label, CEP, Street, Number, Complement, District, City, State string
}

// Terms is how an order is handed over and paid, and the days its deadline
// counts. The app layer resolves each field from the request, the kit and
// the store's defaults, and checks who may set what (ADR 0030).
type Terms struct {
	Handover Handover
	Address  *DeliveryAddress // required for delivery, nil for pickup
	Freight  shared.Money     // Frete; zero for pickup
	// Shipping is the quoted option the frete came from (ADR 0038), nil for a
	// frete typed by staff or none. A choice needs a delivery. Staff may
	// adjust Freight away from its price (before a payment with order:write,
	// after one through the paid-order change); a store page order's frete
	// is always its price.
	Shipping         *shipping.Choice
	Discount         shared.Money // Desconto; never above the subtotal
	DepositPercent   int          // Sinal, 0..100
	AssemblyDays     int          // 0..60, the effective value (order > kit > store)
	SafetyMarginDays int          // 0..60
}

const (
	maxPercent   = 100
	maxOrderDays = 60
)

// check returns a ValidationError listing every term that breaks a rule,
// given the order's subtotal. checkState says whether the delivery address's
// UF is compared with its CEP: a new order always does, a change only when
// the address or the frete option is new in it (newToCheck).
func (t Terms) check(subtotal shared.Money, checkState bool) error {
	var errs []error
	if !t.Handover.Valid() {
		errs = append(errs, fieldError("handover", msgHandover))
	}
	if t.Handover == HandoverDelivery && t.Address == nil {
		errs = append(errs, fieldError("addressId", msgAddress))
	}
	if checkState && t.Handover == HandoverDelivery && t.Address != nil {
		// H1 (docs/plans/m11-code-design.md section 11): the UF is the CEP's.
		// Only for an address or a frete option that is new in this write
		// (amendment A20): a stored address from before the check never
		// blocks an unrelated change.
		if err := shipping.CheckStateMatchesCEP(t.Address.CEP, t.Address.State, "address.state"); err != nil {
			errs = append(errs, err)
		}
	}
	errs = append(errs, t.checkShipping(subtotal)...)
	errs = append(errs, t.checkMoney(subtotal)...)
	if t.DepositPercent < 0 || t.DepositPercent > maxPercent {
		errs = append(errs, fieldError("depositPercent", msgDepositPercent))
	}
	if !validDays(t.AssemblyDays) {
		errs = append(errs, fieldError("assemblyDays", msgDays))
	}
	if !validDays(t.SafetyMarginDays) {
		errs = append(errs, fieldError("safetyMarginDays", msgDays))
	}
	return shared.MergeValidation(errs...)
}

// stateCheckedOnChange reports whether a change from old to next puts a
// delivery address or a quoted option on the order that the UF check has not
// seen: the address is new or any of its fields moved, or next took an option
// old did not have (another option, or the same one quoted again). Removing
// the option, or leaving address and option as they were, is not one
// (amendment A20).
func stateCheckedOnChange(old, next Terms) bool {
	if next.Handover != HandoverDelivery || next.Address == nil {
		return false
	}
	if old.Address == nil || *old.Address != *next.Address {
		return true
	}
	n, o := next.Shipping, old.Shipping
	return n != nil && (o == nil || o.Option.ID != n.Option.ID || o.PostalCode != n.PostalCode || !o.QuotedAt.Equal(n.QuotedAt))
}

// checkShipping checks the quoted option an order took: only a delivery has
// one, and its price is in the order's currency.
func (t Terms) checkShipping(subtotal shared.Money) []error {
	if t.Shipping == nil {
		return nil
	}
	var errs []error
	if t.Handover != HandoverDelivery {
		errs = append(errs, fieldError("shipping", msgShippingDelivery))
	}
	if t.Shipping.Option.Price.Currency() != subtotal.Currency() {
		errs = append(errs, fieldError("freightCents", msgCurrency))
	}
	return errs
}

// checkMoney checks freight and discount. Total = subtotal + freight −
// discount, and the discount never takes the total below the freight
// (ADR 0030).
func (t Terms) checkMoney(subtotal shared.Money) []error {
	var errs []error
	switch {
	case t.Freight.Currency() != subtotal.Currency():
		errs = append(errs, fieldError("freightCents", msgCurrency))
	case t.Freight.IsNegative():
		errs = append(errs, fieldError("freightCents", msgNegative))
	case t.Freight.Cents() > maxAmountCents:
		errs = append(errs, fieldError("freightCents", msgAmountTooHigh))
	case t.Handover == HandoverPickup && !t.Freight.IsZero():
		errs = append(errs, fieldError("freightCents", msgFreightPickup))
	}
	switch {
	case t.Discount.Currency() != subtotal.Currency():
		errs = append(errs, fieldError("discountCents", msgCurrency))
	case t.Discount.IsNegative():
		errs = append(errs, fieldError("discountCents", msgNegative))
	case t.Discount.Cents() > subtotal.Cents():
		errs = append(errs, fieldError("discountCents", msgDiscount))
	}
	return errs
}

func validDays(d int) bool { return d >= 0 && d <= maxOrderDays }
