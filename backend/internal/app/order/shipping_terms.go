package order

import (
	"context"

	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
)

// pt-BR refusals of the frete (docs/product/design-document.md, Novo pedido
// and Finalizar).
const (
	msgShippingDelivery = "O frete por transportadora é só para entrega."
	msgShippingPrice    = "Informe o valor do frete que você viu."
	msgShippingBoth     = "Escolha uma opção de frete ou tire a atual, não as duas."
	msgShippingPick     = "Escolha uma opção de frete."
)

// resolveShipping completes the terms t, which resolveTerms made, with the
// frete option of in (ADR 0038). specs are the lines the order will have: the
// quote and the choice's LinesKey are made from them.
//
//   - a pickup has no option and no frete from one; an option sent with it is
//     a validation error on "shippingOptionId";
//   - a delivery to an address whose UF is not its CEP's is refused on
//     "address.state" (code design section 11, H1), when the address is new or
//     changed from current (the order's address; nil for a new order) or an
//     option is taken: a saved address is never rechecked for an unrelated
//     change (amendment A20);
//   - RemoveShipping drops the order's choice and keeps the frete as sent or
//     as it was;
//   - an option is read from the quote cache or by quoting again, and its
//     price must be the one the screen saw (ShippingPriceCents), or nothing is
//     saved and *ShippingQuoteChangedError carries the new options. The frete
//     becomes the option's price unless FreightCents was sent too, which is
//     how staff adjust it;
//   - neither field keeps t's choice, which a new order has none of.
//
// Who may set the frete follows the order's state: before a payment
// order:write, after one only the paid-order change (mayChange), as for any
// term.
func (s *Service) resolveShipping(ctx context.Context, w writeCtx, specs []order.LineSpec, in TermsInput, t order.Terms, current *order.DeliveryAddress) (order.Terms, error) {
	if in.ShippingOption != "" && in.RemoveShipping {
		return order.Terms{}, shared.NewValidationError(shared.FieldError{Field: "shippingOptionId", Message: msgShippingBoth})
	}
	if t.Handover != order.HandoverDelivery {
		if in.ShippingOption != "" {
			return order.Terms{}, shared.NewValidationError(shared.FieldError{Field: "shippingOptionId", Message: msgShippingDelivery})
		}
		t.Shipping = nil
		return t, nil
	}
	if current == nil || *current != *t.Address || in.ShippingOption != "" {
		if err := shipping.CheckStateMatchesCEP(t.Address.CEP, t.Address.State, "address.state"); err != nil {
			return order.Terms{}, err
		}
	}
	switch {
	case in.RemoveShipping:
		t.Shipping = nil
	case in.ShippingOption != "":
		return s.takeOption(ctx, w, specs, in, t)
	}
	return t, nil
}

// takeOption makes the order's choice from the option in.ShippingOption.
func (s *Service) takeOption(ctx context.Context, w writeCtx, specs []order.LineSpec, in TermsInput, t order.Terms) (order.Terms, error) {
	if in.ShippingPriceCents == nil {
		return order.Terms{}, shared.NewValidationError(shared.FieldError{Field: "shippingPriceCents", Message: msgShippingPrice})
	}
	cep, ok := shared.NormalizeCEP(t.Address.CEP)
	if !ok && w.preview && t.Address.CEP == "" {
		return previewPrice(t, in), nil
	}
	if !ok {
		return order.Terms{}, shared.NewValidationError(shared.FieldError{Field: "address.cep", Message: msgCEP})
	}
	cart, err := s.cartOf(ctx, specs, false)
	if err != nil {
		return order.Terms{}, err
	}
	opt, err := s.optionOf(ctx, cart, cep, false, in.ShippingOption)
	if err != nil {
		return order.Terms{}, err
	}
	if opt.Price.Cents() != *in.ShippingPriceCents {
		res, err := s.quoteCart(ctx, cart, cep, false)
		if err != nil {
			return order.Terms{}, err
		}
		return order.Terms{}, &ShippingQuoteChangedError{Quote: shippingQuoteView(res)}
	}
	choice, err := shipping.NewChoice(opt, cep, w.now, order.LinesKey(specs))
	if err != nil {
		return order.Terms{}, err
	}
	t.Shipping = &choice
	if in.FreightCents == nil {
		t.Freight = opt.Price
	}
	return t, nil
}

// previewPrice is a quote's frete for a new order whose address is only named
// by id: a quote has no customer yet, so no CEP to ask a carrier about. It
// takes the price the screen saw, which only shows a total: it keeps no choice
// and saves nothing, and Create asks the carrier for real (resolveShipping).
func previewPrice(t order.Terms, in TermsInput) order.Terms {
	if in.FreightCents == nil && in.ShippingPriceCents != nil {
		if price, err := shared.NewMoney(*in.ShippingPriceCents, t.Freight.Currency()); err == nil {
			t.Freight = price
		}
	}
	return t
}

// storeShipping gives a store page order's terms the frete of the option id
// the client chose, quoted for the store page (ADR 0038): the frete is the
// option's price, and nothing else the client sent counts. cep is the
// delivery address's. It returns an error matching ErrShippingOptionGone
// when a fresh quote no longer has the option.
func (s *Service) storeShipping(ctx context.Context, w writeCtx, specs []order.LineSpec, t order.Terms, cep string, id shipping.OptionID) (order.Terms, error) {
	cart, err := s.cartOf(ctx, specs, true)
	if err != nil {
		return order.Terms{}, err
	}
	opt, err := s.optionOf(ctx, cart, cep, true, id)
	if err != nil {
		return order.Terms{}, err
	}
	choice, err := shipping.NewChoice(opt, cep, w.now, order.LinesKey(specs))
	if err != nil {
		return order.Terms{}, err
	}
	t.Shipping, t.Freight = &choice, opt.Price
	return t, nil
}

// requireStoreChoice refuses a delivery placed with no option while the
// store has any to offer for the CEP (A12): "a combinar com a loja" is only
// for a quote that finds no option at all. It returns a validation error on
// "shippingOptionId" then, and nil when no source has an option.
func (s *Service) requireStoreChoice(ctx context.Context, specs []order.LineSpec, cep string) error {
	cart, err := s.cartOf(ctx, specs, true)
	if err != nil {
		return err
	}
	res, err := s.quoteCart(ctx, cart, cep, true)
	if err != nil {
		return err
	}
	if len(res.Options) > 0 {
		return shared.NewValidationError(shared.FieldError{Field: "shippingOptionId", Message: msgShippingPick})
	}
	return nil
}
