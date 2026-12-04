package handler

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/handler/dto"
	"github.com/bergsantana/encomendo/backend/internal/adapter/http/respond"
	appshipping "github.com/bergsantana/encomendo/backend/internal/app/shipping"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
)

// ActorNames gives the names of staff members for "Conectado por {nome}" and
// "Etiqueta de {nome}". A name it cannot give leaves the field out of the
// answer: the screens fall back to no name.
type ActorNames interface {
	Names(ctx context.Context, ids []shared.UserID) (map[shared.UserID]string, error)
}

// ShippingDeps is what the shipping handlers need. Names is optional.
type ShippingDeps struct {
	UseCases appshipping.UseCases
	Names    ActorNames
	// Cookie binds the OAuth state to the browser that started it.
	Cookie OAuthCookie
	Log    *slog.Logger
}

// Shipping serves Configurações › Envio and the order's shipments under
// /api/v1/admin (ADR 0038). Each use case checks its own permission
// (settings:write, shipping:connect, shipping:buy, shipping:fee, order:read or
// order:write),
// and a label's cost, the account and its balance are the owner's: the use
// cases leave them out of every other role's answer. A route that needs
// Melhor Envio answers 404 when MELHOR_ENVIO_ENABLED is off, which the use
// case decides.
type Shipping struct {
	uc     appshipping.UseCases
	names  ActorNames
	cookie OAuthCookie
	log    *slog.Logger
}

// NewShipping returns the handlers, or an error when a dependency is missing.
func NewShipping(d ShippingDeps) (*Shipping, error) {
	if d.UseCases == nil || d.Log == nil || d.Cookie.IsZero() {
		return nil, errors.New("handler: the shipping handlers need use cases, the OAuth cookie and a logger")
	}
	return &Shipping{uc: d.UseCases, names: d.Names, cookie: d.Cookie, log: d.Log}, nil
}

// actorNames reads the names of ids, none when no reader is wired or it
// fails: a name is a courtesy, never a reason to fail the answer.
func actorNames(ctx context.Context, n ActorNames, log *slog.Logger, ids ...shared.UserID) map[shared.UserID]string {
	if n == nil {
		return nil
	}
	var want []shared.UserID
	for _, id := range ids {
		if !id.IsZero() {
			want = append(want, id)
		}
	}
	if len(want) == 0 {
		return nil
	}
	got, err := n.Names(ctx, want)
	if err != nil {
		log.WarnContext(ctx, "staff names unreadable", "error", err.Error())
		return nil
	}
	return got
}

// GetSettings is GET /api/v1/admin/shipping/settings.
func (h *Shipping) GetSettings(w http.ResponseWriter, r *http.Request) {
	v, err := h.uc.Settings(r.Context())
	reply(w, r, h.log, http.StatusOK, err, func() any { return dto.NewShippingSettings(v) })
}

// SaveSettings is PUT /api/v1/admin/shipping/settings.
func (h *Shipping) SaveSettings(w http.ResponseWriter, r *http.Request) {
	in, ok := decode(w, r, h.log, dto.SaveShippingSettingsRequest.Input)
	if !ok {
		return
	}
	v, err := h.uc.SaveSettings(r.Context(), in)
	reply(w, r, h.log, http.StatusOK, err, func() any { return dto.NewShippingSettings(v) })
}

// GetPostingFee is GET /api/v1/admin/shipping/posting-fee (ADR 0040).
func (h *Shipping) GetPostingFee(w http.ResponseWriter, r *http.Request) {
	v, err := h.uc.PostingFee(r.Context())
	reply(w, r, h.log, http.StatusOK, err, func() any { return dto.NewShippingPostingFee(v) })
}

// SavePostingFee is PUT /api/v1/admin/shipping/posting-fee (ADR 0040).
func (h *Shipping) SavePostingFee(w http.ResponseWriter, r *http.Request) {
	in, ok := decode(w, r, h.log, dto.SavePostingFeeRequest.Input)
	if !ok {
		return
	}
	v, err := h.uc.SavePostingFee(r.Context(), in)
	reply(w, r, h.log, http.StatusOK, err, func() any { return dto.NewShippingPostingFee(v) })
}

