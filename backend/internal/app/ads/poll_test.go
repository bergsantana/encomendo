package ads_test

import (
	"errors"
	"testing"
	"time"

	appads "github.com/bergsantana/encomendo/backend/internal/app/ads"
	"github.com/bergsantana/encomendo/backend/internal/app/ads/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/ads"
)

func (w *world) poll() appads.PollResult {
	w.t.Helper()
	res, err := w.svc.Poll(w.system())
	if err != nil {
		w.t.Fatalf("Poll: %v", err)
	}
	return res
}

func TestPoll_FollowsMetasReview(t *testing.T) {
	t.Parallel()
	w := readyWorld(t)
	approved, rejected, quiet := w.created(), w.created(), w.created()
	w.connector.SetAdState(w.record(approved.ID).Progress.Refs.AdID, appads.AdState{Review: appads.ReviewApproved, Issue: ads.IssueBilling})
	w.connector.SetAdState(w.record(rejected.ID).Progress.Refs.AdID, appads.AdState{Review: appads.ReviewRejected, Reason: "Texto proibido."})
	res := w.poll()
	if res.Read != 3 || res.Moved != 2 || res.Ended != 0 {
		t.Errorf("result = %+v", res)
	}
	if rec := w.record(approved.ID); rec.Status != ads.StatusActive || rec.Issue != ads.IssueBilling || rec.FetchedAt.IsZero() {
		t.Errorf("approved = %s, issue %q", rec.Status, rec.Issue)
	}
	if rec := w.record(rejected.ID); rec.Status != ads.StatusRejected || rec.Reason != "Texto proibido." {
		t.Errorf("rejected = %s %q", rec.Status, rec.Reason)
	}
	if rec := w.record(quiet.ID); rec.Status != ads.StatusInReview {
		t.Errorf("pending = %s", rec.Status)
	}
	// A rejection with no feedback still reads as one.
	other := w.created()
	w.connector.SetAdState(w.record(other.ID).Progress.Refs.AdID, appads.AdState{Review: appads.ReviewRejected})
	w.poll()
	if rec := w.record(other.ID); rec.Reason != "A Meta não informou o motivo." {
		t.Errorf("reason = %q", rec.Reason)
	}
}

func TestPoll_FollowsAdsManager(t *testing.T) {
	t.Parallel()
	w := readyWorld(t)
	v := w.created()
	w.approve(v.ID)
	refs := w.record(v.ID).Progress.Refs
	ctx := w.as(w.owner)
	if err := w.connector.SetStatus(ctx, w.liveToken(), refs.CampaignID, appads.RunPaused); err != nil {
		t.Fatal(err)
	}
	w.poll()
	if st := w.record(v.ID).Status; st != ads.StatusPaused {
		t.Fatalf("after a pause in Ads Manager = %s", st)
	}
	if err := w.connector.SetStatus(ctx, w.liveToken(), refs.CampaignID, appads.RunActive); err != nil {
		t.Fatal(err)
	}
	w.poll()
	if st := w.record(v.ID).Status; st != ads.StatusActive {
		t.Fatalf("after a resume in Ads Manager = %s", st)
	}
	if err := w.connector.Delete(ctx, w.liveToken(), refs.CampaignID); err != nil {
		t.Fatal(err)
	}
	if res := w.poll(); res.Ended != 1 {
		t.Errorf("result = %+v", res)
	}
	if rec := w.record(v.ID); rec.Status != ads.StatusEnded || rec.EndedAt.IsZero() {
		t.Errorf("after a delete in Ads Manager = %s", rec.Status)
	}
}

// liveToken is the store's token as the fake issued it.
func (w *world) liveToken() appads.Secret {
	w.t.Helper()
	rec, _ := w.conns.Record(w.tenant)
	plain, err := fake.Vault{}.Open(rec.Token.Ciphertext, rec.Token.KeyID, appads.TokenBind(w.tenant))
	if err != nil {
		w.t.Fatal(err)
	}
	return appads.NewSecret(string(plain))
}

