package campaigns_test

import (
	"context"
	"errors"
	"testing"
	"time"

	appcampaigns "github.com/bergsantana/encomendo/backend/internal/app/campaigns"
	"github.com/bergsantana/encomendo/backend/internal/app/campaigns/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/billing"
	"github.com/bergsantana/encomendo/backend/internal/domain/campaigns"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Every staff use case of Campanhas asks the plan right after authorizing,
// and a plan without it (Básico, an unpaid store) is refused with
// billing.ErrFeatureNotInPlan, 403 plan_feature_unavailable (ADR 0049
// section 9). Marking an aceite is one of them.
func TestStaffUseCases_RefusedWithoutCampanhasInThePlan(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.connect(fake.SignupCloud)
	tpl := w.template("Chegou.", true)
	w.plan.Remove(storeA, billing.FeatureCampaigns)
	owner, admin, staff := w.owner(), w.admin(), w.staff()
	other := shared.ID{0x99}
	for name, call := range map[string]func() error{
		"StartSignup":    func() error { _, err := w.svc.StartSignup(owner); return err },
		"CompleteSignup": func() error { _, err := w.svc.CompleteSignup(owner, appcampaigns.SignupInput{}); return err },
		"Account":        func() error { _, err := w.svc.Account(admin); return err },
		"Templates":      func() error { _, err := w.svc.Templates(admin); return err },
		"CreateTemplate": func() error {
			_, err := w.svc.CreateTemplate(admin, appcampaigns.NewTemplateInput{})
			return err
		},
		"DeleteTemplate": func() error { return w.svc.DeleteTemplate(admin, tpl.ID) },
		"Campaigns":      func() error { _, err := w.svc.Campaigns(admin, "", firstPage()); return err },
		"Campaign":       func() error { _, err := w.svc.Campaign(admin, other); return err },
		"Preview":        func() error { _, err := w.svc.Preview(admin, appcampaigns.PreviewInput{}); return err },
		"CreateCampaign": func() error {
			_, err := w.svc.CreateCampaign(admin, appcampaigns.CampaignInput{Name: "N", Template: tpl.ID, Audience: everyone})
			return err
		},
		"UpdateCampaign": func() error { _, err := w.svc.UpdateCampaign(admin, appcampaigns.UpdateInput{ID: other}); return err },
		"DeleteCampaign": func() error { return w.svc.DeleteCampaign(admin, other) },
		"SendCampaign":   func() error { _, err := w.svc.SendCampaign(admin, appcampaigns.SendInput{ID: other}); return err },
		"CancelCampaign": func() error { _, err := w.svc.CancelCampaign(admin, appcampaigns.CancelInput{ID: other}); return err },
		"SetCustomerNews yes": func() error {
			_, err := w.svc.SetCustomerNews(staff, custA, true)
			return err
		},
		"SetLeadNews yes": func() error { _, err := w.svc.SetLeadNews(staff, leadA, true); return err },
	} {
		if err := call(); !errors.Is(err, billing.ErrFeatureNotInPlan) {
			t.Errorf("%s on Básico: %v, want ErrFeatureNotInPlan", name, err)
		}
	}
	if _, found := w.open(phoneMaria); found {
		t.Error("a refused yes opened an aceite")
	}
	if _, err := w.svc.Account(w.viewer()); !errors.Is(err, shared.ErrForbidden) {
		t.Errorf("a viewer still gets the plain 403 first: %v", err)
	}
	w.plan.Restore(storeA)
	if _, err := w.svc.Templates(admin); err != nil {
		t.Errorf("Templates after the upgrade: %v", err)
	}
}

// Reading an aceite and "Parar de enviar" always work, whatever the plan,
// and so do the stops WhatsApp reports (LGPD, ADR 0049 section 9).
func TestAceites_StopAlwaysWorks(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	s := w.connect(fake.SignupCloud)
	if _, err := w.svc.SetCustomerNews(w.staff(), custA, true); err != nil {
		t.Fatal(err)
	}
	if _, err := w.svc.SetLeadNews(w.staff(), leadA, true); err != nil {
		t.Fatal(err)
	}
	w.subscribe(phoneJoao)
	w.plan.Remove(storeA)
	if v, err := w.svc.CustomerNews(w.viewer(), custA); err != nil || !v.Subscribed {
		t.Errorf("CustomerNews on Básico = %+v, %v", v, err)
	}
	if v, err := w.svc.SetCustomerNews(w.staff(), custA, false); err != nil || v.Subscribed {
		t.Errorf("Parar de enviar on Básico = %+v, %v", v, err)
	}
	if v, err := w.svc.LeadNews(w.viewer(), leadA); err != nil || !v.Subscribed {
		t.Errorf("LeadNews on Básico = %+v, %v", v, err)
	}
	if v, err := w.svc.SetLeadNews(w.staff(), leadA, false); err != nil || v.Subscribed {
		t.Errorf("the lead's Parar de enviar on Básico = %+v, %v", v, err)
	}
	w.clock.Advance(time.Minute)
	w.webhook(appcampaigns.Change{WABAID: s.WABAID, Kind: appcampaigns.EventStop, RefID: "wamid.stop", From: phoneJoao, OccurredAt: w.clock.Now()})
	if res := w.apply(); res.Applied != 1 {
		t.Errorf("apply on Básico = %+v", res)
	}
	if _, found := w.open(phoneJoao); found {
		t.Error("WhatsApp's stop left the aceite open on Básico")
	}
}

// The store page asks nothing, and opens no aceite at Finalizar, when the
// plan lacks Campanhas: store_plan() decides, in the page's own scope.
func TestStorePage_AsksNothingWithoutCampanhasInThePlan(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.connect(fake.SignupCloud)
	page := w.page(storeA)
	if asks, err := w.svc.AsksNow(page); err != nil || !asks {
		t.Fatalf("AsksNow with Campanhas = %v, %v", asks, err)
	}
	w.plan.Remove(storeA, billing.FeatureCampaigns)
	if asks, err := w.svc.AsksNow(page); err != nil || asks {
		t.Errorf("AsksNow on Básico = %v, %v; want false", asks, err)
	}
	in := appcampaigns.OrderConsent{Order: shared.OrderID{0x0d}, Number: 231, Phone: phoneMaria, At: start}
	w.inTx(page, func(ctx context.Context) error { return w.svc.OpenFromOrder(ctx, in) })
	if _, found := w.open(phoneMaria); found {
		t.Error("Finalizar opened an aceite on Básico")
	}
	w.plan.Fail(errors.New("boom"))
	if _, err := w.svc.AsksNow(page); err == nil {
		t.Error("a plan that cannot be read answered")
	}
}

// The send is a system path the plan gates too: a sending campaign the
// event missed is cancelled at its next round, and nobody is sent.
func TestSendDue_CancelsWithoutCampanhasInThePlan(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.connect(fake.SignupCloud)
	v := w.sending("Oi {{1}}, chegou.", phoneMaria, phoneJoao)
	w.plan.Remove(storeA, billing.FeatureCampaigns)
	res := w.sendAll()
	if res.Sent != 0 || res.Held != "cancelled" || len(w.wa.Sends()) != 0 {
		t.Fatalf("SendDue on Básico = %+v, %d sends", res, len(w.wa.Sends()))
	}
	if c := w.campaign(v.ID); c.Status() != campaigns.CampaignCancelled || c.CancelReason() != campaigns.CancelPlan {
		t.Errorf("campaign = %s (%s)", c.Status(), c.CancelReason())
	}
	if got, _ := w.svc.SendDue(w.system(storeA)); got != (appcampaigns.SendResult{}) {
		t.Errorf("the next round = %+v", got)
	}
}

// When features go, the worker cancels the store's sending campaign with
// the cause, its people never sent; a replay, or a store with none, does
// nothing (ADR 0049 section 9, C13).
func TestCancelForPlan(t *testing.T) {
	t.Parallel()
	for _, reason := range []campaigns.CancelReason{campaigns.CancelPlan, campaigns.CancelStoreSuspended} {
		t.Run(string(reason), func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			if done, err := w.svc.CancelForPlan(w.system(storeA), reason); err != nil || done {
				t.Fatalf("nothing sending = %v, %v", done, err)
			}
			w.connect(fake.SignupCloud)
			v := w.sending("Oi {{1}}, chegou.", phoneMaria, phoneJoao)
			done, err := w.svc.CancelForPlan(w.system(storeA), reason)
			if err != nil || !done {
				t.Fatalf("CancelForPlan = %v, %v", done, err)
			}
			c := w.campaign(v.ID)
			if c.Status() != campaigns.CampaignCancelled || c.CancelReason() != reason || !c.CancelledBy().IsZero() {
				t.Errorf("campaign = %s (%s) by %v", c.Status(), c.CancelReason(), c.CancelledBy())
			}
			if again, err := w.svc.CancelForPlan(w.system(storeA), reason); err != nil || again {
				t.Errorf("a replay = %v, %v", again, err)
			}
			if res := w.sendAll(); res.Sent != 0 || len(w.wa.Sends()) != 0 {
				t.Errorf("sent after the cancel: %+v", res)
			}
			if got, _ := w.svc.Campaign(w.viewer(), v.ID); got.Results.Waiting != 0 {
				t.Errorf("people still waiting: %+v", got.Results)
			}
		})
	}
}

