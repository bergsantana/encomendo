package order_test

import (
	"errors"
	"strconv"
	"testing"
	"time"

	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	"github.com/bergsantana/encomendo/backend/internal/app/order/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// withMeasuring rebuilds the harness's service with m as its Meta measuring
// port (META_ENABLED on).
func withMeasuring(t *testing.T, h *harness, m apporder.AdMeasuring) {
	t.Helper()
	d := h.deps
	d.Measuring = m
	svc, err := apporder.NewService(d)
	if err != nil {
		t.Fatal(err)
	}
	h.svc = svc
}

// accepted is "Aceitar" with an arrival from ad, as the HTTP adapter fills
// it.
func accepted(ad shared.ID, landed time.Time) func(*apporder.StorePlaceInput) {
	return func(in *apporder.StorePlaceInput) {
		in.Measurement = &apporder.MeasurementInput{
			Arrival:   order.Arrival{FBClid: "IwAR0AbC", Campaign: ad.String(), LandedAt: landed},
			UserAgent: "Mozilla/5.0", IP: "203.0.113.7",
		}
	}
}

func TestPlace_MeasuredKeepsTheConsentTheAdAndQueuesThePurchase(t *testing.T) {
	t.Parallel()
	h := storeHarness(t)
	ad := h.ids.NewID()
	withMeasuring(t, h, fake.NewMeasuring(true, ad))
	_, id := h.place(h.page(), t, accepted(ad, start.Add(-time.Hour)))

	src, ok := h.measures.SourceOf(h.store, id)
	if !ok || src.Via != order.AdViaStorePage || src.Ad != ad || !src.ConsentAt.Equal(start) || src.Phone != "5592999990000" {
		t.Fatalf("source = %+v, %v", src, ok)
	}
	if want := "fb.1." + strconv.FormatInt(start.Add(-time.Hour).UnixMilli(), 10) + ".IwAR0AbC"; src.FBC != want || !src.MatchExpiresAt.Equal(start.Add(order.MeasurementWindow)) {
		t.Errorf("fbc = %q until %v, want %q", src.FBC, src.MatchExpiresAt, want)
	}
	q := h.measures.Queued(h.store, id)
	if len(q) != 1 || q[0].Kind != order.ConversionPurchase || q[0].UserAgent != "Mozilla/5.0" || q[0].IP != "203.0.113.7" ||
		q[0].SourceURL != "https://altarpm.encomendo.test/" || q[0].Value.Cents() == 0 || q[0].EventID() != id.String()+":purchase" {
		t.Errorf("queued = %+v", q)
	}
}

func TestPlace_MeasuresNothingWithoutConsentOrMeasuring(t *testing.T) {
	t.Parallel()
	ad := shared.ID{0x0a}
	for name, c := range map[string]struct {
		measuring apporder.AdMeasuring
		accept    bool
	}{
		"no consent":              {fake.NewMeasuring(true, ad), false},
		"the store not measuring": {fake.NewMeasuring(false, ad), true},
		"META_ENABLED off":        {nil, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := storeHarness(t)
			withMeasuring(t, h, c.measuring)
			var edit func(*apporder.StorePlaceInput)
			if c.accept {
				edit = accepted(ad, start)
			}
			_, id := h.place(h.page(), t, edit)
			if _, ok := h.measures.SourceOf(h.store, id); ok || len(h.measures.Queued(h.store, id)) != 0 {
				t.Error("an order kept or queued measuring")
			}
		})
	}
}

