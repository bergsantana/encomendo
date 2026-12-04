package order_test

import (
	"strings"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

var (
	measuredAt = time.Date(2026, 12, 4, 15, 0, 0, 0, time.UTC)
	measuredID = shared.OrderID{0x01}
)

func brlCents(t *testing.T, cents int64, currency string) shared.Money {
	t.Helper()
	m, err := shared.NewMoney(cents, currency)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestNewStorePageSource(t *testing.T) {
	t.Parallel()
	ad := shared.ID{0x0a}
	tests := map[string]struct {
		arrival       order.Arrival
		phone         string
		fbc, campaign string
		phoneKept     string
		expires       bool
	}{
		"a click an hour ago": {
			order.Arrival{FBClid: "IwAR0AbC", Campaign: ad.String(), LandedAt: measuredAt.Add(-time.Hour)}, "(92) 99999-0000",
			"fb.1.1796392800000.IwAR0AbC", ad.String(), "92999990000", true,
		},
		"a landing in the future is now": {
			order.Arrival{FBClid: "x", LandedAt: measuredAt.Add(time.Hour)}, "", "fb.1.1796396400000.x", "", "", true,
		},
		"no landing time is the order's": {order.Arrival{FBClid: "x"}, "", "fb.1.1796396400000.x", "", "", true},
		"older than 7 days drops the click and the ad": {
			order.Arrival{FBClid: "x", Campaign: ad.String(), LandedAt: measuredAt.Add(-8 * 24 * time.Hour)}, "5592999990000",
			"", "", "5592999990000", true,
		},
		"an fbclid out of shape is dropped": {order.Arrival{FBClid: "a b"}, "", "", "", "", false},
		"a phone too short is dropped":      {order.Arrival{}, "123", "", "", "", false},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			src, campaign := order.NewStorePageSource(measuredID, tt.arrival, tt.phone, measuredAt)
			if src.FBC != tt.fbc || campaign != tt.campaign || src.Phone != tt.phoneKept || !src.ConsentAt.Equal(measuredAt) || src.Via != order.AdViaStorePage {
				t.Errorf("source = %+v, campaign %q", src, campaign)
			}
			if got := !src.MatchExpiresAt.IsZero(); got != tt.expires || (got && !src.MatchExpiresAt.Equal(measuredAt.Add(order.MeasurementWindow))) {
				t.Errorf("expires at %v", src.MatchExpiresAt)
			}
		})
	}
}

func TestAdOfCampaign(t *testing.T) {
	t.Parallel()
	ad := shared.ID{0x0a}
	if got, ok := order.AdOfCampaign(ad.String()); !ok || got != ad {
		t.Errorf("an ad id: %v %v", got, ok)
	}
	for _, c := range []string{"", "verao", "00000000-0000-0000-0000-000000000000"} {
		if _, ok := order.AdOfCampaign(c); ok {
			t.Errorf("%q names an ad", c)
		}
	}
}

func TestAdSource_Stop(t *testing.T) {
	t.Parallel()
	src, _ := order.NewStorePageSource(measuredID, order.Arrival{FBClid: "x"}, "92999990000", measuredAt)
	src.Ad = shared.ID{0x0a}
	if src.Stop(shared.UserID{}, measuredAt) {
		t.Error("stopped by no one")
	}
	by := shared.UserID{0x02}
	if !src.Stop(by, measuredAt) || src.Measured() || src.FBC != "" || src.Phone != "" || !src.Ad.IsZero() || src.StoppedBy != by {
		t.Fatalf("stopped = %+v", src)
	}
	if src.Stop(by, measuredAt) {
		t.Error("stopped twice")
	}
	lead := order.NewLeadFormSource(measuredID, shared.ID{0x0a})
	if lead.Measured() || lead.Stop(by, measuredAt) {
		t.Error("a lead form source is measured")
	}
}

func TestNewPurchaseAndPayment(t *testing.T) {
	t.Parallel()
	src, _ := order.NewStorePageSource(measuredID, order.Arrival{}, "", measuredAt)
	spec := order.PurchaseSpec{
		ID: shared.ID{0x03}, Source: src, Value: brlCents(t, 34990, "BRL"), SourceURL: "https://moto.encomendo.com.br/",
		UserAgent: " Mozilla/5.0 ", IP: "::ffff:203.0.113.7", At: measuredAt,
	}
	c, ok := order.NewPurchase(spec)
	if !ok || c.UserAgent != "Mozilla/5.0" || c.IP != "203.0.113.7" || c.EventID() != measuredID.String()+":purchase" || c.Kind.MetaName() != "Purchase" {
		t.Fatalf("purchase = %+v, %v", c, ok)
	}
	long := spec
	long.UserAgent, long.IP = strings.Repeat("a", 600), "not an ip"
	if c, _ := order.NewPurchase(long); len(c.UserAgent) != order.MaxUserAgent || c.IP != "" {
		t.Errorf("long user agent kept %d, ip %q", len(c.UserAgent), c.IP)
	}
	for name, bad := range map[string]func(*order.PurchaseSpec){
		"no user agent": func(s *order.PurchaseSpec) { s.UserAgent = " " },
		"not reais":     func(s *order.PurchaseSpec) { s.Value = brlCents(t, 100, "USD") },
		"no consent":    func(s *order.PurchaseSpec) { s.Source = order.NewLeadFormSource(measuredID, shared.ID{1}) },
	} {
		s := spec
		bad(&s)
		if _, ok := order.NewPurchase(s); ok {
			t.Errorf("%s: a Purchase", name)
		}
	}
	p, ok := order.NewPayment(shared.ID{0x04}, src, brlCents(t, 100, "BRL"), measuredAt.Add(6*24*time.Hour))
	if !ok || p.Kind.MetaName() != "Pagamento" || p.EventID() != measuredID.String()+":payment" || p.UserAgent != "" {
		t.Errorf("payment = %+v, %v", p, ok)
	}
	if _, ok := order.NewPayment(shared.ID{0x04}, src, brlCents(t, 100, "BRL"), measuredAt.Add(8*24*time.Hour)); ok {
		t.Error("a Pagamento 8 days after the placing")
	}
}
