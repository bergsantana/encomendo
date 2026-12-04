package orderports

import (
	"strings"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
)

// The freight half of the port (ADR 0038): the quoted option an order took,
// the day the carrier posted it, and the three columns the client views read.
var shippingCases = []contractCase{
	{"a quoted Melhor Envio option reads back with the frete staff adjusted", shippingMelhorEnvioRoundTrip},
	{"a quoted table option reads back", shippingTableRoundTrip},
	{"a change of the quoted option is stored, and its removal", shippingChoiceChanges},
	{"CarrierPostedAt is written by an update and read back with its history entry", shippingCarrierPostedRoundTrip},
	{"CarrierDeliveredAt is written by an update and read back with its history entry", shippingCarrierDeliveredRoundTrip},
	{"the client reads carry the carrier, the service and the days of the quote only", shippingClientColumns},
	{"a client read of an order with no quote has no shipping columns", shippingClientColumnsNone},
}

// melhorEnvioChoice is the quote of PAC for a CEP in Manaus.
func (h Harness) melhorEnvioChoice(t *testing.T, cents int64) shipping.Choice {
	t.Helper()
	return h.choice(t, shipping.Option{
		ID: shipping.MelhorEnvioOptionID("1"), Source: shipping.SourceMelhorEnvio, Service: "1",
		Carrier: shipping.CarrierCorreios, CarrierName: "Correios", ServiceName: "PAC", Price: brl(t, cents), Days: 7,
	})
}

// tableChoice is the quote of one of the store's own rules.
func (h Harness) tableChoice(t *testing.T) shipping.Choice {
	t.Helper()
	rule := shared.ShippingRuleID(h.NewID())
	return h.choice(t, shipping.Option{
		ID: shipping.RuleOptionID(rule), Source: shipping.SourceTable, Service: rule.String(),
		ServiceName: "Entrega local", Price: brl(t, 1200), Days: 2, Free: true,
	})
}

