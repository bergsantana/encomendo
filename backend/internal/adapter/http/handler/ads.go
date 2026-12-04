package handler

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/handler/dto"
	"github.com/bergsantana/encomendo/backend/internal/adapter/http/respond"
	appads "github.com/bergsantana/encomendo/backend/internal/app/ads"
)

// AdsDeps is what the ads handlers need, all required.
type AdsDeps struct {
	UseCases appads.UseCases
	// Cookie binds the login's state to the browser that started it.
	Cookie OAuthCookie
	Log    *slog.Logger
}

// Ads serves Configurações › Anúncios under /api/v1/admin/ads (ADR 0043).
// Each use case checks its own permission (ads:read for the connection,
// ads:connect for the rest); none answers a token. The router mounts these
// routes only with META_ENABLED on.
type Ads struct {
	uc     appads.UseCases
	cookie OAuthCookie
	log    *slog.Logger
}

// NewAds returns the handlers, or an error when a dependency is missing.
func NewAds(d AdsDeps) (*Ads, error) {
	if d.UseCases == nil || d.Log == nil || d.Cookie.IsZero() {
		return nil, errors.New("handler: the ads handlers need use cases, the OAuth cookie and a logger")
	}
	return &Ads{uc: d.UseCases, cookie: d.Cookie, log: d.Log}, nil
}

// GetConnection is GET /api/v1/admin/ads/meta/connection.
func (h *Ads) GetConnection(w http.ResponseWriter, r *http.Request) {
	v, err := h.uc.Connection(r.Context())
	reply(w, r, h.log, http.StatusOK, err, func() any { return dto.NewMetaConnection(v) })
}

// StartConnection is POST /api/v1/admin/ads/meta/connect: where to send the
// browser, and the cookie that binds the state to it, set only with a
// successful answer.
func (h *Ads) StartConnection(w http.ResponseWriter, r *http.Request) {
	var body dto.EmptyRequest
	if err := respond.Decode(w, r, &body, respond.DefaultMaxBodyBytes); err != nil {
		respond.Error(w, r, h.log, err)
		return
	}
	start, err := h.uc.StartConnect(r.Context())
	if err != nil {
		respond.Error(w, r, h.log, err)
		return
	}
	h.cookie.set(w, start.Binding.Reveal())
	w.Header().Set("Cache-Control", "no-store")
	respond.JSON(w, r, h.log, http.StatusOK, dto.MetaAuthorization{URL: start.AuthorizeURL})
}

// ListAssets is GET /api/v1/admin/ads/meta/assets: read live, never cached.
func (h *Ads) ListAssets(w http.ResponseWriter, r *http.Request) {
	v, err := h.uc.Assets(r.Context())
	if err == nil {
		w.Header().Set("Cache-Control", "no-store")
	}
	reply(w, r, h.log, http.StatusOK, err, func() any { return dto.NewMetaAssets(v) })
}

// ChooseAssets is PUT /api/v1/admin/ads/meta/connection.
func (h *Ads) ChooseAssets(w http.ResponseWriter, r *http.Request) {
	in, ok := decode(w, r, h.log, dto.MetaAssetsChoice.Input)
	if !ok {
		return
	}
	v, err := h.uc.Choose(r.Context(), in)
	reply(w, r, h.log, http.StatusOK, err, func() any { return dto.NewMetaConnection(v) })
}

// Disconnect is DELETE /api/v1/admin/ads/meta/connection.
func (h *Ads) Disconnect(w http.ResponseWriter, r *http.Request) {
	err := h.uc.Disconnect(r.Context())
	reply(w, r, h.log, http.StatusNoContent, err, nil)
}

// GetSettings is GET /api/v1/admin/ads/settings: the store's own privacy
// link and the notice Encomendo serves for it.
func (h *Ads) GetSettings(w http.ResponseWriter, r *http.Request) {
	v, err := h.uc.Settings(r.Context())
	reply(w, r, h.log, http.StatusOK, err, func() any { return dto.NewAdsSettings(v) })
}

// SaveSettings is PUT /api/v1/admin/ads/settings.
func (h *Ads) SaveSettings(w http.ResponseWriter, r *http.Request) {
	in, ok := decode(w, r, h.log, dto.AdsSettingsInput.Input)
	if !ok {
		return
	}
	v, err := h.uc.SaveSettings(r.Context(), in)
	reply(w, r, h.log, http.StatusOK, err, func() any { return dto.NewAdsSettings(v) })
}
