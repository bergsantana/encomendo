package handler_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/handler"
	"github.com/bergsantana/encomendo/backend/internal/adapter/http/respond"
	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	appshipping "github.com/bergsantana/encomendo/backend/internal/app/shipping"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
)

type shOp struct {
	pattern string
	body    string
	status  int
}

func (o shOp) method() string { m, _, _ := strings.Cut(o.pattern, " "); return m }

func (o shOp) path() string { _, p, _ := strings.Cut(o.pattern, " "); return shPaths.Replace(p) }

func shOps() []shOp {
	const base = "/api/v1/admin/shipping"
	const shipments = "/api/v1/admin/orders/{orderId}/shipments"
	return []shOp{
		{"GET " + base + "/settings", "", 200},
		{"PUT " + base + "/settings", `{"origin":` + shOriginBody + `,"declareValue":true,"version":2}`, 200},
		{"PUT " + base + "/rules", shRulesBody(), 200},
		{"GET " + base + "/posting-fee", "", 200},
		{"PUT " + base + "/posting-fee", `{"postingFee":{"basisPoints":1250,"fixedCents":200},"version":2}`, 200},
		{"GET " + base + "/connection", "", 200},
		{"POST " + base + "/melhor-envio/connect", `{}`, 200},
		{"DELETE " + base + "/melhor-envio/connection", "", 204},
		{"GET " + shipments, "", 200},
		{"DELETE " + shipments + "/{shipmentId}", "", 204},
		{"POST " + shipments + "/{shipmentId}/print", `{}`, 200},
		{"POST " + shipments + "/{shipmentId}/cancel", `{}`, 200},
	}
}

// Every operation the shipping handlers serve answers what the contract
// documents, and runs one use case.
func TestShipping_ServeEveryOperation(t *testing.T) {
	t.Parallel()

	for _, op := range shOps() {
		t.Run(op.pattern, func(t *testing.T) {
			t.Parallel()

			h := newShHandlers(t)
			h.uc.costs = true
			rec := h.call(t, shared.RoleOwner, op.method(), op.path(), op.body)
			if rec.Code != op.status {
				t.Fatalf("answered %d %s, want %d", rec.Code, rec.Body.String(), op.status)
			}
			if h.uc.calls != 1 {
				t.Errorf("%d use-case calls, want 1", h.uc.calls)
			}
		})
	}
}

// A path id that is not an id names nothing: 404 and no use case runs.
func TestShipping_MalformedPathIDIsNotFound(t *testing.T) {
	t.Parallel()

	for _, op := range shOps() {
		if !strings.Contains(op.pattern, "{") {
			continue
		}
		t.Run(op.pattern, func(t *testing.T) {
			t.Parallel()

			h := newShHandlers(t)
			path := strings.NewReplacer("{orderId}", "nope", "{shipmentId}", "nope").Replace(op.pattern[strings.Index(op.pattern, " ")+1:])
			rec := h.call(t, shared.RoleOwner, op.method(), path, op.body)
			if rec.Code != http.StatusNotFound || h.uc.calls != 0 {
				t.Errorf("answered %d with %d calls, want 404 and none", rec.Code, h.uc.calls)
			}
		})
	}
}

// The label's cost is in the owner's answers only: the use cases leave it out
// of every other role's view and the handler adds none (rule 7).
func TestShipments_LabelCostOwnerOnly(t *testing.T) {
	t.Parallel()

	for _, c := range []struct {
		name  string
		costs bool
	}{{"owner", true}, {"admin", false}} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			h := newShHandlers(t)
			h.uc.costs = c.costs
			path := shPaths.Replace("/api/v1/admin/orders/{orderId}/shipments")
			b := body(t, h.call(t, shared.RoleAdmin, "GET", path, ""))
			ship := b["shipments"].([]any)[0].(map[string]any)
			_, hasCost := ship["labelCost"]
			_, hasTotal := b["labelCostTotal"]
			if hasCost != c.costs || hasTotal != c.costs {
				t.Errorf("labelCost %v, labelCostTotal %v, want both %v: %v", hasCost, hasTotal, c.costs, b)
			}
			// ADR 0040: the posting fee and "Ganho no frete" are the owner's too.
			_, hasFee := b["postingFee"]
			_, hasEarned := b["freightEarned"]
			if hasFee != c.costs || hasEarned != c.costs {
				t.Errorf("postingFee %v, freightEarned %v, want both %v: %v", hasFee, hasEarned, c.costs, b)
			}
			for _, secret := range []string{"providerOrderId", "protocol", "9a8b7c", "ORD-1"} {
				if strings.Contains(fmt.Sprint(b), secret) {
					t.Errorf("the answer carries %q", secret)
				}
			}
		})
	}
}

