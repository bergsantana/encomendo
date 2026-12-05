package adsports

import (
	"context"
	"encoding/binary"
	"errors"
	"strconv"
	"testing"
	"time"

	appads "github.com/bergsantana/encomendo/backend/internal/app/ads"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// AdsHarness is an Ads repository with what the suite needs around it.
type AdsHarness struct {
	Ads appads.Ads
	Tx  appshared.TxManager
	// NewStore returns a new store with a staff user.
	NewStore func(t *testing.T) Store
	// Item returns an item of the store, for an item ad.
	Item func(t *testing.T, s Store) shared.ID
	// NewID returns a fresh id.
	NewID func() shared.ID
	// Now is the time the suite stamps ads with, as the database sees it.
	Now func() time.Time
	// Order stores an order of s that came from ad (order_ad_sources), as
	// o says, for Orders.
	Order func(t *testing.T, s Store, ad shared.ID, o OrderOfAd)
}

// OrderOfAd is an order the Orders case counts: its total now (the frete
// included), when it was placed and whether it is cancelled.
type OrderOfAd struct {
	TotalCents int64
	PlacedAt   time.Time
	Cancelled  bool
}

type adsCase struct {
	name string
	run  func(*testing.T, AdsHarness)
}

// AdsCases are the contract of appads.Ads.
var AdsCases = []adsCase{
	{"an ad round-trips with everything the store wrote", adsRoundTrip},
	{"the cause the system paused an ad for round-trips, and Resume clears it", adsPausedFor},
	{"Update raises the version and refuses a stale one", adsVersion},
	{"only a draft is deleted, at its version", adsDelete},
	{"List is newest first, by status, in pages", adsList},
	{"an item of another store is refused", adsForeignTarget},
	{"ToPoll picks what the worker reads", adsToPoll},
	{"days are upserted and read by period and by day", adsDays},
	{"a store sees its own ads only", adsIsolation},
	{"Orders counts the ad's orders, cancelled left out, by window", adsOrders},
	{"the store page, no user and no transaction are refused", adsScopes},
}

// RunAds runs every case; fresh makes a new harness for each.
func RunAds(t *testing.T, fresh func(t *testing.T) AdsHarness) {
	t.Helper()
	for _, c := range AdsCases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			c.run(t, fresh(t))
		})
	}
}

func (h AdsHarness) in(scope appshared.Scope, fn func(ctx context.Context) error) error {
	return h.Tx.WithinTx(appshared.WithScope(context.Background(), scope), fn)
}

func (h AdsHarness) must(t *testing.T, scope appshared.Scope, fn func(ctx context.Context) error) {
	t.Helper()
	if err := h.in(scope, fn); err != nil {
		t.Fatal(err)
	}
}

