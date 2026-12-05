package campaigns_test

import (
	"context"
	"errors"
	"testing"
	"time"

	appcampaigns "github.com/bergsantana/encomendo/backend/internal/app/campaigns"
	"github.com/bergsantana/encomendo/backend/internal/app/campaigns/fake"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/campaigns"
	"github.com/bergsantana/encomendo/backend/internal/domain/leads"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

var everyone = campaigns.Audience{Kind: campaigns.AudienceAllConsented}

func TestPreview(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.connect(fake.SignupCloud)
	named := w.template("Oi {{1}}, chegou.", true)
	plain := w.template("Chegou o Natal.", true)
	w.customer(phoneMaria, "Maria Silva")
	w.subscribe(phoneMaria)
	w.audience.AddLead(storeA, fake.Lead{Phone: phoneLead, Name: "", Status: leads.StatusTalking})
	w.subscribe(phoneLead)
	w.customer(phoneJoao, "João")
	w.subscribe(phoneJoao)
	w.customer("5511911112222", "Sem aceite")
	got, err := w.svc.Preview(w.admin(), appcampaigns.PreviewInput{Audience: everyone, Template: named.ID})
	if err != nil {
		t.Fatal(err)
	}
	if got.Count != (campaigns.Count{InAudience: 3, SkippedNoName: 1}) || got.EstimatedCost.Cents() != 64 ||
		got.CostPerMessage != rate() || got.MessagingLimit != 250 || got.SendingDays != 1 {
		t.Errorf("preview = %+v", got)
	}
	got, _ = w.svc.Preview(w.admin(), appcampaigns.PreviewInput{Audience: everyone, Template: plain.ID})
	if got.Count.Recipients() != 3 {
		t.Errorf("without {{1}} = %+v", got.Count)
	}
	got, _ = w.svc.Preview(w.admin(), appcampaigns.PreviewInput{Audience: everyone})
	if got.Count.SkippedNoName != 0 {
		t.Errorf("no template = %+v", got.Count)
	}
	leadsOnly, _ := w.svc.Preview(w.admin(), appcampaigns.PreviewInput{
		Audience: campaigns.Audience{Kind: campaigns.AudienceLeads, LeadStatus: leads.StatusTalking},
	})
	if leadsOnly.Count.InAudience != 1 {
		t.Errorf("leads = %+v", leadsOnly.Count)
	}
	if _, err := w.svc.Preview(w.admin(), appcampaigns.PreviewInput{Audience: campaigns.Audience{}}); !errors.Is(err, shared.ErrInvalid) {
		t.Errorf("bad audience: %v", err)
	}
	_, err = w.svc.Preview(w.admin(), appcampaigns.PreviewInput{Audience: everyone, Template: shared.ID{0x99}})
	var ve *shared.ValidationError
	if !errors.As(err, &ve) || ve.Fields[0].Field != "templateId" {
		t.Errorf("unknown template: %v", err)
	}
	// With no account the limit is none.
	if err := w.svc.Disconnect(w.owner()); err != nil {
		t.Fatal(err)
	}
	got, _ = w.svc.Preview(w.admin(), appcampaigns.PreviewInput{Audience: everyone})
	if got.MessagingLimit != 0 || got.SendingDays != 1 {
		t.Errorf("no account = %+v", got)
	}
}

func TestCampaign_DraftLifecycle(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.connect(fake.SignupCloud)
	tpl := w.template("Oi {{1}}, chegou.", false)
	other := w.template("Chegou.", true)
	w.customer(phoneMaria, "Maria")
	w.subscribe(phoneMaria)
	if _, err := w.svc.CreateCampaign(w.admin(), appcampaigns.CampaignInput{Name: "", Template: tpl.ID, Audience: everyone}); !errors.Is(err, shared.ErrInvalid) {
		t.Errorf("no name: %v", err)
	}
	if _, err := w.svc.CreateCampaign(w.admin(), appcampaigns.CampaignInput{Name: "x", Template: shared.ID{0x99}, Audience: everyone}); !errors.Is(err, shared.ErrInvalid) {
		t.Errorf("unknown template: %v", err)
	}
	c, err := w.svc.CreateCampaign(w.admin(), appcampaigns.CampaignInput{Name: " Natal ", Template: tpl.ID, Audience: everyone})
	if err != nil || c.Status != campaigns.CampaignDraft || c.Name != "Natal" || c.Version != 1 || c.Preview == nil ||
		c.Preview.Count.Recipients() != 1 || c.Results != nil || c.CreatedBy == nil || c.CreatedBy.Name != "Bia" ||
		c.Template.Name != "Modelo" || c.Template.Preview != "Oi Maria, chegou." {
		t.Fatalf("draft = %+v, %v", c, err)
	}
	recent := campaigns.Audience{Kind: campaigns.AudienceRecentCustomers, Days: 30}
	u, err := w.svc.UpdateCampaign(w.admin(), appcampaigns.UpdateInput{
		ID: c.ID, Version: c.Version, CampaignInput: appcampaigns.CampaignInput{Name: "Páscoa", Template: other.ID, Audience: recent},
	})
	if err != nil || u.Name != "Páscoa" || u.Template.ID != other.ID || u.Audience != recent || u.Version != 2 {
		t.Fatalf("updated = %+v, %v", u, err)
	}
	if _, err := w.svc.UpdateCampaign(w.admin(), appcampaigns.UpdateInput{
		ID: c.ID, Version: 1, CampaignInput: appcampaigns.CampaignInput{Name: "x", Template: other.ID, Audience: recent},
	}); !errors.Is(err, shared.ErrVersionConflict) {
		t.Errorf("old version: %v", err)
	}
	if _, err := w.svc.UpdateCampaign(w.admin(), appcampaigns.UpdateInput{
		ID: c.ID, Version: 2, CampaignInput: appcampaigns.CampaignInput{Name: "", Template: other.ID, Audience: recent},
	}); !errors.Is(err, shared.ErrInvalid) {
		t.Errorf("bad update: %v", err)
	}
	if _, err := w.svc.UpdateCampaign(w.admin(), appcampaigns.UpdateInput{
		ID: c.ID, Version: 2, CampaignInput: appcampaigns.CampaignInput{Name: "x", Template: shared.ID{0x99}, Audience: recent},
	}); !errors.Is(err, shared.ErrInvalid) {
		t.Errorf("update to an unknown template: %v", err)
	}
	if _, err := w.svc.UpdateCampaign(w.admin(), appcampaigns.UpdateInput{ID: shared.ID{0x98}, Version: 1}); !errors.Is(err, appcampaigns.ErrCampaignNotFound) {
		t.Errorf("unknown campaign: %v", err)
	}
	got, err := w.svc.Campaign(w.viewer(), c.ID)
	if err != nil || got.Version != 2 || got.Preview == nil {
		t.Errorf("get = %+v, %v", got, err)
	}
	page, err := w.svc.Campaigns(w.viewer(), "draft", firstPage())
	if err != nil || len(page.Items) != 1 || page.Items[0].Preview != nil {
		t.Errorf("list = %+v, %v", page, err)
	}
	if page, _ := w.svc.Campaigns(w.viewer(), "sent", firstPage()); len(page.Items) != 0 {
		t.Errorf("sent = %+v", page.Items)
	}
	if _, err := w.svc.Campaigns(w.viewer(), "bogus", firstPage()); !errors.Is(err, shared.ErrInvalid) {
		t.Errorf("bad status: %v", err)
	}
	if err := w.svc.DeleteCampaign(w.admin(), c.ID); err != nil {
		t.Fatal(err)
	}
	if err := w.svc.DeleteCampaign(w.admin(), c.ID); err != nil {
		t.Errorf("deleted twice: %v", err)
	}
	if _, err := w.svc.Campaign(w.viewer(), c.ID); !errors.Is(err, appcampaigns.ErrCampaignNotFound) {
		t.Errorf("deleted: %v", err)
	}
}

func TestCampaign_OtherAccountAndDeletedTemplates(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.connect(fake.SignupCloud)
	old := w.template("Chegou.", true)
	gone := w.template("Já era.", false)
	if err := w.svc.DeleteTemplate(w.admin(), gone.ID); err != nil {
		t.Fatal(err)
	}
	w.connect(fake.SignupCoexistence)
	for name, id := range map[string]shared.ID{"other account": old.ID, "deleted": gone.ID} {
		_, err := w.svc.CreateCampaign(w.admin(), appcampaigns.CampaignInput{Name: "x", Template: id, Audience: everyone})
		var ve *shared.ValidationError
		if !errors.As(err, &ve) || ve.Fields[0].Field != "templateId" {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestSendCampaign(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.connect(fake.SignupCloud)
	tpl := w.template("Oi {{1}}, chegou.", true)
	w.customer(phoneMaria, "Maria")
	w.subscribe(phoneMaria)
	w.customer(phoneJoao, "")
	w.subscribe(phoneJoao)
	c, err := w.svc.CreateCampaign(w.admin(), appcampaigns.CampaignInput{Name: "Natal", Template: tpl.ID, Audience: everyone})
	if err != nil {
		t.Fatal(err)
	}
	in := appcampaigns.SendInput{ID: c.ID, Key: key("s1"), Version: c.Version, Expected: 1}
	if _, err := w.svc.SendCampaign(w.admin(), appcampaigns.SendInput{ID: c.ID, Version: 1, Expected: 1}); !errors.Is(err, appcampaigns.ErrIdempotencyKeyRequired) {
		t.Errorf("no key: %v", err)
	}
	wrong := in
	wrong.Expected = 2
	_, err = w.svc.SendCampaign(w.admin(), wrong)
	var changed *appcampaigns.AudienceChangedError
	if !errors.As(err, &changed) || changed.Preview.Count.Recipients() != 1 || changed.Preview.Count.SkippedNoName != 1 || changed.Error() == "" {
		t.Fatalf("audience changed: %v", err)
	}
	v, err := w.svc.SendCampaign(w.admin(), in)
	if err != nil || v.Status != campaigns.CampaignSending || v.Results == nil || v.Results.Count.Recipients() != 1 ||
		v.Results.Waiting != 1 || v.StartedBy == nil || v.Results.CostPerMessage != rate() || v.Preview != nil || v.SentSoFar != 0 {
		t.Fatalf("sent = %+v, %v", v, err)
	}
	again, err := w.svc.SendCampaign(w.admin(), in)
	if err != nil || again.ID != c.ID {
		t.Errorf("replay: %v", err)
	}
	other, _ := w.svc.CreateCampaign(w.admin(), appcampaigns.CampaignInput{Name: "Outra", Template: tpl.ID, Audience: everyone})
	if _, err := w.svc.SendCampaign(w.admin(), appcampaigns.SendInput{ID: other.ID, Key: key("s1"), Version: 1, Expected: 1}); !errors.Is(err, shared.ErrConflict) {
		t.Errorf("a key of another campaign: %v", err)
	}
	if _, err := w.svc.SendCampaign(w.admin(), appcampaigns.SendInput{ID: other.ID, Key: key("s2"), Version: 1, Expected: 1}); !errors.Is(err, appcampaigns.ErrCampaignSending) {
		t.Errorf("a second sending: %v", err)
	}
	if _, err := w.svc.SendCampaign(w.admin(), appcampaigns.SendInput{ID: c.ID, Key: key("s3"), Version: v.Version, Expected: 1}); !isMove(err, appcampaigns.MsgAlreadySent) {
		t.Errorf("sent twice: %v", err)
	}
	if _, err := w.svc.UpdateCampaign(w.admin(), appcampaigns.UpdateInput{ID: c.ID, Version: v.Version,
		CampaignInput: appcampaigns.CampaignInput{Name: "x", Template: tpl.ID, Audience: everyone}}); !isMove(err, appcampaigns.MsgAlreadySent) {
		t.Errorf("update after send: %v", err)
	}
	if err := w.svc.DeleteCampaign(w.admin(), c.ID); !isMove(err, appcampaigns.MsgOnlyDrafts) {
		t.Errorf("delete after send: %v", err)
	}
	if page, _ := w.svc.Campaigns(w.viewer(), "", firstPage()); len(page.Items) != 2 {
		t.Errorf("list = %d", len(page.Items))
	}
}

func isMove(err error, title string) bool {
	var m *appcampaigns.MoveRefusedError
	return errors.As(err, &m) && m.Title == title && errors.Is(err, campaigns.ErrInvalidTransition) && m.Error() != ""
}

func TestSendCampaign_Refusals(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		prep func(w *world, tpl appcampaigns.TemplateView)
		want func(error) bool
	}{
		{"nobody", func(w *world, _ appcampaigns.TemplateView) {
			c, _ := w.open(phoneMaria)
			w.inTx(w.system(storeA), func(ctx context.Context) error {
				_ = c.Close(campaigns.CloseStaff, ana, w.clock.Now())
				return w.consents.Close(ctx, c)
			})
		}, func(err error) bool {
			var ve *shared.ValidationError
			return errors.As(err, &ve) && ve.Fields[0].Message == appcampaigns.MsgNobody
		}},
		{"not approved", func(w *world, tpl appcampaigns.TemplateView) { w.review(tpl.ID, "PAUSED", "") },
			templateRefusal("Este modelo foi pausado pela Meta.")},
		{"no account", func(w *world, _ appcampaigns.TemplateView) { _ = w.svc.Disconnect(w.owner()) },
			func(err error) bool { return errors.Is(err, appcampaigns.ErrNotConnected) }},
		{"no billing", func(w *world, _ appcampaigns.TemplateView) {
			a := w.account()
			info := a.Info()
			no := false
			info.BillingReady = &no
			_ = a.Refresh(info, w.clock.Now())
			w.inTx(w.system(storeA), func(ctx context.Context) error { return w.accounts.Save(ctx, a) })
		}, accountRefusal(campaigns.MsgNoBilling)},
		{"version", nil, func(err error) bool { return errors.Is(err, shared.ErrVersionConflict) }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			w.connect(fake.SignupCloud)
			tpl := w.template("Chegou.", true)
			w.customer(phoneMaria, "Maria")
			w.subscribe(phoneMaria)
			c, err := w.svc.CreateCampaign(w.admin(), appcampaigns.CampaignInput{Name: "N", Template: tpl.ID, Audience: everyone})
			if err != nil {
				t.Fatal(err)
			}
			version := c.Version
			if tt.prep != nil {
				tt.prep(w, tpl)
			} else {
				version = 7
			}
			_, err = w.svc.SendCampaign(w.admin(), appcampaigns.SendInput{ID: c.ID, Key: key("k"), Version: version, Expected: 1})
			if !tt.want(err) {
				t.Errorf("error = %v", err)
			}
			if got := w.campaign(c.ID); got.Status() != campaigns.CampaignDraft {
				t.Errorf("status = %s", got.Status())
			}
		})
	}
}

func templateRefusal(title string) func(error) bool {
	return func(err error) bool {
		var r *campaigns.TemplateRefusal
		return errors.As(err, &r) && r.Title == title
	}
}

func accountRefusal(title string) func(error) bool {
	return func(err error) bool {
		var r *campaigns.AccountRefusal
		return errors.As(err, &r) && r.Title == title
	}
}

func TestCancelCampaign(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.connect(fake.SignupCloud)
	v := w.sending("Oi {{1}}, chegou.", phoneMaria, phoneJoao)
	if _, err := w.svc.CancelCampaign(w.admin(), appcampaigns.CancelInput{ID: v.ID, Version: v.Version + 3}); !errors.Is(err, shared.ErrVersionConflict) {
		t.Errorf("old version: %v", err)
	}
	got, err := w.svc.CancelCampaign(w.admin(), appcampaigns.CancelInput{ID: v.ID, Version: v.Version})
	if err != nil || got.Status != campaigns.CampaignCancelled || got.CancelReason != campaigns.CancelStaff ||
		got.CancelledBy == nil || got.CancelledBy.ID != bia || got.Results.NotSent != 2 || got.Results.Waiting != 0 || got.FinishedAt.IsZero() {
		t.Fatalf("cancelled = %+v, %v", got, err)
	}
	if _, err := w.svc.CancelCampaign(w.admin(), appcampaigns.CancelInput{ID: v.ID, Version: got.Version}); !isMove(err, appcampaigns.MsgOnlySending) {
		t.Errorf("cancel twice: %v", err)
	}
	if _, err := w.svc.CancelCampaign(w.admin(), appcampaigns.CancelInput{ID: shared.ID{0x99}, Version: 1}); !errors.Is(err, appcampaigns.ErrCampaignNotFound) {
		t.Errorf("unknown: %v", err)
	}
	_ = time.Second
	_ = appshared.Scope{}
}
