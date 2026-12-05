package campaigns_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	appcampaigns "github.com/bergsantana/encomendo/backend/internal/app/campaigns"
	"github.com/bergsantana/encomendo/backend/internal/app/campaigns/fake"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/campaigns"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

func TestCreateTemplate(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	in := appcampaigns.NewTemplateInput{Key: key("t1"), Name: "Kits de Natal", Body: "Oi {{1}}, chegaram os kits."}
	if _, err := w.svc.CreateTemplate(w.admin(), in); !errors.Is(err, appcampaigns.ErrNotConnected) {
		t.Fatalf("no account: %v", err)
	}
	s := w.connect(fake.SignupCloud)
	v, err := w.svc.CreateTemplate(w.admin(), in)
	if err != nil {
		t.Fatal(err)
	}
	if v.Status != campaigns.TemplatePending || v.Footer != campaigns.Footer || !v.UsesName || v.OtherAccount ||
		v.Preview != "Oi Maria, chegaram os kits." || v.CreatedBy == nil || v.CreatedBy.Name != "Bia" ||
		!strings.HasPrefix(v.MetaName, "kits_de_natal_") {
		t.Errorf("view = %+v", v)
	}
	ref, sent, found := w.wa.Template(s.WABAID, v.MetaName)
	if !found || ref.MetaID == "" || sent.Footer != campaigns.Footer || sent.Sample != campaigns.SampleName || sent.ButtonURL != "" {
		t.Errorf("at Meta: %+v %+v", ref, sent)
	}
	again, err := w.svc.CreateTemplate(w.admin(), in)
	if err != nil || again.ID != v.ID || w.wa.Calls("CreateTemplate") != 1 {
		t.Errorf("replay = %+v, %v, %d creates", again, err, w.wa.Calls("CreateTemplate"))
	}
	if _, err := w.svc.CreateTemplate(w.admin(), appcampaigns.NewTemplateInput{Name: "x", Body: "y"}); !errors.Is(err, appcampaigns.ErrIdempotencyKeyRequired) {
		t.Errorf("no key: %v", err)
	}
	reused := in
	reused.Key.RequestHash = [32]byte{9}
	if _, err := w.svc.CreateTemplate(w.admin(), reused); !errors.Is(err, appshared.ErrIdempotencyKeyReused) {
		t.Errorf("key reused: %v", err)
	}
	list, err := w.svc.Templates(w.viewer())
	if err != nil || len(list) != 1 || list[0].ID != v.ID {
		t.Errorf("list = %+v, %v", list, err)
	}
}

func TestCreateTemplate_Buttons(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	s := w.connect(fake.SignupCloud)
	tests := []struct {
		target ads.Target
		url    string
	}{
		{ads.Target{Kind: ads.TargetPage}, "https://alta.encomendo.test/"},
		{ads.Target{Kind: ads.TargetBuild}, "https://alta.encomendo.test/monte"},
		{ads.Target{Kind: ads.TargetItem, ID: itemOK}, "https://alta.encomendo.test/monte?item=" + itemOK.String()},
	}
	for i, tt := range tests {
		v, err := w.svc.CreateTemplate(w.admin(), appcampaigns.NewTemplateInput{
			Key: key("b" + string(rune('0'+i))), Name: "Botão", Body: "Veja a loja hoje.",
			Button: &appcampaigns.ButtonInput{Label: "Ver na loja", Target: tt.target},
		})
		if err != nil || v.Button == nil || v.Button.URL != tt.url || strings.Contains(v.Button.URL, "utm_") {
			t.Errorf("%s: %+v, %v", tt.target.Kind, v.Button, err)
			continue
		}
		if _, sent, _ := w.wa.Template(s.WABAID, v.MetaName); sent.ButtonURL != tt.url || sent.ButtonLabel != "Ver na loja" || sent.Sample != "" {
			t.Errorf("at Meta: %+v", sent)
		}
	}
	kit := ads.Target{Kind: ads.TargetKit, ID: shared.ID{0x77}}
	refusals := []struct {
		name   string
		target ads.Target
		field  string
		msg    string
	}{
		{"unpublished kit", ads.Target{Kind: ads.TargetKit, ID: kitOff}, "button.target", appcampaigns.MsgKitNotOnPage},
		{"unknown kit", kit, "button.target", appcampaigns.MsgKitNotOnPage},
		{"unknown item", ads.Target{Kind: ads.TargetItem, ID: shared.ID{0x78}}, "button.target", appcampaigns.MsgItemNotOnPage},
		{"bad target", ads.Target{Kind: ads.TargetKit}, "button.target", "Escolha para onde o botão leva."},
	}
	for i, r := range refusals {
		_, err := w.svc.CreateTemplate(w.admin(), appcampaigns.NewTemplateInput{
			Key: key("r" + string(rune('0'+i))), Name: "Botão", Body: "Veja.",
			Button: &appcampaigns.ButtonInput{Label: "Ver", Target: r.target},
		})
		var ve *shared.ValidationError
		if !errors.As(err, &ve) || ve.Fields[0].Field != r.field || ve.Fields[0].Message != r.msg {
			t.Errorf("%s: %v", r.name, err)
		}
	}
	w.store.facts.Published = false
	_, err := w.svc.CreateTemplate(w.admin(), appcampaigns.NewTemplateInput{
		Key: key("off"), Name: "Botão", Body: "Veja.", Button: &appcampaigns.ButtonInput{Label: "Ver", Target: ads.Target{Kind: ads.TargetPage}},
	})
	if !errors.Is(err, appcampaigns.ErrStoreNotPublished) {
		t.Errorf("page off the air: %v", err)
	}
	w.store.err = errors.New("db")
	if _, err := w.svc.CreateTemplate(w.admin(), appcampaigns.NewTemplateInput{
		Key: key("st"), Name: "Botão", Body: "Veja.", Button: &appcampaigns.ButtonInput{Label: "Ver", Target: ads.Target{Kind: ads.TargetPage}},
	}); err == nil {
		t.Error("an unreadable store made a button")
	}
}