// SaveRules is PUT /api/v1/admin/shipping/rules.
func (h *Shipping) SaveRules(w http.ResponseWriter, r *http.Request) {
	in, ok := decode(w, r, h.log, dto.SaveShippingRulesRequest.Input)
	if !ok {
		return
	}
	v, err := h.uc.SaveRules(r.Context(), in)
	reply(w, r, h.log, http.StatusOK, err, func() any { return dto.NewShippingSettings(v) })
}

// GetConnection is GET /api/v1/admin/shipping/connection: the owner's.
func (h *Shipping) GetConnection(w http.ResponseWriter, r *http.Request) {
	v, err := h.uc.Connection(r.Context())
	if err != nil {
		respond.Error(w, r, h.log, err)
		return
	}
	names := actorNames(r.Context(), h.names, h.log, v.ConnectedBy)
	reply(w, r, h.log, http.StatusOK, nil, func() any { return dto.NewShippingConnection(v, names) })
}

// StartConnection is POST /api/v1/admin/shipping/melhor-envio/connect: where
// to send the browser, and the cookie that binds the state to it. The cookie
// is set only with a successful answer.
func (h *Shipping) StartConnection(w http.ResponseWriter, r *http.Request) {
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
	respond.JSON(w, r, h.log, http.StatusOK, dto.MelhorEnvioAuthorization{AuthorizeURL: start.AuthorizeURL})
}

// Disconnect is DELETE /api/v1/admin/shipping/melhor-envio/connection.
func (h *Shipping) Disconnect(w http.ResponseWriter, r *http.Request) {
	err := h.uc.Disconnect(r.Context())
	reply(w, r, h.log, http.StatusNoContent, err, nil)
}

// ListShipments is GET /api/v1/admin/orders/{orderId}/shipments.
func (h *Shipping) ListShipments(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam[shared.OrderID](w, r, h.log, "orderId")
	if !ok {
		return
	}
	v, err := h.uc.OrderShipments(r.Context(), id)
	if err != nil {
		respond.Error(w, r, h.log, err)
		return
	}
	names := actorNames(r.Context(), h.names, h.log, creators(v.Shipments)...)
	reply(w, r, h.log, http.StatusOK, nil, func() any { return dto.NewOrderShipments(v, names) })
}

func creators(in []appshipping.ShipmentView) []shared.UserID {
	out := make([]shared.UserID, 0, len(in))
	for _, s := range in {
		out = append(out, s.Record.CreatedBy)
	}
	return out
}

// RemoveShipment is DELETE /api/v1/admin/orders/{orderId}/shipments/{shipmentId}:
// a typed code only, a typo.
func (h *Shipping) RemoveShipment(w http.ResponseWriter, r *http.Request) {
	order, id, ok := h.shipmentOf(w, r)
	if !ok {
		return
	}
	err := h.uc.RemoveTyped(r.Context(), order, id)
	reply(w, r, h.log, http.StatusNoContent, err, nil)
}

func (h *Shipping) shipmentOf(w http.ResponseWriter, r *http.Request) (shared.OrderID, shared.ShipmentID, bool) {
	order, ok := idParam[shared.OrderID](w, r, h.log, "orderId")
	if !ok {
		return shared.OrderID{}, shared.ShipmentID{}, false
	}
	id, ok := idParam[shared.ShipmentID](w, r, h.log, "shipmentId")
	return order, id, ok
}

// emptyBody reads the empty JSON object of an action with no input.
func (h *Shipping) emptyBody(w http.ResponseWriter, r *http.Request) bool {
	var body dto.EmptyRequest
	if err := respond.Decode(w, r, &body, respond.DefaultMaxBodyBytes); err != nil {
		respond.Error(w, r, h.log, err)
		return false
	}
	return true
}

// PrintLabel is POST /api/v1/admin/orders/{orderId}/shipments/{shipmentId}/print:
// Melhor Envio's printable page, never stored. A label that cannot be printed
// yet is shipment_state, the contract's code for it.
func (h *Shipping) PrintLabel(w http.ResponseWriter, r *http.Request) {
	if !h.emptyBody(w, r) {
		return
	}
	order, id, ok := h.shipmentOf(w, r)
	if !ok {
		return
	}
	url, err := h.uc.PrintLabel(r.Context(), order, id)
	if errors.Is(err, appshipping.ErrLabelState) {
		err = shipping.ErrShipmentState
	}
	reply(w, r, h.log, http.StatusOK, err, func() any { return dto.LabelPrint{URL: url} })
}