// The staff's name comes with "Conectado por", and a store with no names
// still answers.
func TestShipping_ConnectionNamesWhoConnected(t *testing.T) {
	t.Parallel()

	h := newShHandlers(t)
	b := body(t, h.call(t, shared.RoleOwner, "GET", "/api/v1/admin/shipping/connection", ""))
	by, _ := b["connectedBy"].(map[string]any)
	if by["name"] != "Ana Souza" || b["accountName"] != "Alta RPM" {
		t.Errorf("connection = %v", b)
	}
	if strings.Contains(fmt.Sprint(b), "oken") {
		t.Errorf("the answer names a token: %v", b)
	}
}

// Starting a connection sets the binding cookie, httpOnly, SameSite=Lax and
// secure under the __Host- name, only when it worked.
func TestShipping_StartConnectionSetsTheBindingCookie(t *testing.T) {
	t.Parallel()

	h := newShHandlers(t)
	rec := h.call(t, shared.RoleOwner, "POST", "/api/v1/admin/shipping/melhor-envio/connect", `{}`)
	var got *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == handler.HostOAuthCookie {
			got = c
		}
	}
	if got == nil {
		t.Fatalf("no %s cookie: %v", handler.HostOAuthCookie, rec.Result().Cookies())
	}
	if !got.HttpOnly || !got.Secure || got.SameSite != http.SameSiteLaxMode || got.Path != "/" || got.MaxAge != 600 || got.Domain != "" {
		t.Errorf("cookie = %+v, want HttpOnly, Secure, Lax, Path=/, 10 minutes and no Domain", got)
	}
	if got.Value != (shared.Secret{1}).Reveal() {
		t.Errorf("cookie value is not the binding the use case gave")
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("Cache-Control = %q, want no-store", rec.Header().Get("Cache-Control"))
	}

	h = newShHandlers(t)
	h.uc.err = appshipping.ErrMelhorEnvioOff
	rec = h.call(t, shared.RoleOwner, "POST", "/api/v1/admin/shipping/melhor-envio/connect", `{}`)
	if rec.Code != http.StatusNotFound || len(rec.Result().Cookies()) != 0 {
		t.Errorf("off answered %d with cookies %v, want 404 and none", rec.Code, rec.Result().Cookies())
	}
}

// The plain cookie name is for a stack on plain HTTP only, and has no Secure.
func TestOAuthCookie_PlainNameIsNotSecure(t *testing.T) {
	t.Parallel()

	uc := &shippingCases{t: t}
	h, err := handler.NewShipping(handler.ShippingDeps{UseCases: uc, Cookie: handler.NewOAuthCookie(true), Log: discardLog()})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("POST", "/api/v1/admin/shipping/melhor-envio/connect", strings.NewReader(`{}`))
	rec := httptest.NewRecorder()
	h.StartConnection(rec, req)
	var got *http.Cookie
	for _, c := range rec.Result().Cookies() {
		got = c
	}
	if got == nil || got.Name != "encomendo_me_oauth" || got.Secure || !got.HttpOnly || got.SameSite != http.SameSiteLaxMode {
		t.Errorf("cookie = %+v, want encomendo_me_oauth, HttpOnly, not Secure, Lax", got)
	}
}