func TestCancelForPlan_TheWorkersOnly(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	if _, err := w.svc.CancelForPlan(w.owner(), campaigns.CancelPlan); !errors.Is(err, shared.ErrForbidden) {
		t.Errorf("as the owner: %v", err)
	}
	if _, err := w.svc.CancelForPlan(w.system(storeA), campaigns.CancelStaff); !errors.Is(err, shared.ErrInvalid) {
		t.Errorf("another reason: %v", err)
	}
}

// "Desconectar" the WhatsApp works whatever the plan, so a store that lost
// Campanhas can take its number back (ADR 0049 section 9). The permission
// is still checked.
func TestDisconnect_WorksWithoutCampanhasInThePlan(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.connect(fake.SignupCloud)
	w.plan.Remove(storeA)
	if err := w.svc.Disconnect(w.admin()); !errors.Is(err, shared.ErrForbidden) || errors.Is(err, billing.ErrFeatureNotInPlan) {
		t.Errorf("an admin's Disconnect: %v, want the plain 403", err)
	}
	if err := w.svc.Disconnect(w.owner()); err != nil {
		t.Fatalf("Disconnect on Básico: %v", err)
	}
	w.plan.Restore(storeA)
	if v, err := w.svc.Account(w.owner()); err != nil || v.State != appcampaigns.AccountNone {
		t.Errorf("after Disconnect: %+v, %v; want no account", v, err)
	}
}
