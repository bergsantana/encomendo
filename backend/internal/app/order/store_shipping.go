package order

import (
	"context"

	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
)

// StoreShippingInput is the frete calculator on the store page: the cart's lines
// and the CEP the client typed.
type StoreShippingInput struct {
	Lines      []LineRequest
	PostalCode string
}

// StoreShippingOption is one way to ship, in the client's words: "Correios
// SEDEX" or the store's rule name, its price ("Grátis" when Free) and "chega
// em até {n} dias úteis depois de enviado". ID is sent back to choose it.
type StoreShippingOption struct {
	ID    shipping.OptionID
	Name  string
	Price shared.Money
	Days  int
	Free  bool
}

// StoreShippingView is what the store page shows of a quote. It has no
// field for the provider's state beyond CarrierFailed, a package, a missing
// product, a service id or a carrier account: a client learns only the
// options and whether the carriers failed (ADR 0038).
//
// CarrierFailed says the carriers failed or are busy, so the page tells
// the client its notice about carriers while the store's own options still
// show. ToAgree is "Frete a combinar com a loja": no option at all (A12).
type StoreShippingView struct {
	Options       []StoreShippingOption
	CarrierFailed bool
	ToAgree       bool
}

// ShippingQuote implements ForStorefront: the options of the cart for the
// CEP, from the store's table and Melhor Envio, merged by price (ADR 0038).
// It needs a store page scope and nothing is written. It returns a
// *shared.ValidationError for a CEP that is not 8 digits or bad lines, and
// the catalog's refusal for an item or kit not on the page.
func (f *Storefront) ShippingQuote(ctx context.Context, in StoreShippingInput) (StoreShippingView, error) {
	s := f.s
	if _, err := authz.RequireStore(ctx); err != nil {
		return StoreShippingView{}, err
	}
	cep, ok := shared.NormalizeCEP(in.PostalCode)
	if !ok {
		return StoreShippingView{}, shared.NewValidationError(shared.FieldError{Field: "postalCode", Message: msgCEP})
	}
	var out StoreShippingView
	err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		lines, err := s.storeLines(ctx, in.Lines)
		if err != nil {
			return err
		}
		cart, err := s.cartOf(ctx, lines, true)
		if err != nil {
			return err
		}
		res, err := s.quoteCart(ctx, cart, cep, true)
		if err != nil {
			return err
		}
		out = storeShippingView(res)
		return nil
	})
	return out, err
}

// storeShippingView maps a quote to what the client may see.
func storeShippingView(res shipping.QuoteResult) StoreShippingView {
	v := StoreShippingView{
		ToAgree:       len(res.Options) == 0,
		CarrierFailed: res.Provider == shipping.ProviderUnavailable || res.Provider == shipping.ProviderBusy,
	}
	for _, o := range res.Options {
		v.Options = append(v.Options, StoreShippingOption{
			ID: o.ID, Name: optionName(o.CarrierName, o.ServiceName), Price: o.Price, Days: o.Days, Free: o.Free,
		})
	}
	return v
}