// CancelLabel is POST /api/v1/admin/orders/{orderId}/shipments/{shipmentId}/cancel.
func (h *Shipping) CancelLabel(w http.ResponseWriter, r *http.Request) {
	if !h.emptyBody(w, r) {
		return
	}
	order, id, ok := h.shipmentOf(w, r)
	if !ok {
		return
	}
	v, err := h.uc.CancelLabel(r.Context(), order, id)
	if err != nil {
		respond.Error(w, r, h.log, err)
		return
	}
	names := actorNames(r.Context(), h.names, h.log, v.Record.CreatedBy)
	reply(w, r, h.log, http.StatusOK, nil, func() any { return dto.NewShipment(v, names) })
}

// The names of the OAuth binding cookie (ADR 0038, amendment A6).
const (
	// HostOAuthCookie is the production name; its __Host- prefix makes
	// browsers refuse a cookie of that name set by a store subdomain.
	HostOAuthCookie = "__Host-encomendo_me_oauth"
	// PlainOAuthCookie is for a local stack on plain HTTP, where browsers
	// refuse __Host- cookies. It is accepted only when ADMIN_ORIGIN is
	// plain http (code design section 11, L3).
	PlainOAuthCookie = "encomendo_me_oauth"
	// HostMetaOAuthCookie and PlainMetaOAuthCookie bind a started "Conectar
	// a Meta" the same way, under their own names, so the two logins never
	// read each other's binding (ADR 0043).
	HostMetaOAuthCookie  = "__Host-encomendo_meta_oauth"
	PlainMetaOAuthCookie = "encomendo_meta_oauth"
)

// oauthCookieLife is how long the binding lives: the state's own life.
const oauthCookieLife = appshipping.OAuthStateTTL

// OAuthCookie writes, reads and clears the cookie that binds a started
// Melhor Envio connection to the browser that started it. Only its own name
// is read: in production the plain name is never accepted, so a cookie
// planted by a store subdomain cannot stand in for it.
type OAuthCookie struct{ name string }

// NewOAuthCookie returns the cookie for an admin origin on plain HTTP
// (development) or on HTTPS.
func NewOAuthCookie(plainHTTP bool) OAuthCookie {
	if plainHTTP {
		return OAuthCookie{name: PlainOAuthCookie}
	}
	return OAuthCookie{name: HostOAuthCookie}
}

// NewMetaOAuthCookie returns the cookie of the Meta login for an admin
// origin on plain HTTP (development) or on HTTPS.
func NewMetaOAuthCookie(plainHTTP bool) OAuthCookie {
	if plainHTTP {
		return OAuthCookie{name: PlainMetaOAuthCookie}
	}
	return OAuthCookie{name: HostMetaOAuthCookie}
}

// IsZero reports whether c is the zero OAuthCookie, which names no cookie.
func (c OAuthCookie) IsZero() bool { return c.name == "" }

// set writes the binding for ten minutes: HttpOnly, SameSite=Lax (the callback
// is a top-level GET from Melhor Envio), Path=/, no Domain, and Secure except
// on the plain name.
func (c OAuthCookie) set(w http.ResponseWriter, binding string) {
	http.SetCookie(w, c.cookie(binding, int(oauthCookieLife/time.Second)))
}

// clear drops the cookie.
func (c OAuthCookie) clear(w http.ResponseWriter) { http.SetCookie(w, c.cookie("", -1)) }

func (c OAuthCookie) cookie(value string, maxAge int) *http.Cookie {
	// Secure is off only on the plain name, kept for a local stack on plain
	// HTTP; the configuration requires an https ADMIN_ORIGIN elsewhere.
	return &http.Cookie{ //nolint:gosec // G124: Secure is deliberate per name, see above
		Name: c.name, Value: value, Path: "/", MaxAge: maxAge,
		HttpOnly: true, Secure: strings.HasPrefix(c.name, "__Host-"), SameSite: http.SameSiteLaxMode,
	}
}

// binding returns the binding the request carries: the one cookie of the
// configured name, and the zero Secret for none, several, or one that is no
// binding, which the use case refuses as an expired connection.
func (c OAuthCookie) binding(r *http.Request) shared.Secret {
	var found []string
	for _, k := range r.Cookies() {
		if k.Name == c.name {
			found = append(found, k.Value)
		}
	}
	if len(found) != 1 {
		return shared.Secret{}
	}
	s, err := shared.ParseSecret(found[0])
	if err != nil {
		return shared.Secret{}
	}
	return s
}
