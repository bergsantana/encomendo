package adsports

import (
	"context"
	"testing"
	"time"

	appads "github.com/bergsantana/encomendo/backend/internal/app/ads"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// SeedSpec is one measured store page order the queue suite seeds: a
// consenting order with its click id ("fb.1.…"), the WhatsApp
// "92999990000" and a pending Purchase at At (user agent "Mozilla/5.0", IP
// "203.0.113.7"), changed as the flags say.
type SeedSpec struct {
	At time.Time
	// MatchExpires is when the click id and the phone go; zero is At plus
	// 7 days.
	MatchExpires time.Time
	// Stopped is "Parar a medição" made (the click id, phone and ad gone).
	Stopped bool
	// Cancelled is the order cancelled.
	Cancelled bool
	// PaymentSent adds the order's Pagamento, already sent.
	PaymentSent bool
}

// QueueHarness is a ConversionQueue with what the suite needs around it.
type QueueHarness struct {
	Queue appads.ConversionQueue
	Tx    appshared.TxManager
	// NewStore returns a new store with a staff user.
	NewStore func(t *testing.T) Store
	// Seed stores a measured order of s as spec says and returns it with
	// its Purchase's id.
	Seed func(t *testing.T, s Store, spec SeedSpec) (shared.OrderID, shared.ID)
	// Email is what every seeded order's client typed.
	Email string
	// Now is the time as the store sees it.
	Now func() time.Time
}

type queueCase struct {
	name string
	run  func(*testing.T, QueueHarness)
}

// QueueCases are the contract of appads.ConversionQueue (0038).
var QueueCases = []queueCase{
	{"Pending is oldest first, limited, with the contact", queuePending},
	{"a stopped order's conversions are not pending", queueStopped},
	{"marked sent or dropped, a conversion is pending no more", queueMarks},
	{"DropBefore drops only what is older", queueDropBefore},
	{"ClearClickIDs: expired, cancelled and Pagamento sent", queueClear},
	{"only the store's own system scope reaches the queue", queueScopes},
}

// RunConversionQueue runs every case; fresh makes a new harness for each.
func RunConversionQueue(t *testing.T, fresh func(t *testing.T) QueueHarness) {
	t.Helper()
	for _, c := range QueueCases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			c.run(t, fresh(t))
		})
	}
}

func (h QueueHarness) pending(t *testing.T, s Store, limit int) []appads.PendingConversion {
	t.Helper()
	var out []appads.PendingConversion
	err := h.Tx.WithinTx(appshared.WithScope(context.Background(), s.System()), func(ctx context.Context) error {
		var err error
		out, err = h.Queue.Pending(ctx, limit)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func (h QueueHarness) system(t *testing.T, s Store, fn func(ctx context.Context) error) {
	t.Helper()
	if err := h.Tx.WithinTx(appshared.WithScope(context.Background(), s.System()), fn); err != nil {
		t.Fatal(err)
	}
}

func queuePending(t *testing.T, h QueueHarness) {
	s, now := h.NewStore(t), h.Now()
	first, _ := h.Seed(t, s, SeedSpec{At: now.Add(-3 * time.Hour)})
	h.Seed(t, s, SeedSpec{At: now.Add(-time.Hour)})
	second, _ := h.Seed(t, s, SeedSpec{At: now.Add(-2 * time.Hour)})
	got := h.pending(t, s, 2)
	if len(got) != 2 || got[0].Order != first || got[1].Order != second {
		t.Fatalf("pending = %+v, want the two oldest, oldest first", got)
	}
	p := got[0]
	if p.Kind != order.ConversionPurchase || p.Email != h.Email || p.Phone != "92999990000" || p.FBC == "" ||
		p.UserAgent != "Mozilla/5.0" || p.IP != "203.0.113.7" || p.SourceURL == "" || p.Value.Currency() != "BRL" {
		t.Errorf("pending[0] = %+v", p)
	}
}

func queueStopped(t *testing.T, h QueueHarness) {
	s := h.NewStore(t)
	h.Seed(t, s, SeedSpec{At: h.Now(), Stopped: true})
	if got := h.pending(t, s, 10); len(got) != 0 {
		t.Errorf("pending = %+v, want none", got)
	}
}

func queueMarks(t *testing.T, h QueueHarness) {
	s := h.NewStore(t)
	_, sent := h.Seed(t, s, SeedSpec{At: h.Now()})
	_, dropped := h.Seed(t, s, SeedSpec{At: h.Now()})
	_, kept := h.Seed(t, s, SeedSpec{At: h.Now()})
	h.system(t, s, func(ctx context.Context) error {
		if err := h.Queue.MarkSent(ctx, []shared.ID{sent}, h.Now()); err != nil {
			return err
		}
		return h.Queue.Drop(ctx, []shared.ID{dropped}, h.Now())
	})
	if got := h.pending(t, s, 10); len(got) != 1 || got[0].ID != kept {
		t.Errorf("pending = %+v, want only the unmarked one", got)
	}
}

func queueDropBefore(t *testing.T, h QueueHarness) {
	s, now := h.NewStore(t), h.Now()
	h.Seed(t, s, SeedSpec{At: now.Add(-8 * 24 * time.Hour), MatchExpires: now.Add(time.Hour)})
	_, fresh := h.Seed(t, s, SeedSpec{At: now})
	var n int64
	h.system(t, s, func(ctx context.Context) error {
		var err error
		n, err = h.Queue.DropBefore(ctx, now.Add(-order.MeasurementWindow), now)
		return err
	})
	if got := h.pending(t, s, 10); n != 1 || len(got) != 1 || got[0].ID != fresh {
		t.Errorf("dropped %d, pending %+v; want the old one dropped", n, got)
	}
}

func queueClear(t *testing.T, h QueueHarness) {
	s, now := h.NewStore(t), h.Now()
	expired, _ := h.Seed(t, s, SeedSpec{At: now, MatchExpires: now.Add(-time.Minute)})
	cancelled, _ := h.Seed(t, s, SeedSpec{At: now, Cancelled: true})
	paid, _ := h.Seed(t, s, SeedSpec{At: now, PaymentSent: true})
	live, _ := h.Seed(t, s, SeedSpec{At: now})
	var n int64
	h.system(t, s, func(ctx context.Context) error {
		var err error
		n, err = h.Queue.ClearClickIDs(ctx, now)
		return err
	})
	if n != 3 {
		t.Errorf("cleared %d orders, want 3", n)
	}
	for _, p := range h.pending(t, s, 10) {
		keeps := p.Order == live
		if (p.FBC != "") != keeps || (p.Phone != "") != keeps {
			t.Errorf("order %s: fbc %q, phone %q; want them kept only for the live one", p.Order, p.FBC, p.Phone)
		}
		if p.Order != expired && p.Order != cancelled && p.Order != paid && !keeps {
			t.Errorf("an unknown order %s is pending", p.Order)
		}
	}
}

func queueScopes(t *testing.T, h QueueHarness) {
	s, other := h.NewStore(t), h.NewStore(t)
	h.Seed(t, s, SeedSpec{At: h.Now()})
	if got := h.pending(t, other, 10); len(got) != 0 {
		t.Errorf("another store's system scope reads %+v", got)
	}
	for name, scope := range map[string]appshared.Scope{"staff": s.Staff(), "store page": s.Page(), "no user": {TenantID: s.Tenant}} {
		err := h.Tx.WithinTx(appshared.WithScope(context.Background(), scope), func(ctx context.Context) error {
			_, err := h.Queue.Pending(ctx, 1)
			return err
		})
		if err == nil {
			t.Errorf("a %s scope read the queue", name)
		}
	}
}