func TestPoll_EndsAnAdPastItsEndAndKeepsResults(t *testing.T) {
	t.Parallel()
	w := readyWorld(t)
	v := w.created()
	w.approve(v.ID)
	metaAd := w.record(v.ID).Progress.Refs.AdID
	d14 := ads.Results{Day: day(t, "2026-12-14"), Spend: brl(t, 1900), Reach: 50, Impressions: 70, Clicks: 4}
	lifetime := ads.Totals{Spend: brl(t, 19000), Reach: 400, HasReach: true, Impressions: 900, Clicks: 40}
	w.connector.SetResults(metaAd, []ads.Results{d14}, lifetime)
	w.clock.Set(time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)) // 09:00 on the 15th in São Paulo
	if res := w.poll(); res.Ended != 1 {
		t.Fatalf("result = %+v", res)
	}
	rec := w.record(v.ID)
	if st, _ := w.connector.Status(rec.Progress.Refs.CampaignID); rec.Status != ads.StatusEnded || st != appads.RunArchived {
		t.Fatalf("status %s, campaign %s", rec.Status, st)
	}
	if rec.Totals != lifetime {
		t.Errorf("totals = %+v", rec.Totals)
	}
	got, err := w.svc.Get(w.as(w.viewer), v.ID, appads.Period{From: day(t, "2026-12-10"), To: day(t, "2026-12-15")})
	if err != nil || len(got.Results.Days) != 1 || got.Results.Totals.Spend != brl(t, 1900) || got.Results.Totals.HasReach ||
		!got.Totals.HasReach || got.KeyResult.Count != 40 {
		t.Errorf("view = %+v, %v", got.Results, err)
	}
	// An ended ad is read once a day for a week, then never.
	before := w.connector.Calls("Lifetime")
	w.poll()
	w.clock.Advance(appads.PollEndedEvery)
	w.poll()
	w.clock.Advance(appads.PollEndedFor)
	w.poll()
	if calls := w.connector.Calls("Lifetime") - before; calls != 1 {
		t.Errorf("ended ad read %d times, want 1", calls)
	}
}

func TestPoll_BacksOffAndSkips(t *testing.T) {
	t.Parallel()
	w := readyWorld(t)
	w.created()
	w.created()
	w.connector.Fail("AdState", &appads.BusyError{RetryAfter: time.Hour})
	if res := w.poll(); res.RetryAfter != time.Hour || res.Read != 0 || w.connector.Calls("AdState") != 1 {
		t.Errorf("busy: %+v after %d calls", res, w.connector.Calls("AdState"))
	}
	w.connector.Fail("AdState", appads.ErrMetaBusy)
	if res := w.poll(); res.RetryAfter != appads.DefaultBusyWait {
		t.Errorf("busy without a wait: %+v", res)
	}
	w.connector.Fail("AdState", appads.ErrMetaUnavailable)
	if _, err := w.svc.Poll(w.system()); !errors.Is(err, appads.ErrMetaUnavailable) {
		t.Errorf("unavailable: %v", err)
	}
	w.connector.Fail("AdState", nil)
	w.connector.RefuseTokens(true)
	_, err := w.svc.Poll(w.system())
	isErr(t, err, ads.ErrReconnectNeeded)
	if rec, _ := w.conns.Record(w.tenant); rec.State != ads.ConnectionNeedsReconnect {
		t.Errorf("state = %s", rec.State)
	}
	calls := w.connector.Calls("AdState")
	if res := w.poll(); res != (appads.PollResult{}) || w.connector.Calls("AdState") != calls {
		t.Errorf("a store that must reconnect was read: %+v", res)
	}
}

func TestPoll_NeedsTheStoresSystemScope(t *testing.T) {
	t.Parallel()
	w := readyWorld(t)
	if _, err := w.svc.Poll(w.as(w.owner)); err == nil {
		t.Error("a staff member ran the poll")
	}
	fresh := newWorld(t)
	if res, err := fresh.svc.Poll(fresh.system()); err != nil || res != (appads.PollResult{}) {
		t.Errorf("a store with no connection: %+v, %v", res, err)
	}
}
