package campaigns_test

import (
	"context"
	"errors"
	"testing"

	appcampaigns "github.com/bergsantana/encomendo/backend/internal/app/campaigns"
	"github.com/bergsantana/encomendo/backend/internal/app/campaigns/fake"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/campaigns"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

func TestNewService_RequiresItsPorts(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	for name, mod := range map[string]func(*appcampaigns.Deps){
		"Vault":       func(d *appcampaigns.Deps) { d.Vault = nil },
		"Plan":        func(d *appcampaigns.Deps) { d.Plan = nil },
		"StorePlan":   func(d *appcampaigns.Deps) { d.StorePlan = nil },
		"Rate":        func(d *appcampaigns.Deps) { d.Config.Rate = shared.Money{} },
		"Clock":       func(d *appcampaigns.Deps) { d.Clock = nil },
		"States":      func(d *appcampaigns.Deps) { d.States = nil },
		"ConfigID":    func(d *appcampaigns.Deps) { d.Config.ConfigID = "" },
		"Idempotency": func(d *appcampaigns.Deps) { d.Idempotency = nil },
	} {
		d := w.deps(w.wa)
		mod(&d)
		if _, err := appcampaigns.NewService(d); err == nil {
			t.Errorf("%s missing: no error", name)
		}
	}
	d := w.deps(nil)
	d.States, d.Access, d.Catalog, d.People, d.Names, d.Idempotency, d.Secrets = nil, nil, nil, nil, nil, nil, nil
	d.Config.ConfigID = ""
	if _, err := appcampaigns.NewService(d); err != nil {
		t.Errorf("without WhatsApp the signup ports are optional: %v", err)
	}
}

func TestUseCases_OffAndForbidden(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	off := w.build(nil)
	id := shared.ID{9}
	calls := map[string]func(s *appcampaigns.Service, ctx context.Context) error{
		"StartSignup": func(s *appcampaigns.Service, ctx context.Context) error { _, err := s.StartSignup(ctx); return err },
		"CompleteSignup": func(s *appcampaigns.Service, ctx context.Context) error {
			_, err := s.CompleteSignup(ctx, appcampaigns.SignupInput{})
			return err
		},
		"Disconnect": func(s *appcampaigns.Service, ctx context.Context) error { return s.Disconnect(ctx) },
		"CreateTemplate": func(s *appcampaigns.Service, ctx context.Context) error {
			_, err := s.CreateTemplate(ctx, appcampaigns.NewTemplateInput{})
			return err
		},
		"DeleteTemplate": func(s *appcampaigns.Service, ctx context.Context) error { return s.DeleteTemplate(ctx, id) },
		"Preview": func(s *appcampaigns.Service, ctx context.Context) error {
			_, err := s.Preview(ctx, appcampaigns.PreviewInput{})
			return err
		},
		"CreateCampaign": func(s *appcampaigns.Service, ctx context.Context) error {
			_, err := s.CreateCampaign(ctx, appcampaigns.CampaignInput{})
			return err
		},
		"UpdateCampaign": func(s *appcampaigns.Service, ctx context.Context) error {
			_, err := s.UpdateCampaign(ctx, appcampaigns.UpdateInput{})
			return err
		},
		"DeleteCampaign": func(s *appcampaigns.Service, ctx context.Context) error { return s.DeleteCampaign(ctx, id) },
		"SendCampaign": func(s *appcampaigns.Service, ctx context.Context) error {
			_, err := s.SendCampaign(ctx, appcampaigns.SendInput{})
			return err
		},
		"CancelCampaign": func(s *appcampaigns.Service, ctx context.Context) error {
			_, err := s.CancelCampaign(ctx, appcampaigns.CancelInput{})
			return err
		},
		"SetCustomerNews": func(s *appcampaigns.Service, ctx context.Context) error {
			_, err := s.SetCustomerNews(ctx, custA, true)
			return err
		},
		"SetLeadNews": func(s *appcampaigns.Service, ctx context.Context) error {
			_, err := s.SetLeadNews(ctx, leadA, true)
			return err
		},
	}
	reads := map[string]func(s *appcampaigns.Service, ctx context.Context) error{
		"Account":   func(s *appcampaigns.Service, ctx context.Context) error { _, err := s.Account(ctx); return err },
		"Templates": func(s *appcampaigns.Service, ctx context.Context) error { _, err := s.Templates(ctx); return err },
		"Campaigns": func(s *appcampaigns.Service, ctx context.Context) error {
			_, err := s.Campaigns(ctx, "", firstPage())
			return err
		},
		"Campaign": func(s *appcampaigns.Service, ctx context.Context) error { _, err := s.Campaign(ctx, id); return err },
		"CustomerNews": func(s *appcampaigns.Service, ctx context.Context) error {
			_, err := s.CustomerNews(ctx, custA)
			return err
		},
		"LeadNews": func(s *appcampaigns.Service, ctx context.Context) error { _, err := s.LeadNews(ctx, leadA); return err },
	}
	for name, call := range calls {
		if err := call(w.svc, w.viewer()); !errors.Is(err, shared.ErrForbidden) {
			t.Errorf("%s as viewer: %v", name, err)
		}
		if err := call(off, w.owner()); !errors.Is(err, appcampaigns.ErrCampaignsOff) {
			t.Errorf("%s off: %v", name, err)
		}
	}
	for name, call := range reads {
		if err := call(w.svc, context.Background()); err == nil {
			t.Errorf("%s with no principal: no error", name)
		}
		if err := call(off, w.viewer()); !errors.Is(err, appcampaigns.ErrCampaignsOff) {
			t.Errorf("%s off: %v", name, err)
		}
	}
	for _, f := range []func() error{
		func() error { _, err := w.svc.StartSignup(w.admin()); return err },
		func() error { return w.svc.Disconnect(w.admin()) },
		func() error { _, err := w.svc.CreateTemplate(w.staff(), appcampaigns.NewTemplateInput{}); return err },
	} {
		if err := f(); !errors.Is(err, shared.ErrForbidden) {
			t.Errorf("a role without the permission: %v", err)
		}
	}
}

func TestSignup_Connects(t *testing.T) {
	t.Parallel()
	for _, kind := range []fake.SignupKind{fake.SignupCloud, fake.SignupCoexistence} {
		t.Run(string(kind), func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			ctx := w.owner()
			st, err := w.svc.StartSignup(ctx)
			if err != nil || st.AppID != "1000000001" || st.ConfigID != "3000000001" || st.APIVersion != "v27.0" ||
				!st.Coexistence || st.SessionInfoVersion != "3" || st.State == "" {
				t.Fatalf("start = %+v, %v", st, err)
			}
			key, _ := appshared.TenantKey(storeA, "portal", "page", "x")
			_ = w.cache.Set(ctx, key, true, 0)
			s := w.wa.IssueSignup(kind)
			v, err := w.svc.CompleteSignup(ctx, appcampaigns.SignupInput{State: st.State, Code: s.Code, WABAID: s.WABAID, PhoneNumberID: s.PhoneNumberID})
			if err != nil || v.State != "connected" || v.Info.Phone != s.Phone || v.CostPerMessage != rate() ||
				v.Coexistence != (kind == fake.SignupCoexistence) || v.ConnectedAt != start {
				t.Fatalf("complete = %+v, %v", v, err)
			}
			if registered := w.wa.Registered(s.PhoneNumberID) != ""; registered != (kind == fake.SignupCloud) {
				t.Errorf("registered = %v for %s", registered, kind)
			}
			if !w.wa.Subscribed(s.WABAID) {
				t.Error("the app was not subscribed")
			}
			var hit bool
			if found, _ := w.cache.Get(ctx, key, &hit); found {
				t.Error("the store page's cache was not dropped")
			}
			got, err := w.svc.Account(w.viewer())
			if err != nil || got.State != "connected" || got.Info.DisplayName == "" {
				t.Errorf("account = %+v, %v", got, err)
			}
			if _, err := w.svc.CompleteSignup(ctx, appcampaigns.SignupInput{State: st.State, Code: s.Code}); !errors.Is(err, appcampaigns.ErrSignupExpired) {
				t.Errorf("a state used twice: %v", err)
			}
		})
	}
}