// Saving the settings: the origin key is required but may be null, which
// clears it; a field the contract does not know is refused.
func TestShipping_SaveSettingsOrigin(t *testing.T) {
	t.Parallel()

	const path = "/api/v1/admin/shipping/settings"
	h := newShHandlers(t)
	if rec := h.call(t, shared.RoleOwner, "PUT", path, `{"origin":null,"declareValue":false,"version":2}`); rec.Code != 200 {
		t.Fatalf("null origin answered %d %s", rec.Code, rec.Body.String())
	}
	in, _ := h.uc.got.(appshipping.SaveSettingsInput)
	if in.Origin != nil || in.DeclareValue || in.Version != 2 {
		t.Errorf("input = %+v, want no origin, declareValue off, version 2", in)
	}

	h = newShHandlers(t)
	if rec := h.call(t, shared.RoleOwner, "PUT", path, `{"origin":`+shOriginBody+`,"declareValue":true,"version":2}`); rec.Code != 200 {
		t.Fatalf("origin answered %d %s", rec.Code, rec.Body.String())
	}
	in, _ = h.uc.got.(appshipping.SaveSettingsInput)
	if in.Origin == nil || in.Origin.PostalCode != "69057-000" || in.Origin.Document != "123.456.789-09" {
		t.Errorf("origin = %+v, want the fields as typed for the domain to clean", in.Origin)
	}

	for name, bad := range map[string]string{
		"no origin key":     `{"declareValue":true,"version":2}`,
		"an unknown field":  `{"origin":` + strings.Replace(shOriginBody, `"name"`, `"nome"`, 1) + `,"declareValue":true,"version":2}`,
		"an origin in text": `{"origin":"Rua A","declareValue":true,"version":2}`,
		"no switch":         `{"origin":null,"version":2}`,
		"no version":        `{"origin":null,"declareValue":true}`,
	} {
		h = newShHandlers(t)
		rec := h.call(t, shared.RoleOwner, "PUT", path, bad)
		if rec.Code != http.StatusBadRequest || h.uc.calls != 0 {
			t.Errorf("%s answered %d with %d calls, want 400 and none", name, rec.Code, h.uc.calls)
		}
	}
}

// Rules carry their field errors as rules[i].field, and a rule without its
// price is refused before the use case.
func TestShipping_SaveRulesNamesTheFields(t *testing.T) {
	t.Parallel()

	h := newShHandlers(t)
	rec := h.call(t, shared.RoleOwner, "PUT", "/api/v1/admin/shipping/rules",
		`{"rules":[{"label":"Local","region":"all","days":2}],"version":1}`)
	if rec.Code != http.StatusBadRequest || h.uc.calls != 0 {
		t.Fatalf("answered %d with %d calls, want 400 and none", rec.Code, h.uc.calls)
	}
	if !strings.Contains(rec.Body.String(), `"rules[0].priceCents"`) {
		t.Errorf("body = %s, want an error on rules[0].priceCents", rec.Body.String())
	}

	h = newShHandlers(t)
	if rec := h.call(t, shared.RoleOwner, "PUT", "/api/v1/admin/shipping/rules", shRulesBody()); rec.Code != 200 {
		t.Fatalf("answered %d %s", rec.Code, rec.Body.String())
	}
	in := h.uc.got.(appshipping.SaveRulesInput)
	if len(in.Rules) != 1 || in.Rules[0].ID != shRule || in.Rules[0].PriceCents != 1500 || in.Rules[0].FreeAbove == nil || *in.Rules[0].FreeAbove != 50000 {
		t.Errorf("rules = %+v", in.Rules)
	}
}