func (h Harness) choice(t *testing.T, o shipping.Option) shipping.Choice {
	t.Helper()
	c, err := shipping.NewChoice(o, "69000000", epoch.Add(-time.Hour), strings.Repeat("ab", 32))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func shippingMelhorEnvioRoundTrip(t *testing.T, h Harness) {
	s := h.newStore(t)
	c := h.melhorEnvioChoice(t, 3200)
	o := h.insert(t, s, rich(), withChoice(c)) // rich's frete is 25,00: staff adjusted it away from 32,00
	got := h.record(t, s, o.ID())
	sameRecord(t, got, o.Record())
	if got.Terms.Shipping == nil || got.Terms.Freight.Cents() != 2500 || got.Terms.Shipping.Option.Price.Cents() != 3200 {
		t.Errorf("shipping %+v with frete %d, want the quote at 3200 and the adjusted frete 2500", got.Terms.Shipping, got.Terms.Freight.Cents())
	}
	sameRecord(t, *got.Terms.Shipping, c)
}

func shippingTableRoundTrip(t *testing.T, h Harness) {
	s := h.newStore(t)
	c := h.tableChoice(t)
	o := h.insert(t, s, withChoice(c))
	got := h.record(t, s, o.ID())
	sameRecord(t, got, o.Record())
	if got.Terms.Shipping == nil || got.Terms.Shipping.Option.Source != shipping.SourceTable || got.Terms.Shipping.Option.CarrierName != "" {
		t.Errorf("shipping = %+v, want the table option with no carrier", got.Terms.Shipping)
	}
	sameRecord(t, *got.Terms.Shipping, c)
}

func shippingChoiceChanges(t *testing.T, h Harness) {
	s := h.newStore(t)
	o := h.insert(t, s, withChoice(h.melhorEnvioChoice(t, 3200)))
	loaded := h.load(t, s, o.ID())
	rec := loaded.Record()
	next := h.tableChoice(t)
	rec.Terms.Shipping, rec.Terms.Freight = &next, next.Option.Price
	changed := restoreAt(t, h, rec)
	h.mustUpdate(t, s, changed)
	got := h.record(t, s, o.ID())
	if got.Terms.Shipping == nil || got.Terms.Shipping.Option.Source != shipping.SourceTable {
		t.Fatalf("shipping = %+v, want the table option", got.Terms.Shipping)
	}
	sameRecord(t, *got.Terms.Shipping, next)

	loaded = h.load(t, s, o.ID())
	rec = loaded.Record()
	rec.Terms.Shipping = nil // a frete typed by staff: the columns go empty
	h.mustUpdate(t, s, restoreAt(t, h, rec))
	if got := h.record(t, s, o.ID()); got.Terms.Shipping != nil {
		t.Errorf("shipping = %+v after its removal, want none", got.Terms.Shipping)
	}
}

// restoreAt restores rec on the suite's workflow.
func restoreAt(t *testing.T, h Harness, rec order.Record) *order.Order {
	t.Helper()
	o, err := order.Restore(rec, h.Workflow)
	if err != nil {
		t.Fatal(err)
	}
	return o
}

func shippingCarrierPostedRoundTrip(t *testing.T, h Harness) {
	s := h.newStore(t)
	o := h.insert(t, s, rich())
	if got := h.record(t, s, o.ID()); !got.CarrierPostedAt.IsZero() {
		t.Fatalf("carrier posted at %v on a new order", got.CarrierPostedAt)
	}
	loaded := h.load(t, s, o.ID())
	ref, err := shipping.NewTrackingRef("correios", "", "AA123456789BR")
	if err != nil {
		t.Fatal(err)
	}
	at := epoch.Add(2 * time.Hour)
	if noted, err := loaded.NoteCarrierPost(ref, at); err != nil || !noted {
		t.Fatalf("NoteCarrierPost = %v, %v", noted, err)
	}
	want := loaded.PendingHistory()
	h.mustUpdate(t, s, loaded)
	got := h.record(t, s, o.ID())
	sameRecord(t, got, versioned(loaded.Record(), 2))
	if !got.CarrierPostedAt.Equal(at) {
		t.Errorf("carrier posted at %v, want %v", got.CarrierPostedAt, at)
	}
	rows := h.history(t, s, o.ID(), 10)
	if len(rows) == 0 || len(want) != 1 {
		t.Fatalf("history has %d rows, the change made %d entries", len(rows), len(want))
	}
	sameRecord(t, rows[0].Entry, want[0])
	if rows[0].Entry.Kind != order.HistoryCarrierPosted || rows[0].Entry.TrackingCode != "AA123456789BR" {
		t.Errorf("newest entry = %+v, want the carrier_posted one with the code", rows[0].Entry)
	}
}

// placeQuoted stores a staff order that took c, with a tracking token, and
// links it to account. A store page order with a quote needs the store's own
// rule or connection behind it (store_shipping_choice_ok), which the RLS tests
// cover; the client views read the same columns whoever made the order.
func (h Harness) placeQuoted(t *testing.T, s store, c shipping.Choice, account shared.ClientAccountID) (*order.Order, shared.Secret) {
	t.Helper()
	tok := h.newToken()
	o := h.insert(t, s, withChoice(c), withToken(tok))
	h.claim(t, s, tok, account)
	return o, tok
}

func shippingClientColumns(t *testing.T, h Harness) {
	s := h.newStore(t)
	ana := h.NewClientAccount(t)
	for name, c := range map[string]shipping.Choice{"Melhor Envio": h.melhorEnvioChoice(t, 3200), "table": h.tableChoice(t)} {
		o, tok := h.placeQuoted(t, s, c, ana)
		want := h.want(t, s, o.ID())
		if want.ShippingDays == nil || *want.ShippingDays != c.Option.Days || want.ShipsByCarrier != (c.Option.Source == shipping.SourceMelhorEnvio) ||
			want.ShippingCarrierName != c.Option.CarrierName || want.ShippingServiceName != c.Option.ServiceName {
			t.Fatalf("%s: the expected read is %q %q %v", name, want.ShippingCarrierName, want.ShippingServiceName, want.ShippingDays)
		}
		mine, err := h.clientOrder(client(ana), o.ID())
		if err != nil {
			t.Fatal(err)
		}
		sameRecord(t, mine, want)
		tracked, err := h.tracked(s.page(), tok)
		if err != nil {
			t.Fatal(err)
		}
		sameRecord(t, tracked, want)
		if mine.Freight != c.Option.Price {
			t.Errorf("%s: client freight %v, want the option's price %v", name, mine.Freight, c.Option.Price)
		}
	}
	if list := h.clientPage(t, ana, "", 10); len(list.Items) != 2 {
		t.Fatalf("Minhas encomendas has %d orders, want 2", len(list.Items))
	} else {
		for _, r := range list.Items {
			sameRecord(t, r, h.want(t, s, r.ID))
		}
	}
}

func shippingClientColumnsNone(t *testing.T, h Harness) {
	s := h.newStore(t)
	o, tok := h.place(t, s)
	got, err := h.tracked(s.page(), tok)
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != o.ID() || got.ShippingDays != nil || got.ShippingCarrierName != "" || got.ShippingServiceName != "" {
		t.Errorf("read = %q %q %v, want no shipping columns", got.ShippingCarrierName, got.ShippingServiceName, got.ShippingDays)
	}
}

// versioned returns rec as it reads back after one update.
func versioned(rec order.Record, v int) order.Record {
	rec.Version = v
	return rec
}

// shippingCarrierDeliveredRoundTrip: a delivery the order could not be
// handed over on (its sinal is unpaid) is noted: carrier_delivered_at and a
// carrier_delivered entry with the carrier and code (0033, ADR 0041).
func shippingCarrierDeliveredRoundTrip(t *testing.T, h Harness) {
	s := h.newStore(t)
	o := h.insert(t, s, rich(), withChoice(h.melhorEnvioChoice(t, 3200)))
	if got := h.record(t, s, o.ID()); !got.CarrierDeliveredAt.IsZero() {
		t.Fatalf("carrier delivered at %v on a new order", got.CarrierDeliveredAt)
	}
	loaded := h.load(t, s, o.ID())
	ref, err := shipping.NewTrackingRef("correios", "", "AA123456789BR")
	if err != nil {
		t.Fatal(err)
	}
	at := epoch.Add(3 * time.Hour)
	res, err := loaded.DeliverByCarrier(ref, today(at), at)
	if err != nil || !res.Noted {
		t.Fatalf("DeliverByCarrier = %+v, %v; want it noted", res, err)
	}
	want := loaded.PendingHistory()
	h.mustUpdate(t, s, loaded)
	got := h.record(t, s, o.ID())
	sameRecord(t, got, versioned(loaded.Record(), 2))
	if !got.CarrierDeliveredAt.Equal(at) {
		t.Errorf("carrier delivered at %v, want %v", got.CarrierDeliveredAt, at)
	}
	rows := h.history(t, s, o.ID(), 10)
	if len(rows) == 0 || len(want) != 1 {
		t.Fatalf("history has %d rows, the change made %d entries", len(rows), len(want))
	}
	sameRecord(t, rows[0].Entry, want[0])
	if e := rows[0].Entry; e.Kind != order.HistoryCarrierDelivered || e.TrackingCode != "AA123456789BR" || e.CarrierEvent != "" {
		t.Errorf("newest entry = %+v, want the carrier_delivered one with the code", e)
	}
}
