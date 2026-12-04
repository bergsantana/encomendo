package ads

import (
	"errors"
	"fmt"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/ads"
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
	// ErrBudgetLimitAtMeta means Meta refused an ad set's budget change for
	// its limit of 4 changes per hour, used up by changes made in Ads
	// Manager. The API answers it as Encomendo's own limit (409
	// budget_change_limit). It matches shared.ErrConflict.
	ErrBudgetLimitAtMeta = fmt.Errorf("meta: the ad set's budget changed too often: %w", shared.ErrConflict)
)

// BusyError is ErrMetaBusy with Meta's own estimate of when the ad account
// may call again (X-Business-Use-Case-Usage, estimated_time_to_regain_access),
// zero when Meta gave none. errors.Is(err, ErrMetaBusy) holds for it.
type BusyError struct{ RetryAfter time.Duration }

// Error describes the limit.
func (e *BusyError) Error() string {
	return fmt.Sprintf("meta: rate limit reached, retry after %s", e.RetryAfter)
}

// Unwrap makes errors.Is(err, ErrMetaBusy) true.
func (e *BusyError) Unwrap() error { return ErrMetaBusy }

// RetryAfter returns how long Meta asked to wait, from a *BusyError in err,
// and zero for any other error.
func RetryAfter(err error) time.Duration {
	var b *BusyError
	if errors.As(err, &b) {
		return b.RetryAfter
	}
	return 0
}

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

// Errors of the ad use cases (ADR 0043, phase 2).
var (
	// ErrIdempotencyKeyRequired means "Novo anúncio" came without an
	// Idempotency-Key (400 idempotency_key_missing). It matches
	// shared.ErrInvalid.
	ErrIdempotencyKeyRequired = fmt.Errorf("ads: idempotency key required: %w", shared.ErrInvalid)
	// ErrConnectionIncomplete means the store logged in to Meta but the Dono
	// has not picked the Page and the ad account yet (409
	// meta_not_connected). It matches shared.ErrConflict.
	ErrConnectionIncomplete = fmt.Errorf("ads: the Meta connection is not finished: %w", shared.ErrConflict)
	// ErrStoreNotPublished means a traffic ad while the store page is off the
	// air (409 store_not_published). It matches shared.ErrConflict.
	ErrStoreNotPublished = fmt.Errorf("ads: the store page is not published: %w", shared.ErrConflict)
	// ErrAdNotFound means the store has no such ad. It matches
	// shared.ErrNotFound.
	ErrAdNotFound = fmt.Errorf("ads: ad not found: %w", shared.ErrNotFound)
	// ErrTargetGone means the ad's item or kit is not the store's. It
	// matches shared.ErrInvalid.
	ErrTargetGone = fmt.Errorf("ads: the target is not in the catalog: %w", shared.ErrInvalid)
)

// The titles of a refused move, each naming its action
// (docs/api/openapi.yaml, AdConflict).
const (
	MsgCannotPause   = "Este anúncio não pode ser pausado agora."
	MsgCannotResume  = "Este anúncio não pode ser retomado agora."
	MsgCannotEnd     = "Este anúncio não pode ser encerrado agora."
	MsgCannotBudget  = "O orçamento deste anúncio não pode mais ser mudado."
	MsgAlreadySent   = "Este anúncio já foi enviado para a Meta."
	MsgOnlyDrafts    = "Só um rascunho pode ser excluído. Encerre o anúncio."
	MsgAdRefused     = "A Meta recusou o anúncio. Confira a foto e o texto e tente de novo pelo rascunho."
	MsgConnectFinish = "Termine de conectar a Meta em Configurações › Anúncios."
)

// MoveRefusedError is an action the ad's status does not allow, with the
// title that names it (409 invalid_transition). It matches
// ads.ErrInvalidTransition.
type MoveRefusedError struct{ Title string }

// Error returns the title.
func (e *MoveRefusedError) Error() string { return "ads: " + e.Title }

// Unwrap makes errors.Is(err, ads.ErrInvalidTransition) true.
func (e *MoveRefusedError) Unwrap() error { return ads.ErrInvalidTransition }

// BudgetLimitError is a budget change past Meta's 4 per hour, Encomendo's
// count or Meta's own (409 budget_change_limit): RetryAt is when the next
// one is allowed, and Title says it at the store's hour. It matches
// ads.ErrBudgetChangeLimit.
type BudgetLimitError struct {
	RetryAt time.Time
	Title   string
}

// Error returns the title.
func (e *BudgetLimitError) Error() string { return "ads: " + e.Title }

// Unwrap makes errors.Is(err, ads.ErrBudgetChangeLimit) true.
func (e *BudgetLimitError) Unwrap() error { return ads.ErrBudgetChangeLimit }

// DraftKeptError is "Novo anúncio" failing at Meta after the draft was
// saved: Err is Meta's failure (refused or unavailable), and Ad names the
// draft the store resumes with "Enviar para a Meta".
type DraftKeptError struct {
	Ad   shared.ID
	Name string
	Err  error
}

// Error describes the failure; it holds no token.
func (e *DraftKeptError) Error() string { return fmt.Sprintf("ads: draft %s kept: %v", e.Ad, e.Err) }

// Unwrap returns Meta's failure.
func (e *DraftKeptError) Unwrap() error { return e.Err }
