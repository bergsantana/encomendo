package handler

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	appads "github.com/bergsantana/encomendo/backend/internal/app/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// MetaCompleter is the Meta login callback's use case.
type MetaCompleter interface {
	CompleteConnect(ctx context.Context, in appads.CallbackInput) (appads.CallbackOutcome, error)
}

// MetaCallbackDeps is what the callback needs, all required.
type MetaCallbackDeps struct {
	UseCases MetaCompleter
	Cookie   OAuthCookie
	// AdminOrigin is ADMIN_ORIGIN: where the browser is sent back to.
	AdminOrigin string
	Log         *slog.Logger
}

// MetaCallback serves GET /api/v1/ads/meta/callback (ADR 0043): where Meta
// sends the Dono's browser back after Facebook Login for Business. It is
// public, a top-level navigation with no bearer, on the admin's origin so the
// binding cookie comes with it. It trusts only the state and that cookie: it
// never reads a store from the address, and the use case checks again that
// the user may still connect the store.
//
// Every outcome is 303 to
// {ADMIN_ORIGIN}/configuracoes?meta={conectado|recusado|expirado|sem-permissao|falhou}#anuncios,
// which names no store and never echoes the code, with the cookie cleared,
// Cache-Control: no-store and Referrer-Policy: no-referrer. The query is
// never logged. The router mounts it only with META_ENABLED on.
type MetaCallback struct{ d MetaCallbackDeps }

// NewMetaCallback returns the callback, or an error when a dependency is
// missing.
func NewMetaCallback(d MetaCallbackDeps) (*MetaCallback, error) {
	if d.UseCases == nil || d.Cookie.IsZero() || d.AdminOrigin == "" || d.Log == nil {
		return nil, errors.New("handler: the Meta callback needs a use case, the cookie, the admin origin and a logger")
	}
	return &MetaCallback{d: d}, nil
}

// metaOutcomeWord is the word the admin reads for an outcome.
func metaOutcomeWord(o appads.CallbackOutcome) string {
	switch o {
	case appads.OutcomeConnected:
		return "conectado"
	case appads.OutcomeDenied:
		return "recusado"
	case appads.OutcomeExpired:
		return "expirado"
	case appads.OutcomeForbidden:
		return "sem-permissao"
	}
	return "falhou"
}

// ServeHTTP implements http.Handler.
func (h *MetaCallback) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	in := appads.CallbackInput{State: q.Get("state"), Code: q.Get("code"), ProviderError: q.Get("error"), Binding: h.d.Cookie.binding(r)}
	outcome := appads.OutcomeFailed
	switch {
	case len(in.State) > maxCallbackState:
		outcome = appads.OutcomeExpired
	case len(in.Code) > maxCallbackCode || len(in.ProviderError) > maxCallbackError:
	default:
		got, err := h.d.UseCases.CompleteConnect(r.Context(), in)
		if errors.Is(err, shared.ErrNotFound) {
			answerBare(w, http.StatusNotFound)
			return
		}
		if err != nil {
			// Never the query: the code and the state are credentials.
			h.d.Log.ErrorContext(r.Context(), "meta callback failed", "err", err)
		} else {
			outcome = got
		}
	}
	h.d.Cookie.clear(w)
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Location", strings.TrimRight(h.d.AdminOrigin, "/")+"/configuracoes?meta="+metaOutcomeWord(outcome)+"#anuncios")
	w.WriteHeader(http.StatusSeeOther)
}
