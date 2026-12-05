package main

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/inproc"
	appcampaigns "github.com/bergsantana/encomendo/backend/internal/app/campaigns"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	sharedfake "github.com/bergsantana/encomendo/backend/internal/app/shared/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/platform/config"
)

type campaignLists struct {
	events, send, erase, stalled []shared.TenantID
	err                          error
	// stalledBefore is what WithCampaignsToCancel was asked for.
	stalledBefore *time.Time
}

func (l campaignLists) WithCampaignsToCancel(_ context.Context, before time.Time) ([]shared.TenantID, error) {
	if l.stalledBefore != nil {
		*l.stalledBefore = before
	}
	return l.stalled, l.err
}

func (l campaignLists) WithRecipientsToErase(context.Context, time.Time) ([]shared.TenantID, error) {
	return l.erase, l.err
}

func (l campaignLists) WithWhatsAppEventsToApply(context.Context) ([]shared.TenantID, error) {
	return l.events, l.err
}

func (l campaignLists) WithCampaignsToSend(context.Context, time.Time) ([]shared.TenantID, error) {
	return l.send, l.err
}

// campaignSpy records the order and scopes it ran in.
type campaignSpy struct {
	calls []string
	fail  shared.TenantID
}

func (s *campaignSpy) record(ctx context.Context, what string) error {
	sc := appshared.ScopeFrom(ctx)
	if !sc.System {
		return errors.New("not a system scope")
	}
	s.calls = append(s.calls, what+":"+sc.TenantID.String()[:2])
	if sc.TenantID == s.fail {
		panic("boom") // one store failing stops no other
	}
	return nil
}

func (s *campaignSpy) ApplyEvents(ctx context.Context) (appcampaigns.ApplyResult, error) {
	return appcampaigns.ApplyResult{Applied: 1}, s.record(ctx, "events")
}

func (s *campaignSpy) SendDue(ctx context.Context) (appcampaigns.SendResult, error) {
	return appcampaigns.SendResult{Sent: 1}, s.record(ctx, "send")
}

func (s *campaignSpy) RefreshAccount(ctx context.Context) error { return s.record(ctx, "refresh") }

func (s *campaignSpy) CancelStalled(ctx context.Context) (bool, error) {
	return true, s.record(ctx, "stalled")
}

func (s *campaignSpy) EraseRecipients(ctx context.Context) (int64, error) {
	return 1, s.record(ctx, "erase")
}

// Events are applied before any send, so a "Parar" reaches its aceite
// before the sender checks it; each store runs in its own system scope and
// a panic stops no other store (ADR 0043, phase 5).
func TestCampaignJobs_EventsThenSends(t *testing.T) {
	t.Parallel()
	a, b := shared.TenantID{0x01}, shared.TenantID{0x02}
	spy := &campaignSpy{fail: a}
	now := time.Date(2026, 12, 4, 15, 0, 0, 0, time.UTC)
	var stalledBefore time.Time
	var logs bytes.Buffer
	j := &campaignJobs{stores: campaignLists{events: []shared.TenantID{a, b}, send: []shared.TenantID{b}, stalled: []shared.TenantID{a, b},
		erase: []shared.TenantID{b}, stalledBefore: &stalledBefore},
		system: spy, clock: fixedClock(now),
		log: slog.New(slog.NewTextHandler(&logs, nil)), events: true, send: true}
	j.round(context.Background())
	want := []string{"events:01", "events:02", "send:02", "stalled:01", "stalled:02", "erase:02"}
	if strings.Join(spy.calls, ",") != strings.Join(want, ",") {
		t.Errorf("calls = %v, want %v", spy.calls, want)
	}
	if !stalledBefore.Equal(now.Add(-30 * 24 * time.Hour)) {
		t.Errorf("the stalled list was asked for campaigns started before %v", stalledBefore)
	}
	if !strings.Contains(logs.String(), "panicked") || strings.Contains(logs.String(), "boom") {
		t.Errorf("logs = %s", logs.String())
	}
	// Campaigns off and META_ENABLED off: only the stalled cancel and the
	// erasure run, so a campaign ends and its people are erased on time.
	spy.calls = nil
	j.events, j.send = false, false
	j.round(context.Background())
	if strings.Join(spy.calls, ",") != "stalled:01,stalled:02,erase:02" {
		t.Errorf("off: calls = %v", spy.calls)
	}
	logs.Reset()
	j.stores = campaignLists{err: errors.New("down")}
	j.round(context.Background())
	if !strings.Contains(logs.String(), "list the stores") {
		t.Errorf("a failing list is not logged: %s", logs.String())
	}
	if n, err := (accountRefresher{svc: &campaignSpy{}}).Purge(appshared.WithScope(context.Background(), appshared.Scope{TenantID: b, System: true})); n != 0 || err != nil {
		t.Errorf("refresh = %d, %v", n, err)
	}
}

// The worker builds the campaigns context whatever META_ENABLED says, for
// the erasure; Meta's WhatsApp only while campaigns are served.
func TestBuildCampaigns_Worker(t *testing.T) {
	t.Parallel()
	log := slog.New(slog.DiscardHandler)
	ports := workerPorts{cache: sharedfake.NewCache(sharedfake.NewClock(time.Now())), plan: inproc.BillingOff{}}
	if svc, err := buildCampaigns(config.Meta{}, ports, nil, log); err != nil || svc == nil {
		t.Errorf("off: %v, %v", svc, err)
	}
	bad := config.Meta{Enabled: true, WhatsAppConfigID: "3000000001", GraphBaseURL: "nonsense"}
	if _, err := buildCampaigns(bad, ports, nil, log); err == nil {
		t.Error("a bad Graph URL was accepted")
	}
	if _, _, err := (noVault{}).Seal(nil, nil); err == nil {
		t.Error("the worker's vault sealed")
	}
	if _, err := (noVault{}).Open(nil, "", nil); err == nil {
		t.Error("the worker's vault opened")
	}
	if ok, err := (noCampaignsAccess{}).MayConnect(context.Background(), shared.TenantID{}, shared.UserID{}); ok || err == nil {
		t.Error("the worker connected a WhatsApp")
	}
	if _, err := (noCampaignsCatalog{}).Targets(context.Background(), nil); err == nil {
		t.Error("the worker read the catalog")
	}
}
