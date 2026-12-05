package storefront

import (
	"context"

	appcatalog "github.com/bergsantana/encomendo/backend/internal/app/catalog"
	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	apportal "github.com/bergsantana/encomendo/backend/internal/app/portal"
	apptenancy "github.com/bergsantana/encomendo/backend/internal/app/tenancy"
	"github.com/bergsantana/encomendo/backend/internal/domain/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/portal"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// UseCases is the driving port of the store page. The HTTP layer calls it
// with a store page scope (a tenant and the Store mark, with or without a
// client account).
type UseCases interface {
	// Page returns the page's settings, published or not.
	Page(ctx context.Context) (PageView, error)
	// Catalog returns the published catalog, or only what serves fits when
	// it is not the zero id. ErrNotPublished for an unpublished page.
	Catalog(ctx context.Context, fits shared.AttributeValueID) (appcatalog.StoreCatalog, error)
	// Kit returns one published kit. ErrNotPublished for an unpublished
	// page, and the catalog's not-found for any other kit.
	Kit(ctx context.Context, id shared.KitID) (appcatalog.StoreKit, error)
	// Quote is Monte o seu's live total. ErrNotPublished for an unpublished
	// page.
	Quote(ctx context.Context, in apporder.StoreQuoteInput) (apporder.StoreQuoteView, error)
	// Place is "Fazer pedido". ErrNotPublished for an unpublished page;
	// otherwise the order's own errors, wrapped: match them with errors.Is
	// and errors.As, a *apporder.QuoteChangedError included.
	Place(ctx context.Context, in apporder.StorePlaceInput) (PlacedView, error)
	// Track is "Acompanhar pedido"; it works for an unpublished store.
	Track(ctx context.Context, token shared.Secret) (TrackingView, error)
	// Claim is "Adicionar às minhas encomendas".
	Claim(ctx context.Context, token shared.Secret) (apporder.ClaimResult, error)
	// ShippingQuote is the frete calculator on the item and kit detail, the cart
	// and the checkout (ADR 0038). ErrNotPublished for an unpublished page.
	ShippingQuote(ctx context.Context, in apporder.StoreShippingInput) (apporder.StoreShippingView, error)
	// Photo returns the storage key behind /api/v1/store/photos/{id}.
	Photo(ctx context.Context, id shared.PhotoID) (string, error)
	// Head returns the tags of the page's <head>: the defaults for a store
	// that is unknown or unpublished, never an error for those.
	Head(ctx context.Context) (HeadView, error)
}

// Pages is what the store page reads of the portal (apportal.ForStorefront).
type Pages interface {
	Page(ctx context.Context) (apportal.PageFacts, error)
	// Pix is read only when an answer shows it; it is never cached.
	Pix(ctx context.Context) (portal.PixKey, error)
	Photo(ctx context.Context, id shared.PhotoID) (string, error)
}

// Catalog is what the store page reads of the catalog
// (appcatalog.StoreQueries).
type Catalog interface {
	PublicCatalog(ctx context.Context) (appcatalog.StoreCatalog, error)
	PublicKit(ctx context.Context, id shared.KitID) (appcatalog.StoreKit, error)
	StorePhoto(ctx context.Context, id shared.PhotoID) (string, error)
}

// Orders is the store page side of orders (apporder.ForStorefront).
type Orders interface {
	Quote(ctx context.Context, in apporder.StoreQuoteInput) (apporder.StoreQuoteView, error)
	Place(ctx context.Context, in apporder.StorePlaceInput) (apporder.StorePlacedView, error)
	Track(ctx context.Context, token shared.Secret) (apporder.ClientOrderView, error)
	Claim(ctx context.Context, token shared.Secret) (apporder.ClaimResult, error)
	ShippingQuote(ctx context.Context, in apporder.StoreShippingInput) (apporder.StoreShippingView, error)
}

// Store reads the store's own facts: the slug that builds its address.
// *apptenancy.Service answers it.
type Store interface {
	StoreDefaults(ctx context.Context) (apptenancy.StoreDefaultsView, error)
}

// OrderConfirmation is one email to send: where, and what it says. The
// subject and body are built by BuildConfirmation, so the adapter only
// delivers them (adapter/notify/smtp.go).
type OrderConfirmation struct {
	To      string
	Subject string
	Body    string
}

// Confirmations sends the order confirmation email.
type Confirmations interface {
	// SendOrderConfirmation returns at once: delivery happens off the
	// request path and a failure is logged by the adapter, never returned,
	// so the order is never lost to a mail server. It must not stop when
	// ctx, the request's context, ends, and it must not log the body, which
	// carries the tracking link.
	SendOrderConfirmation(ctx context.Context, c OrderConfirmation)
}

// Links builds wa.me links with a prefilled text. Nothing is sent
// (adapter/notify/whatsapp_link.go).
type Links interface {
	Link(phone, text string) (string, error)
}

// RecipientLimiter spends the per-recipient allowance of confirmation
// emails: 3 an hour (rule store-confirmation-email, ADR 0033).
type RecipientLimiter interface {
	// Allow reports whether one more email may go to recipient, and counts
	// it when it may. A failure of the limiter is an error, and the caller
	// then sends nothing.
	Allow(ctx context.Context, recipient string) (bool, error)
}

// OnlinePayments tells what the store of the store page's scope takes
// online: whether its Asaas account is approved and who pays the installment
// cost (ADR 0039 sections 1 and 2). adapter/inproc answers it from
// app/charge.
type OnlinePayments interface {
	// Settings returns the store's payment settings. A store with no account
	// is not approved.
	Settings(ctx context.Context) (OnlineSettings, error)
}

// OnlineSettings is all the store page learns of the store's Asaas account:
// whether it is approved and who pays what a card costs, which decides
// "sem juros" (ADR 0048 section 5); never a key, a rate or a fee.
type OnlineSettings struct {
	Approved          bool
	InstallmentCost   charge.InstallmentCost
	Anticipation      bool
	AnticipationPayer charge.AnticipationPayer
}

// AdMeasuring answers whether the store measures its Meta ads (app/ads'
// Measuring, cached like the page and dropped on every connection change):
// a boolean, never the dataset or anything of the connection (ADR 0043,
// phase 4).
type AdMeasuring interface {
	Measures(ctx context.Context) (bool, error)
}

// NewsAsking answers, in a store page scope, whether Finalizar shows the box
// "Quero receber novidades da loja pelo WhatsApp" (app/campaigns' Asks,
// cached like the page and dropped on every WhatsApp connection change):
// campaigns are served and the store's account is connected or
// needs_reconnect (ADR 0043, phase 5).
type NewsAsking interface {
	Asks(ctx context.Context) (bool, error)
}
