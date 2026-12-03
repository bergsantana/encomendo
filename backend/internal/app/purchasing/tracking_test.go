package purchasing_test

import (
	"errors"
	"testing"

	apppurchasing "github.com/bergsantana/encomendo/backend/internal/app/purchasing"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/purchasing"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
)

// A supplier's code (ADR 0038): kept for staff to copy and open, never a
// date, never a client's.

func hasField(err error, name string) bool {
	var ve *shared.ValidationError
	if !errors.As(err, &ve) {
		return false
	}
	for _, f := range ve.Fields {
		if f.Field == name {
			return true
		}
	}
	return false
}

func TestMarkInTransit_WithCode(t *testing.T) {
	w := newWorld(t)
	s := sendTwo(w, w.owner)
	ctx := w.ctx(w.admin)
	bad := &apppurchasing.TrackingInput{Carrier: "correios", Code: "x"}
	if _, err := w.svc.MarkInTransit(ctx, apppurchasing.InTransitInput{ID: s.view.ID, Version: s.view.Version, Tracking: bad}); !hasField(err, "tracking.trackingCode") {
		t.Fatalf("bad code: err = %v, want tracking.trackingCode", err)
	}
	if _, err := w.svc.MarkInTransit(ctx, apppurchasing.InTransitInput{ID: s.view.ID, Version: s.view.Version, Tracking: &apppurchasing.TrackingInput{}}); !hasField(err, "tracking.carrier") {
		t.Fatalf("no carrier: err = %v, want tracking.carrier", err)
	}
	if got := w.itemStatus(s.order1, s.items1[0]); got == order.ItemInTransit {
		t.Fatal("a refused code moved the items")
	}
	in := &apppurchasing.TrackingInput{Carrier: "jadlog", Code: "jd-998877"}
	v, err := w.svc.MarkInTransit(ctx, apppurchasing.InTransitInput{ID: s.view.ID, Version: s.view.Version, Tracking: in})
	if err != nil {
		t.Fatal(err)
	}
	site, withCode := shipping.CarrierJadlog.Site("JD-998877")
	if v.Tracking == nil || v.Tracking.Code != "JD-998877" || v.Tracking.CarrierName != "Jadlog" || v.Tracking.Carrier != shipping.CarrierJadlog ||
		v.Tracking.Site != site || v.Tracking.SiteWithCode != withCode {
		t.Fatalf("tracking = %+v", v.Tracking)
	}
	// "Enviadas" lists it too.
	page, err := w.svc.SupplierOrders(ctx, false, shared.PageRequest{})
	if err != nil || len(page.Items) != 1 || page.Items[0].Tracking == nil || page.Items[0].Tracking.Code != "JD-998877" {
		t.Errorf("list = %+v %v", page.Items, err)
	}
	// Without a code, none shows, and a code never moves a date.
	other := sendTwo(w, w.owner)
	moved, err := w.svc.MarkInTransit(ctx, apppurchasing.InTransitInput{ID: other.view.ID, Version: other.view.Version})
	if err != nil || moved.Tracking != nil {
		t.Errorf("no code: %+v %v", moved.Tracking, err)
	}
	if !v.Promised.IsZero() {
		t.Errorf("the code filled the promised date: %v", v.Promised)
	}
}

