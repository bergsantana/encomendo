package ads

import (
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// StateNone is the view's state of a store with no connection: it never
// connected, or it disconnected.
const StateNone ads.ConnectionState = "none"

// ConnectionView is the store's Meta connection as Configurações › Anúncios
// shows it to every staff role. It never holds a token, a key id or the
// store's Meta business id. Choice is zero while choosing; ConnectedAt is
// zero with no connection.
type ConnectionView struct {
	State       ads.ConnectionState
	Choice      ads.Choice
	ConnectedAt time.Time
}

// AssetsView is what the token reaches now, for the Dono's three pickers.
// Datasets are those of every ad account the token reaches, once each.
type AssetsView struct {
	Pages      []ads.Asset
	AdAccounts []ads.AdAccount
	Datasets   []ads.Asset
}

// ChooseInput is the Dono's three picks, by Meta's ids.
type ChooseInput struct {
	PageID, AdAccountID, DatasetID string
}

// ConnectStart is what "Conectar a Meta" gives the handler: where to send
// the browser, and the binding to set as the __Host- cookie so only this
// browser can finish the connection.
type ConnectStart struct {
	AuthorizeURL string
	Binding      shared.Secret
}

// CallbackInput is what the login's callback carries: the state and code (or
// Meta's error) of its query, and the binding cookie. Nothing in it names a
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
	// OutcomeConnected: the token is kept; the Dono picks next.
	OutcomeConnected CallbackOutcome = "connected"
	// OutcomeDenied: the Dono refused on Meta's dialog.
	OutcomeDenied CallbackOutcome = "denied"
	// OutcomeExpired: the state is unknown, used, too old or bound to
	// another browser.
	OutcomeExpired CallbackOutcome = "expired"
	// OutcomeForbidden: the store is suspended or unpaid, or the user is
	// gone or no longer allowed to connect.
	OutcomeForbidden CallbackOutcome = "forbidden"
	// OutcomeFailed: Meta gave no token, or no business with it.
	OutcomeFailed CallbackOutcome = "failed"
)
