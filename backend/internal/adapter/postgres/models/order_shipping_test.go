package models

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
)

func shippingChoice(t *testing.T, o shipping.Option) *shipping.Choice {
	t.Helper()
	c, err := shipping.NewChoice(o, "01310100", time.Date(2026, 12, 1, 15, 0, 0, 0, time.UTC), strings.Repeat("ab", 32))
	if err != nil {
		t.Fatal(err)
	}
	return &c
}

func orderWith(t *testing.T, c *shipping.Choice, posted time.Time) order.Record {
	t.Helper()
	zero, err := shared.NewMoney(0, "BRL")
	if err != nil {
		t.Fatal(err)
	}
	freight := zero
	if c != nil {
		freight = c.Option.Price
	}
	return order.Record{
		Tenant: shared.TenantID(shared.NewV7(1, [10]byte{1})), ID: shared.OrderID(shared.NewV7(1, [10]byte{2})), Number: 231,
		Customer: shared.CustomerID(shared.NewV7(1, [10]byte{3})), WorkflowID: shared.WorkflowID(shared.NewV7(1, [10]byte{4})),
		WorkflowVersion: 1, StatusKey: "awaiting_deposit", Promise: shared.CivilDate{},
		Terms:     order.Terms{Handover: order.HandoverDelivery, Freight: freight, Discount: zero, Shipping: c},
		CreatedAt: time.Date(2026, 12, 1, 15, 0, 0, 0, time.UTC), Version: 1, Origin: order.OriginAdmin, CarrierPostedAt: posted,
	}
}

// The frete's quoted option is stored in the order's own columns and reads
// back whole, for a Melhor Envio option and a table rule's, and an order
// with none leaves every column null (ADR 0038, orders_shipping_whole).
func TestOrder_ShippingChoiceRoundTrips(t *testing.T) {
	t.Parallel()
	price, _ := shared.NewMoney(2890, "BRL")
	fee, _ := shared.NewMoney(489, "BRL")
	rule := shared.ShippingRuleID(shared.NewV7(1, [10]byte{9}))
	cases := map[string]*shipping.Choice{
		"Melhor Envio": shippingChoice(t, shipping.Option{
			ID: shipping.MelhorEnvioOptionID("2"), Source: shipping.SourceMelhorEnvio, Service: "2", Carrier: shipping.CarrierCorreios,
			CarrierName: "Correios", ServiceName: "SEDEX", Price: price, Days: 3,
		}),
		"Melhor Envio with a posting fee": shippingChoice(t, shipping.Option{
			ID: shipping.MelhorEnvioOptionID("2"), Source: shipping.SourceMelhorEnvio, Service: "2", Carrier: shipping.CarrierCorreios,
			CarrierName: "Correios", ServiceName: "SEDEX", Price: price, Fee: fee, Days: 3,
		}),
		"table rule": shippingChoice(t, shipping.Option{
			ID: shipping.RuleOptionID(rule), Source: shipping.SourceTable, Service: rule.String(), ServiceName: "Entrega local", Price: price, Days: 1,
		}),
		"none": nil,
	}
	for name, want := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m, err := orderFromRecord(orderWith(t, want, time.Time{}))
			if err != nil {
				t.Fatal(err)
			}
			if (want == nil) != (m.ShippingSource == nil && m.ShippingPriceCents == nil && m.ShippingLinesKey == nil) {
				t.Fatalf("columns = %+v for choice %v", m, want)
			}
			if want == nil && (m.ShippingCarrier != nil || m.ShippingQuotedAt != nil) {
				t.Errorf("an order with no choice has columns set: %+v", m)
			}
			m.TrackingTokenHash = make([]byte, 32)
			got, err := m.toRecord()
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got.Terms.Shipping, want) {
				t.Errorf("choice = %+v, want %+v", got.Terms.Shipping, want)
			}
		})
	}
}

// A table option has no carrier, so its two carrier columns stay null (the
// store page's insert policy and the contract's views never see one).
func TestOrder_TableChoiceHasNoCarrierColumns(t *testing.T) {
	t.Parallel()
	price, _ := shared.NewMoney(1000, "BRL")
	rule := shared.ShippingRuleID(shared.NewV7(1, [10]byte{9}))
	c := shippingChoice(t, shipping.Option{
		ID: shipping.RuleOptionID(rule), Source: shipping.SourceTable, Service: rule.String(), ServiceName: "Entrega local", Price: price, Days: 1,
	})
	m, err := orderFromRecord(orderWith(t, c, time.Time{}))
	if err != nil {
		t.Fatal(err)
	}
	if m.ShippingCarrier != nil || m.ShippingCarrierName != nil || m.ShippingService == nil || *m.ShippingService != rule.String() {
		t.Errorf("table choice columns = %+v", m)
	}
}