func brl(t *testing.T, cents int64) shared.Money {
	t.Helper()
	m, err := shared.NewMoney(cents, ads.Currency)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// draft is a page ad of s made now, of kind k; mod changes its spec.
func (h AdsHarness) draft(t *testing.T, s Store, k ads.Kind, mod ...func(*ads.Spec)) *ads.Ad {
	t.Helper()
	return h.draftAt(t, s, h.Now(), k, mod...)
}

// draftAt is draft made at.
func (h AdsHarness) draftAt(t *testing.T, s Store, at time.Time, k ads.Kind, mod ...func(*ads.Spec)) *ads.Ad {
	t.Helper()
	area, err := ads.NewArea("2673660", "Campinas", 12, nil)
	if err != nil {
		t.Fatal(err)
	}
	if area, err = area.WithRegion("São Paulo"); err != nil {
		t.Fatal(err)
	}
	start := shared.DateOf(h.Now(), time.UTC)
	sched, err := ads.NewSchedule(start, start.AddDays(9))
	if err != nil {
		t.Fatal(err)
	}
	budget, err := ads.NewBudget(brl(t, 2000), brl(t, 600))
	if err != nil {
		t.Fatal(err)
	}
	spec := ads.Spec{
		TenantID: s.Tenant, ID: h.NewID(), Kind: k, Name: "Anúncio", Text: "Texto\ncom linhas", Target: ads.Target{Kind: ads.TargetPage},
		Photo: ads.Photo{Source: ads.PhotoStoreCover}, Budget: budget, Area: area, Schedule: sched, CreatedBy: s.User,
	}
	switch k {
	case ads.KindWhatsApp:
		spec.Creative.WelcomeMessage = "Olá!"
	case ads.KindLeadForm:
		spec.Creative.LeadForm = &ads.LeadForm{AsksOptIn: true}
	}
	for _, m := range mod {
		m(&spec)
	}
	a, err := ads.New(spec, at)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

// stored inserts a and reads it back.
func (h AdsHarness) stored(t *testing.T, s Store, a *ads.Ad) *ads.Ad {
	t.Helper()
	var out *ads.Ad
	h.must(t, s.Staff(), func(ctx context.Context) error {
		if err := h.Ads.Insert(ctx, a); err != nil {
			return err
		}
		var err error
		out, err = h.Ads.ByID(ctx, a.ID())
		return err
	})
	return out
}

// moved applies change to the stored ad and saves it, and reads it back.
func (h AdsHarness) moved(t *testing.T, s Store, id shared.ID, change func(*ads.Ad) error) *ads.Ad {
	t.Helper()
	var out *ads.Ad
	h.must(t, s.Staff(), func(ctx context.Context) error {
		a, err := h.Ads.ByID(ctx, id)
		if err != nil {
			return err
		}
		if err := change(a); err != nil {
			return err
		}
		if err := h.Ads.Update(ctx, a); err != nil {
			return err
		}
		out, err = h.Ads.ByID(ctx, id)
		return err
	})
	return out
}

// sent is what a whole send made at Meta, with ids no other ad of any store
// has (Meta's ad id is unique across stores).
func (h AdsHarness) sent() ads.Progress {
	raw := h.NewID()
	n := binary.BigEndian.Uint64(raw[8:]) % 1_000_000_000_000
	id := func(step uint64) string { return strconv.FormatUint(n*10+step, 10) }
	return ads.Progress{ImageHash: "abc123", LeadFormID: id(5), Refs: ads.MetaRefs{
		CampaignID: id(1), AdSetID: id(2), CreativeID: id(3), AdID: id(4),
	}}
}

func adsRoundTrip(t *testing.T, h AdsHarness) {
	s := h.NewStore(t)
	item := h.Item(t, s)
	a := h.draft(t, s, ads.KindLeadForm, func(sp *ads.Spec) {
		sp.Target, sp.Photo = ads.Target{Kind: ads.TargetItem, ID: item}, ads.Photo{Source: ads.PhotoCatalog, ID: shared.PhotoID(h.NewID())}
	})
	got := h.stored(t, s, a)
	if got.Version() != 1 || got.Kind() != ads.KindLeadForm || got.Target() != a.Target() || got.Photo() != a.Photo() ||
		got.Text() != a.Text() || got.Area() != a.Area() || got.Schedule() != a.Schedule() || got.Budget() != a.Budget() ||
		*got.Creative().LeadForm != *a.Creative().LeadForm || got.CreatedBy() != s.User || !got.CreatedAt().Equal(a.CreatedAt()) {
		t.Fatalf("stored %+v, want %+v", got.Record(), a.Record())
	}
	now, refs := h.Now(), h.sent()
	done := h.moved(t, s, a.ID(), func(a *ads.Ad) error {
		if err := a.Submit(refs, now); err != nil {
			return err
		}
		if err := a.ChangeBudget(mustBudget(t, 3000), now); err != nil {
			return err
		}
		if _, err := a.SetIssue(ads.IssueBilling, now); err != nil {
			return err
		}
		return a.RecordResults(ads.Totals{Spend: brl(t, 900), Reach: 40, HasReach: true, Clicks: 5, Leads: 2}, now)
	})
	if done.Status() != ads.StatusInReview || done.Progress() != refs || done.Version() != 2 || done.Issue() != ads.IssueBilling ||
		done.BudgetChangesLeft(now) != 3 || done.Totals().Reach != 40 || !done.Totals().HasReach || done.Totals().Leads != 2 ||
		!done.ResultsFetchedAt().Equal(now) {
		t.Errorf("after Submit = %+v", done.Record())
	}
	whatsapp := h.stored(t, s, h.draft(t, s, ads.KindWhatsApp))
	if whatsapp.Creative().WelcomeMessage != "Olá!" || whatsapp.Creative().LeadForm != nil || whatsapp.Totals().HasReach {
		t.Errorf("whatsapp ad = %+v", whatsapp.Record())
	}
}

// adsPausedFor: the system's pause for the plan or a suspension (ADR 0049
// section 9, 0047's paused_for) is stored with its cause, on an active ad
// (now paused) and on one in review (still in review); resuming it clears
// the cause.
func adsPausedFor(t *testing.T, h AdsHarness) {
	s := h.NewStore(t)
	now := h.Now()
	active := h.moved(t, s, h.stored(t, s, h.draft(t, s, ads.KindTraffic)).ID(), func(a *ads.Ad) error {
		if err := a.Submit(h.sent(), now); err != nil {
			return err
		}
		return a.Approve(now)
	})
	review := h.moved(t, s, h.stored(t, s, h.draft(t, s, ads.KindTraffic)).ID(), func(a *ads.Ad) error {
		return a.Submit(h.sent(), now)
	})
	for _, c := range []struct {
		ad     *ads.Ad
		cause  ads.PauseCause
		status ads.Status
	}{{active, ads.PausePlan, ads.StatusPaused}, {review, ads.PauseStoreSuspended, ads.StatusInReview}} {
		var got *ads.Ad
		h.must(t, s.System(), func(ctx context.Context) error {
			a, err := h.Ads.ByID(ctx, c.ad.ID())
			if err != nil {
				return err
			}
			if changed, err := a.PauseFor(c.cause, now); err != nil || !changed {
				return errors.Join(err, errors.New("PauseFor changed nothing"))
			}
			if err := h.Ads.Update(ctx, a); err != nil {
				return err
			}
			got, err = h.Ads.ByID(ctx, a.ID())
			return err
		})
		if got.PausedFor() != c.cause || got.Status() != c.status {
			t.Errorf("paused for %s: stored %s, %s", c.cause, got.PausedFor(), got.Status())
		}
	}
	resumed := h.moved(t, s, active.ID(), func(a *ads.Ad) error { return a.Resume(shared.DateOf(now, time.UTC), now) })
	if resumed.PausedFor() != ads.PauseNone || resumed.Status() != ads.StatusActive {
		t.Errorf("resumed: %s, %s; want active with no cause", resumed.PausedFor(), resumed.Status())
	}
}

func mustBudget(t *testing.T, cents int64) ads.Budget {
	t.Helper()
	b, err := ads.NewBudget(brl(t, cents), brl(t, 600))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func adsVersion(t *testing.T, h AdsHarness) {
	s := h.NewStore(t)
	a := h.stored(t, s, h.draft(t, s, ads.KindTraffic))
	h.moved(t, s, a.ID(), func(a *ads.Ad) error { return a.BeginSubmit(h.Now()) })
	err := h.in(s.Staff(), func(ctx context.Context) error { return h.Ads.Update(ctx, a) })
	if !errors.Is(err, shared.ErrVersionConflict) {
		t.Errorf("a stale update: %v", err)
	}
	err = h.in(s.Staff(), func(ctx context.Context) error { _, err := h.Ads.ByID(ctx, h.NewID()); return err })
	if !errors.Is(err, appads.ErrAdNotFound) {
		t.Errorf("an unknown ad: %v", err)
	}
}

func adsDelete(t *testing.T, h AdsHarness) {
	s := h.NewStore(t)
	draft := h.stored(t, s, h.draft(t, s, ads.KindTraffic))
	sent := h.moved(t, s, h.stored(t, s, h.draft(t, s, ads.KindTraffic)).ID(), func(a *ads.Ad) error {
		return a.Submit(h.sent(), h.Now())
	})
	err := h.in(s.Staff(), func(ctx context.Context) error { return h.Ads.Delete(ctx, sent) })
	if !errors.Is(err, shared.ErrVersionConflict) {
		t.Errorf("deleting a sent ad: %v", err)
	}
	h.must(t, s.Staff(), func(ctx context.Context) error { return h.Ads.Delete(ctx, draft) })
	err = h.in(s.Staff(), func(ctx context.Context) error { _, err := h.Ads.ByID(ctx, draft.ID()); return err })
	if !errors.Is(err, appads.ErrAdNotFound) {
		t.Errorf("after Delete: %v", err)
	}
}

func adsList(t *testing.T, h AdsHarness) {
	s := h.NewStore(t)
	var made []shared.ID
	for i := range 3 {
		made = append(made, h.stored(t, s, h.draftAt(t, s, h.Now().Add(time.Duration(i)*time.Minute), ads.KindTraffic)).ID())
	}
	h.moved(t, s, made[0], func(a *ads.Ad) error { return a.Submit(h.sent(), h.Now()) })
	page := h.list(t, s, appads.ListFilter{}, "", 2)
	if len(page.Items) != 2 || page.Items[0].ID() != made[2] || page.Items[1].ID() != made[1] || page.NextCursor == "" {
		t.Fatalf("first page = %v", idsOf(page.Items))
	}
	rest := h.list(t, s, appads.ListFilter{}, page.NextCursor, 2)
	if len(rest.Items) != 1 || rest.Items[0].ID() != made[0] || rest.NextCursor != "" {
		t.Errorf("second page = %v", idsOf(rest.Items))
	}
	review := h.list(t, s, appads.ListFilter{Status: ads.StatusInReview}, "", 10)
	if len(review.Items) != 1 || review.Items[0].ID() != made[0] {
		t.Errorf("in review = %v", idsOf(review.Items))
	}
}

func (h AdsHarness) list(t *testing.T, s Store, f appads.ListFilter, cursor string, limit int) shared.Page[*ads.Ad] {
	t.Helper()
	req, err := shared.NewPageRequest(cursor, limit)
	if err != nil {
		t.Fatal(err)
	}
	var out shared.Page[*ads.Ad]
	h.must(t, s.Staff(), func(ctx context.Context) error {
		out, err = h.Ads.List(ctx, f, req)
		return err
	})
	return out
}

func idsOf(list []*ads.Ad) []shared.ID {
	out := make([]shared.ID, 0, len(list))
	for _, a := range list {
		out = append(out, a.ID())
	}
	return out
}

func adsForeignTarget(t *testing.T, h AdsHarness) {
	s, other := h.NewStore(t), h.NewStore(t)
	foreign := h.Item(t, other)
	a := h.draft(t, s, ads.KindTraffic, func(sp *ads.Spec) { sp.Target = ads.Target{Kind: ads.TargetItem, ID: foreign} })
	err := h.in(s.Staff(), func(ctx context.Context) error { return h.Ads.Insert(ctx, a) })
	if !errors.Is(err, appads.ErrTargetGone) {
		t.Errorf("another store's item: %v", err)
	}
}

func adsToPoll(t *testing.T, h AdsHarness) {
	s := h.NewStore(t)
	now := h.Now()
	draft := h.stored(t, s, h.draft(t, s, ads.KindTraffic)).ID()
	review := h.moved(t, s, h.stored(t, s, h.draft(t, s, ads.KindTraffic)).ID(), func(a *ads.Ad) error {
		return a.Submit(h.sent(), now)
	}).ID()
	endedFresh := h.moved(t, s, h.stored(t, s, h.draft(t, s, ads.KindTraffic)).ID(), func(a *ads.Ad) error {
		if err := a.Submit(h.sent(), now); err != nil {
			return err
		}
		return a.End(now.Add(-time.Hour))
	}).ID()
	endedRead := h.moved(t, s, h.stored(t, s, h.draft(t, s, ads.KindTraffic)).ID(), func(a *ads.Ad) error {
		if err := a.Submit(h.sent(), now); err != nil {
			return err
		}
		if err := a.End(now.Add(-time.Hour)); err != nil {
			return err
		}
		return a.RecordResults(ads.ZeroTotals(), now.Add(-time.Minute))
	}).ID()
	var got []shared.ID
	h.must(t, s.System(), func(ctx context.Context) error {
		list, err := h.Ads.ToPoll(ctx, now)
		got = idsOf(list)
		return err
	})
	if len(got) != 2 || !contains(got, review) || !contains(got, endedFresh) || contains(got, draft) || contains(got, endedRead) {
		t.Errorf("ToPoll = %v; want the ad in review %s and the ended one never read %s", got, review, endedFresh)
	}
	h.must(t, s.System(), func(ctx context.Context) error {
		list, err := h.Ads.ToPoll(ctx, now.Add(appads.PollEndedFor+time.Hour))
		if err == nil && (len(list) != 1 || list[0].ID() != review) {
			t.Errorf("a week later ToPoll = %v, want the ad in review only", idsOf(list))
		}
		return err
	})
}

func contains(list []shared.ID, id shared.ID) bool {
	for _, x := range list {
		if x == id {
			return true
		}
	}
	return false
}

func adsDays(t *testing.T, h AdsHarness) {
	s := h.NewStore(t)
	a := h.stored(t, s, h.draft(t, s, ads.KindTraffic))
	d1, d2 := shared.DateOf(h.Now(), time.UTC), shared.DateOf(h.Now(), time.UTC).AddDays(1)
	day := func(d shared.CivilDate, cents int64) ads.Results {
		return ads.Results{Day: d, Spend: brl(t, cents), Reach: 10, Impressions: 20, Clicks: 3, Conversations: 1, Leads: 2}
	}
	h.must(t, s.System(), func(ctx context.Context) error {
		return h.Ads.SaveDays(ctx, a.ID(), []ads.Results{day(d1, 100), day(d2, 200)}, h.Now())
	})
	h.must(t, s.System(), func(ctx context.Context) error {
		return h.Ads.SaveDays(ctx, a.ID(), []ads.Results{day(d2, 250)}, h.Now())
	})
	h.must(t, s.Staff(), func(ctx context.Context) error {
		got, err := h.Ads.Days(ctx, a.ID(), d1, d2)
		if err == nil && (len(got) != 2 || got[0] != day(d1, 100) || got[1] != day(d2, 250)) {
			t.Errorf("days = %+v", got)
		}
		spent, err2 := h.Ads.SpendOn(ctx, []shared.ID{a.ID(), h.NewID()}, d2)
		if err2 == nil && (len(spent) != 1 || spent[a.ID()] != brl(t, 250)) {
			t.Errorf("spend on %s = %v", d2, spent)
		}
		return errors.Join(err, err2)
	})
}

func adsIsolation(t *testing.T, h AdsHarness) {
	s, other := h.NewStore(t), h.NewStore(t)
	a := h.stored(t, s, h.draft(t, s, ads.KindTraffic))
	err := h.in(other.Staff(), func(ctx context.Context) error { _, err := h.Ads.ByID(ctx, a.ID()); return err })
	if !errors.Is(err, appads.ErrAdNotFound) {
		t.Errorf("another store reads the ad: %v", err)
	}
	if page := h.list(t, other, appads.ListFilter{}, "", 10); len(page.Items) != 0 {
		t.Errorf("another store lists %v", idsOf(page.Items))
	}
}

func adsScopes(t *testing.T, h AdsHarness) {
	s := h.NewStore(t)
	h.stored(t, s, h.draft(t, s, ads.KindTraffic))
	for name, scope := range map[string]appshared.Scope{
		"store page": s.Page(), "no user": {TenantID: s.Tenant},
	} {
		err := h.in(scope, func(ctx context.Context) error { _, err := h.Ads.ToPoll(ctx, h.Now()); return err })
		if err == nil {
			t.Errorf("%s reads the ads", name)
		}
	}
	if _, err := h.Ads.ToPoll(appshared.WithScope(context.Background(), s.Staff()), h.Now()); err == nil {
		t.Error("a read outside a transaction was served")
	}
}

func adsOrders(t *testing.T, h AdsHarness) {
	s, other := h.NewStore(t), h.NewStore(t)
	ad := h.stored(t, s, h.draft(t, s, ads.KindTraffic))
	none := h.stored(t, s, h.draft(t, s, ads.KindTraffic))
	foreign := h.stored(t, other, h.draft(t, other, ads.KindTraffic))
	now := h.Now()
	h.Order(t, s, ad.ID(), OrderOfAd{TotalCents: 10_000, PlacedAt: now})
	h.Order(t, s, ad.ID(), OrderOfAd{TotalCents: 5_000, PlacedAt: now.Add(-40 * 24 * time.Hour)})
	h.Order(t, s, ad.ID(), OrderOfAd{TotalCents: 7_000, PlacedAt: now, Cancelled: true})
	h.Order(t, other, foreign.ID(), OrderOfAd{TotalCents: 9_000, PlacedAt: now})
	var life, recent map[shared.ID]appads.OrderTotals
	h.must(t, s.Staff(), func(ctx context.Context) error {
		var err error
		ids := []shared.ID{ad.ID(), none.ID(), foreign.ID()}
		if life, err = h.Ads.Orders(ctx, ids, appads.Window{}); err != nil {
			return err
		}
		recent, err = h.Ads.Orders(ctx, ids, appads.Window{From: now.Add(-24 * time.Hour), To: now.Add(time.Hour)})
		return err
	})
	if got := life[ad.ID()]; got != (appads.OrderTotals{Count: 2, Value: brl(t, 15_000)}) {
		t.Errorf("whole life = %+v, want 2 orders of R$ 150,00", got)
	}
	if got := recent[ad.ID()]; got != (appads.OrderTotals{Count: 1, Value: brl(t, 10_000)}) {
		t.Errorf("last day = %+v, want 1 order of R$ 100,00", got)
	}
	if _, ok := life[none.ID()]; ok {
		t.Error("an ad with no orders is listed")
	}
	if _, ok := life[foreign.ID()]; ok {
		t.Error("another store's ad is counted")
	}
}