func TestSignup_Refusals(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		do   func(w *world, st appcampaigns.SignupStart, s fake.Signup, in *appcampaigns.SignupInput) context.Context
		want func(error) bool
	}{
		{"bad state", func(w *world, _ appcampaigns.SignupStart, _ fake.Signup, in *appcampaigns.SignupInput) context.Context {
			in.State = "not a state"
			return w.owner()
		}, func(err error) bool { return errors.Is(err, appcampaigns.ErrSignupExpired) }},
		{"unknown state", func(w *world, _ appcampaigns.SignupStart, _ fake.Signup, in *appcampaigns.SignupInput) context.Context {
			in.State = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
			return w.owner()
		}, func(err error) bool { return errors.Is(err, appcampaigns.ErrSignupExpired) }},
		{"expired", func(w *world, _ appcampaigns.SignupStart, _ fake.Signup, _ *appcampaigns.SignupInput) context.Context {
			w.clock.Advance(appcampaigns.SignupTTL + 1)
			return w.owner()
		}, func(err error) bool { return errors.Is(err, appcampaigns.ErrSignupExpired) }},
		{"another user", func(w *world, _ appcampaigns.SignupStart, _ fake.Signup, _ *appcampaigns.SignupInput) context.Context {
			return w.as(shared.RoleOwner, storeA, bia)
		}, func(err error) bool { return errors.Is(err, appcampaigns.ErrSignupExpired) }},
		{"another store", func(w *world, _ appcampaigns.SignupStart, _ fake.Signup, _ *appcampaigns.SignupInput) context.Context {
			return w.as(shared.RoleOwner, storeB, ana)
		}, func(err error) bool { return errors.Is(err, appcampaigns.ErrSignupExpired) }},
		{"states down", func(w *world, _ appcampaigns.SignupStart, _ fake.Signup, _ *appcampaigns.SignupInput) context.Context {
			w.states.Fail = true
			return w.owner()
		}, func(err error) bool { return errors.Is(err, shared.ErrUnavailable) }},
		{"account not granted", func(w *world, _ appcampaigns.SignupStart, _ fake.Signup, in *appcampaigns.SignupInput) context.Context {
			in.WABAID = w.wa.IssueSignup(fake.SignupCloud).WABAID
			return w.owner()
		}, refusedSignup},
		{"number of another account", func(w *world, _ appcampaigns.SignupStart, _ fake.Signup, in *appcampaigns.SignupInput) context.Context {
			in.PhoneNumberID = w.wa.IssueSignup(fake.SignupCloud).PhoneNumberID
			return w.owner()
		}, refusedSignup},
		{"code refused", func(w *world, _ appcampaigns.SignupStart, _ fake.Signup, in *appcampaigns.SignupInput) context.Context {
			in.Code = "used"
			return w.owner()
		}, refusedSignup},
		{"token refused", func(w *world, _ appcampaigns.SignupStart, _ fake.Signup, _ *appcampaigns.SignupInput) context.Context {
			w.wa.Fail("GrantedAccounts", appcampaigns.ErrWhatsAppUnauthorized, false)
			return w.owner()
		}, refusedSignup},
		{"Meta down", func(w *world, _ appcampaigns.SignupStart, _ fake.Signup, _ *appcampaigns.SignupInput) context.Context {
			w.wa.Fail("ExchangeCode", appcampaigns.ErrWhatsAppUnavailable, false)
			return w.owner()
		}, func(err error) bool { return errors.Is(err, appcampaigns.ErrWhatsAppUnavailable) }},
		{"read refused", func(w *world, _ appcampaigns.SignupStart, _ fake.Signup, _ *appcampaigns.SignupInput) context.Context {
			w.wa.Fail("ReadAccount", appcampaigns.ErrWhatsAppUnavailable, false)
			return w.owner()
		}, func(err error) bool { return errors.Is(err, shared.ErrUnavailable) }},
		{"numbers down", func(w *world, _ appcampaigns.SignupStart, _ fake.Signup, _ *appcampaigns.SignupInput) context.Context {
			w.wa.Fail("Numbers", appcampaigns.ErrWhatsAppUnavailable, false)
			return w.owner()
		}, func(err error) bool { return errors.Is(err, shared.ErrUnavailable) }},
		{"register refused", func(w *world, _ appcampaigns.SignupStart, _ fake.Signup, _ *appcampaigns.SignupInput) context.Context {
			w.wa.Fail("Register", &appcampaigns.Refusal{Code: 100}, false)
			return w.owner()
		}, refusedSignup},
		{"no PIN drawn", func(w *world, _ appcampaigns.SignupStart, _ fake.Signup, _ *appcampaigns.SignupInput) context.Context {
			w.secrets.Fail(errors.New("no randomness"))
			return w.owner()
		}, func(err error) bool { return err != nil }},
		{"access lost before saving", func(w *world, _ appcampaigns.SignupStart, _ fake.Signup, _ *appcampaigns.SignupInput) context.Context {
			w.access.ok = false
			return w.owner()
		}, func(err error) bool { return errors.Is(err, shared.ErrForbidden) }},
		{"access unreadable", func(w *world, _ appcampaigns.SignupStart, _ fake.Signup, _ *appcampaigns.SignupInput) context.Context {
			w.access.err = errors.New("db")
			return w.owner()
		}, func(err error) bool { return err != nil && !errors.Is(err, shared.ErrForbidden) }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			st, err := w.svc.StartSignup(w.owner())
			if err != nil {
				t.Fatal(err)
			}
			s := w.wa.IssueSignup(fake.SignupCloud)
			in := appcampaigns.SignupInput{State: st.State, Code: s.Code, WABAID: s.WABAID, PhoneNumberID: s.PhoneNumberID}
			ctx := tt.do(w, st, s, &in)
			if _, err := w.svc.CompleteSignup(ctx, in); !tt.want(err) {
				t.Fatalf("error = %v", err)
			}
			if a := w.account(); a != nil {
				t.Errorf("an account was kept: %+v", a.Record())
			}
		})
	}
}

