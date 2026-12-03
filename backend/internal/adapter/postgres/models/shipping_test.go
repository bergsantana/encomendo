package models

import (
	"reflect"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/purchasing"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
)

func tid(n byte) shared.ID { return shared.NewV7(1_700_000_000_000, [10]byte{n}) }

func TestShippingSettings_RoundTrip(t *testing.T) {
	t.Parallel()
	tenant := shared.TenantID(tid(1))
	origin, err := shipping.NewOrigin(shipping.OriginInput{
		Name: "Moto Peças Ltda", Document: "529.982.247-25", Phone: "11987654321", Email: "loja@exemplo.com.br",
		PostalCode: "04538-132", Street: "Av. Brigadeiro Faria Lima", Number: "1000", Complement: "",
		District: "Itaim Bibi", City: "São Paulo", State: "SP",
	})
	if err != nil {
		t.Fatal(err)
	}
	for name, o := range map[string]*shipping.Origin{"with an origin": &origin, "without": nil} {
		rec := shipping.SettingsRecord{Tenant: tenant, Origin: o, DeclareValue: false, Version: 3}
		m := ShippingSettingsFromRecord(rec, 4)
		if m.Version != 4 {
			t.Errorf("%s: row version = %d, want the stored one", name, m.Version)
		}
		got, err := m.ToRecord()
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		got.Version = rec.Version
		if !reflect.DeepEqual(got, rec) {
			t.Errorf("%s: round trip\n got %+v\nwant %+v", name, got, rec)
		}
		if o != nil && m.OriginComplement != nil {
			t.Errorf("an empty complement is stored as null, got %q", *m.OriginComplement)
		}
	}
	// Part of an origin is a broken row, never a sender with holes.
	bad := ShippingSettingsFromRecord(shipping.SettingsRecord{Tenant: tenant, Origin: &origin, Version: 1}, 2)
	bad.OriginStreet = nil
	if _, err := bad.ToRecord(); err == nil {
		t.Error("a row with part of an origin was restored")
	}
}

func TestShippingRule_RoundTrip(t *testing.T) {
	t.Parallel()
	tenant := shared.TenantID(tid(1))
	free := int64(50000)
	cases := []shipping.RuleInput{
		{ID: shared.ShippingRuleID(tid(2)), Label: "Brasil", Region: shipping.RegionAll, PriceCents: 6000, Days: 9},
		{ID: shared.ShippingRuleID(tid(3)), Label: "Sudeste", Region: shipping.RegionStates, States: []string{"SP", "RJ"}, PriceCents: 3000, Days: 4, FreeAbove: &free},
		{ID: shared.ShippingRuleID(tid(4)), Label: "Local", Region: shipping.RegionCEPRanges, PriceCents: 0, Days: 0,
			CEPRanges: []shipping.CEPRange{{From: "01000000", To: "01999999"}, {From: "05000000", To: "05999999"}}},
	}
	for _, in := range cases {
		row, err := ShippingRuleFromInput(tenant, 2, in)
		if err != nil {
			t.Fatal(err)
		}
		if row.Position != 2 || row.TenantID != tenant.String() {
			t.Errorf("row = %+v", row)
		}
		got, err := row.ToInput()
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, in) {
			t.Errorf("%s: round trip\n got %+v\nwant %+v", in.Label, got, in)
		}
	}
	// The ranges are stored as the JSON the SQL function reads (0030).
	row, _ := ShippingRuleFromInput(tenant, 0, cases[2])
	if want := `[{"from":"01000000","to":"01999999"},{"from":"05000000","to":"05999999"}]`; string(row.CEPRanges) != want {
		t.Errorf("cep_ranges = %s, want %s", row.CEPRanges, want)
	}
	if row, _ := ShippingRuleFromInput(tenant, 0, cases[0]); string(row.CEPRanges) != "[]" || row.States != "" {
		t.Errorf("an all-Brazil rule stores %s and %q", row.CEPRanges, row.States)
	}
}

func TestShippingConnection_RoundTripAndKeys(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 3, 15, 0, 0, 0, time.UTC)
	c, err := shipping.Connect(shipping.ConnectSpec{
		Tenant: shared.TenantID(tid(1)), Access: shipping.Sealed{Ciphertext: []byte("a"), KeyID: "k1"},
		Refresh: shipping.Sealed{Ciphertext: []byte("r"), KeyID: "k1"}, AccessExpires: now.Add(time.Hour),
		RefreshExpires: now.Add(shipping.RefreshTokenLife), By: shared.UserID(tid(2)), Now: now,
	})
	if err != nil {
		t.Fatal(err)
	}
	row, err := ShippingConnectionFromRecord(c.Record())
	if err != nil {
		t.Fatal(err)
	}
	if row.AccountName != nil || row.AccountEmail != nil || row.TokenKeyID != "k1" {
		t.Errorf("row = %+v", row)
	}
	got, err := row.ToRecord()
	if err != nil || !reflect.DeepEqual(got, c.Record()) {
		t.Errorf("round trip = %+v, %v\nwant %+v", got, err, c.Record())
	}
	// The table keeps one key id for both tokens.
	split := c.Record()
	split.Refresh.KeyID = "k2"
	if _, err := ShippingConnectionFromRecord(split); err == nil {
		t.Error("tokens under two keys were accepted")
	}
}

