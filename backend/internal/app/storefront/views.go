package storefront

import (
	"errors"
	"fmt"

	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	apportal "github.com/bergsantana/encomendo/backend/internal/app/portal"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// ErrNotPublished means the store's page is not published, so its catalog,
// its kits and its orders are closed ("Loja em preparação"). It matches
// shared.ErrNotFound; the API answers 404 store_not_published (ADR 0033).
var ErrNotPublished = fmt.Errorf("storefront: the store page is not published: %w", shared.ErrNotFound)

// PageView is the page's settings and "Falar com a loja": the wa.me link to
// the store's WhatsApp, empty when the store has no number. An unpublished
// page has no sections, filter, information or hero.
type PageView struct {
	apportal.PageFacts
	WhatsAppURL string
	// PrivacyNotice says Encomendo serves the store's /privacidade: a
	// published page while META_ENABLED is on (ADR 0043, phase 4).
	PrivacyNotice bool
	// MeasuresAds says the page shows the measuring notice: a published
	// page of a store whose Meta connection measures. Never more of the
	// connection (rule 7).
	MeasuresAds bool
	// AsksWhatsappNews says Finalizar shows the unchecked box "Quero
	// receber novidades da loja pelo WhatsApp": a published page while
	// WhatsApp campaigns are served and the store's account is connected or
	// needs_reconnect (ADR 0043, phase 5). The only thing of campaigns the
	// store page receives (rule 7).
	AsksWhatsappNews bool
	// TakesOrders says Finalizar's "Fazer pedido e pagar" is on: a published
	// page while online payments are on and the store's Asaas account is
	// approved, read on every page request, never cached (ADR 0048 answer 4,
	// choice I). False otherwise: the page stays browsable and says "Esta
	// loja ainda não recebe pedidos pelo site.". Place checks it again.
	TakesOrders bool
}

// PlacedView is the answer to "Fazer pedido": the order's confirmation, with
// the payment it waits for, paid on the order's link through Asaas (ADR
// 0048). It has no field for what the store knows of the customer.
type PlacedView struct {
	apporder.StorePlacedView
	// WhatsAppURL is "Falar com a loja", naming the order; empty when the
	// store has no WhatsApp number.
	WhatsAppURL string
	// ConfirmationEmail is whether an email is on its way: false on a
	// replay, without an address, and once the recipient is over its limit.
	ConfirmationEmail bool
}

// TrackingView is "Acompanhar pedido": the client's view of the order and
// "Falar com a loja". What is due is paid in the page's payment block,
// through Asaas (ADR 0048).
type TrackingView struct {
	Order apporder.ClientOrderView
	// WhatsAppURL names the order; empty when the store has no WhatsApp
	// number.
	WhatsAppURL string
}

// HeadView is what the page's <head> shows: the title and the tags for a
// link shared on WhatsApp or Instagram. The HTTP layer escapes and renders
// it. For a store that is unknown or unpublished Default is true and the
// text is Encomendo's own.
type HeadView struct {
	Title, Description string
	// Image is the cover or the logo; nil for none.
	Image *shared.PhotoID
	// URL is the store's address, built from its resolved slug and never
	// from the raw Host; empty for the defaults.
	URL     string
	Default bool
}

// Encomendo's own tags, for a store that has none.
const (
	defaultHeadTitle       = "Encomendo"
	defaultHeadDescription = "Peça sob encomenda e acompanhe seu pedido."
)

// isNoStore reports an error that means "there is no such store here": no
// tenant in the scope, or a store that does not exist.
func isNoStore(err error) bool {
	return errors.Is(err, shared.ErrNotFound) || errors.Is(err, authz.ErrTenantRequired)
}
