package shipping

import (
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
)

// SaveSettingsInput is the Envio screen's origin and switch. A nil Origin
// clears the sender. Version is the one the screen read.
type SaveSettingsInput struct {
	Origin       *shipping.OriginInput
	DeclareValue bool
	Version      int
}

// SavePostingFeeInput is the "Remuneração por postagem" form (ADR 0040): a
// zero PostingFee is none. Version is the settings' version the form read;
// the fee shares it with the origin and the table.
type SavePostingFeeInput struct {
	PostingFee shipping.PostingFeeInput
	Version    int
}

// SaveRulesInput is the Tabela de frete as the screen sends it, whole. A
// rule that keeps its id keeps the option it makes. Version is the one the
// screen read.
type SaveRulesInput struct {
	Rules   []shipping.RuleInput
	Version int
}

// ConnectStart is what "Conectar Melhor Envio" gives the handler: where to
// send the browser, and the binding to set as the __Host- cookie so only
// this browser can finish the connection.
type ConnectStart struct {
	AuthorizeURL string
	Binding      shared.Secret
}

// CallbackInput is what the OAuth callback carries: the state and code (or
// the error) of its query, and the binding cookie. Nothing in it names a
// store.
type CallbackInput struct {
	State         string
	Code          string
	ProviderError string
	Binding       shared.Secret
}

// CallbackOutcome is how a callback ended, for the handler's redirect.
type CallbackOutcome string

// The outcomes of CompleteConnect.
const (
	// OutcomeConnected: the account is linked.
	OutcomeConnected CallbackOutcome = "connected"
	// OutcomeDenied: the owner refused on Melhor Envio's page.
	OutcomeDenied CallbackOutcome = "denied"
	// OutcomeExpired: the state is unknown, used, too old or bound to
	// another browser.
	OutcomeExpired CallbackOutcome = "expired"
	// OutcomeForbidden: the store is suspended or unpaid, or the user is
	// gone or no longer allowed to connect.
	OutcomeForbidden CallbackOutcome = "forbidden"
	// OutcomeFailed: Melhor Envio did not give tokens.
	OutcomeFailed CallbackOutcome = "failed"
)

// QuoteRequest is a quote: the cart, the destination CEP and who asks. Store
// marks the store page, whose per-store budget applies and which reads the
// store's source instead of the staff tables. The UF is never an input: a
// rule matches on the CEP's own UF (code design section 11, H1).
type QuoteRequest struct {
	Cart       shipping.Cart
	PostalCode string
	Store      bool
}

// TypedInput is a code staff typed for an order.
type TypedInput struct {
	Order shared.OrderID
	Ref   shipping.TrackingRef
}
