package orderports

import (
	"context"
	"errors"
	"testing"
	"time"

	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// MeasureStore is a store of the measurements suite, with a staff user.
type MeasureStore struct {
	Tenant shared.TenantID
	User   shared.UserID
}

func (s MeasureStore) staff() appshared.Scope {
	return appshared.Scope{TenantID: s.Tenant, UserID: s.User}
}

// MeasurementsHarness is a Measurements store with what the suite needs
// around it (ADR 0043, phase 4).
type MeasurementsHarness struct {
	Measurements apporder.Measurements
	Tx           appshared.TxManager
	// NewStore returns a new store with a staff user.
	NewStore func(t *testing.T) MeasureStore
	// NewOrder returns an order of s with no source.
	NewOrder func(t *testing.T, s MeasureStore) shared.OrderID
	// NewAd returns an ad of s named name.
	NewAd func(t *testing.T, s MeasureStore, name string) shared.ID
	NewID func() shared.ID
	// Now is the time as the database keeps it (microseconds).
	Now func() time.Time
}

type measurementsCase struct {
	name string
	run  func(*testing.T, MeasurementsHarness)
}

// MeasurementsCases are the contract of apporder.Measurements in a staff
// scope; the store page's inserts are 0038's and its RLS suite's.
var MeasurementsCases = []measurementsCase{
	{"a source round-trips with its ad's name", measureRoundTrip},
	{"a lead form source keeps the ad only; no source is false", measureLeadForm},
	{"Enqueue keeps one conversion of each kind", measureEnqueue},
	{"Stop forgets the click id, phone and ad, once", measureStop},
	{"a store reads its own sources only, never from the store page", measureScopes},
	{"Drop leaves the source as it is, may repeat, and is never the store page's", measureDrop},
}

// RunMeasurements runs every case; fresh makes a new harness for each.
func RunMeasurements(t *testing.T, fresh func(t *testing.T) MeasurementsHarness) {
	t.Helper()
	for _, c := range MeasurementsCases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			c.run(t, fresh(t))
		})
	}
}

func (h MeasurementsHarness) in(scope appshared.Scope, fn func(ctx context.Context) error) error {
	return h.Tx.WithinTx(appshared.WithScope(context.Background(), scope), fn)
}

func (h MeasurementsHarness) must(t *testing.T, s MeasureStore, fn func(ctx context.Context) error) {
	t.Helper()
	if err := h.in(s.staff(), fn); err != nil {
		t.Fatal(err)
	}
}

func (h MeasurementsHarness) source(t *testing.T, s MeasureStore, id shared.OrderID) (apporder.SourceRecord, bool) {
	t.Helper()
	var (
		rec apporder.SourceRecord
		ok  bool
	)
	h.must(t, s, func(ctx context.Context) error {
		var err error
		rec, ok, err = h.Measurements.Source(ctx, id)
		return err
	})
	return rec, ok
}

// measured adds a store page source of a new order of s naming ad.
func (h MeasurementsHarness) measured(t *testing.T, s MeasureStore, ad shared.ID) order.AdSource {
	t.Helper()
	src, _ := order.NewStorePageSource(h.NewOrder(t, s), order.Arrival{FBClid: "IwAR0AbC"}, "92999990000", h.Now())
	src.Ad = ad
	h.must(t, s, func(ctx context.Context) error { return h.Measurements.AddSource(ctx, src) })
	return src
}

func measureRoundTrip(t *testing.T, h MeasurementsHarness) {
	s := h.NewStore(t)
	ad := h.NewAd(t, s, "Banco — Manaus")
	src := h.measured(t, s, ad)
	got, ok := h.source(t, s, src.Order)
	if !ok || got.AdName != "Banco — Manaus" || got.Ad != ad || got.Via != order.AdViaStorePage || got.FBC != src.FBC ||
		got.Phone != "92999990000" || !got.ConsentAt.Equal(src.ConsentAt) || !got.MatchExpiresAt.Equal(src.MatchExpiresAt) ||
		!got.StoppedAt.IsZero() {
		t.Errorf("source = %+v, %v; want %+v", got, ok, src)
	}
}

