package campaigns_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	appcampaigns "github.com/bergsantana/encomendo/backend/internal/app/campaigns"
	"github.com/bergsantana/encomendo/backend/internal/app/campaigns/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/campaigns"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

func TestSendDue_SendsAndCompletes(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	if res, err := w.svc.SendDue(w.system(storeA)); err != nil || res != (appcampaigns.SendResult{}) {
		t.Fatalf("nothing sending = %+v, %v", res, err)
	}
	s := w.connect(fake.SignupCloud)
	v := w.sending("Oi {{1}}, chegou.", phoneMaria, phoneJoao)
	res := w.sendAll()
	if res.Sent != 2 {
		t.Fatalf("res = %+v", res)
	}
	sends := w.wa.Sends()
	names := map[string]string{}
	for _, sent := range sends {
		names[sent.Message.To] = sent.Message.FirstName
	}
	if len(sends) != 2 || sends[0].PhoneNumberID != s.PhoneNumberID || names[phoneMaria] != "Maria" || names[phoneJoao] != "João" ||
		sends[0].Message.TemplateName != w.storedTemplate(v.Template.ID).MetaName() {
		t.Errorf("sends = %+v", sends)
	}
	if c := w.campaign(v.ID); c.Status() != campaigns.CampaignSent || c.FinishedAt().IsZero() {
		t.Errorf("campaign = %s", c.Status())
	}
	got, _ := w.svc.Campaign(w.viewer(), v.ID)
	if got.Results.Sent != 2 || got.Results.Waiting != 0 || got.SentSoFar != 0 {
		t.Errorf("results = %+v, sentSoFar %d", got.Results, got.SentSoFar)
	}
	if _, err := w.svc.SendDue(w.owner()); err == nil {
		t.Error("a staff scope sent")
	}
	if res, err := w.build(nil).SendDue(w.system(storeA)); err != nil || res.Sent != 0 {
		t.Errorf("off = %+v, %v", res, err)
	}
}

func TestSendDue_NoNameTemplateSendsNoName(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.connect(fake.SignupCloud)
	w.sending("Chegou o Natal.", phoneMaria)
	w.sendAll()
	if sends := w.wa.Sends(); len(sends) != 1 || sends[0].Message.FirstName != "" {
		t.Errorf("sends = %+v", sends)
	}
}

func TestSendDue_Window(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.connect(fake.SignupCloud)
	v := w.sending("Oi {{1}}, chegou.", phoneMaria)
	w.clock.Set(time.Date(2026, 12, 5, 0, 30, 0, 0, time.UTC)) // 21h30 in São Paulo
	if res := w.sendAll(); res.Held != string(campaigns.WaitWindow) || res.Sent != 0 {
		t.Fatalf("res = %+v", res)
	}
	c := w.campaign(v.ID)
	nine := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	if c.WaitReason() != campaigns.WaitWindow || !c.NextSendAt().Equal(nine) {
		t.Errorf("wait = %s %v", c.WaitReason(), c.NextSendAt())
	}
	got, _ := w.svc.Campaign(w.viewer(), v.ID)
	if got.WaitReason != campaigns.WaitWindow || !got.NextSendAt.Equal(nine) {
		t.Errorf("view = %+v", got)
	}
	w.clock.Advance(time.Hour)
	if res := w.sendAll(); res.Held != string(campaigns.WaitWindow) {
		t.Errorf("before 9h = %+v", res)
	}
	w.clock.Set(nine)
	if res := w.sendAll(); res.Sent != 1 {
		t.Errorf("at 9h = %+v", res)
	}
}

