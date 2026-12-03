package handler_test

import (
	"strings"
	"testing"

	apppurchasing "github.com/bergsantana/encomendo/backend/internal/app/purchasing"
	"github.com/bergsantana/encomendo/backend/internal/domain/purchasing"
)

const (
	puInTransit = "/api/v1/admin/purchasing/supplier-orders/{supplierOrderId}/in-transit"
	puTracking  = "/api/v1/admin/purchasing/supplier-orders/{supplierOrderId}/tracking"
)

// "Marcar como em trânsito" takes the supplier's carrier and code, its
// errors named tracking.<field>; without them it is the call it was.
func TestPurchasing_InTransitTakesTheSuppliersCode(t *testing.T) {
	t.Parallel()

	f := newPuFixture(t)
	rec := f.call(t, "POST", puPaths.Replace(puInTransit), `{"version":3,"tracking":{"carrier":"jadlog","trackingCode":"10002345678"}}`)
	in, _ := f.uc.got.(apppurchasing.InTransitInput)
	if rec.Code != 200 || in.ID != puSupplierOrder || in.Version != 3 || in.Tracking == nil || in.Tracking.Carrier != "jadlog" || in.Tracking.Code != "10002345678" {
		t.Fatalf("answered %d %s with input %+v", rec.Code, rec.Body.String(), in)
	}

	f = newPuFixture(t)
	f.call(t, "POST", puPaths.Replace(puInTransit), `{"version":3}`)
	if in, _ = f.uc.got.(apppurchasing.InTransitInput); in.Tracking != nil {
		t.Errorf("tracking = %+v, want none", in.Tracking)
	}

	f = newPuFixture(t)
	rec = f.call(t, "POST", puPaths.Replace(puInTransit), `{"version":3,"tracking":{"carrier":"jadlog"}}`)
	if rec.Code != 400 || f.uc.calls != 0 || !strings.Contains(rec.Body.String(), `"tracking.trackingCode"`) {
		t.Errorf("answered %d %s with %d calls, want 400 on tracking.trackingCode and none", rec.Code, rec.Body.String(), f.uc.calls)
	}
}

// The supplier's code can be set, changed or removed while the pedido de
// compra is open; leaving tracking out removes it, and a closed one is 409.
func TestPurchasing_SetTheSuppliersCode(t *testing.T) {
	t.Parallel()

	f := newPuFixture(t)
	rec := f.call(t, "PUT", puPaths.Replace(puTracking), `{"version":3,"tracking":{"carrier":"other","carrierName":"Rodonaves","trackingCode":"RTE-1234"}}`)
	in, _ := f.uc.got.(apppurchasing.SetTrackingInput)
	if rec.Code != 200 || in.Tracking == nil || in.Tracking.Carrier != "other" || in.Tracking.CarrierName != "Rodonaves" || in.Version != 3 {
		t.Fatalf("answered %d %s with input %+v", rec.Code, rec.Body.String(), in)
	}
	tracking, _ := body(t, rec)["tracking"].(map[string]any)
	if tracking["carrier"] != "jadlog" || tracking["trackingCode"] != "10002345678" || tracking["siteHasCode"] != true {
		t.Errorf("tracking = %v, want the supplier's code with its carrier's page", tracking)
	}

	f = newPuFixture(t)
	rec = f.call(t, "PUT", puPaths.Replace(puTracking), `{"version":3}`)
	in, _ = f.uc.got.(apppurchasing.SetTrackingInput)
	if rec.Code != 200 || in.Tracking != nil {
		t.Errorf("without tracking: %d with input %+v, want 200 and a removal", rec.Code, in)
	}

	f = newPuFixture(t)
	f.uc.err = purchasing.ErrLineClosed
	rec = f.call(t, "PUT", puPaths.Replace(puTracking), `{"version":3}`)
	if rec.Code != 409 || code(t, rec) != "line_closed" {
		t.Errorf("a closed pedido de compra answered %d %s, want 409 line_closed", rec.Code, rec.Body.String())
	}
}

// Receber itens shows the supplier's code in the group it belongs to.
func TestPurchasing_ToReceiveShowsTheCode(t *testing.T) {
	t.Parallel()

	f := newPuFixture(t)
	rec := f.call(t, "GET", "/api/v1/admin/purchasing/to-receive", "")
	if rec.Code != 200 {
		t.Fatalf("answered %d %s", rec.Code, rec.Body.String())
	}
	groups, _ := body(t, rec)["groups"].([]any)
	tracking, _ := groups[0].(map[string]any)["tracking"].(map[string]any)
	if tracking["trackingCode"] != "AA123456789BR" || tracking["carrierName"] != "Correios" {
		t.Errorf("group tracking = %v, want the supplier's code", tracking)
	}
}