// carrier_posted_at is written by an update only: no INSERT grant covers it,
// so the model leaves it out of a create (<-:update) and OrderUpdate carries it.
func TestOrder_CarrierPostedAtIsUpdateOnly(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC)
	m, err := orderFromRecord(orderWith(t, nil, at))
	if err != nil {
		t.Fatal(err)
	}
	upd := OrderUpdate(m, 2)
	if got, ok := upd["carrier_posted_at"].(time.Time); !ok || !got.Equal(at) {
		t.Errorf("carrier_posted_at in the update = %v, want %v", upd["carrier_posted_at"], at)
	}
	for _, name := range []string{"CarrierPostedAt", "CarrierDeliveredAt"} {
		field, ok := reflect.TypeOf(Order{}).FieldByName(name)
		if !ok || !strings.Contains(field.Tag.Get("gorm"), "<-:update") {
			t.Errorf("%s tag = %q, want <-:update", name, field.Tag.Get("gorm"))
		}
	}
	if _, ok := upd["carrier_delivered_at"]; !ok {
		t.Error("the update leaves carrier_delivered_at out")
	}
	m.TrackingTokenHash = make([]byte, 32)
	back, err := m.toRecord()
	if err != nil || !back.CarrierPostedAt.Equal(at) {
		t.Errorf("round trip = %v, %v", back.CarrierPostedAt, err)
	}
}

// A choice with columns only partly set is refused, never read as none.
func TestOrder_PartlySetChoiceIsRefused(t *testing.T) {
	t.Parallel()
	svc := "2"
	m := Order{ShippingSource: ptr("melhor_envio"), ShippingService: &svc}
	if _, err := m.choice(); err == nil {
		t.Error("a choice with most columns missing was restored")
	}
}

func ptr[T any](v T) *T { return &v }

// The posting fee (0031, ADR 0040) is written with the choice, zero for a
// table option, and null without one; a choice stored before 0031 (null fee)
// reads as a zero fee.
func TestOrder_ShippingFeeColumn(t *testing.T) {
	t.Parallel()
	price, _ := shared.NewMoney(2890, "BRL")
	fee, _ := shared.NewMoney(489, "BRL")
	rule := shared.ShippingRuleID(shared.NewV7(1, [10]byte{9}))
	me := shippingChoice(t, shipping.Option{
		ID: shipping.MelhorEnvioOptionID("2"), Source: shipping.SourceMelhorEnvio, Service: "2", Carrier: shipping.CarrierCorreios,
		CarrierName: "Correios", ServiceName: "SEDEX", Price: price, Fee: fee, Days: 3,
	})
	table := shippingChoice(t, shipping.Option{
		ID: shipping.RuleOptionID(rule), Source: shipping.SourceTable, Service: rule.String(), ServiceName: "Entrega local", Price: price, Days: 1,
	})
	for name, c := range map[string]struct {
		choice *shipping.Choice
		want   *int64
	}{"Melhor Envio": {me, ptr(int64(489))}, "table": {table, ptr(int64(0))}, "none": {nil, nil}} {
		m, err := orderFromRecord(orderWith(t, c.choice, time.Time{}))
		if err != nil {
			t.Fatal(err)
		}
		if (m.ShippingFeeCents == nil) != (c.want == nil) || (c.want != nil && *m.ShippingFeeCents != *c.want) {
			t.Errorf("%s: shipping_fee_cents = %v, want %v", name, m.ShippingFeeCents, c.want)
		}
		if got := OrderUpdate(m, 2)["shipping_fee_cents"]; (got == nil) != (c.want == nil) {
			t.Errorf("%s: the update carries %v", name, got)
		}
	}
	m, err := orderFromRecord(orderWith(t, me, time.Time{}))
	if err != nil {
		t.Fatal(err)
	}
	m.ShippingFeeCents = nil
	c, err := m.choice()
	if err != nil || c.Option.Fee.Cents() != 0 || c.Option.Fee.Currency() != "BRL" {
		t.Errorf("a choice from before 0031 = %+v, %v; want a zero fee in BRL", c, err)
	}
}