func TestCreateTemplate_MetaFails(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	s := w.connect(fake.SignupCloud)
	in := appcampaigns.NewTemplateInput{Key: key("m1"), Name: "Natal", Body: "Chegou o Natal."}
	w.wa.Fail("CreateTemplate", &appcampaigns.Refusal{Code: 100, Message: "Invalid parameter."}, false)
	_, err := w.svc.CreateTemplate(w.admin(), in)
	var refused *appcampaigns.ProviderRefusedError
	if !errors.As(err, &refused) || refused.Title != appcampaigns.MsgTemplateRefused {
		t.Fatalf("refused: %v", err)
	}
	if list, _ := w.svc.Templates(w.viewer()); len(list) != 0 {
		t.Errorf("a refused template was kept: %+v", list)
	}
	// Meta made it but the answer was lost: the retry finds it by name.
	in.Key = key("m2")
	w.wa.Fail("CreateTemplate", appcampaigns.ErrWhatsAppUnavailable, false)
	if _, err := w.svc.CreateTemplate(w.admin(), in); !errors.Is(err, appcampaigns.ErrWhatsAppUnavailable) {
		t.Fatalf("unavailable: %v", err)
	}
	v, err := w.svc.CreateTemplate(w.admin(), in)
	if err != nil || w.wa.Calls("FindTemplate") != 1 {
		t.Fatalf("resumed = %+v, %v, finds %d", v, err, w.wa.Calls("FindTemplate"))
	}
	// A template Meta has already, under the name a retry looks up.
	in.Key = key("m3")
	if _, err := w.svc.CreateTemplate(w.admin(), in); err != nil {
		t.Fatal(err)
	}
	if n := len(mustTemplates(t, w)); n != 2 {
		t.Errorf("%d templates", n)
	}
	w.wa.Revoke()
	in.Key = key("m4")
	if _, err := w.svc.CreateTemplate(w.admin(), in); !errors.Is(err, appcampaigns.ErrWhatsAppUnauthorized) {
		t.Errorf("token refused: %v", err)
	}
	if a := w.account(); a.State() != campaigns.AccountNeedsReconnect {
		t.Errorf("state = %s", a.State())
	}
	in.Key = key("m5")
	_, err = w.svc.CreateTemplate(w.admin(), in)
	var ar *campaigns.AccountRefusal
	if !errors.As(err, &ar) || !ar.Reconnect {
		t.Errorf("needs_reconnect: %v", err)
	}
	_ = s
}

func mustTemplates(t *testing.T, w *world) []appcampaigns.TemplateView {
	t.Helper()
	list, err := w.svc.Templates(w.viewer())
	if err != nil {
		t.Fatal(err)
	}
	return list
}