// The shipping refusals are 409s with their own codes, and the provider's are
// 503 and 422 (code design section 5.4).
func TestShipping_ErrorsMapToTheirCodes(t *testing.T) {
	t.Parallel()

	for _, c := range []struct {
		name   string
		err    error
		status int
		code   string
	}{
		{"not connected", appshipping.ErrNotConnected, 409, respond.CodeShippingNotConnected},
		{"reconnect", fmt.Errorf("quote: %w", appshipping.ErrReconnect), 409, respond.CodeShippingReconnect},
		{"no origin", appshipping.ErrNoOrigin, 409, respond.CodeShippingNoOrigin},
		{"balance", appshipping.ErrInsufficientBalance, 409, respond.CodeShippingBalance},
		{"option gone", apporder.ErrShippingOptionGone, 409, respond.CodeShippingOptionGone},
		{"option gone in shipping", appshipping.ErrOptionGone, 409, respond.CodeShippingOptionGone},
		{"label not allowed", apporder.ErrLabelNotAllowed, 409, respond.CodeLabelState},
		{"label state", appshipping.ErrLabelState, 409, respond.CodeLabelState},
		{"shipment state", shipping.ErrShipmentState, 409, respond.CodeShipmentState},
		{"a label removed as a typo", shipping.ErrNotTyped, 409, respond.CodeShipmentState},
		{"a typed code cancelled", shipping.ErrNotLabel, 409, respond.CodeShipmentState},
		{"busy", shipping.ErrShipmentBusy, 409, respond.CodeConflict},
		{"unavailable", appshipping.ErrProviderUnavailable, 503, respond.CodeProviderUnavailable},
		{"refused", appshipping.NewRefusedError([]string{"CPF 123.456.789-09 inválido"}, nil), 422, respond.CodeProviderRefused},
		{"off", appshipping.ErrMelhorEnvioOff, 404, respond.CodeNotFound},
		{"version", shared.ErrVersionConflict, 409, respond.CodeVersionConflict},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			h := newShHandlers(t)
			h.uc.err = c.err
			rec := h.call(t, shared.RoleOwner, "POST", shPaths.Replace("/api/v1/admin/orders/{orderId}/shipments/{shipmentId}/cancel"), `{}`)
			if rec.Code != c.status || code(t, rec) != c.code {
				t.Fatalf("answered %d %s, want %d %s", rec.Code, rec.Body.String(), c.status, c.code)
			}
			if c.status == 503 && rec.Header().Get("Retry-After") == "" {
				t.Error("a 503 carries no Retry-After")
			}
			if strings.Contains(rec.Body.String(), "123.456.789-09") {
				t.Errorf("the refusal carries a CPF: %s", rec.Body.String())
			}
		})
	}
}

// A label that is not generated cannot be printed: the contract names it
// shipment_state, though the use case calls it a label state.
func TestShipping_PrintBeforeGeneratedIsShipmentState(t *testing.T) {
	t.Parallel()

	h := newShHandlers(t)
	h.uc.err = appshipping.ErrLabelState
	op := shOp{"POST /api/v1/admin/orders/{orderId}/shipments/{shipmentId}/print", `{}`, 409}
	rec := h.call(t, shared.RoleOwner, op.method(), op.path(), op.body)
	if rec.Code != 409 || code(t, rec) != respond.CodeShipmentState {
		t.Errorf("answered %d %s, want 409 shipment_state", rec.Code, rec.Body.String())
	}
}

// The quote that changed carries the options as they are now.
func TestProblem_ShippingQuoteChangedCarriesTheOptions(t *testing.T) {
	t.Parallel()

	view := apporder.ShippingQuoteView{
		Provider: shipping.ProviderOK, HasTable: true,
		Options: []apporder.ShippingOptionView{{
			ID: "me-2", Source: shipping.SourceMelhorEnvio, Carrier: shipping.CarrierCorreios, CarrierName: "Correios",
			ServiceName: "SEDEX", Price: ctMoney(3100), Days: 3,
		}},
	}
	h := newOrHandlers(t)
	h.fail(&apporder.ShippingQuoteChangedError{Quote: view})
	rec := h.call(t, "PUT", "/api/v1/admin/orders/"+orOrder.String(), orChangeBody)
	if rec.Code != 409 || code(t, rec) != respond.CodeShippingQuoteChanged {
		t.Fatalf("answered %d %s, want 409 shipping_quote_changed", rec.Code, rec.Body.String())
	}
	q, _ := body(t, rec)["shippingQuote"].(map[string]any)
	opts, _ := q["options"].([]any)
	if len(opts) != 1 || opts[0].(map[string]any)["id"] != "me-2" {
		t.Errorf("shippingQuote = %v, want the new options", q)
	}
	if _, ok := body(t, rec)["quote"]; ok {
		t.Error("a staff 409 carries the store page's quote key")
	}
}

