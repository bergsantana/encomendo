package respond

import (
	"errors"
	"net/http"

	appads "github.com/bergsantana/encomendo/backend/internal/app/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/ads"
)

// CodeMetaNotConnected is a call that needs the store's Meta token while it
// has none, or one Meta refused or that expired (ADR 0043). It is part of
// the contract: docs/api/openapi.yaml lists it in the Problem schema. Meta
// not answering reuses provider_unavailable.
const CodeMetaNotConnected = "meta_not_connected"

// CodeBudgetChangeLimit is a budget change past Meta's 4 per hour, with
// retryAt (ADR 0043, phase 2).
const CodeBudgetChangeLimit = "budget_change_limit"

// The titles of the ads refusals with no title of their own in app/ads.
const (
	msgAdSending       = "Este anúncio ainda está sendo enviado. Tente de novo em instantes."
	msgAdStoreNotOnAir = "Publique a página da loja antes de criar um anúncio de visita."
	msgAdKeyMissing    = "Falta o cabeçalho Idempotency-Key."
)

// msgMetaReconnect is the title of a token Meta refused or that expired.
const msgMetaReconnect = "A Meta não aceita mais o acesso desta loja. Conecte a Meta de novo em Configurações › Anúncios."

// adsProblemFor maps the errors of the ads context. The second result is
// false for any other error. It runs before the generic mapping, because
// these match shared sentinels (ErrConflict, ErrUnavailable) that would give
// them a code without their meaning. Meta refusing the store's token never
// reaches here as ErrUnauthenticated: the use cases turn it into
// ads.ErrReconnectNeeded, so it is never read as the user's own session
// failing.
func adsProblemFor(err error) (Problem, bool) {
	if p, ok := adProblemFor(err); ok {
		return p, true
	}
	var refused *appads.RefusedError
	switch {
	case errors.As(err, &refused):
		// Meta's own text is English and may name its objects: the Dono
		// reads a fixed sentence (docs/api/openapi.yaml, MetaRefused).
		return Problem{Status: http.StatusUnprocessableEntity, Code: CodeProviderRefused, Title: appads.MsgMetaRefused}, true
	case errors.Is(err, appads.ErrMetaUnauthorized):
		// A path that did not mark the connection still never answers 401.
		return Problem{Status: http.StatusConflict, Code: CodeMetaNotConnected, Title: msgMetaReconnect}, true
	case errors.Is(err, appads.ErrNotConnected):
		return Problem{Status: http.StatusConflict, Code: CodeMetaNotConnected, Title: "Conecte a Meta em Configurações › Anúncios."}, true
	case errors.Is(err, ads.ErrReconnectNeeded):
		return Problem{Status: http.StatusConflict, Code: CodeMetaNotConnected, Title: msgMetaReconnect}, true
	case errors.Is(err, appads.ErrMetaUnavailable), errors.Is(err, appads.ErrMetaBusy):
		return Problem{Status: http.StatusServiceUnavailable, Code: CodeProviderUnavailable, Title: appads.MsgMetaUnavailable}, true
	}
	return Problem{}, false
}

// adProblemFor maps the refusals of the ad use cases (phase 2). A draft
// kept after Meta failed answers Meta's failure, with the draft named in
// references and, for a refusal, the ad's own title.
func adProblemFor(err error) (Problem, bool) {
	var (
		kept  *appads.DraftKeptError
		moved *appads.MoveRefusedError
		limit *appads.BudgetLimitError
	)
	switch {
	case errors.As(err, &kept):
		return draftKept(kept), true
	case errors.As(err, &moved):
		return Problem{Status: http.StatusConflict, Code: CodeInvalidTransition, Title: moved.Title}, true
	case errors.As(err, &limit):
		at := limit.RetryAt.UTC()
		return Problem{Status: http.StatusConflict, Code: CodeBudgetChangeLimit, Title: limit.Title, RetryAt: &at}, true
	case errors.Is(err, ads.ErrSubmitInProgress):
		return Problem{Status: http.StatusConflict, Code: CodeConflict, Title: msgAdSending}, true
	case errors.Is(err, appads.ErrConnectionIncomplete):
		return Problem{Status: http.StatusConflict, Code: CodeMetaNotConnected, Title: appads.MsgConnectFinish}, true
	case errors.Is(err, appads.ErrStoreNotPublished):
		return Problem{Status: http.StatusConflict, Code: CodeStoreNotPublished, Title: msgAdStoreNotOnAir}, true
	case errors.Is(err, appads.ErrIdempotencyKeyRequired):
		return Problem{Status: http.StatusBadRequest, Code: CodeIdempotencyKeyMissing, Title: msgAdKeyMissing}, true
	}
	return Problem{}, false
}

// draftKept is the problem of Meta's failure behind a kept draft. Only a
// refusal or an outage names the draft (docs/api/openapi.yaml, Problem
// references); any other failure is answered as itself.
func draftKept(kept *appads.DraftKeptError) Problem {
	p := problemFor(kept.Err)
	switch p.Code {
	case CodeProviderRefused:
		p.Title = appads.MsgAdRefused
	case CodeProviderUnavailable:
	default:
		return p
	}
	p.References = []Reference{{ID: kept.Ad.String(), Name: kept.Name}}
	return p
}
