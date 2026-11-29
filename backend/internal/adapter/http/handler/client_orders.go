package handler

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/handler/dto"
	"github.com/bergsantana/encomendo/backend/internal/adapter/http/respond"
	"github.com/bergsantana/encomendo/backend/internal/app/clientarea"
	"github.com/bergsantana/encomendo/backend/internal/app/storefront"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// ClientOrdersDeps is what the Minhas encomendas handlers need.
type ClientOrdersDeps struct {
	UseCases clientarea.UseCases
	Links    WhatsAppLinks
	// Origins is where the stores' pages live: a store's logo is read from
	// its own host, since the client area is on another one.
	Origins dto.StoreOrigins
	Log     *slog.Logger
}

// ClientOrders serves /api/v1/me/orders, Minhas encomendas (ADR 0033). The
// router puts the client authn in front, so a staff token is 401 and the
// scope is the account's alone. Every answer is Cache-Control: no-store and
// a failure is a closed StoreProblem. Its views have no field for a
// supplier, a cost, an alert, an expected date or what a store knows of
// the client.
type ClientOrders struct {
	uc      clientarea.UseCases
	links   WhatsAppLinks
	origins dto.StoreOrigins
	log     *slog.Logger
}

// NewClientOrders returns the Minhas encomendas handlers, or an error when a
// dependency is missing.
func NewClientOrders(d ClientOrdersDeps) (*ClientOrders, error) {
	if d.UseCases == nil || d.Links == nil || d.Log == nil || d.Origins.Template == "" {
		return nil, errors.New("handler: the Minhas encomendas handlers need use cases, a link builder, the store origins and a logger")
	}
	return &ClientOrders{uc: d.UseCases, links: d.Links, origins: d.Origins, log: d.Log}, nil
}

// List is GET /api/v1/me/orders: one page, newest first, from every store.
func (c *ClientOrders) List(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	page, err := pageRequest(r)
	if err != nil {
		respond.StoreError(w, r, c.log, err)
		return
	}
	v, err := c.uc.Orders(r.Context(), page)
	if err != nil {
		respond.StoreError(w, r, c.log, err)
		return
	}
	respond.JSON(w, r, c.log, http.StatusOK, c.origins.NewClientOrderPage(v))
}

// Get is GET /api/v1/me/orders/{orderId}: an order that is not the
// account's, or that does not exist, is 404 not_found.
func (c *ClientOrders) Get(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	id, err := pathID(r, "orderId")
	if err != nil {
		respond.StoreError(w, r, c.log, err)
		return
	}
	v, err := c.uc.Order(r.Context(), shared.OrderID(id))
	if err != nil {
		respond.StoreError(w, r, c.log, err)
		return
	}
	var link string
	if v.WhatsApp != "" {
		// A malformed stored number leaves the button out.
		link, _ = c.links.Link(v.WhatsApp, storefront.TrackingText(v.Number))
	}
	respond.JSON(w, r, c.log, http.StatusOK, c.origins.NewClientAreaOrder(v, link))
}