func TestShipment_RoundTrip(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 3, 15, 0, 0, 0, time.UTC)
	tenant, order, by := shared.TenantID(tid(1)), shared.OrderID(tid(2)), shared.UserID(tid(3))
	other, err := shipping.NewTrackingRef("other", "Transportadora Sol", "SOL-1234")
	if err != nil {
		t.Fatal(err)
	}
	correios, err := shipping.NewTrackingRef("correios", "", "AA123456789BR")
	if err != nil {
		t.Fatal(err)
	}
	for name, ref := range map[string]shipping.TrackingRef{"correios": correios, "other": other} {
		typed, err := shipping.NewTyped(tenant, shared.ShipmentID(tid(4)), order, ref, by, now)
		if err != nil {
			t.Fatal(err)
		}
		m := ShipmentFromRecord(typed.Record())
		if m.CarrierName == nil || *m.CarrierName != ref.CarrierName() || m.ProviderOrderID != nil || m.LabelCostCents != nil {
			t.Errorf("%s: typed row = %+v", name, m)
		}
		rec, err := m.ToRecord(nil)
		if err != nil {
			t.Fatal(err)
		}
		if rec.Ref != ref || !reflect.DeepEqual(rec, typed.Record()) {
			t.Errorf("%s: round trip\n got %+v\nwant %+v", name, rec, typed.Record())
		}
	}
	// A draft label has a carrier and no code yet.
	opt := shipping.Option{
		ID: shipping.MelhorEnvioOptionID("1"), Source: shipping.SourceMelhorEnvio, Service: "1", Carrier: shipping.CarrierCorreios,
		CarrierName: "Correios", ServiceName: "PAC", Days: 6,
		Packed: []shipping.Volume{{Package: mustPackage(t), Products: []shipping.VolumeProduct{{Ref: "item:1", Quantity: 1}}}},
	}
	label, err := shipping.NewLabel(tenant, shared.ShipmentID(tid(5)), order, opt, shipping.LabelPlan{Volume: 1, Volumes: opt.Packed}, by, now)
	if err != nil {
		t.Fatal(err)
	}
	m := ShipmentFromRecord(label.Record())
	if m.TrackingCode != nil || m.ServiceRef == nil || *m.ServiceRef != "1" || m.LeaseUntil != nil {
		t.Errorf("label row = %+v", m)
	}
	rec, err := m.ToRecord(nil)
	if err != nil || !reflect.DeepEqual(rec, label.Record()) {
		t.Errorf("label round trip = %+v, %v\nwant %+v", rec, err, label.Record())
	}
	if upd := m.Update(2); len(upd) != 15 {
		t.Errorf("update sets %d columns, want the 15 0030 grants: %v", len(upd), upd)
	}
}

func mustPackage(t *testing.T) shipping.Package {
	t.Helper()
	p, err := shipping.RestorePackage(800, 10, 20, 30)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// A package is stored in four columns, all set or all null (items_package_whole).
func TestPackageColumns(t *testing.T) {
	t.Parallel()
	w, h, wd, l := packageColumns(mustPackage(t), true)
	got, err := storedPackage(w, h, wd, l)
	if err != nil || got == nil || *got != mustPackage(t) {
		t.Errorf("round trip = %v, %v", got, err)
	}
	if w, h, wd, l := packageColumns(shipping.Package{}, false); w != nil || h != nil || wd != nil || l != nil {
		t.Error("no package must be four nulls")
	}
	if got, err := storedPackage(nil, nil, nil, nil); got != nil || err != nil {
		t.Errorf("four nulls = %v, %v, want no package", got, err)
	}
	if _, err := storedPackage(w, nil, wd, l); err == nil {
		t.Error("three of four columns were accepted")
	}
	one := 0
	if _, err := storedPackage(&one, &one, &one, &one); err == nil {
		t.Error("a package of zero was accepted")
	}
}

// A supplier's carrier and code are stored in the pedido de compra's own
// columns, the typed name for "other" only.
func TestSupplierOrder_TrackingColumns(t *testing.T) {
	t.Parallel()
	other, _ := shipping.NewTrackingRef("other", "Transportadora Sol", "SOL-1234")
	jadlog, _ := shipping.NewTrackingRef("jadlog", "", "JD123456")
	for name, ref := range map[string]shipping.TrackingRef{"other": other, "jadlog": jadlog, "none": {}} {
		rec := purchasing.Record{
			Tenant: shared.TenantID(tid(1)), ID: shared.SupplierOrderID(tid(2)), Supplier: shared.SupplierID(tid(3)),
			SentBy: shared.UserID(tid(4)), SentAt: time.Date(2026, 12, 3, 15, 0, 0, 0, time.UTC), Version: 1, Tracking: ref,
		}
		m := SupplierOrderFromRecord(rec, "texto", "https://wa.me/55")
		if (ref.IsZero()) != (m.Carrier == nil && m.CarrierName == nil && m.TrackingCode == nil) {
			t.Errorf("%s: columns = %+v", name, m)
		}
		if (ref.Carrier() == shipping.CarrierOther) != (m.CarrierName != nil) {
			t.Errorf("%s: carrier_name = %v, want it for other only", name, m.CarrierName)
		}
		upd := SupplierOrderUpdate(rec, 2)
		if _, ok := upd["tracking_code"]; !ok {
			t.Errorf("%s: the update leaves the code out: %v", name, upd)
		}
		back, err := m.ToRecord(nil)
		if err != nil || back.Tracking != ref {
			t.Errorf("%s: round trip = %+v, %v", name, back.Tracking, err)
		}
	}
}
