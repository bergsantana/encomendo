package http

import (
	"context"
	"strings"

	appshipping "github.com/bergsantana/encomendo/backend/internal/app/shipping"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// shippingAdminPaths are the admin routes of the shipping handlers (ADR 0038).
// The four order routes and the supplier's code are in orderAdminPaths and
// purchasingAdminPaths.
var shippingAdminPaths = []struct{ method, path string }{
	{"GET", "/api/v1/admin/shipping/settings"},
	{"PUT", "/api/v1/admin/shipping/settings"},
	{"PUT", "/api/v1/admin/shipping/rules"},
	{"GET", "/api/v1/admin/shipping/posting-fee"},
	{"PUT", "/api/v1/admin/shipping/posting-fee"},
	{"GET", "/api/v1/admin/shipping/connection"},
	{"POST", "/api/v1/admin/shipping/melhor-envio/connect"},
	{"DELETE", "/api/v1/admin/shipping/melhor-envio/connection"},
	{"GET", "/api/v1/admin/orders/" + sampleID + "/shipments"},
	{"DELETE", "/api/v1/admin/orders/" + sampleID + "/shipments/" + sampleID},
	{"POST", "/api/v1/admin/orders/" + sampleID + "/shipments/" + sampleID + "/print"},
	{"POST", "/api/v1/admin/orders/" + sampleID + "/shipments/" + sampleID + "/cancel"},
}

// shippingReached is an appshipping.UseCases that counts each call into n
// and refuses it with ErrForbidden, as every admin route may.
type shippingReached struct{ n *int }

var _ appshipping.UseCases = shippingReached{}

func (u shippingReached) hit() error { *u.n++; return shared.ErrForbidden }

func (u shippingReached) Settings(context.Context) (appshipping.SettingsView, error) {
	return appshipping.SettingsView{}, u.hit()
}

func (u shippingReached) SaveSettings(context.Context, appshipping.SaveSettingsInput) (appshipping.SettingsView, error) {
	return appshipping.SettingsView{}, u.hit()
}

func (u shippingReached) PostingFee(context.Context) (appshipping.PostingFeeView, error) {
	return appshipping.PostingFeeView{}, u.hit()
}

func (u shippingReached) SavePostingFee(context.Context, appshipping.SavePostingFeeInput) (appshipping.PostingFeeView, error) {
	return appshipping.PostingFeeView{}, u.hit()
}

func (u shippingReached) SaveRules(context.Context, appshipping.SaveRulesInput) (appshipping.SettingsView, error) {
	return appshipping.SettingsView{}, u.hit()
}

func (u shippingReached) Connection(context.Context) (appshipping.ConnectionView, error) {
	return appshipping.ConnectionView{}, u.hit()
}

func (u shippingReached) StartConnect(context.Context) (appshipping.ConnectStart, error) {
	return appshipping.ConnectStart{}, u.hit()
}

func (u shippingReached) CompleteConnect(context.Context, appshipping.CallbackInput) (appshipping.CallbackOutcome, error) {
	return "", u.hit()
}

func (u shippingReached) Disconnect(context.Context) error { return u.hit() }

func (u shippingReached) OrderShipments(context.Context, shared.OrderID) (appshipping.OrderShipmentsView, error) {
	return appshipping.OrderShipmentsView{}, u.hit()
}

func (u shippingReached) PrintLabel(context.Context, shared.OrderID, shared.ShipmentID) (string, error) {
	return "", u.hit()
}

func (u shippingReached) CancelLabel(context.Context, shared.OrderID, shared.ShipmentID) (appshipping.ShipmentView, error) {
	return appshipping.ShipmentView{}, u.hit()
}

func (u shippingReached) RemoveTyped(context.Context, shared.OrderID, shared.ShipmentID) error {
	return u.hit()
}

// newShippingBody gives the shipping routes a body that passes decoding, so
// the request reaches the use case. It is asked before the order bodies: a
// shipment's /cancel is not an order's.
func newShippingBody(method, path string) string {
	switch {
	case method == "PUT" && path == "/api/v1/admin/shipping/settings":
		return `{"origin":null,"declareValue":true,"version":1}`
	case method == "PUT" && path == "/api/v1/admin/shipping/posting-fee":
		return `{"postingFee":{"basisPoints":0,"fixedCents":0},"version":1}`
	case method == "PUT" && path == "/api/v1/admin/shipping/rules":
		return `{"rules":[],"version":1}`
	case path == "/api/v1/admin/shipping/melhor-envio/connect":
		return `{}`
	case method == "POST" && strings.Contains(path, "/shipments/") && (strings.HasSuffix(path, "/print") || strings.HasSuffix(path, "/cancel")):
		return `{}`
	}
	return ""
}
