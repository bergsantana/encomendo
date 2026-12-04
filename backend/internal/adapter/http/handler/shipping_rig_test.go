package handler_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/handler"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	appshipping "github.com/bergsantana/encomendo/backend/internal/app/shipping"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
)

// Fixture ids for the shipping handlers.
var (
	shShipment = shared.ShipmentID(ctID(701))
	shRule     = shared.ShippingRuleID(ctID(702))
	shUser     = shared.UserID(ctID(208))
	shTenant   = shared.TenantID(ctID(700))
)

// shPaths fills the path parameters of a shipping route with fixture ids.
var shPaths = strings.NewReplacer("{orderId}", orOrder.String(), "{shipmentId}", shShipment.String(), "{supplierOrderId}", puSupplierOrder.String())

func shTracking() shipping.TrackingRef {
	return shipping.RestoreTrackingRef(shipping.CarrierCorreios, "Correios", "AA123456789BR")
}

// shRecord is a posted label of the order as the shipping context stores it,
// with a cost, which only the owner's view keeps.
func shRecord() shipping.ShipmentRecord {
	cost := ctMoney(2490)
	return shipping.ShipmentRecord{
		Tenant: shTenant, ID: shShipment, Order: orOrder, Kind: shipping.ShipmentLabel, State: shipping.StatePosted,
		Ref: shTracking(), Service: "2", ServiceName: "SEDEX", ProviderOrderID: "9a8b7c", Protocol: "ORD-1", Volume: 1, Volumes: 1,
		LabelCost: &cost, PostedAt: ctWhen, CreatedBy: shUser, CreatedAt: ctWhen,
		Events: []shipping.TrackingEvent{
			{Kind: shipping.EventPosted, At: ctWhen, Source: shipping.SourceWebhook, Code: "AA123456789BR"},
			{Kind: shipping.EventCancelled, At: ctWhen, Source: shipping.SourcePoll},
		},
	}
}

func shShipmentView(costs bool) appshipping.ShipmentView {
	v := appshipping.ShipmentView{Record: shRecord(), Site: "https://rastreamento.correios.com.br/", Events: shRecord().Events}
	if costs {
		v.LabelCost = v.Record.LabelCost
	} else {
		v.Record.LabelCost = nil
	}
	return v
}

func shSettingsView(t *testing.T) appshipping.SettingsView {
	t.Helper()
	origin, err := shipping.NewOrigin(shipping.OriginInput{
		Name: "Alta RPM", Document: "12345678909", Phone: "92981234567", Email: "alta@example.com", PostalCode: "69057000",
		Street: "Rua A", Number: "10", District: "Centro", City: "Manaus", State: "AM",
	})
	if err != nil {
		t.Fatal(err)
	}
	settings := shipping.NewSettings(shTenant)
	settings.SetOrigin(&origin)
	free := int64(50000)
	if err := settings.ReplaceRules([]shipping.RuleInput{{
		Label: "Entrega local", Region: shipping.RegionStates, States: []string{"AM"}, PriceCents: 1500, Days: 2, FreeAbove: &free,
	}}, func() shared.ShippingRuleID { return shRule }); err != nil {
		t.Fatal(err)
	}
	fee, err := shipping.NewPostingFee(shipping.PostingFeeInput{BasisPoints: 1250, FixedCents: 200})
	if err != nil {
		t.Fatal(err)
	}
	return appshipping.SettingsView{
		Origin: &origin, DeclareValue: true, PostingFee: fee, Rules: settings.Rules(), Version: 2,
		Connection: appshipping.ConnectionSummary{State: appshipping.StateConnected, Enabled: true},
	}
}

// shippingCases is a fake appshipping.UseCases. Every call counts and records
// its input, and answers the fixtures, or err.
type shippingCases struct {
	t     *testing.T
	err   error
	calls int
	got   any
	costs bool
}

var _ appshipping.UseCases = (*shippingCases)(nil)

func (u *shippingCases) record(in any) { u.calls++; u.got = in }

func (u *shippingCases) Settings(context.Context) (appshipping.SettingsView, error) {
	u.record(nil)
	return shSettingsView(u.t), u.err
}

func (u *shippingCases) SaveSettings(_ context.Context, in appshipping.SaveSettingsInput) (appshipping.SettingsView, error) {
	u.record(in)
	return shSettingsView(u.t), u.err
}

func (u *shippingCases) PostingFee(context.Context) (appshipping.PostingFeeView, error) {
	u.record(nil)
	return appshipping.PostingFeeView{PostingFee: shSettingsView(u.t).PostingFee, Version: 2}, u.err
}

func (u *shippingCases) SavePostingFee(_ context.Context, in appshipping.SavePostingFeeInput) (appshipping.PostingFeeView, error) {
	u.record(in)
	return appshipping.PostingFeeView{PostingFee: shSettingsView(u.t).PostingFee, Version: 2}, u.err
}

func (u *shippingCases) SaveRules(_ context.Context, in appshipping.SaveRulesInput) (appshipping.SettingsView, error) {
	u.record(in)
	return shSettingsView(u.t), u.err
}

func (u *shippingCases) Connection(context.Context) (appshipping.ConnectionView, error) {
	u.record(nil)
	balance := ctMoney(15000)
	return appshipping.ConnectionView{
		Summary:     appshipping.ConnectionSummary{State: appshipping.StateConnected, Enabled: true},
		AccountName: "Alta RPM", AccountEmail: "alta@example.com", ConnectedBy: shUser, ConnectedAt: ctWhen,
		AccessExpires: ctWhen.Add(24 * time.Hour), Balance: &balance,
	}, u.err
}

