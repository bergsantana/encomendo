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