func refusedSignup(err error) bool {
	var r *appcampaigns.ProviderRefusedError
	return errors.As(err, &r) && r.Title == appcampaigns.MsgSignupRefused && r.Error() != ""
}

func TestSignup_StartFails(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.states.Fail = true
	if _, err := w.svc.StartSignup(w.owner()); err == nil {
		t.Error("a state store down started a signup")
	}
	w = newWorld(t)
	w.secrets.Fail(errors.New("no randomness"))
	if _, err := w.svc.StartSignup(w.owner()); err == nil {
		t.Error("no state drawn started a signup")
	}
}

func TestSignup_AnotherAccountCancelsSending(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.connect(fake.SignupCloud)
	v := w.sending("Oi {{1}}, chegou.", phoneMaria)
	w.connect(fake.SignupCoexistence)
	c := w.campaign(v.ID)
	if c.Status() != campaigns.CampaignCancelled || c.CancelReason() != campaigns.CancelWhatsAppDisconnected {
		t.Errorf("campaign = %s %s", c.Status(), c.CancelReason())
	}
	if tpls, _ := w.svc.Templates(w.viewer()); len(tpls) != 1 || !tpls[0].OtherAccount {
		t.Errorf("templates = %+v", tpls)
	}
	if a := w.account(); !a.Coexistence() || a.Version() != 2 {
		t.Errorf("account = %+v", a.Record())
	}
}

