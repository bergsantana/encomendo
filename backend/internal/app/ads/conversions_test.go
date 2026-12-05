package ads_test

import (
	"context"
	"errors"
	"testing"
	"time"

	appads "github.com/bergsantana/encomendo/backend/internal/app/ads"
	"github.com/bergsantana/encomendo/backend/internal/app/ads/fake"
	billingfake "github.com/bergsantana/encomendo/backend/internal/app/billing/fake"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	sharedfake "github.com/bergsantana/encomendo/backend/internal/app/shared/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// sender is an appads.Conversions that records what it was asked to send
// and answers err.
type sender struct {
	dataset string
	code    string
	events  []appads.ConversionEvent
	err     error
}

func (s *sender) SendEvents(_ context.Context, _ appads.Secret, dataset string, events []appads.ConversionEvent, code string) error {
	s.dataset, s.code, s.events = dataset, code, append(s.events, events...)
	return s.err
}

type convWorld struct {
	*world
	queue *fake.ConversionQueue
	send  *sender
}

func newConvWorld(t *testing.T) *convWorld {
	t.Helper()
	q, s := fake.NewConversionQueue(), &sender{}
	w := newWorldWith(t, func(d *appads.Deps) { d.Conversions, d.Queue, d.TestEventCode = s, q, "TEST123" })
	return &convWorld{world: w, queue: q, send: s}
}

// queued adds a Purchase and a Pagamento of one order, placed at at.
func (w *convWorld) queued(at time.Time) {
	w.t.Helper()
	ord := shared.OrderID(w.ids.NewID())
	value := brl(w.t, 34990)
	w.queue.Add(w.tenant, appads.PendingConversion{
		Conversion: order.Conversion{
			ID: w.ids.NewID(), Order: ord, Kind: order.ConversionPurchase, At: at, Value: value,
			SourceURL: "https://moto.encomendo.test/", UserAgent: "Mozilla/5.0", IP: "203.0.113.7",
		},
		Email: "maria@example.com", Phone: "92999990000", FBC: "fb.1.1.x",
	})
	w.queue.Add(w.tenant, appads.PendingConversion{
		Conversion: order.Conversion{ID: w.ids.NewID(), Order: ord, Kind: order.ConversionPayment, At: at.Add(time.Hour), Value: value},
		Phone:      "92999990000",
	})
}

func (w *convWorld) pending() (n int) {
	for _, r := range w.queue.Rows(w.tenant) {
		if r.SentAt.IsZero() && r.DroppedAt.IsZero() {
			n++
		}
	}
	return n
}

func TestSendConversions_ConnectedSendsAndErasesTheBrowser(t *testing.T) {
	t.Parallel()
	w := newConvWorld(t)
	w.ready()
	w.queued(start)
	res, err := w.svc.SendConversions(w.system())
	if err != nil || res.Sent != 2 || w.pending() != 0 {
		t.Fatalf("send = %+v, %v; %d pending", res, err, w.pending())
	}
	if w.send.dataset != goodChoice().DatasetID || w.send.code != "TEST123" || len(w.send.events) != 2 {
		t.Fatalf("sent %q %q %+v", w.send.dataset, w.send.code, w.send.events)
	}
	p, pay := w.send.events[0], w.send.events[1]
	if p.Name != "Purchase" || p.Source != appads.ActionWebsite || p.UserAgent == "" || p.IP == "" || p.SourceURL == "" || p.FBC == "" {
		t.Errorf("purchase = %+v", p)
	}
	if pay.Name != "Pagamento" || pay.Source != appads.ActionSystem || pay.UserAgent != "" || pay.IP != "" || pay.SourceURL != "" {
		t.Errorf("pagamento = %+v", pay)
	}
	for _, r := range w.queue.Rows(w.tenant) {
		if r.UserAgent != "" || r.IP != "" {
			t.Errorf("a sent row kept the browser: %+v", r)
		}
	}
}

func TestSendConversions_FollowsTheConnection(t *testing.T) {
	t.Parallel()
	t.Run("needs a new login: they wait", func(t *testing.T) {
		t.Parallel()
		w := newConvWorld(t)
		w.ready()
		w.queued(start)
		w.send.err = appads.ErrMetaUnauthorized // Meta refuses the token once
		if _, err := w.svc.SendConversions(w.system()); err != nil {
			t.Fatal(err)
		}
		w.send.err, w.send.events = nil, nil
		res, err := w.svc.SendConversions(w.system())
		if err != nil || res.Waiting != 2 || w.pending() != 2 || len(w.send.events) != 0 {
			t.Errorf("send = %+v, %v", res, err)
		}
	})
	t.Run("disconnected: dropped", func(t *testing.T) {
		t.Parallel()
		w := newConvWorld(t)
		w.queued(start)
		res, err := w.svc.SendConversions(w.system())
		if err != nil || res.Dropped != 2 || w.pending() != 0 || len(w.send.events) != 0 {
			t.Errorf("send = %+v, %v", res, err)
		}
	})
	t.Run("older than 7 days: dropped first", func(t *testing.T) {
		t.Parallel()
		w := newConvWorld(t)
		w.ready()
		w.queued(start.Add(-8 * 24 * time.Hour))
		res, err := w.svc.SendConversions(w.system())
		if err != nil || res.Dropped != 2 || len(w.send.events) != 0 {
			t.Errorf("send = %+v, %v", res, err)
		}
	})
}

func TestSendConversions_MetasAnswers(t *testing.T) {
	t.Parallel()
	t.Run("a refused token marks the connection and the batch waits", func(t *testing.T) {
		t.Parallel()
		w := newConvWorld(t)
		w.ready()
		w.queued(start)
		w.send.err = appads.ErrMetaUnauthorized
		res, err := w.svc.SendConversions(w.system())
		if rec, _ := w.conns.Record(w.tenant); err != nil || res.Waiting != 2 || rec.State != ads.ConnectionNeedsReconnect || w.pending() != 2 {
			t.Errorf("send = %+v, %v, state %s", res, err, rec.State)
		}
	})
	t.Run("an invalid batch is dropped", func(t *testing.T) {
		t.Parallel()
		w := newConvWorld(t)
		w.ready()
		w.queued(start)
		w.send.err = &appads.RefusedError{Message: "bad"}
		if res, err := w.svc.SendConversions(w.system()); err != nil || res.Dropped != 2 || w.pending() != 0 {
			t.Errorf("send = %+v, %v", res, err)
		}
	})
	t.Run("Meta down: the error, and they stay", func(t *testing.T) {
		t.Parallel()
		w := newConvWorld(t)
		w.ready()
		w.queued(start)
		w.send.err = appads.ErrMetaUnavailable
		if _, err := w.svc.SendConversions(w.system()); !errors.Is(err, appads.ErrMetaUnavailable) || w.pending() != 2 {
			t.Errorf("err = %v, %d pending", err, w.pending())
		}
	})
}

func TestSendConversions_SystemScopeAndMetaOn(t *testing.T) {
	t.Parallel()
	w := newConvWorld(t)
	w.ready()
	if _, err := w.svc.SendConversions(w.as(w.owner)); err == nil {
		t.Error("a staff scope sent conversions")
	}
	off := newWorld(t)
	if _, err := off.svc.SendConversions(off.system()); !errors.Is(err, appads.ErrMetaOff) {
		t.Errorf("no Conversions port: %v", err)
	}
}

func TestConnectionChanges_DropThePagesCache(t *testing.T) {
	t.Parallel()
	w := readyWorld(t)
	key, err := appshared.TenantKey(w.tenant, "portal", "page", "measures-ads")
	if err != nil {
		t.Fatal(err)
	}
	put := func() {
		t.Helper()
		if err := w.cache.Set(context.Background(), key, true, time.Hour); err != nil {
			t.Fatal(err)
		}
	}
	cached := func() bool {
		var v bool
		hit, _ := w.cache.Get(context.Background(), key, &v)
		return hit
	}
	put()
	if _, err := w.svc.Choose(w.as(w.owner), goodChoice()); err != nil {
		t.Fatal(err)
	}
	if cached() {
		t.Error("Choose kept the cached answer")
	}
	put()
	if err := w.svc.Disconnect(w.as(w.owner)); err != nil {
		t.Fatal(err)
	}
	if cached() {
		t.Error("Disconnect kept the cached answer")
	}
}

func TestMeasuring_MeasuresIsCachedAndStoreOnly(t *testing.T) {
	t.Parallel()
	clock := sharedfake.NewClock(start)
	reads, queue := fake.NewMeasuringReads(), fake.NewConversionQueue()
	m, err := appads.NewMeasuring(appads.MeasuringDeps{
		Reads: reads, Queue: queue, Plan: billingfake.NewPlan(), Cache: sharedfake.NewCache(clock), Tx: sharedfake.NewTxManager(), Clock: clock,
	})
	if err != nil {
		t.Fatal(err)
	}
	tenant, ad := shared.TenantID{0x01}, shared.ID{0x0a}
	reads.SetMeasures(tenant, true)
	reads.AddAd(tenant, ad)
	page := appshared.WithScope(context.Background(), appshared.Scope{TenantID: tenant, Store: true})
	for range 2 {
		if on, err := m.Measures(page); !on || err != nil {
			t.Fatalf("Measures = %v, %v", on, err)
		}
	}
	if reads.Reads != 1 {
		t.Errorf("read %d times, want once and then the cache", reads.Reads)
	}
	reads.SetMeasures(tenant, false)
	if on, _ := m.MeasuresNow(page); on {
		t.Error("MeasuresNow read the cache")
	}
	var known bool
	err = sharedfake.NewTxManager().WithinTx(page, func(ctx context.Context) error {
		known, err = m.StoreAd(ctx, ad)
		return err
	})
	if err != nil || !known {
		t.Errorf("StoreAd = %v, %v", known, err)
	}
	if _, err := m.Measures(context.Background()); err == nil {
		t.Error("no store page scope answered")
	}
}

func TestMeasuring_SweepDropsStaleAndClearsClickIDs(t *testing.T) {
	t.Parallel()
	clock := sharedfake.NewClock(start)
	queue := fake.NewConversionQueue()
	m, err := appads.NewMeasuring(appads.MeasuringDeps{
		Reads: fake.NewMeasuringReads(), Queue: queue, Plan: billingfake.NewPlan(), Cache: sharedfake.NewCache(clock),
		Tx: sharedfake.NewTxManager(), Clock: clock,
	})
	if err != nil {
		t.Fatal(err)
	}
	tenant := shared.TenantID{0x01}
	queue.Add(tenant, appads.PendingConversion{Conversion: order.Conversion{ID: shared.ID{1}, Order: shared.OrderID{1}, At: start.Add(-8 * 24 * time.Hour), UserAgent: "UA"}})
	live := queue.Add(tenant, appads.PendingConversion{Conversion: order.Conversion{ID: shared.ID{2}, Order: shared.OrderID{2}, At: start}, FBC: "fb.1.1.x"})
	live.ClickExpires = start.Add(time.Hour)
	expired := queue.Add(tenant, appads.PendingConversion{Conversion: order.Conversion{ID: shared.ID{3}, Order: shared.OrderID{3}, At: start}, FBC: "fb", Phone: "9299"})
	expired.ClickExpires = start
	p, _ := shared.NewSystemPrincipal(tenant)
	res, err := m.Sweep(authz.WithPrincipal(context.Background(), p))
	if err != nil || res.Dropped != 1 || res.Cleared != 1 {
		t.Fatalf("sweep = %+v, %v", res, err)
	}
	rows := queue.Rows(tenant)
	if rows[0].DroppedAt.IsZero() || rows[0].UserAgent != "" || rows[1].FBC == "" || rows[2].FBC != "" || rows[2].Phone != "" {
		t.Errorf("rows = %+v", rows)
	}
}

func TestListAndGet_CountOurOrders(t *testing.T) {
	t.Parallel()
	w := readyWorld(t)
	ad := w.created()
	w.ads.AddOrder(w.tenant, ad.ID, fake.OrderOfAd{PlacedAt: start, Total: brl(t, 10000)})
	w.ads.AddOrder(w.tenant, ad.ID, fake.OrderOfAd{PlacedAt: start.Add(-60 * 24 * time.Hour), Total: brl(t, 5000)})
	w.ads.AddOrder(w.tenant, ad.ID, fake.OrderOfAd{PlacedAt: start, Total: brl(t, 7000), Cancelled: true})
	page, err := w.svc.List(w.as(w.viewer), appads.ListFilter{}, mustPage(t, 5))
	if err != nil || len(page.Items) != 1 || page.Items[0].Orders.Count != 2 || page.Items[0].Orders.Value != brl(t, 15000) {
		t.Fatalf("list = %+v, %v", page.Items, err)
	}
	v, err := w.svc.Get(w.as(w.viewer), ad.ID, appads.Period{})
	if err != nil || v.Orders.Count != 2 || v.Results.Orders.Count != 1 || v.Results.Orders.Value != brl(t, 10000) {
		t.Errorf("get = whole life %+v, period %+v, %v", v.Orders, v.Results.Orders, err)
	}
	empty := w.created()
	got, _ := w.svc.Get(w.as(w.viewer), empty.ID, appads.Period{})
	if got.Orders.Count != 0 || got.Orders.Value != brl(t, 0) || got.Results.Orders.Value != brl(t, 0) {
		t.Errorf("no orders = %+v %+v", got.Orders, got.Results.Orders)
	}
}