func TestSendDue_DailyLimit(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	s := w.connect(fake.SignupCloud)
	facts := appcampaigns.AccountFacts{Info: campaigns.NumberInfo{Phone: s.Phone, NameStatus: campaigns.NameApproved, MessagingLimit: 2}}
	w.wa.SetFacts(s.PhoneNumberID, facts)
	if err := w.svc.RefreshAccount(w.system(storeA)); err != nil {
		t.Fatal(err)
	}
	people := []string{"5511911110001", "5511911110002", "5511911110003"}
	v := w.sending("Oi {{1}}, chegou.", people...)
	first := w.clock.Now()
	if res := w.sendAll(); res.Sent != 2 {
		t.Fatalf("first = %+v", res)
	}
	got, _ := w.svc.Campaign(w.viewer(), v.ID)
	if got.SentSoFar != 2 || got.Status != campaigns.CampaignSending {
		t.Errorf("sentSoFar = %d", got.SentSoFar)
	}
	w.clock.Advance(time.Minute)
	if res := w.sendAll(); res.Held != string(campaigns.WaitDailyLimit) {
		t.Fatalf("second = %+v", res)
	}
	c := w.campaign(v.ID)
	if c.WaitReason() != campaigns.WaitDailyLimit || !c.NextSendAt().Equal(first.Add(24*time.Hour)) {
		t.Errorf("wait = %s %v", c.WaitReason(), c.NextSendAt())
	}
	if res := w.sendAll(); res.Held != string(campaigns.WaitDailyLimit) {
		t.Errorf("waiting = %+v", res)
	}
	w.clock.Set(first.Add(24 * time.Hour))
	if res := w.sendAll(); res.Sent != 1 {
		t.Errorf("next day = %+v", res)
	}
	if c := w.campaign(v.ID); c.Status() != campaigns.CampaignSent || c.WaitReason() != campaigns.WaitNone {
		t.Errorf("campaign = %s %s", c.Status(), c.WaitReason())
	}
}

func TestSendDue_PersonRefusals(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.connect(fake.SignupCloud)
	v := w.sending("Oi {{1}}, chegou.", fake.PhoneNotOnWhatsApp, fake.PhoneStoppedOffers, fake.PhonePersonLimit, phoneMaria)
	if res := w.sendAll(); res.Sent != 1 || res.Failed != 3 {
		t.Fatalf("res = %+v", res)
	}
	got, _ := w.svc.Campaign(w.viewer(), v.ID)
	f := got.Results.Failures
	if f.NotOnWhatsApp != 1 || f.StoppedOffers != 1 || f.MetaLimit != 1 || got.Status != campaigns.CampaignSent {
		t.Errorf("failures = %+v", f)
	}
	if _, found := w.open(fake.PhoneStoppedOffers); found {
		t.Error("stopped offers left the aceite open")
	}
}

func TestSendDue_ClosedAceiteIsNotSent(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.connect(fake.SignupCloud)
	v := w.sending("Oi {{1}}, chegou.", phoneMaria, phoneJoao)
	if _, err := w.svc.SetCustomerNews(w.staff(), custA, false); err != nil {
		t.Fatal(err)
	}
	if res := w.sendAll(); res.Sent != 1 || res.Skipped != 1 {
		t.Fatalf("res = %+v", res)
	}
	if r := w.recipientOf(v.ID, phoneMaria); r.State != campaigns.RecipientNotSent {
		t.Errorf("maria = %s", r.State)
	}
}

func TestSendDue_LostAnswerIsNeverRetried(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.connect(fake.SignupCloud)
	v := w.sending("Oi {{1}}, chegou.", phoneMaria)
	w.wa.Fail("SendMarketing", appcampaigns.ErrWhatsAppUnavailable, false)
	if res := w.sendAll(); res.Failed != 1 {
		t.Fatalf("res = %+v", res)
	}
	r := w.recipientOf(v.ID, phoneMaria)
	if r.State != campaigns.RecipientFailed || r.Failure != campaigns.FailureOther {
		t.Errorf("recipient = %+v", r)
	}
	w.sendAll()
	if w.wa.Calls("SendMarketing") != 1 {
		t.Errorf("sent %d times", w.wa.Calls("SendMarketing"))
	}
	if c := w.campaign(v.ID); c.Status() != campaigns.CampaignSent {
		t.Errorf("campaign = %s", c.Status())
	}
}

func TestSendDue_OtherRefusalFails(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.connect(fake.SignupCloud)
	v := w.sending("Oi {{1}}, chegou.", phoneMaria)
	w.wa.Fail("SendMarketing", &appcampaigns.Refusal{Code: 100}, false)
	w.sendAll()
	if r := w.recipientOf(v.ID, phoneMaria); r.State != campaigns.RecipientFailed || r.Failure != campaigns.FailureOther {
		t.Errorf("recipient = %+v", r)
	}
}

func TestSendDue_BusyReleases(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.connect(fake.SignupCloud)
	v := w.sending("Oi {{1}}, chegou.", phoneMaria, phoneJoao)
	w.wa.Fail("SendMarketing", appcampaigns.ErrWhatsAppBusy, false)
	if res := w.sendAll(); res.Held != "busy" || res.Sent != 0 {
		t.Fatalf("res = %+v", res)
	}
	for _, p := range []string{phoneMaria, phoneJoao} {
		if r := w.recipientOf(v.ID, p); r.State != campaigns.RecipientQueued {
			t.Errorf("%s = %s", p, r.State)
		}
	}
	if res := w.sendAll(); res.Sent != 2 {
		t.Errorf("next round = %+v", res)
	}
}