// "Remuneração por postagem" (ADR 0040) has its own route: the fee is
// required, zero for none, its fields reach the use case as sent for the
// domain to check, and the answer is the fee and the settings' version, with
// nothing else of the settings. The settings' own save no longer takes it.
func TestShipping_SavePostingFee(t *testing.T) {
	t.Parallel()

	const path = "/api/v1/admin/shipping/posting-fee"
	h := newShHandlers(t)
	rec := h.call(t, shared.RoleAdmin, "PUT", path, `{"postingFee":{"basisPoints":1250,"fixedCents":200},"version":2}`)
	if rec.Code != 200 {
		t.Fatalf("answered %d %s", rec.Code, rec.Body.String())
	}
	in, _ := h.uc.got.(appshipping.SavePostingFeeInput)
	if in.PostingFee != (shipping.PostingFeeInput{BasisPoints: 1250, FixedCents: 200}) || in.Version != 2 {
		t.Errorf("input = %+v", in)
	}
	b := body(t, rec)
	fee, _ := b["postingFee"].(map[string]any)
	fixed, _ := fee["fixed"].(map[string]any)
	if fee["basisPoints"] != float64(1250) || fixed["cents"] != float64(200) || fixed["currency"] != "BRL" || b["version"] != float64(2) || len(b) != 2 {
		t.Errorf("answer = %v, want the fee and the version only", b)
	}
	if got := body(t, newShHandlers(t).call(t, shared.RoleAdmin, "GET", path, "")); len(got) != 2 || got["origin"] != nil {
		t.Errorf("GET answer = %v, want the fee and the version only", got)
	}

	for name, c := range map[string]struct{ body, field string }{
		"no fee":         {`{"version":2}`, `"postingFee"`},
		"a null fee":     {`{"postingFee":null,"version":2}`, `"postingFee"`},
		"no percent":     {`{"postingFee":{"fixedCents":0},"version":2}`, `"postingFee.basisPoints"`},
		"no fixed":       {`{"postingFee":{"basisPoints":0},"version":2}`, `"postingFee.fixedCents"`},
		"no version":     {`{"postingFee":{"basisPoints":0,"fixedCents":0}}`, `"version"`},
		"a decimal":      {`{"postingFee":{"basisPoints":12.5,"fixedCents":0},"version":2}`, ""},
		"an extra field": {`{"postingFee":{"basisPoints":0,"fixedCents":0,"percent":10},"version":2}`, ""},
		"an origin":      {`{"origin":null,"postingFee":{"basisPoints":0,"fixedCents":0},"version":2}`, ""},
	} {
		h = newShHandlers(t)
		rec := h.call(t, shared.RoleOwner, "PUT", path, c.body)
		if rec.Code != http.StatusBadRequest || h.uc.calls != 0 {
			t.Errorf("%s answered %d with %d calls, want 400 and none", name, rec.Code, h.uc.calls)
		}
		if c.field != "" && !strings.Contains(rec.Body.String(), c.field) {
			t.Errorf("%s: %s names no %s", name, rec.Body.String(), c.field)
		}
	}
	h = newShHandlers(t)
	if rec := h.call(t, shared.RoleOwner, "PUT", "/api/v1/admin/shipping/settings",
		`{"origin":null,"declareValue":true,"postingFee":{"basisPoints":0,"fixedCents":0},"version":2}`); rec.Code != http.StatusBadRequest {
		t.Errorf("the settings' save took a fee: %d", rec.Code)
	}

	// The domain's field errors come back as they are.
	h = newShHandlers(t)
	h.uc.err = shared.NewValidationError(shared.FieldError{Field: "postingFee.fixedCents", Message: "Use um valor de R$ 0,00 a R$ 100,00."})
	rec = h.call(t, shared.RoleOwner, "PUT", path, `{"postingFee":{"basisPoints":0,"fixedCents":10001},"version":2}`)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "postingFee.fixedCents") {
		t.Errorf("answered %d %s", rec.Code, rec.Body.String())
	}
}
