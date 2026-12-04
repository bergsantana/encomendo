package ads

import (
	"errors"
	"fmt"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Errors of the connect use cases. Each matches one shared sentinel, so the
// API maps it without knowing the context.
var (
	// ErrMetaOff means META_ENABLED is off, so there is no Connector. It
	// matches shared.ErrNotFound: the feature does not exist (404).
	ErrMetaOff = fmt.Errorf("ads: Meta is off: %w", shared.ErrNotFound)
	// ErrNotConnected means the store has no Meta token: it never connected
	// or it disconnected (409 meta_not_connected). It matches
	// shared.ErrConflict.
	ErrNotConnected = fmt.Errorf("ads: the store has no Meta connection: %w", shared.ErrConflict)
	// ErrPageTaken means another store of Encomendo already picked the Page.
	// A Page belongs to one store, because Meta's lead webhook names the Page
	// and Interessados must reach that store alone (ADR 0043). It is a
	// ValidationError on pageId, so the Dono reads it beside the picker; it
	// tells only that the Page, one the Dono's own login manages, is taken.
	ErrPageTaken error = shared.NewValidationError(shared.FieldError{
		Field: "pageId", Message: "Esta página já está conectada a outra loja do Encomendo.",
	})
)

// MsgMetaUnavailable is what the store reads when Meta does not answer
// (docs/api/openapi.yaml, MetaUnavailable).
const MsgMetaUnavailable = "Não foi possível falar com a Meta agora. Tente de novo em instantes."

// MsgMetaRefused is what the store reads when Meta refuses a request it
// understood (docs/api/openapi.yaml, MetaRefused): Meta's own text is
// English and is kept for the logs only.
const MsgMetaRefused = "A Meta recusou o pedido. Tente de novo; se continuar, conecte a Meta de novo."

// Errors a Meta port returns. An adapter wraps one of these around its own
// detail, and never puts a token in the text.
var (
	// ErrMetaUnavailable means Meta timed out, refused the connection or
	// answered 5xx. It matches shared.ErrUnavailable. Reads may be retried;
	// a create is retried only with its IdempotencyKey.
	ErrMetaUnavailable = fmt.Errorf("meta: unavailable: %w", shared.ErrUnavailable)
	// ErrMetaBusy means Meta's business-use-case limit for the ad account
	// was reached (error codes 80000, 80003, 80004, 80014). The caller waits
	// and tries later. It matches shared.ErrUnavailable.
	ErrMetaBusy = fmt.Errorf("meta: rate limit reached: %w", shared.ErrUnavailable)
	// ErrMetaUnauthorized means Meta refused the token: expired, revoked or
	// missing a permission. The store has to connect again. It matches no
	// shared sentinel on purpose: the store's token being refused is never
	// the user's own session failing (401), and the API maps it to 409
	// meta_not_connected (as ErrProviderUnauthorized of shipping and charge).
	ErrMetaUnauthorized = errors.New("meta: token refused")
)

// RefusedError is Meta saying no to a request that reached it: a policy, a
// field or a limit. Message is Meta's own text, which the store may need to
// read. It matches shared.ErrInvalid.
type RefusedError struct {
	Code    int
	Subcode int
	Message string
}

// Error describes the refusal; it holds no token.
func (e *RefusedError) Error() string {
	return fmt.Sprintf("meta: refused (code %d, subcode %d): %s", e.Code, e.Subcode, e.Message)
}

// Unwrap makes errors.Is(err, shared.ErrInvalid) true.
func (e *RefusedError) Unwrap() error { return shared.ErrInvalid }

// IsRefused reports whether err is a *RefusedError and returns it.
func IsRefused(err error) (*RefusedError, bool) {
	var r *RefusedError
	ok := errors.As(err, &r)
	return r, ok
}
