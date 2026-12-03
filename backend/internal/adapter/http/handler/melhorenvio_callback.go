package handler

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	appshipping "github.com/bergsantana/encomendo/backend/internal/app/shipping"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// The limits of the callback's query, the contract's.
const (
	maxCallbackState = 128
	maxCallbackCode  = 2048
	maxCallbackError = 100
)

// ConnectionCompleter is the OAuth callback's use case.
type ConnectionCompleter interface {
	CompleteConnect(ctx context.Context, in appshipping.CallbackInput) (appshipping.CallbackOutcome, error)
}

// MelhorEnvioCallbackDeps is what the callback needs, all required.
type MelhorEnvioCallbackDeps struct {
	UseCases ConnectionCompleter
	Cookie   OAuthCookie
	// AdminOrigin is ADMIN_ORIGIN: where the browser is sent back to.
	AdminOrigin string
	Log         *slog.Logger
}

// MelhorEnvioCallback serves GET /api/v1/shipping/melhor-envio/callback (ADR
// 0038, amendment A6): where Melhor Envio sends the owner's browser back
// after authorizing. It is public, a top-level navigation with no bearer, on
// the admin's origin so the binding cookie of the started connection comes
// with it. It trusts only the state and that cookie: it never reads a store
// from the address, and the use case checks again that the user may still
// connect the store.
//
// Every outcome is 303 to
// {ADMIN_ORIGIN}/configuracoes?melhorEnvio={conectado|recusado|expirado|sem-permissao|falhou}#envio,
// which names no store and never echoes the code, with the cookie cleared,
// Cache-Control: no-store and Referrer-Policy: no-referrer, so the code in
// this request's address never travels on. The query is never logged. With
// Melhor Envio off it answers 404 with no body.
type MelhorEnvioCallback struct{ d MelhorEnvioCallbackDeps }

// NewMelhorEnvioCallback returns the callback, or an error when a
// dependency is missing.
func NewMelhorEnvioCallback(d MelhorEnvioCallbackDeps) (*MelhorEnvioCallback, error) {
	if d.UseCases == nil || d.Cookie.IsZero() || d.AdminOrigin == "" || d.Log == nil {
		return nil, errors.New("handler: the Melhor Envio callback needs a use case, the cookie, the admin origin and a logger")
	}
	return &MelhorEnvioCallback{d: d}, nil
}

// outcomeWord is the word the admin's callbackMessage.ts reads for an outcome.
func outcomeWord(o appshipping.CallbackOutcome) string {
	switch o {
	case appshipping.OutcomeConnected:
		return "conectado"
	case appshipping.OutcomeDenied:
		return "recusado"
	case appshipping.OutcomeExpired:
		return "expirado"
	case appshipping.OutcomeForbidden:
		return "sem-permissao"
	}
	return "falhou"
}

// ServeHTTP implements http.Handler.
func (h *MelhorEnvioCallback) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	in := appshipping.CallbackInput{
		State: q.Get("state"), Code: q.Get("code"), ProviderError: q.Get("error"), Binding: h.d.Cookie.binding(r),
	}
	outcome := appshipping.OutcomeFailed
	switch {
	case len(in.State) > maxCallbackState:
		outcome = appshipping.OutcomeExpired
	case len(in.Code) > maxCallbackCode || len(in.ProviderError) > maxCallbackError:
	default:
		got, err := h.d.UseCases.CompleteConnect(r.Context(), in)
		if errors.Is(err, shared.ErrNotFound) {
			answerBare(w, http.StatusNotFound)
			return
		}
		if err != nil {
			// Never the query: the code and the state are credentials.
			h.d.Log.ErrorContext(r.Context(), "melhor envio callback failed", "err", err)
		} else {
			outcome = got
		}
	}
	h.d.Cookie.clear(w)
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Location", strings.TrimRight(h.d.AdminOrigin, "/")+"/configuracoes?melhorEnvio="+outcomeWord(outcome)+"#envio")
	w.WriteHeader(http.StatusSeeOther)
}
