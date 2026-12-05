package campaigns_test

import (
	"errors"
	"testing"
	"time"

	appcampaigns "github.com/bergsantana/encomendo/backend/internal/app/campaigns"
	"github.com/bergsantana/encomendo/backend/internal/app/campaigns/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/campaigns"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// sendAll runs the sender for storeA and fails the test on an error.
func (w *world) sendAll() appcampaigns.SendResult {
	w.t.Helper()
	res, err := w.svc.SendDue(w.system(storeA))
	if err != nil {
		w.t.Fatal(err)
	}
	return res
}

func (w *world) apply() appcampaigns.ApplyResult {
	w.t.Helper()
	res, err := w.svc.ApplyEvents(w.system(storeA))
	if err != nil {
		w.t.Fatal(err)
	}
	return res
}

func (w *world) recipientOf(campaign shared.ID, phone string) fake.Recipient {
	w.t.Helper()
	for _, r := range w.recipients.All(storeA, campaign) {
		if r.Phone == phone {
			return r
		}
	}
	w.t.Fatalf("no recipient %s", phone)
	return fake.Recipient{}
}

func TestApplyEvents_Statuses(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	s := w.connect(fake.SignupCloud)
	v := w.sending("Oi {{1}}, chegou.", phoneMaria, phoneJoao, "5511988887777")
	if res := w.sendAll(); res.Sent != 3 {
		t.Fatalf("sent = %+v", res)
	}
	maria, joao := w.recipientOf(v.ID, phoneMaria), w.recipientOf(v.ID, phoneJoao)
	third := w.recipientOf(v.ID, "5511988887777")
	at := w.clock.Now()
	for _, c := range []appcampaigns.Change{
		{Kind: appcampaigns.EventMessageStatus, RefID: maria.MessageID, Status: "sent"},
		{Kind: appcampaigns.EventMessageStatus, RefID: maria.MessageID, Status: "read"},
		{Kind: appcampaigns.EventMessageStatus, RefID: maria.MessageID, Status: "delivered"},
		{Kind: appcampaigns.EventMessageStatus, RefID: joao.MessageID, Status: "failed", ErrorCode: 131050},
		{Kind: appcampaigns.EventMessageStatus, RefID: third.MessageID, Status: "failed", ErrorCode: 131026},
		{Kind: appcampaigns.EventMessageStatus, RefID: "wamid.unknown", Status: "delivered"},
		{Kind: appcampaigns.EventMessageStatus, RefID: maria.MessageID, Status: "deleted"},
		{Kind: appcampaigns.EventQuality, RefID: s.Phone},
	} {
		c.WABAID, c.OccurredAt = s.WABAID, at
		w.webhook(c)
		at = at.Add(time.Second)
	}
	if res := w.apply(); res.Applied != 8 || res.Failed != 0 {
		t.Errorf("apply = %+v", res)
	}
	if r := w.recipientOf(v.ID, phoneMaria); r.State != campaigns.RecipientRead {
		t.Errorf("maria = %s", r.State)
	}
	if _, found := w.open(phoneJoao); found {
		t.Error("stopped offers left the aceite open")
	}
	got, _ := w.svc.Campaign(w.viewer(), v.ID)
	r := got.Results
	if r.Sent != 1 || r.Delivered != 1 || r.Read != 1 || r.Failed != 2 || r.Failures.StoppedOffers != 1 ||
		r.Failures.NotOnWhatsApp != 1 || r.EstimatedCost.Cents() != 32 || got.Status != campaigns.CampaignSent {
		t.Errorf("results = %+v (%s)", r, got.Status)
	}
	if _, err := w.svc.ApplyEvents(w.owner()); err == nil {
		t.Error("a staff scope applied events")
	}
	d := w.deps(w.wa)
	d.Events = nil
	svc, _ := appcampaigns.NewService(d)
	if _, err := svc.ApplyEvents(w.system(storeA)); err == nil {
		t.Error("no Events port applied events")
	}
}

func TestApplyEvents_FailedCodes(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	s := w.connect(fake.SignupCloud)
	v := w.sending("Chegou o Natal.", phoneMaria, phoneJoao)
	w.sendAll()
	for phone, code := range map[string]int{phoneMaria: 131049, phoneJoao: 1} {
		w.webhook(appcampaigns.Change{
			WABAID: s.WABAID, Kind: appcampaigns.EventMessageStatus, RefID: w.recipientOf(v.ID, phone).MessageID,
			Status: "failed", ErrorCode: code, OccurredAt: w.clock.Now(),
		})
	}
	w.apply()
	got, _ := w.svc.Campaign(w.viewer(), v.ID)
	if got.Results.Failures.MetaLimit != 1 || got.Results.Failures.Other != 1 {
		t.Errorf("failures = %+v", got.Results.Failures)
	}
}

func TestApplyEvents_Reviews(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.connect(fake.SignupCloud)
	pending := w.template("Chegou.", false)
	w.review(pending.ID, "REJECTED", "Texto fora da política.")
	got := w.storedTemplate(pending.ID)
	if got.Status() != campaigns.TemplateRejected || got.RejectionReason() != "Texto fora da política." {
		t.Errorf("rejected = %s %q", got.Status(), got.RejectionReason())
	}
	w.review(pending.ID, "APPROVED", "")
	w.review(pending.ID, "FLAGGED", "")
	if got := w.storedTemplate(pending.ID); got.Status() != campaigns.TemplateRejected {
		t.Errorf("a late review moved a rejected template: %s", got.Status())
	}
	v := w.sending("Oi {{1}}, chegou.", phoneMaria)
	w.review(v.Template.ID, "PAUSED", "Qualidade baixa.")
	if res := w.sendAll(); res.Held != string(campaigns.IssueTemplatePaused) {
		t.Errorf("paused: %+v", res)
	}
	if c := w.campaign(v.ID); c.Issue() != campaigns.IssueTemplatePaused || c.Status() != campaigns.CampaignSending {
		t.Errorf("paused campaign = %s %s", c.Status(), c.Issue())
	}
	w.review(v.Template.ID, "DISABLED", "")
	c := w.campaign(v.ID)
	if c.Status() != campaigns.CampaignCancelled || c.CancelReason() != campaigns.CancelTemplateDisabled {
		t.Errorf("disabled = %s %s", c.Status(), c.CancelReason())
	}
	// A review of a template Encomendo does not know changes nothing.
	w.webhook(appcampaigns.Change{
		WABAID: w.account().WABAID(), Kind: appcampaigns.EventTemplateStatus, RefID: "1079999", Status: "APPROVED",
		OccurredAt: w.clock.Now(),
	})
	if res := w.apply(); res.Applied != 1 {
		t.Errorf("unknown template = %+v", res)
	}
}

func TestApplyEvents_Stops(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	s := w.connect(fake.SignupCloud)
	v := w.sending("Oi {{1}}, chegou.", phoneMaria, phoneJoao)
	w.sendAll()
	w.clock.Advance(time.Hour)
	// WhatsApp names Maria without the ninth digit.
	w.webhook(appcampaigns.Change{WABAID: s.WABAID, Kind: appcampaigns.EventStop, RefID: "wamid.in1", From: "551999998888", OccurredAt: w.clock.Now()})
	// A stop from before João's aceite was given: he said yes since.
	w.webhook(appcampaigns.Change{WABAID: s.WABAID, Kind: appcampaigns.EventStop, RefID: "wamid.in2", From: phoneJoao, OccurredAt: start.Add(-time.Hour)})
	// A stop from a number with no aceite.
	w.webhook(appcampaigns.Change{WABAID: s.WABAID, Kind: appcampaigns.EventStop, RefID: "wamid.in3", From: "5511977776666", OccurredAt: w.clock.Now()})
	if res := w.apply(); res.Applied != 3 {
		t.Errorf("apply = %+v", res)
	}
	if _, found := w.open(phoneMaria); found {
		t.Error("the stop left Maria's aceite open")
	}
	if _, found := w.open(phoneJoao); !found {
		t.Error("an old stop closed João's new aceite")
	}
	got, _ := w.svc.Campaign(w.viewer(), v.ID)
	if got.Results.Stops != 1 {
		t.Errorf("stops = %d", got.Results.Stops)
	}
	v2, _ := w.svc.CustomerNews(w.viewer(), custA)
	if len(v2.History) != 1 || v2.History[0].CloseSource != campaigns.CloseReplyStop || v2.History[0].ClosedBy != nil {
		t.Errorf("history = %+v", v2.History)
	}
}

func TestApplyEvents_RefusedChangeFails(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	s := w.connect(fake.SignupCloud)
	w.webhook(appcampaigns.Change{WABAID: s.WABAID, Kind: appcampaigns.EventStop, RefID: "wamid.bad", From: "12345", OccurredAt: w.clock.Now()})
	res := w.apply()
	if res.Failed != 1 || res.Applied != 0 {
		t.Errorf("apply = %+v", res)
	}
	if res := w.apply(); res.Applied+res.Failed != 0 {
		t.Errorf("a failed event came back: %+v", res)
	}
	_ = errors.New
}