func TestCreateTemplate_MetaApprovesAtOnce(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.connect(fake.SignupCloud)
	wa := approvingWhatsApp{w.wa}
	svc := w.build(wa)
	v, err := svc.CreateTemplate(w.admin(), appcampaigns.NewTemplateInput{Key: key("x"), Name: "Natal", Body: "Chegou."})
	if err != nil || v.Status != campaigns.TemplateApproved {
		t.Errorf("view = %+v, %v", v, err)
	}
}

// approvingWhatsApp answers a created template approved at once.
type approvingWhatsApp struct{ *fake.WhatsApp }

func (a approvingWhatsApp) CreateTemplate(ctx context.Context, access appcampaigns.Secret, waba string, in appcampaigns.TemplateInput) (appcampaigns.MetaTemplate, error) {
	ref, err := a.WhatsApp.CreateTemplate(ctx, access, waba, in)
	ref.Status = campaigns.TemplateApproved
	return ref, err
}

func TestCreateTemplate_Invalid(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.connect(fake.SignupCloud)
	_, err := w.svc.CreateTemplate(w.admin(), appcampaigns.NewTemplateInput{Key: key("i"), Name: "", Body: "{{1}} oi"})
	var ve *shared.ValidationError
	if !errors.As(err, &ve) || len(ve.Fields) != 2 {
		t.Errorf("error = %v", err)
	}
	if w.wa.Calls("CreateTemplate") != 0 {
		t.Error("an invalid template reached Meta")
	}
	// The key was not spent: a fixed body with the same key is new.
	if _, err := w.svc.CreateTemplate(w.admin(), appcampaigns.NewTemplateInput{Key: key("i"), Name: "Ok", Body: "Oi."}); err != nil {
		t.Errorf("the key was spent: %v", err)
	}
}

func TestDeleteTemplate(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	s := w.connect(fake.SignupCloud)
	tpl := w.template("Oi {{1}}, chegou.", true)
	c, err := w.svc.CreateCampaign(w.admin(), appcampaigns.CampaignInput{
		Name: "Natal", Template: tpl.ID, Audience: campaigns.Audience{Kind: campaigns.AudienceAllConsented},
	})
	if err != nil {
		t.Fatal(err)
	}
	err = w.svc.DeleteTemplate(w.admin(), tpl.ID)
	var inUse *appcampaigns.TemplateInUseError
	if !errors.As(err, &inUse) || len(inUse.Campaigns) != 1 || inUse.Campaigns[0].Name != "Natal" || inUse.Error() == "" {
		t.Fatalf("in use: %v", err)
	}
	if err := w.svc.DeleteCampaign(w.admin(), c.ID); err != nil {
		t.Fatal(err)
	}
	w.wa.Fail("DeleteTemplate", appcampaigns.ErrWhatsAppUnavailable, false)
	if err := w.svc.DeleteTemplate(w.admin(), tpl.ID); !errors.Is(err, appcampaigns.ErrWhatsAppUnavailable) {
		t.Fatalf("Meta down: %v", err)
	}
	if len(mustTemplates(t, w)) != 1 {
		t.Error("a template Meta did not delete left the list")
	}
	if err := w.svc.DeleteTemplate(w.admin(), tpl.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, found := w.wa.Template(s.WABAID, tpl.MetaName); found || len(mustTemplates(t, w)) != 0 {
		t.Error("the template is still at Meta or listed")
	}
	if err := w.svc.DeleteTemplate(w.admin(), tpl.ID); err != nil {
		t.Errorf("deleted twice: %v", err)
	}
	if err := w.svc.DeleteTemplate(w.admin(), shared.ID{0x99}); !errors.Is(err, shared.ErrNotFound) {
		t.Errorf("unknown: %v", err)
	}
	// A template of another account is only removed here.
	other := w.template("Oi.", false)
	w.connect(fake.SignupCoexistence)
	if err := w.svc.DeleteTemplate(w.admin(), other.ID); err != nil || w.wa.Calls("DeleteTemplate") != 2 {
		t.Errorf("other account: %v, %d deletes", err, w.wa.Calls("DeleteTemplate"))
	}
	// Meta refusing the delete still removes it here.
	mine := w.template("Olá.", false)
	w.wa.Fail("DeleteTemplate", &appcampaigns.Refusal{Code: 100}, false)
	if err := w.svc.DeleteTemplate(w.admin(), mine.ID); err != nil || len(mustTemplates(t, w)) != 0 {
		t.Errorf("refused at Meta: %v", err)
	}
}