func TestSetTracking_Permissions(t *testing.T) {
	w := newWorld(t)
	s := sendTwo(w, w.owner)
	in := apppurchasing.SetTrackingInput{ID: s.view.ID, Version: s.view.Version, Tracking: &apppurchasing.TrackingInput{Carrier: "correios", Code: "AA123456789BR"}}
	for name, who := range map[string]shared.Principal{"viewer": w.viewer, "staff": w.staff} {
		if _, err := w.svc.SetTracking(w.ctx(who), in); !errors.Is(err, shared.ErrForbidden) {
			t.Errorf("%s: err = %v, want forbidden", name, err)
		}
	}
	v, err := w.svc.SetTracking(w.ctx(w.admin), in)
	if err != nil || v.Tracking == nil || v.Tracking.Code != "AA123456789BR" || v.Tracking.Site != "https://rastreamento.correios.com.br/app/index.php" || v.Tracking.SiteWithCode {
		t.Fatalf("set: %+v %v", v.Tracking, err)
	}
	// Change it, with a stale version first.
	in.Version, in.Tracking = v.Version, &apppurchasing.TrackingInput{Carrier: "other", CarrierName: "Rodonaves", Code: "RD-5566"}
	stale := in
	stale.Version = 99
	if _, err := w.svc.SetTracking(w.ctx(w.admin), stale); !errors.Is(err, shared.ErrVersionConflict) {
		t.Errorf("stale: err = %v", err)
	}
	v, err = w.svc.SetTracking(w.ctx(w.admin), in)
	if err != nil || v.Tracking == nil || v.Tracking.CarrierName != "Rodonaves" || v.Tracking.Site != "" {
		t.Fatalf("change: %+v %v", v.Tracking, err)
	}
	// Remove it: a nil code.
	v, err = w.svc.SetTracking(w.ctx(w.admin), apppurchasing.SetTrackingInput{ID: v.ID, Version: v.Version})
	if err != nil || v.Tracking != nil {
		t.Errorf("remove: %+v %v", v.Tracking, err)
	}
	if _, err := w.svc.SetTracking(w.ctx(w.admin), apppurchasing.SetTrackingInput{ID: shared.SupplierOrderID(w.ids.NewID()), Version: 1}); !errors.Is(err, purchasing.ErrSupplierOrderNotFound) {
		t.Errorf("unknown: err = %v", err)
	}
	if _, err := w.svc.SetTracking(w.ctx(w.admin), apppurchasing.SetTrackingInput{ID: v.ID, Version: v.Version, Tracking: &apppurchasing.TrackingInput{Carrier: "xx", Code: "AA123456789BR"}}); !hasField(err, "tracking.carrier") {
		t.Errorf("bad carrier: err = %v", err)
	}
}

func TestSetTracking_ClosedOrUndone(t *testing.T) {
	w := newWorld(t)
	s := sendTwo(w, w.owner)
	undone, err := w.svc.Undo(w.ctx(w.owner), apppurchasing.VersionInput{ID: s.view.ID, Version: s.view.Version})
	if err != nil {
		t.Fatal(err)
	}
	in := apppurchasing.SetTrackingInput{ID: undone.ID, Version: undone.Version, Tracking: &apppurchasing.TrackingInput{Carrier: "correios", Code: "AA123456789BR"}}
	if _, err := w.svc.SetTracking(w.ctx(w.owner), in); !errors.Is(err, purchasing.ErrUndone) {
		t.Errorf("undone: err = %v, want ErrUndone", err)
	}
}

func TestToReceive_ShowsCode(t *testing.T) {
	w := newWorld(t)
	_, i1 := w.order(231, bought{name: "Banco de couro", qty: 1})
	_, i2 := w.order(232, bought{name: "Guidão", qty: 1})
	first := w.send(w.owner, i1[0]).SupplierOrder
	w.clock.Advance(60_000_000_000)
	second := w.send(w.owner, i2[0]).SupplierOrder
	if _, err := w.svc.SetTracking(w.ctx(w.owner), apppurchasing.SetTrackingInput{
		ID: second.ID, Version: second.Version, Tracking: &apppurchasing.TrackingInput{Carrier: "loggi", Code: "lg-1234"},
	}); err != nil {
		t.Fatal(err)
	}
	v, err := w.svc.ToReceive(w.ctx(w.staff))
	if err != nil || len(v.Groups) != 2 {
		t.Fatalf("groups = %+v %v", v.Groups, err)
	}
	if v.Groups[0].SupplierOrder != first.ID || v.Groups[0].Tracking != nil {
		t.Errorf("first = %+v, want no code", v.Groups[0])
	}
	if tr := v.Groups[1].Tracking; tr == nil || tr.Code != "LG-1234" || tr.CarrierName != "Loggi" || !tr.SiteWithCode {
		t.Errorf("second = %+v, want Loggi's code and its page", tr)
	}
}
