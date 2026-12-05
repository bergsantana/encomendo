package campaignsports

import (
	"context"
	"errors"
	"testing"
	"time"

	appcampaigns "github.com/bergsantana/encomendo/backend/internal/app/campaigns"
	"github.com/bergsantana/encomendo/backend/internal/domain/campaigns"
	"github.com/bergsantana/encomendo/backend/internal/domain/leads"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// CampaignCases are the contract of appcampaigns.CampaignStore.
var CampaignCases = []suiteCase{
	{"a campaign round-trips through its moves with versions", campaignRoundTrip},
	{"a campaign cancelled as stalled is stored with its reason and no member", campaignStalledCancel},
	{"a campaign cancelled for the plan or a suspension keeps its reason", campaignPlanCancel},
	{"one campaign sends at a time per store", campaignOneSending},
	{"the list orders, filters and pages", campaignList},
	{"only a draft at its version is deleted", campaignDeleteDraft},
	{"a campaign needs a template of its store, and another store sees none", campaignIsolation},
}

func campaignRoundTrip(t *testing.T, h Harness) {
	s := h.NewStore(t)
	tpl := h.template(t, s, "Natal", h.NewMetaID())
	d := h.draft(t, s, tpl.ID(), "Natal")
	if d.Version() != 1 || d.Status() != campaigns.CampaignDraft || d.CreatedBy() != s.User || d.TemplateID() != tpl.ID() {
		t.Fatalf("draft = %+v", d.Record())
	}
	other := h.template(t, s, "Páscoa", tpl.WABAID())
	audience := campaigns.Audience{Kind: campaigns.AudienceLeads, LeadStatus: leads.StatusTalking}
	if err := d.Update("Páscoa", other.ID(), audience); err != nil {
		t.Fatal(err)
	}
	h.must(t, s.staff(), func(ctx context.Context) error { return h.Campaigns.Update(ctx, d) })
	if err := h.in(s.staff(), func(ctx context.Context) error { return h.Campaigns.Update(ctx, d) }); !errors.Is(err, shared.ErrVersionConflict) {
		t.Errorf("a stale update: %v", err)
	}
	got := h.campaign(t, s, d.ID())
	if got.Version() != 2 || got.Name() != "Páscoa" || got.TemplateID() != other.ID() || got.Audience() != audience {
		t.Fatalf("updated = %+v", got.Record())
	}
	rate, _ := shared.NewMoney(32, "BRL")
	count := campaigns.Count{InAudience: 10, SkippedRecent: 2, SkippedNoName: 1}
	if err := got.Start(campaigns.StartSpec{Count: count, Rate: rate, By: s.User}, h.Now()); err != nil {
		t.Fatal(err)
	}
	got.Hold(campaigns.IssueBilling)
	next := h.Now().Add(12 * time.Hour)
	got.WaitUntil(next, campaigns.WaitDailyLimit)
	h.must(t, s.system(), func(ctx context.Context) error { return h.Campaigns.Update(ctx, got) })
	started := h.campaign(t, s, d.ID())
	if started.Status() != campaigns.CampaignSending || started.Count() != count || started.Rate() != rate ||
		started.StartedBy() != s.User || started.Issue() != campaigns.IssueBilling || !started.NextSendAt().Equal(next) ||
		started.WaitReason() != campaigns.WaitDailyLimit {
		t.Fatalf("started = %+v", started.Record())
	}
	if err := started.Cancel(campaigns.CancelWhatsAppDisconnected, shared.UserID{}, h.Now()); err != nil {
		t.Fatal(err)
	}
	h.must(t, s.system(), func(ctx context.Context) error { return h.Campaigns.Update(ctx, started) })
	done := h.campaign(t, s, d.ID())
	if done.Status() != campaigns.CampaignCancelled || done.CancelReason() != campaigns.CancelWhatsAppDisconnected ||
		done.FinishedAt().IsZero() || done.Issue() != campaigns.IssueNone || !done.NextSendAt().IsZero() || done.WaitReason() != campaigns.WaitNone || done.Version() != 4 {
		t.Errorf("cancelled = %+v", done.Record())
	}
}

func campaignStalledCancel(t *testing.T, h Harness) {
	s := h.NewStore(t)
	c := h.start(t, s, h.draft(t, s, h.template(t, s, "Natal", h.NewMetaID()).ID(), "Parada"), 2)
	later := h.Now().Add(campaigns.StalledAfter + time.Hour)
	if err := c.Cancel(campaigns.CancelStalled, shared.UserID{}, later); err != nil {
		t.Fatal(err)
	}
	h.must(t, s.system(), func(ctx context.Context) error { return h.Campaigns.Update(ctx, c) })
	got := h.campaign(t, s, c.ID())
	if got.Status() != campaigns.CampaignCancelled || got.CancelReason() != campaigns.CancelStalled ||
		!got.CancelledBy().IsZero() || !got.FinishedAt().Equal(later) {
		t.Errorf("cancelled = %+v", got.Record())
	}
}

// campaignPlanCancel: the system's cancels when the plan loses Campanhas or
// the store is suspended (ADR 0049 section 9, 0047's cancel reasons) are
// stored with their reason and no member.
func campaignPlanCancel(t *testing.T, h Harness) {
	s := h.NewStore(t)
	tpl := h.template(t, s, "Natal", h.NewMetaID())
	for _, reason := range []campaigns.CancelReason{campaigns.CancelPlan, campaigns.CancelStoreSuspended} {
		c := h.start(t, s, h.draft(t, s, tpl.ID(), "Campanha "+string(reason)), 2)
		if err := c.Cancel(reason, shared.UserID{}, h.Now()); err != nil {
			t.Fatal(err)
		}
		h.must(t, s.system(), func(ctx context.Context) error { return h.Campaigns.Update(ctx, c) })
		got := h.campaign(t, s, c.ID())
		if got.Status() != campaigns.CampaignCancelled || got.CancelReason() != reason || !got.CancelledBy().IsZero() {
			t.Errorf("cancelled for %s = %+v", reason, got.Record())
		}
	}
}

func campaignOneSending(t *testing.T, h Harness) {
	s, other := h.NewStore(t), h.NewStore(t)
	tpl := h.template(t, s, "Natal", h.NewMetaID())
	first := h.start(t, s, h.draft(t, s, tpl.ID(), "Primeira"), 2)
	second := h.draft(t, s, tpl.ID(), "Segunda")
	rate, _ := shared.NewMoney(32, "BRL")
	if err := second.Start(campaigns.StartSpec{Count: campaigns.Count{InAudience: 1}, Rate: rate, By: s.User}, h.Now()); err != nil {
		t.Fatal(err)
	}
	if err := h.in(s.staff(), func(ctx context.Context) error { return h.Campaigns.Update(ctx, second) }); !errors.Is(err, appcampaigns.ErrCampaignSending) {
		t.Fatalf("a second sending campaign: %v", err)
	}
	h.must(t, s.staff(), func(ctx context.Context) error {
		got, found, err := h.Campaigns.Sending(ctx)
		if err != nil || !found || got.ID() != first.ID() {
			t.Errorf("Sending = %v, %v, %v", got, found, err)
		}
		with, err := h.Campaigns.SendingWith(ctx, tpl.ID())
		if err != nil || len(with) != 1 || with[0].ID() != first.ID() {
			t.Errorf("SendingWith = %d, %v", len(with), err)
		}
		return nil
	})
	h.start(t, other, h.draft(t, other, h.template(t, other, "Natal", h.NewMetaID()).ID(), "Outra loja"), 1)
	if err := first.Complete(h.Now()); err != nil {
		t.Fatal(err)
	}
	h.must(t, s.staff(), func(ctx context.Context) error { return h.Campaigns.Update(ctx, first) })
	h.must(t, s.staff(), func(ctx context.Context) error { return h.Campaigns.Update(ctx, second) })
	h.must(t, s.staff(), func(ctx context.Context) error {
		if got, found, _ := h.Campaigns.Sending(ctx); !found || got.ID() != second.ID() {
			t.Errorf("after the first finished, Sending = %v", got)
		}
		return nil
	})
}

func campaignList(t *testing.T, h Harness) {
	s := h.NewStore(t)
	tpl := h.template(t, s, "Natal", h.NewMetaID())
	var ids []shared.ID
	for _, name := range []string{"Um", "Dois", "Três"} {
		ids = append(ids, h.draft(t, s, tpl.ID(), name).ID())
	}
	h.start(t, s, h.campaign(t, s, ids[0]), 1)
	page := func(status campaigns.CampaignStatus, cursor string, limit int) shared.Page[*campaigns.Campaign] {
		t.Helper()
		req, err := shared.NewPageRequest(cursor, limit)
		if err != nil {
			t.Fatal(err)
		}
		var out shared.Page[*campaigns.Campaign]
		h.must(t, s.staff(), func(ctx context.Context) error {
			var err error
			out, err = h.Campaigns.List(ctx, status, req)
			return err
		})
		return out
	}
	first := page("", "", 2)
	if len(first.Items) != 2 || first.Items[0].ID() != ids[2] || first.Items[1].ID() != ids[1] || first.NextCursor == "" {
		t.Fatalf("first page = %d items, cursor %q", len(first.Items), first.NextCursor)
	}
	rest := page("", first.NextCursor, 2)
	if len(rest.Items) != 1 || rest.Items[0].ID() != ids[0] || rest.NextCursor != "" {
		t.Errorf("second page = %d items", len(rest.Items))
	}
	if drafts := page(campaigns.CampaignDraft, "", 10); len(drafts.Items) != 2 {
		t.Errorf("drafts = %d", len(drafts.Items))
	}
}

func campaignDeleteDraft(t *testing.T, h Harness) {
	s := h.NewStore(t)
	tpl := h.template(t, s, "Natal", h.NewMetaID())
	d := h.draft(t, s, tpl.ID(), "Rascunho")
	started := h.start(t, s, h.draft(t, s, tpl.ID(), "Enviando"), 1)
	del := func(id shared.ID, version int) error {
		return h.in(s.staff(), func(ctx context.Context) error { return h.Campaigns.DeleteDraft(ctx, id, version) })
	}
	if err := del(d.ID(), 7); !errors.Is(err, shared.ErrVersionConflict) {
		t.Errorf("another version: %v", err)
	}
	if err := del(started.ID(), started.Version()); !errors.Is(err, shared.ErrVersionConflict) {
		t.Errorf("a started campaign: %v", err)
	}
	if err := del(d.ID(), d.Version()); err != nil {
		t.Fatal(err)
	}
	if err := del(d.ID(), d.Version()); !errors.Is(err, appcampaigns.ErrCampaignNotFound) {
		t.Errorf("deleted twice: %v", err)
	}
}

func campaignIsolation(t *testing.T, h Harness) {
	s, other := h.NewStore(t), h.NewStore(t)
	tpl := h.template(t, s, "Natal", h.NewMetaID())
	stranger, err := campaigns.NewCampaign(campaigns.CampaignSpec{
		TenantID: other.Tenant, ID: h.NewID(), Name: "Alheia", TemplateID: tpl.ID(),
		Audience: campaigns.Audience{Kind: campaigns.AudienceAllConsented}, CreatedBy: other.User,
	}, h.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := h.in(other.staff(), func(ctx context.Context) error { return h.Campaigns.Insert(ctx, stranger) }); !errors.Is(err, appcampaigns.ErrTemplateNotFound) {
		t.Errorf("another store's template: %v", err)
	}
	d := h.draft(t, s, tpl.ID(), "Natal")
	h.must(t, other.staff(), func(ctx context.Context) error {
		if _, err := h.Campaigns.ByID(ctx, d.ID()); !errors.Is(err, appcampaigns.ErrCampaignNotFound) {
			t.Errorf("another store's ByID: %v", err)
		}
		return nil
	})
	if err := h.in(s.page(), func(ctx context.Context) error { _, err := h.Campaigns.ByID(ctx, d.ID()); return err }); err == nil {
		t.Error("the store page read a campaign")
	}
}
