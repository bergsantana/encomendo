package storefront

import (
	"context"
	"slices"

	appcatalog "github.com/bergsantana/encomendo/backend/internal/app/catalog"
	"github.com/bergsantana/encomendo/backend/internal/domain/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// CardPlan prices the card line of a product (ADR 0037, "Parcelamento no
// cartão"; ADR 0039): it returns nil when the product has none. A nil
// CardPlan offers nothing.
type CardPlan func(price shared.Money) *charge.CardOffer

// cardPlan reads the store's payment settings and returns the plan of an
// approved store, and nil for any other. The settings are one indexed read
// of the store's own account, so the offers are computed on every catalog
// read, after the catalog's cache and never inside it: there is nothing to
// invalidate when the account or its installment setting changes.
//
// A read that fails gives no offers. A product shown without its card line
// is the safe side, and the catalog is the page's front door, which a
// payment settings failure must not close; the order and payment routes
// still refuse on that failure.
func (s *Service) cardPlan(ctx context.Context) CardPlan {
	if s.d.Payments == nil {
		return nil
	}
	online, err := s.d.Payments.Settings(ctx)
	if err != nil || !online.Approved {
		return nil
	}
	return func(price shared.Money) *charge.CardOffer {
		// The line reads no rate: "sem juros" depends on who pays only.
		terms := charge.CardTerms{
			InstallmentCost: online.InstallmentCost, Anticipation: online.Anticipation, AnticipationPayer: online.AnticipationPayer,
		}
		offer, ok := charge.OfferCard(price, terms)
		if !ok {
			return nil
		}
		return &offer
	}
}

// takesOrders reports whether the store takes store page orders now: online
// payments are on (Payments is nil while ASAAS_ENABLED is off) and its Asaas
// account is approved (ADR 0048 choice I). The read is one indexed row of the
// store's own account, made on every page request and never cached, so an
// approval or an unlink shows at the next load. A failed read answers false
// and never fails the page: the catalog stays open, and Place, which re-reads
// the account, decides.
func (s *Service) takesOrders(ctx context.Context) bool {
	if s.d.Payments == nil {
		return false
	}
	online, err := s.d.Payments.Settings(ctx)
	return err == nil && online.Approved
}

// WithCardOffers returns c with the card line of every item and kit that has
// a price, by plan. A product on request never gets one (ADR 0037 section
// 8). The slices are new, because c may be the catalog's cached copy.
func WithCardOffers(c appcatalog.StoreCatalog, plan CardPlan) appcatalog.StoreCatalog {
	if plan == nil {
		return c
	}
	c.Items = slices.Clone(c.Items)
	for i, it := range c.Items {
		if !it.PriceOnRequest {
			c.Items[i].Card = plan(it.Price)
		}
	}
	c.Kits = slices.Clone(c.Kits)
	for i, k := range c.Kits {
		c.Kits[i] = WithKitCard(k, plan)
	}
	return c
}

// WithKitCard is WithCardOffers for one kit.
func WithKitCard(k appcatalog.StoreKit, plan CardPlan) appcatalog.StoreKit {
	if plan != nil && !k.PriceOnRequest {
		k.Card = plan(k.Price)
	}
	return k
}
