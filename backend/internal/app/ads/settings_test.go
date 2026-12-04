package ads_test

import (
	"errors"
	"testing"

	appads "github.com/bergsantana/encomendo/backend/internal/app/ads"
	"github.com/bergsantana/encomendo/backend/internal/app/ads/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

func ptr(s string) *string { return &s }

func TestSettings_ReadAndSave(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	v, err := w.svc.Settings(w.as(w.viewer))
	if err != nil {
		t.Fatal(err)
	}
	page := "https://loja.encomendo.test/privacidade"
	if v.Version != 0 || v.PrivacyURL != "" || v.PrivacyPageURL != page || v.FormPrivacyURL != page || v.PageNeedsWhatsApp {
		t.Fatalf("never saved = %+v", v)
	}
	if _, err := w.svc.SaveSettings(w.as(w.admin), appads.SettingsInput{PrivacyURL: ptr("https://a.com/p"), Version: 0}); !errors.Is(err, shared.ErrForbidden) {
		t.Errorf("an admin saved: %v", err)
	}
	v, err = w.svc.SaveSettings(w.as(w.owner), appads.SettingsInput{PrivacyURL: ptr(" https://loja.com.br/privacidade "), Version: 0})
	if err != nil || v.Version != 1 || v.PrivacyURL != "https://loja.com.br/privacidade" || v.FormPrivacyURL != v.PrivacyURL {
		t.Fatalf("saved = %+v, %v", v, err)
	}
	_, err = w.svc.SaveSettings(w.as(w.owner), appads.SettingsInput{PrivacyURL: nil, Version: 0})
	isErr(t, err, shared.ErrVersionConflict)
	v, err = w.svc.SaveSettings(w.as(w.owner), appads.SettingsInput{PrivacyURL: nil, Version: 1})
	if err != nil || v.Version != 2 || v.PrivacyURL != "" || v.FormPrivacyURL != page {
		t.Errorf("removed = %+v, %v", v, err)
	}
	_, err = w.svc.SaveSettings(w.as(w.owner), appads.SettingsInput{PrivacyURL: ptr("http://a.com"), Version: 2})
	if got := fieldsOf(err); len(got) != 1 || got[0] != "privacyUrl: "+ads.MsgPrivacyURLHTTPS {
		t.Errorf("an http link: %v", err)
	}
	w.store.Edit(func(f *appads.StoreFacts) { f.WhatsApp = "" })
	if v, _ := w.svc.Settings(w.as(w.owner)); !v.PageNeedsWhatsApp {
		t.Error("a store without WhatsApp is not flagged")
	}
	off := newWorldWith(t, func(d *appads.Deps) {
		d.Connector, d.Publisher, d.Reporter, d.Locator, d.Leads = nil, nil, nil, nil, nil
	})
	_, err = off.svc.Settings(off.as(off.owner))
	isErr(t, err, appads.ErrMetaOff)
	_, err = off.svc.SaveSettings(off.as(off.owner), appads.SettingsInput{Version: 0})
	isErr(t, err, appads.ErrMetaOff)
}

// leadFormAd is a "Formulário" ad of the store page.
func leadFormAd(in *appads.NewAdInput) {
	in.Kind, in.Creative = ads.KindLeadForm, ads.Creative{LeadForm: &ads.LeadForm{AsksEmail: true}}
	in.Target, in.Photo = ads.Target{Kind: ads.TargetPage}, ads.Photo{Source: ads.PhotoStoreCover}
}

func TestCreate_LeadFormCarriesThePrivacyLink(t *testing.T) {
	t.Parallel()
	w := readyWorld(t)
	page := w.created(leadFormAd)
	own := "https://loja.com.br/privacidade"
	if _, err := w.svc.SaveSettings(w.as(w.owner), appads.SettingsInput{PrivacyURL: &own, Version: 0}); err != nil {
		t.Fatal(err)
	}
	mine := w.created(leadFormAd)
	forms := w.connector.LeadForms()
	byAd := map[shared.ID]string{}
	for _, id := range []shared.ID{page.ID, mine.ID} {
		byAd[id] = forms[w.record(id).Progress.LeadFormID].PrivacyURL
	}
	if byAd[page.ID] != "https://loja.encomendo.test/privacidade" || byAd[mine.ID] != own {
		t.Errorf("privacy links = %v", byAd)
	}
}

func TestCreate_LeadFormNeedsALinkOrWhatsApp(t *testing.T) {
	t.Parallel()
	w := readyWorld(t)
	w.store.Edit(func(f *appads.StoreFacts) { f.WhatsApp = "" })
	_, err := w.svc.Create(w.as(w.admin), w.newAd(leadFormAd))
	if got := fieldsOf(err); len(got) != 1 || got[0] != "leadForm: "+appads.MsgFormNeedsPrivacy {
		t.Fatalf("refusal = %v", err)
	}
	if w.connector.Objects("campaign") != 0 {
		t.Error("an ad was made at Meta")
	}
	// Other kinds need no privacy link.
	w.created()
	own := "https://loja.com.br/p"
	if _, err := w.svc.SaveSettings(w.as(w.owner), appads.SettingsInput{PrivacyURL: &own, Version: 0}); err != nil {
		t.Fatal(err)
	}
	w.created(leadFormAd)
}

func TestFetchLead(t *testing.T) {
	t.Parallel()
	w := readyWorld(t)
	yes := true
	want := appads.MetaLead{FormID: "f1", MetaAdID: "a1", Fields: []appads.LeadField{{Name: "full_name", Values: []string{"Maria"}}}, OptIn: &yes}
	w.connector.PutLead(fake.DefaultPage.ID, "55501", want)
	got, err := w.svc.FetchLead(w.system(), "55501")
	if err != nil || got.FormID != "f1" || len(got.Fields) != 1 || got.OptIn == nil {
		t.Fatalf("lead = %+v, %v", got, err)
	}
	if _, err := w.svc.FetchLead(w.as(w.owner), "55501"); err == nil {
		t.Error("a staff caller read a lead")
	}
	_, err = w.svc.FetchLead(w.system(), "404")
	isErr(t, err, shared.ErrNotFound)
	w.connector.RefuseTokens(true)
	_, err = w.svc.FetchLead(w.system(), "55501")
	isErr(t, err, ads.ErrReconnectNeeded)
	if rec, _ := w.conns.Record(w.tenant); rec.State != ads.ConnectionNeedsReconnect {
		t.Errorf("a refused token left the connection %s", rec.State)
	}
	_, err = w.svc.FetchLead(w.system(), "55501")
	isErr(t, err, ads.ErrReconnectNeeded)
	none := newWorld(t)
	_, err = none.svc.FetchLead(none.system(), "1")
	isErr(t, err, appads.ErrNotConnected)
}