func (u *shippingCases) StartConnect(context.Context) (appshipping.ConnectStart, error) {
	u.record(nil)
	return appshipping.ConnectStart{AuthorizeURL: "https://melhorenvio.com.br/oauth/authorize?state=abc", Binding: shared.Secret{1}}, u.err
}

func (u *shippingCases) CompleteConnect(_ context.Context, in appshipping.CallbackInput) (appshipping.CallbackOutcome, error) {
	u.record(in)
	return appshipping.OutcomeConnected, u.err
}

func (u *shippingCases) Disconnect(context.Context) error { u.record(nil); return u.err }

func (u *shippingCases) OrderShipments(_ context.Context, id shared.OrderID) (appshipping.OrderShipmentsView, error) {
	u.record(id)
	v := appshipping.OrderShipmentsView{
		Shipments:  []appshipping.ShipmentView{shShipmentView(u.costs)},
		Connection: appshipping.ConnectionSummary{State: appshipping.StateConnected, Enabled: true},
	}
	if u.costs {
		total, fee, earned := ctMoney(2490), ctMoney(449), ctMoney(-90)
		v.LabelCostTotal, v.PostingFee, v.FreightEarned = &total, &fee, &earned
	}
	return v, u.err
}

func (u *shippingCases) PrintLabel(_ context.Context, order shared.OrderID, id shared.ShipmentID) (string, error) {
	u.record([]any{order, id})
	return "https://melhorenvio.com.br/imprimir/abc", u.err
}

func (u *shippingCases) CancelLabel(_ context.Context, order shared.OrderID, id shared.ShipmentID) (appshipping.ShipmentView, error) {
	u.record([]any{order, id})
	v := shShipmentView(u.costs)
	v.Record.State = shipping.StateCancelled
	return v, u.err
}

func (u *shippingCases) RemoveTyped(_ context.Context, order shared.OrderID, id shared.ShipmentID) error {
	u.record([]any{order, id})
	return u.err
}

// Names answers the one staff member of the fixtures.
type shNames struct{}

func (shNames) Names(_ context.Context, ids []shared.UserID) (map[shared.UserID]string, error) {
	out := map[shared.UserID]string{}
	for _, id := range ids {
		out[id] = "Ana Souza"
	}
	return out, nil
}

// shHandlers are the shipping handlers over a fake use case.
type shHandlers struct {
	uc *shippingCases
	h  *handler.Shipping
}

func newShHandlers(t *testing.T) *shHandlers {
	t.Helper()
	uc := &shippingCases{t: t}
	h, err := handler.NewShipping(handler.ShippingDeps{UseCases: uc, Names: shNames{}, Cookie: handler.NewOAuthCookie(false), Log: discardLog()})
	if err != nil {
		t.Fatal(err)
	}
	return &shHandlers{uc: uc, h: h}
}

// shRoutes are the shipping handlers' routes, as the router mounts them.
func shRoutes(h *handler.Shipping) map[string]http.HandlerFunc {
	const base = "/api/v1/admin/shipping"
	const shipments = "/api/v1/admin/orders/{orderId}/shipments"
	return map[string]http.HandlerFunc{
		"GET " + base + "/settings":                   h.GetSettings,
		"PUT " + base + "/settings":                   h.SaveSettings,
		"GET " + base + "/posting-fee":                h.GetPostingFee,
		"PUT " + base + "/posting-fee":                h.SavePostingFee,
		"PUT " + base + "/rules":                      h.SaveRules,
		"GET " + base + "/connection":                 h.GetConnection,
		"POST " + base + "/melhor-envio/connect":      h.StartConnection,
		"DELETE " + base + "/melhor-envio/connection": h.Disconnect,
		"GET " + shipments:                            h.ListShipments,
		"DELETE " + shipments + "/{shipmentId}":       h.RemoveShipment,
		"POST " + shipments + "/{shipmentId}/print":   h.PrintLabel,
		"POST " + shipments + "/{shipmentId}/cancel":  h.CancelLabel,
	}
}

// call sends the request as a member with role and checks the answer against
// the contract.
func (h *shHandlers) call(t *testing.T, role shared.Role, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	mux := http.NewServeMux()
	for pattern, fn := range shRoutes(h.h) {
		mux.HandleFunc(pattern, fn)
	}
	var r *http.Request
	if body == "" {
		r = httptest.NewRequest(method, path, nil)
	} else {
		r = httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
	}
	r = r.WithContext(authz.WithPrincipal(r.Context(), staffIn(t, role)))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, r)
	checkContract(t, r, rec)
	return rec
}

var shOriginBody = `{"name":"Alta RPM","document":"123.456.789-09","phone":"(92) 98123-4567","email":"alta@example.com","postalCode":"69057-000",` +
	`"street":"Rua A","number":"10","complement":"","district":"Centro","city":"Manaus","state":"AM"}`

func shRulesBody() string {
	return fmt.Sprintf(`{"rules":[{"id":%q,"label":"Entrega local","region":"states","states":["AM"],"cepRanges":[],"priceCents":1500,"days":2,"freeAboveCents":50000}],"version":2}`, shRule.String())
}