func TestSendDue_Unauthorized(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.connect(fake.SignupCloud)
	v := w.sending("Oi {{1}}, chegou.", phoneMaria)
	w.wa.Fail("SendMarketing", appcampaigns.ErrWhatsAppUnauthorized, false)
	if res := w.sendAll(); res.Held != string(campaigns.IssueWhatsAppReconnect) {
		t.Fatalf("res = %+v", res)
	}
	if a := w.account(); a.State() != campaigns.AccountNeedsReconnect {
		t.Errorf("account = %s", a.State())
	}
	if r := w.recipientOf(v.ID, phoneMaria); r.State != campaigns.RecipientQueued {
		t.Errorf("recipient = %s", r.State)
	}
	if res := w.sendAll(); res.Held != string(campaigns.IssueWhatsAppReconnect) {
		t.Errorf("held = %+v", res)
	}
	if c := w.campaign(v.ID); c.Issue() != campaigns.IssueWhatsAppReconnect {
		t.Errorf("issue = %s", c.Issue())
	}
}

func TestSendDue_BillingHoldsAndResumes(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	s := w.connect(fake.SignupCloud)
	v := w.sending("Oi {{1}}, chegou.", phoneMaria)
	no := false
	w.wa.SetBilling(s.WABAID, &no)
	if res := w.sendAll(); res.Held != string(campaigns.IssueBilling) {
		t.Fatalf("refused for billing = %+v", res)
	}
	if c := w.campaign(v.ID); c.Issue() != campaigns.IssueBilling {
		t.Errorf("issue = %s", c.Issue())
	}
	if err := w.svc.RefreshAccount(w.system(storeA)); err != nil {
		t.Fatal(err)
	}
	if res := w.sendAll(); res.Held != string(campaigns.IssueBilling) || w.wa.Calls("SendMarketing") != 1 {
		t.Errorf("held by the account = %+v, %d sends", res, w.wa.Calls("SendMarketing"))
	}
	yes := true
	w.wa.SetBilling(s.WABAID, &yes)
	if err := w.svc.RefreshAccount(w.system(storeA)); err != nil {
		t.Fatal(err)
	}
	if res := w.sendAll(); res.Sent != 1 {
		t.Errorf("resumed = %+v", res)
	}
	if c := w.campaign(v.ID); c.Issue() != campaigns.IssueNone || c.Status() != campaigns.CampaignSent {
		t.Errorf("campaign = %s %s", c.Status(), c.Issue())
	}
}

func TestSendDue_TemplateRefusals(t *testing.T) {
	t.Parallel()
	for _, kind := range []appcampaigns.SendRefusalKind{
		appcampaigns.RefusedTemplatePaused, appcampaigns.RefusedTemplateDisabled, appcampaigns.RefusedDailyLimit,
	} {
		t.Run(string(kind), func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			w.connect(fake.SignupCloud)
			v := w.sending("Oi {{1}}, chegou.", phoneMaria, phoneJoao)
			w.wa.Fail("SendMarketing", &appcampaigns.SendRefusal{Kind: kind}, false)
			now := w.clock.Now()
			res := w.sendAll()
			c := w.campaign(v.ID)
			switch kind {
			case appcampaigns.RefusedTemplatePaused:
				if c.Issue() != campaigns.IssueTemplatePaused {
					t.Errorf("issue = %s", c.Issue())
				}
			case appcampaigns.RefusedTemplateDisabled:
				if c.Status() != campaigns.CampaignCancelled || c.CancelReason() != campaigns.CancelTemplateDisabled {
					t.Errorf("campaign = %s %s", c.Status(), c.CancelReason())
				}
			case appcampaigns.RefusedDailyLimit:
				if c.WaitReason() != campaigns.WaitDailyLimit || !c.NextSendAt().Equal(now.Add(24*time.Hour)) {
					t.Errorf("wait = %s %v", c.WaitReason(), c.NextSendAt())
				}
			}
			if res.Held != string(kind) && res.Held != string(campaigns.IssueTemplatePaused) {
				t.Errorf("held = %q", res.Held)
			}
		})
	}
}