func measureLeadForm(t *testing.T, h MeasurementsHarness) {
	s := h.NewStore(t)
	ad := h.NewAd(t, s, "Formulário")
	id := h.NewOrder(t, s)
	h.must(t, s, func(ctx context.Context) error { return h.Measurements.AddSource(ctx, order.NewLeadFormSource(id, ad)) })
	got, ok := h.source(t, s, id)
	if !ok || got.Via != order.AdViaLeadForm || got.Ad != ad || got.AdName != "Formulário" || !got.ConsentAt.IsZero() || got.FBC != "" {
		t.Errorf("lead form source = %+v, %v", got, ok)
	}
	if _, ok := h.source(t, s, h.NewOrder(t, s)); ok {
		t.Error("an order with no source has one")
	}
}

func measureEnqueue(t *testing.T, h MeasurementsHarness) {
	s := h.NewStore(t)
	src := h.measured(t, s, shared.ID{})
	m, err := shared.NewMoney(10_000, "BRL")
	if err != nil {
		t.Fatal(err)
	}
	purchase, _ := order.NewPurchase(order.PurchaseSpec{
		ID: h.NewID(), Source: src, Value: m, SourceURL: "https://loja.encomendo.test/", UserAgent: "Mozilla/5.0", At: h.Now(),
	})
	payment, _ := order.NewPayment(h.NewID(), src, m, h.Now())
	again := purchase
	again.ID = h.NewID()
	for _, c := range []struct {
		c    order.Conversion
		want bool
	}{{purchase, true}, {again, false}, {payment, true}} {
		h.must(t, s, func(ctx context.Context) error {
			added, err := h.Measurements.Enqueue(ctx, c.c)
			if err == nil && added != c.want {
				t.Errorf("%s added = %v, want %v", c.c.Kind, added, c.want)
			}
			return err
		})
	}
	orphan, _ := order.NewStorePageSource(h.NewOrder(t, s), order.Arrival{}, "", h.Now())
	lost, _ := order.NewPayment(h.NewID(), orphan, m, h.Now())
	if err := h.in(s.staff(), func(ctx context.Context) error { _, err := h.Measurements.Enqueue(ctx, lost); return err }); err == nil {
		t.Error("a conversion of an order with no source was queued")
	}
}

func measureStop(t *testing.T, h MeasurementsHarness) {
	s := h.NewStore(t)
	src := h.measured(t, s, h.NewAd(t, s, "Banco"))
	if !src.Stop(s.User, h.Now()) {
		t.Fatal("the source did not stop")
	}
	h.must(t, s, func(ctx context.Context) error { return h.Measurements.Stop(ctx, src) })
	got, _ := h.source(t, s, src.Order)
	if got.StoppedAt.IsZero() || got.StoppedBy != s.User || got.FBC != "" || got.Phone != "" || !got.Ad.IsZero() || got.AdName != "" ||
		got.ConsentAt.IsZero() {
		t.Errorf("stopped = %+v", got)
	}
	err := h.in(s.staff(), func(ctx context.Context) error { return h.Measurements.Stop(ctx, src) })
	if !errors.Is(err, shared.ErrVersionConflict) {
		t.Errorf("a second stop = %v, want ErrVersionConflict", err)
	}
}

func measureScopes(t *testing.T, h MeasurementsHarness) {
	s, other := h.NewStore(t), h.NewStore(t)
	src := h.measured(t, s, shared.ID{})
	if _, ok := h.source(t, other, src.Order); ok {
		t.Error("another store reads the source")
	}
	page := appshared.Scope{TenantID: s.Tenant, Store: true}
	err := h.in(page, func(ctx context.Context) error { _, _, err := h.Measurements.Source(ctx, src.Order); return err })
	if err == nil {
		t.Error("the store page read a source")
	}
}

func measureDrop(t *testing.T, h MeasurementsHarness) {
	s := h.NewStore(t)
	src := h.measured(t, s, shared.ID{})
	for range 2 {
		h.must(t, s, func(ctx context.Context) error { return h.Measurements.Drop(ctx, src.Order, h.Now()) })
	}
	got, ok := h.source(t, s, src.Order)
	if !ok || !got.StoppedAt.IsZero() || got.ConsentAt.IsZero() {
		t.Errorf("source after a drop = %+v %v, want it as it was", got, ok)
	}
	page := appshared.Scope{TenantID: s.Tenant, Store: true}
	if err := h.in(page, func(ctx context.Context) error { return h.Measurements.Drop(ctx, src.Order, h.Now()) }); err == nil {
		t.Error("the store page dropped conversions")
	}
}