func TestPlace_AnotherStoresAdOrAnOldArrivalNamesNoAd(t *testing.T) {
	t.Parallel()
	h := storeHarness(t)
	withMeasuring(t, h, fake.NewMeasuring(true)) // knows no ad
	_, id := h.place(h.page(), t, accepted(shared.ID{0x0b}, start))
	if src, _ := h.measures.SourceOf(h.store, id); !src.Ad.IsZero() || src.FBC == "" {
		t.Errorf("another store's ad: %+v", src)
	}
	ad := h.ids.NewID()
	withMeasuring(t, h, fake.NewMeasuring(true, ad))
	_, old := h.place(h.page(), t, accepted(ad, start.Add(-8*24*time.Hour)))
	src, ok := h.measures.SourceOf(h.store, old)
	if !ok || !src.Ad.IsZero() || src.FBC != "" || len(h.measures.Queued(h.store, old)) != 1 {
		t.Errorf("an arrival of 8 days ago: %+v %v (the consent and the Purchase stay)", src, ok)
	}
}

func TestRecordPayment_QueuesPagamentoOnceWithinSevenDays(t *testing.T) {
	t.Parallel()
	h := storeHarness(t)
	ad := h.ids.NewID()
	withMeasuring(t, h, fake.NewMeasuring(true, ad))
	_, id := h.place(h.page(), t, accepted(ad, start))
	pay := func(cents int64) {
		t.Helper()
		v, err := h.svc.Get(h.owner(t), id)
		if err != nil {
			t.Fatal(err)
		}
		_, err = h.svc.RecordPayment(h.owner(t), apporder.PaymentInput{
			Order: id, Kind: order.PaymentDeposit, AmountCents: cents, Method: order.MethodPix, Version: v.Version, Idempotency: h.key(),
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	h.clock.Advance(2 * 24 * time.Hour)
	pay(100)
	pay(100)
	q := h.measures.Queued(h.store, id)
	if len(q) != 2 || q[1].Kind != order.ConversionPayment || q[1].UserAgent != "" || q[1].SourceURL != "" || !q[1].At.Equal(h.clock.Now()) {
		t.Fatalf("queued = %+v, want the Purchase and one Pagamento", q)
	}

	late := storeHarness(t)
	withMeasuring(t, late, fake.NewMeasuring(true, ad))
	_, lateID := late.place(late.page(), t, accepted(ad, start))
	late.clock.Advance(8 * 24 * time.Hour)
	v, _ := late.svc.Get(late.owner(t), lateID)
	if _, err := late.svc.RecordPayment(late.owner(t), apporder.PaymentInput{
		Order: lateID, Kind: order.PaymentDeposit, AmountCents: 100, Method: order.MethodPix, Version: v.Version, Idempotency: late.key(),
	}); err != nil {
		t.Fatal(err)
	}
	if q := late.measures.Queued(late.store, lateID); len(q) != 1 {
		t.Errorf("a payment 8 days after placing queued %+v", q)
	}
}

func TestStopMeasurement(t *testing.T) {
	t.Parallel()
	h := storeHarness(t)
	ad := h.ids.NewID()
	h.measures.NameAd(ad, "Banco de couro — Manaus")
	withMeasuring(t, h, fake.NewMeasuring(true, ad))
	_, id := h.place(h.page(), t, accepted(ad, start))

	before, err := h.svc.Get(h.staff(t), id)
	if err != nil {
		t.Fatal(err)
	}
	if before.FromAd == nil || before.FromAd.Name != "Banco de couro — Manaus" || before.FromAd.Via != order.AdViaStorePage ||
		before.Measurement == nil || !before.Measurement.AcceptedAt.Equal(start) || !before.Measurement.StoppedAt.IsZero() {
		t.Fatalf("view = %+v %+v", before.FromAd, before.Measurement)
	}
	if _, err := h.svc.StopMeasurement(h.viewer(t), id); !errors.Is(err, shared.ErrForbidden) {
		t.Errorf("a viewer stopped it: %v", err)
	}
	h.clock.Advance(time.Hour)
	v, err := h.svc.StopMeasurement(h.staff(t), id)
	if err != nil {
		t.Fatal(err)
	}
	if v.FromAd != nil || v.Measurement == nil || !v.Measurement.StoppedAt.Equal(h.clock.Now()) || v.Version != before.Version+1 {
		t.Errorf("stopped view = %+v %+v version %d", v.FromAd, v.Measurement, v.Version)
	}
	src, _ := h.measures.SourceOf(h.store, id)
	if src.FBC != "" || src.Phone != "" || !src.Ad.IsZero() || src.StoppedBy.IsZero() {
		t.Errorf("stopped source = %+v", src)
	}
	if q := h.measures.Queued(h.store, id); len(q) != 1 || !q[0].Dropped || q[0].UserAgent != "" || q[0].IP != "" {
		t.Errorf("queued = %+v, want the Purchase dropped and erased", q)
	}
	hist, err := h.svc.History(h.staff(t), id, shared.PageRequest{})
	if err != nil || len(hist.Items) == 0 || hist.Items[0].Kind != order.HistoryMeasurementStopped {
		t.Errorf("history = %+v, %v", hist.Items, err)
	}
	again, err := h.svc.StopMeasurement(h.staff(t), id)
	if err != nil || again.Version != v.Version {
		t.Errorf("a second stop = version %d, %v; want the order as it is", again.Version, err)
	}
}

func TestStopMeasurement_AnOrderWithNoneIsAnsweredAsItIs(t *testing.T) {
	t.Parallel()
	h := storeHarness(t)
	_, id := h.place(h.page(), t, nil)
	before, _ := h.svc.Get(h.owner(t), id)
	v, err := h.svc.StopMeasurement(h.owner(t), id)
	if err != nil || v.Version != before.Version || v.Measurement != nil || v.FromAd != nil {
		t.Errorf("stop = %+v, %v", v, err)
	}
}

func TestCreate_FromALeadKeepsTheFormsAd(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	ad := h.ids.NewID()
	h.measures.NameAd(ad, "Formulário Banco")
	leads := &fakeLeads{ad: ad}
	withLeads(t, h, leads)
	in := apporder.CreateInput{Customer: h.joao.ID, Lines: []apporder.LineRequest{h.bancoLine()}, Terms: pickup, Idempotency: h.key(), Lead: h.ids.NewID()}
	out, err := h.svc.Create(h.staff(t), in)
	if err != nil {
		t.Fatal(err)
	}
	if f := out.Order.FromAd; f == nil || f.ID != ad || f.Via != order.AdViaLeadForm || out.Order.Measurement != nil {
		t.Errorf("fromAd = %+v, measurement = %+v", f, out.Order.Measurement)
	}
}

// A sinal paid online (the worker's System) queues "Pagamento" as one
// recorded by hand does: once, within 7 days, and not after a stop.
func TestSystem_RecordOnlinePayment_QueuesPagamento(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		after time.Duration
		stop  bool
		want  int // conversions queued in the end
	}{
		"within 7 days": {2 * 24 * time.Hour, false, 2},
		"after 7 days":  {8 * 24 * time.Hour, false, 1},
		"after a stop":  {time.Hour, true, 1},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := storeHarness(t)
			ad := h.ids.NewID()
			withMeasuring(t, h, fake.NewMeasuring(true, ad))
			_, id := h.place(h.page(), t, accepted(ad, start))
			if c.stop {
				if _, err := h.svc.StopMeasurement(h.staff(t), id); err != nil {
					t.Fatal(err)
				}
			}
			h.clock.Advance(c.after)
			in := h.online(id, order.PaymentDeposit, brl(t, 50_000))
			y, ctx := h.orderSystem(t), asSystem(t, h.store)
			for range 2 { // the second is a redelivery
				if _, err := y.RecordOnlinePayment(ctx, in); err != nil {
					t.Fatal(err)
				}
			}
			if q := h.measures.Queued(h.store, id); len(q) != c.want || (c.want == 2 && q[1].Kind != order.ConversionPayment) {
				t.Errorf("queued = %+v, want %d", q, c.want)
			}
		})
	}
}