func TestSendDue_DisabledOrOtherAccount(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.connect(fake.SignupCloud)
	v := w.sending("Oi {{1}}, chegou.", phoneMaria)
	// Disabled at Meta, read by the sender before the webhook arrives.
	tpl := w.storedTemplate(v.Template.ID)
	w.inTx(w.system(storeA), func(ctx context.Context) error {
		if err := tpl.ApplyStatus(campaigns.TemplateDisabled, "", w.clock.Now()); err != nil {
			return err
		}
		return w.templates.Update(ctx, tpl)
	})
	if res := w.sendAll(); res.Held != "cancelled" {
		t.Errorf("res = %+v", res)
	}
	if c := w.campaign(v.ID); c.CancelReason() != campaigns.CancelTemplateDisabled {
		t.Errorf("campaign = %s", c.CancelReason())
	}
	w2 := newWorld(t)
	w2.connect(fake.SignupCloud)
	v2 := w2.sending("Oi {{1}}, chegou.", phoneMaria)
	w2.inTx(w2.system(storeA), func(ctx context.Context) error { return w2.accounts.Delete(ctx) })
	if res := w2.sendAll(); res.Held != "cancelled" {
		t.Errorf("no account = %+v", res)
	}
	if c := w2.campaign(v2.ID); c.CancelReason() != campaigns.CancelWhatsAppDisconnected {
		t.Errorf("campaign = %s", c.CancelReason())
	}
}

func TestSendDue_StaleClaimsFail(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.connect(fake.SignupCloud)
	v := w.sending("Oi {{1}}, chegou.", phoneMaria, phoneJoao)
	var claims []appcampaigns.Claim
	w.inTx(w.system(storeA), func(ctx context.Context) error {
		var err error
		claims, err = w.recipients.Claim(ctx, v.ID, 1, w.clock.Now())
		return err
	})
	w.clock.Advance(campaigns.ClaimTimeout + time.Second)
	if res := w.sendAll(); res.Sent != 1 {
		t.Fatalf("res = %+v", res)
	}
	if r := w.recipientOf(v.ID, claims[0].Phone); r.State != campaigns.RecipientFailed || r.Failure != campaigns.FailureOther {
		t.Errorf("stale claim = %+v", r)
	}
	if w.wa.Calls("SendMarketing") != 1 {
		t.Errorf("a lost claim was sent again: %d", w.wa.Calls("SendMarketing"))
	}
}

func TestSendDue_BatchAndStoreErrors(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.connect(fake.SignupCloud)
	people := make([]string, 0, appcampaigns.SendBatch+5)
	for i := range appcampaigns.SendBatch + 5 {
		people = append(people, fmt.Sprintf("55119%08d", 10000000+i))
	}
	s := w.account()
	facts := appcampaigns.AccountFacts{Info: campaigns.NumberInfo{Phone: s.Info().Phone, NameStatus: campaigns.NameApproved}}
	w.wa.SetFacts(s.PhoneNumberID(), facts)
	if err := w.svc.RefreshAccount(w.system(storeA)); err != nil {
		t.Fatal(err)
	}
	v := w.sending("Chegou o Natal.", people...)
	if res := w.sendAll(); res.Sent != appcampaigns.SendBatch {
		t.Fatalf("first batch = %+v", res)
	}
	if c := w.campaign(v.ID); c.Status() != campaigns.CampaignSending {
		t.Errorf("campaign = %s", c.Status())
	}
	w.store.err = errors.New("db")
	if _, err := w.svc.SendDue(w.system(storeA)); err == nil {
		t.Error("an unreadable time zone sent")
	}
	w.store.err = nil
	if res := w.sendAll(); res.Sent != 5 {
		t.Errorf("second batch = %+v", res)
	}
	_ = shared.ID{}
}

func TestEraseRecipients(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.connect(fake.SignupCloud)
	v := w.sending("Oi {{1}}, chegou.", phoneMaria)
	w.sendAll()
	if n, err := w.svc.EraseRecipients(w.system(storeA)); err != nil || n != 0 {
		t.Fatalf("too soon = %d, %v", n, err)
	}
	w.clock.Advance(campaigns.RecipientsKeptFor + time.Hour)
	if n, err := w.svc.EraseRecipients(w.system(storeA)); err != nil || n != 1 {
		t.Fatalf("erased = %d, %v", n, err)
	}
	for _, r := range w.recipients.All(storeA, v.ID) {
		if r.Phone != "" || r.FirstName != "" || r.ErasedAt.IsZero() {
			t.Errorf("recipient = %+v", r)
		}
	}
	got, _ := w.svc.Campaign(w.viewer(), v.ID)
	if got.Results.Sent != 1 {
		t.Errorf("the counts went with the people: %+v", got.Results)
	}
	if _, err := w.svc.EraseRecipients(w.owner()); err == nil {
		t.Error("a staff scope erased")
	}
}
