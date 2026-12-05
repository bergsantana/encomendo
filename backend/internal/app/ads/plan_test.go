package ads_test

import (
	"context"
	"errors"
	"testing"

	appads "github.com/bergsantana/encomendo/backend/internal/app/ads"
	"github.com/bergsantana/encomendo/backend/internal/app/ads/fake"
	billingfake "github.com/bergsantana/encomendo/backend/internal/app/billing/fake"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	sharedfake "github.com/bergsantana/encomendo/backend/internal/app/shared/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/billing"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Every staff use case of Anúncios asks the plan right after authorizing,
// and a plan without Anúncios (Básico, an unpaid store) is refused with
// billing.ErrFeatureNotInPlan, 403 plan_feature_unavailable (ADR 0049
// section 9).
func TestStaffUseCases_RefusedWithoutAnunciosInThePlan(t *testing.T) {
	t.Parallel()
	w := readyWorld(t)
	v := w.created()
	switches := w.connector.Calls("SetStatus")
	w.plan.Remove(w.tenant, billing.FeatureAds)
	owner, admin := w.as(w.owner), w.as(w.admin)
	act := appads.ActionInput{ID: v.ID, Version: v.Version}
	for name, call := range map[string]func() error{
		"Connection":   func() error { _, err := w.svc.Connection(owner); return err },
		"StartConnect": func() error { _, err := w.svc.StartConnect(owner); return err },
		"Assets":       func() error { _, err := w.svc.Assets(owner); return err },
		"Choose":       func() error { _, err := w.svc.Choose(owner, goodChoice()); return err },
		"MinimumBudget": func() error {
			_, err := w.svc.MinimumBudget(admin, appads.BudgetQuery{})
			return err
		},
		"Cities":  func() error { _, err := w.svc.Cities(admin, "Camp"); return err },
		"List":    func() error { _, err := w.svc.List(admin, appads.ListFilter{}, mustPage(t, 10)); return err },
		"Get":     func() error { _, err := w.svc.Get(admin, v.ID, appads.Period{}); return err },
		"Create":  func() error { _, err := w.svc.Create(admin, w.newAd()); return err },
		"Submit":  func() error { _, err := w.svc.Submit(admin, act); return err },
		"Discard": func() error { return w.svc.Discard(admin, act) },
		"Pause":   func() error { _, err := w.svc.Pause(admin, act); return err },
		"Resume":  func() error { _, err := w.svc.Resume(admin, act); return err },
		"End":     func() error { _, err := w.svc.End(admin, act); return err },
		"ChangeBudget": func() error {
			_, err := w.svc.ChangeBudget(admin, appads.BudgetInput{ID: v.ID, Version: v.Version, Daily: brl(t, 3000)})
			return err
		},
		"Settings":     func() error { _, err := w.svc.Settings(admin); return err },
		"SaveSettings": func() error { _, err := w.svc.SaveSettings(owner, appads.SettingsInput{}); return err },
	} {
		if err := call(); !errors.Is(err, billing.ErrFeatureNotInPlan) {
			t.Errorf("%s on Básico: %v, want ErrFeatureNotInPlan", name, err)
		}
	}
	if rec := w.record(v.ID); rec.Status != ads.StatusInReview || w.connector.Calls("SetStatus") != switches {
		t.Errorf("a refused call changed the ad: %s, %d switches", rec.Status, w.connector.Calls("SetStatus")-switches)
	}
	w.plan.Restore(w.tenant)
	if _, err := w.svc.List(admin, appads.ListFilter{}, mustPage(t, 10)); err != nil {
		t.Errorf("List after the upgrade: %v", err)
	}
}

// The permission is checked first: a role without it gets the plain 403,
// and the plan is not asked.
func TestStaffUseCases_PermissionBeforeThePlan(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.plan.Remove(w.tenant)
	_, err := w.svc.StartConnect(w.as(w.viewer))
	if !errors.Is(err, shared.ErrForbidden) || errors.Is(err, billing.ErrFeatureNotInPlan) || w.plan.Calls() != 0 {
		t.Errorf("a viewer's StartConnect: %v, %d plan reads", err, w.plan.Calls())
	}
}

// A failing plan read fails the use case: it never passes it.
func TestStaffUseCases_APlanThatCannotBeReadFails(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	boom := errors.New("boom")
	w.plan.Fail(boom)
	if _, err := w.svc.Connection(w.as(w.owner)); !errors.Is(err, boom) {
		t.Errorf("Connection: %v, want the plan's error", err)
	}
}

// The Meta login's callback, which has no session, checks the plan too:
// a store that lost Anúncios while the Dono was at Meta keeps no token.
func TestCompleteConnect_RefusedWhenThePlanLostAnuncios(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	in := w.started()
	w.plan.Remove(w.tenant, billing.FeatureAds)
	got, err := w.svc.CompleteConnect(context.Background(), in)
	if err != nil || got != appads.OutcomeForbidden {
		t.Fatalf("CompleteConnect = %s, %v; want forbidden", got, err)
	}
	if _, ok := w.conns.Record(w.tenant); ok {
		t.Error("a connection was kept")
	}
}

// With the plan lacking Anúncios the Conversions API sends nothing: what
// was queued is dropped, which erases the browser (ADR 0049 section 9).
func TestSendConversions_NothingWithoutAnunciosInThePlan(t *testing.T) {
	t.Parallel()
	w := newConvWorld(t)
	w.ready()
	w.queued(start)
	w.plan.Remove(w.tenant, billing.FeatureAds)
	res, err := w.svc.SendConversions(w.system())
	if err != nil || res.Dropped != 2 || res.Sent != 0 || w.pending() != 0 || len(w.send.events) != 0 {
		t.Errorf("send = %+v, %v; %d pending, %d sent", res, err, w.pending(), len(w.send.events))
	}
}

// The store page shows no measuring notice, and measures no order, when
// the plan lacks Anúncios: store_plan() decides, in the page's own scope.
func TestMeasuring_NothingWithoutAnunciosInThePlan(t *testing.T) {
	t.Parallel()
	clock := sharedfake.NewClock(start)
	reads, plan := fake.NewMeasuringReads(), billingfake.NewPlan()
	m, err := appads.NewMeasuring(appads.MeasuringDeps{
		Reads: reads, Queue: fake.NewConversionQueue(), Plan: plan, Cache: sharedfake.NewCache(clock),
		Tx: sharedfake.NewTxManager(), Clock: clock,
	})
	if err != nil {
		t.Fatal(err)
	}
	tenant := shared.TenantID{0x01}
	reads.SetMeasures(tenant, true)
	page := appshared.WithScope(context.Background(), appshared.Scope{TenantID: tenant, Store: true})
	if on, err := m.MeasuresNow(page); !on || err != nil {
		t.Fatalf("MeasuresNow with Anúncios = %v, %v", on, err)
	}
	plan.Remove(tenant, billing.FeatureAds)
	if on, err := m.MeasuresNow(page); on || err != nil {
		t.Errorf("MeasuresNow on Básico = %v, %v; want false", on, err)
	}
	if on, err := m.Measures(page); on || err != nil {
		t.Errorf("Measures on Básico = %v, %v; want false", on, err)
	}
	if _, err := appads.NewMeasuring(appads.MeasuringDeps{Reads: reads}); err == nil {
		t.Error("NewMeasuring took no plan")
	}
}

// When the plan loses Anúncios, the worker pauses at Meta every ad that
// runs or may run, then holds it for the cause; a replay calls Meta for
// nothing (ADR 0049 section 9, C13).
func TestPauseForPlan_PausesWhatRunsAndIsIdempotent(t *testing.T) {
	t.Parallel()
	w := readyWorld(t)
	active, review, paused, ended := w.created(), w.created(), w.created(), w.created()
	w.approve(active.ID)
	w.approve(paused.ID)
	if _, err := w.svc.Pause(w.as(w.admin), appads.ActionInput{ID: paused.ID, Version: w.record(paused.ID).Version}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.svc.End(w.as(w.admin), appads.ActionInput{ID: ended.ID, Version: w.record(ended.ID).Version}); err != nil {
		t.Fatal(err)
	}
	switches := w.connector.Calls("SetStatus")
	w.plan.Remove(w.tenant)
	res, err := w.svc.PauseForPlan(w.system(), ads.PausePlan)
	if err != nil || res.Paused != 2 || res.Unreachable != 0 {
		t.Fatalf("PauseForPlan = %+v, %v", res, err)
	}
	for id, want := range map[shared.ID]struct {
		status ads.Status
		cause  ads.PauseCause
	}{
		active.ID: {ads.StatusPaused, ads.PausePlan}, review.ID: {ads.StatusInReview, ads.PausePlan},
		paused.ID: {ads.StatusPaused, ads.PauseNone}, ended.ID: {ads.StatusEnded, ads.PauseNone},
	} {
		rec := w.record(id)
		if rec.Status != want.status || rec.PausedFor != want.cause {
			t.Errorf("ad %s = %s for %q, want %s for %q", id, rec.Status, rec.PausedFor, want.status, want.cause)
		}
	}
	for _, id := range []shared.ID{active.ID, review.ID} {
		if st, _ := w.connector.Status(w.record(id).Progress.Refs.CampaignID); st != appads.RunPaused {
			t.Errorf("campaign of %s = %s, want PAUSED", id, st)
		}
	}
	if got := w.connector.Calls("SetStatus") - switches; got != 2 {
		t.Errorf("%d switches at Meta, want 2", got)
	}
	again, err := w.svc.PauseForPlan(w.system(), ads.PauseStoreSuspended)
	if err != nil || again != (appads.PauseResult{}) || w.connector.Calls("SetStatus")-switches != 2 {
		t.Errorf("a replay = %+v, %v; %d switches", again, err, w.connector.Calls("SetStatus")-switches)
	}
	// Meta's approval of the one in review keeps it held: the poll follows
	// its PAUSED campaign.
	w.approveHeld(review.ID)
	if rec := w.record(review.ID); rec.Status != ads.StatusPaused || rec.PausedFor != ads.PausePlan {
		t.Errorf("approved after the pause = %s for %q", rec.Status, rec.PausedFor)
	}
}

// approveHeld makes Meta approve an ad whose campaign the system paused:
// the poll approves it and then follows the PAUSED campaign.
func (w *world) approveHeld(id shared.ID) {
	w.t.Helper()
	w.connector.SetAdState(w.record(id).Progress.Refs.AdID, appads.AdState{Review: appads.ReviewApproved})
	if _, err := w.svc.Poll(w.system()); err != nil {
		w.t.Fatalf("Poll: %v", err)
	}
}

// The screen shows the cause on the paused ad, and the store's Retomar
// after an upgrade drops it: nothing resumes by itself.
func TestPauseForPlan_TheCauseShowsUntilTheStoreResumes(t *testing.T) {
	t.Parallel()
	w := readyWorld(t)
	v := w.created()
	w.approve(v.ID)
	if _, err := w.svc.PauseForPlan(w.system(), ads.PauseStoreSuspended); err != nil {
		t.Fatal(err)
	}
	got, err := w.svc.Get(w.as(w.admin), v.ID, appads.Period{})
	if err != nil || got.Status != ads.StatusPaused || got.PausedFor != ads.PauseStoreSuspended {
		t.Fatalf("Get = %s for %q, %v", got.Status, got.PausedFor, err)
	}
	resumed, err := w.svc.Resume(w.as(w.admin), appads.ActionInput{ID: v.ID, Version: got.Version})
	if err != nil || resumed.Status != ads.StatusActive || resumed.PausedFor != ads.PauseNone {
		t.Errorf("Resume = %s for %q, %v", resumed.Status, resumed.PausedFor, err)
	}
}

// With no usable connection nothing can be switched at Meta: the ads are
// counted unreachable, left as they are, and the event is done. A token
// Meta refuses marks the connection needs_reconnect the same way; Meta
// unavailable is the error, so the outbox tries again.
func TestPauseForPlan_WithoutAUsableConnection(t *testing.T) {
	t.Parallel()
	t.Run("disconnected", func(t *testing.T) {
		t.Parallel()
		w := readyWorld(t)
		v := w.created()
		if err := w.svc.Disconnect(w.as(w.owner)); err != nil {
			t.Fatal(err)
		}
		res, err := w.svc.PauseForPlan(w.system(), ads.PausePlan)
		if err != nil || res.Unreachable != 1 || res.Paused != 0 || w.record(v.ID).PausedFor != ads.PauseNone {
			t.Errorf("PauseForPlan = %+v, %v", res, err)
		}
	})
	t.Run("a refused token", func(t *testing.T) {
		t.Parallel()
		w := readyWorld(t)
		w.created()
		w.created()
		w.connector.RefuseTokens(true)
		res, err := w.svc.PauseForPlan(w.system(), ads.PausePlan)
		if err != nil || res.Unreachable != 2 {
			t.Errorf("PauseForPlan = %+v, %v", res, err)
		}
		if rec, _ := w.conns.Record(w.tenant); rec.State != ads.ConnectionNeedsReconnect {
			t.Errorf("connection = %s, want needs_reconnect", rec.State)
		}
	})
	t.Run("Meta unavailable", func(t *testing.T) {
		t.Parallel()
		w := readyWorld(t)
		v := w.created()
		w.connector.Fail("SetStatus", appads.ErrMetaUnavailable)
		if _, err := w.svc.PauseForPlan(w.system(), ads.PausePlan); !errors.Is(err, appads.ErrMetaUnavailable) {
			t.Errorf("PauseForPlan: %v, want Meta unavailable", err)
		}
		if w.record(v.ID).PausedFor != ads.PauseNone {
			t.Error("an ad Meta did not pause was held")
		}
	})
}

// PauseForPlan is the worker's: a staff caller is refused.
func TestPauseForPlan_NeedsTheSystemScope(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	if _, err := w.svc.PauseForPlan(w.as(w.owner), ads.PausePlan); !errors.Is(err, shared.ErrForbidden) {
		t.Errorf("as the owner: %v", err)
	}
}

// "Desconectar" works whatever the plan: a store that lost Anúncios can
// still revoke Encomendo's access to its Meta business (ADR 0049 section
// 9). The permission is still checked.
func TestDisconnect_WorksWithoutAnunciosInThePlan(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.connected()
	w.plan.Remove(w.tenant)
	if err := w.svc.Disconnect(w.as(w.admin)); !errors.Is(err, shared.ErrForbidden) || errors.Is(err, billing.ErrFeatureNotInPlan) {
		t.Errorf("an admin's Disconnect: %v, want the plain 403", err)
	}
	if err := w.svc.Disconnect(w.as(w.owner)); err != nil {
		t.Fatalf("Disconnect on Básico: %v", err)
	}
	if _, ok := w.conns.Record(w.tenant); ok {
		t.Error("the connection was kept")
	}
}
