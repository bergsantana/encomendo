package campaigns_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	appcampaigns "github.com/bergsantana/encomendo/backend/internal/app/campaigns"
	"github.com/bergsantana/encomendo/backend/internal/app/campaigns/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/campaigns"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

func TestErrors_MatchTheirSentinels(t *testing.T) {
	t.Parallel()
	tests := []struct {
		err  error
		want error
	}{
		{&appcampaigns.SendRefusal{Kind: appcampaigns.RefusedBilling, Code: 131042}, shared.ErrInvalid},
		{&appcampaigns.Refusal{Code: 100}, shared.ErrInvalid},
		{&appcampaigns.TemplateInUseError{}, shared.ErrConflict},
		{&appcampaigns.AudienceChangedError{}, shared.ErrConflict},
		{&appcampaigns.MoveRefusedError{Title: "x"}, campaigns.ErrInvalidTransition},
		{&appcampaigns.ProviderRefusedError{Title: "x", Err: appcampaigns.ErrWhatsAppUnauthorized}, appcampaigns.ErrWhatsAppUnauthorized},
		{appcampaigns.ErrWhatsAppBusy, shared.ErrUnavailable},
		{appcampaigns.ErrNumberTaken, shared.ErrInvalid},
	}
	for _, tt := range tests {
		if !errors.Is(tt.err, tt.want) || tt.err.Error() == "" {
			t.Errorf("%T does not match %v", tt.err, tt.want)
		}
	}
	if s := (&appcampaigns.SendRefusal{Kind: appcampaigns.RefusedBilling, Code: 131042}).Error(); !strings.Contains(s, "billing") {
		t.Errorf("SendRefusal = %q", s)
	}
	if !appcampaigns.NewSecret("").IsZero() || appcampaigns.NewSecret("x").IsZero() {
		t.Error("Secret.IsZero")
	}
}

func TestSendCampaign_TemplateStates(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		prep  func(w *world, tpl appcampaigns.TemplateView)
		title string
	}{
		{"pending", func(*world, appcampaigns.TemplateView) {}, "Este modelo ainda não foi aprovado pela Meta."},
		{"other account", func(w *world, _ appcampaigns.TemplateView) { w.connect(fake.SignupCoexistence) }, appcampaigns.MsgOtherAccount},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			w.connect(fake.SignupCloud)
			tpl := w.template("Chegou.", false)
			w.customer(phoneMaria, "Maria")
			w.subscribe(phoneMaria)
			c, err := w.svc.CreateCampaign(w.admin(), appcampaigns.CampaignInput{Name: "N", Template: tpl.ID, Audience: everyone})
			if err != nil {
				t.Fatal(err)
			}
			tt.prep(w, tpl)
			_, err = w.svc.SendCampaign(w.admin(), appcampaigns.SendInput{ID: c.ID, Key: key("k"), Version: c.Version, Expected: 1})
			if !templateRefusal(tt.title)(err) {
				t.Errorf("error = %v", err)
			}
		})
	}
}

func TestSendCampaign_NameRefusedAndReconnect(t *testing.T) {
	t.Parallel()
	for name, mod := range map[string]func(a *campaigns.Account){
		"name refused": func(a *campaigns.Account) {
			info := a.Info()
			info.NameStatus = campaigns.NameRejected
			_ = a.Refresh(info, start)
		},
		"needs reconnect": func(a *campaigns.Account) { a.Refused(a.Token()) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			w.connect(fake.SignupCloud)
			tpl := w.template("Chegou.", true)
			w.customer(phoneMaria, "Maria")
			w.subscribe(phoneMaria)
			c, _ := w.svc.CreateCampaign(w.admin(), appcampaigns.CampaignInput{Name: "N", Template: tpl.ID, Audience: everyone})
			a := w.account()
			mod(a)
			w.inTx(w.system(storeA), func(ctx context.Context) error { return w.accounts.Save(ctx, a) })
			_, err := w.svc.SendCampaign(w.admin(), appcampaigns.SendInput{ID: c.ID, Key: key("k"), Version: c.Version, Expected: 1})
			var r *campaigns.AccountRefusal
			if !errors.As(err, &r) {
				t.Errorf("error = %v", err)
			}
		})
	}
}

func TestStoredTokenThatCannotOpen(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.connect(fake.SignupCloud)
	w.template("Chegou.", true)
	v := w.sending("Chegou o Natal.", phoneMaria)
	// The stored token is sealed for another store: it never opens.
	a := w.account()
	r := a.Record()
	r.Token = sealedOf(storeB)
	r.Version = a.Version()
	bad, err := campaigns.RestoreAccount(r)
	if err != nil {
		t.Fatal(err)
	}
	w.inTx(w.system(storeA), func(ctx context.Context) error { return w.accounts.Save(ctx, bad) })
	if _, err := w.svc.SendDue(w.system(storeA)); err == nil {
		t.Error("a token that does not open sent")
	}
	if err := w.svc.RefreshAccount(w.system(storeA)); err == nil {
		t.Error("a token that does not open refreshed")
	}
	if _, err := w.svc.CreateTemplate(w.admin(), appcampaigns.NewTemplateInput{Key: key("z"), Name: "x", Body: "y"}); err == nil {
		t.Error("a token that does not open made a template")
	}
	if c := w.campaign(v.ID); c.Status() != campaigns.CampaignSending {
		t.Errorf("campaign = %s", c.Status())
	}
}