func TestSignup_NumberOfAnotherStore(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	st, _ := w.svc.StartSignup(w.owner())
	s := w.wa.IssueSignup(fake.SignupCloud)
	taken, err := campaigns.Connect(campaigns.AccountSpec{
		TenantID: storeB, WABAID: s.WABAID, PhoneNumberID: "999", Token: sealedOf(storeB), By: ana, Now: start,
		Info: campaigns.NumberInfo{Phone: phoneJoao},
	})
	if err != nil {
		t.Fatal(err)
	}
	w.inTx(w.system(storeB), func(ctx context.Context) error { return w.accounts.Save(ctx, taken) })
	_, err = w.svc.CompleteSignup(w.owner(), appcampaigns.SignupInput{
		State: st.State, Code: s.Code, WABAID: s.WABAID, PhoneNumberID: s.PhoneNumberID,
	})
	if !errors.Is(err, appcampaigns.ErrNumberTaken) {
		t.Errorf("error = %v", err)
	}
}

func sealedOf(tenant shared.TenantID) ads.Sealed {
	ct, key, _ := vault{}.Seal([]byte("token"), appcampaigns.TokenBind(tenant))
	return ads.Sealed{Ciphertext: ct, KeyID: key}
}

func TestDisconnect(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	if err := w.svc.Disconnect(w.owner()); err != nil {
		t.Fatalf("no account: %v", err)
	}
	s := w.connect(fake.SignupCloud)
	v := w.sending("Oi {{1}}, chegou.", phoneMaria, phoneJoao)
	w.wa.Fail("Unsubscribe", appcampaigns.ErrWhatsAppUnavailable, false)
	if err := w.svc.Disconnect(w.owner()); err != nil {
		t.Fatalf("disconnect: %v", err)
	}
	if w.account() != nil {
		t.Error("the account is kept")
	}
	c := w.campaign(v.ID)
	if c.Status() != campaigns.CampaignCancelled || c.CancelReason() != campaigns.CancelWhatsAppDisconnected {
		t.Errorf("campaign = %s", c.Status())
	}
	if got, _ := w.svc.Campaign(w.viewer(), v.ID); got.Results == nil || got.Results.NotSent != 2 {
		t.Errorf("results = %+v", got.Results)
	}
	if !w.wa.Subscribed(s.WABAID) {
		t.Error("Meta was unsubscribed although it failed")
	}
	if got, err := w.svc.Account(w.viewer()); err != nil || got.State != appcampaigns.AccountNone || got.CostPerMessage != rate() {
		t.Errorf("account = %+v, %v", got, err)
	}
	w2 := newWorld(t)
	s2 := w2.connect(fake.SignupCloud)
	if err := w2.svc.Disconnect(w2.owner()); err != nil || w2.wa.Subscribed(s2.WABAID) {
		t.Errorf("disconnect did not unsubscribe: %v", err)
	}
}

func TestRefreshAccount(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	sys := w.system(storeA)
	if err := w.svc.RefreshAccount(sys); err != nil {
		t.Fatalf("no account: %v", err)
	}
	if err := w.svc.RefreshAccount(w.owner()); err == nil {
		t.Error("a staff scope refreshed")
	}
	s := w.connect(fake.SignupCloud)
	facts := appcampaigns.AccountFacts{Info: campaigns.NumberInfo{Phone: s.Phone, Quality: campaigns.QualityLow, MessagingLimit: 2000, NameStatus: campaigns.NameApproved}}
	w.wa.SetFacts(s.PhoneNumberID, facts)
	w.clock.Advance(1)
	if err := w.svc.RefreshAccount(sys); err != nil {
		t.Fatal(err)
	}
	if a := w.account(); a.Info().Quality != campaigns.QualityLow || a.Info().MessagingLimit != 2000 || a.CheckedAt() != w.clock.Now() {
		t.Errorf("account = %+v", a.Info())
	}
	w.wa.Fail("ReadAccount", appcampaigns.ErrWhatsAppUnavailable, false)
	if err := w.svc.RefreshAccount(sys); err == nil {
		t.Error("Meta down read nothing and said nothing")
	}
	w.wa.Revoke()
	if err := w.svc.RefreshAccount(sys); err != nil {
		t.Fatal(err)
	}
	if a := w.account(); a.State() != campaigns.AccountNeedsReconnect {
		t.Errorf("state = %s", a.State())
	}
	if err := w.svc.RefreshAccount(sys); err != nil {
		t.Errorf("a needs_reconnect account: %v", err)
	}
	if err := w.build(nil).RefreshAccount(sys); err != nil {
		t.Errorf("campaigns off: %v", err)
	}
}
