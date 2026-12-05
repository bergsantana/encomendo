package meta_test

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/meta"
	appads "github.com/bergsantana/encomendo/backend/internal/app/ads"
	appcampaigns "github.com/bergsantana/encomendo/backend/internal/app/campaigns"
	"github.com/bergsantana/encomendo/backend/internal/domain/campaigns"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// waScripted serves every call with status and body, keeping the last
// request's body and counting the calls.
type waScripted struct {
	status int
	body   string
	calls  atomic.Int32
	got    atomic.Value
}

func newScripted(t *testing.T, status int, body string) (*meta.WhatsApp, *waScripted) {
	t.Helper()
	s := &waScripted{status: status, body: body}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.calls.Add(1)
		raw, _ := io.ReadAll(r.Body)
		s.got.Store(r.Method + " " + r.URL.Path + "?" + r.URL.RawQuery + " " + string(raw))
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(s.status)
		_, _ = io.WriteString(w, s.body)
	}))
	t.Cleanup(srv.Close)
	c, err := meta.New(meta.Options{
		GraphBaseURL: srv.URL, DialogBaseURL: srv.URL, APIVersion: "v27.0", AppID: fakeAppID,
		AppSecret: meta.StaticSecret(fakeAppSecret), LoginConfigID: fakeConfigID,
		RedirectURL: "http://admin.localhost/cb", RetryDelay: func() time.Duration { return 0 },
	})
	if err != nil {
		t.Fatal(err)
	}
	return meta.NewWhatsApp(c), s
}

func (s *waScripted) request() string { v, _ := s.got.Load().(string); return v }

var waToken = appcampaigns.NewSecret("EAAWtoken")

func metaError(code int) string {
	return `{"error":{"message":"Meta says no","type":"OAuthException","code":` + itoa(code) + `}}`
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }

func TestWhatsApp_SendErrorsMapToTheirKinds(t *testing.T) {
	t.Parallel()
	kinds := map[int]appcampaigns.SendRefusalKind{
		131026: appcampaigns.RefusedNotOnWhatsApp, 131050: appcampaigns.RefusedStoppedOffers,
		131049: appcampaigns.RefusedPersonLimit, 131042: appcampaigns.RefusedBilling,
		131048: appcampaigns.RefusedDailyLimit, 132015: appcampaigns.RefusedTemplatePaused,
		132016: appcampaigns.RefusedTemplateDisabled,
	}
	msg := appcampaigns.MarketingMessage{To: "5519999998888", TemplateName: "x_1"}
	for code, want := range kinds {
		w, _ := newScripted(t, http.StatusBadRequest, metaError(code))
		_, err := w.SendMarketing(t.Context(), waToken, "106000001", msg)
		var r *appcampaigns.SendRefusal
		if !errors.As(err, &r) || r.Kind != want || r.Code != code {
			t.Errorf("code %d: %v, want %s", code, err, want)
		}
	}
	for code, want := range map[int]error{
		130429: appcampaigns.ErrWhatsAppBusy, 80007: appcampaigns.ErrWhatsAppBusy, 4: appcampaigns.ErrWhatsAppBusy,
		190: appcampaigns.ErrWhatsAppUnauthorized, 1: appcampaigns.ErrWhatsAppUnavailable,
	} {
		w, _ := newScripted(t, http.StatusBadRequest, metaError(code))
		_, err := w.SendMarketing(t.Context(), waToken, "106000001", msg)
		if !errors.Is(err, want) {
			t.Errorf("code %d: %v, want %v", code, err, want)
		}
		if errors.Is(err, appads.ErrMetaBusy) || errors.Is(err, appads.ErrMetaUnauthorized) || errors.Is(err, appads.ErrMetaUnavailable) {
			t.Errorf("code %d: an app/ads sentinel leaked: %v", code, err)
		}
	}
	w, _ := newScripted(t, http.StatusBadRequest, metaError(131000))
	_, err := w.SendMarketing(t.Context(), waToken, "106000001", msg)
	var r *appcampaigns.Refusal
	if !errors.As(err, &r) || r.Code != 131000 || !errors.Is(err, shared.ErrInvalid) {
		t.Errorf("another refusal: %v", err)
	}
}

func TestWhatsApp_SendIsNeverRetried(t *testing.T) {
	t.Parallel()
	for name, status := range map[string]int{"an outage": http.StatusServiceUnavailable, "no answer to read": http.StatusOK} {
		body := `not json`
		w, s := newScripted(t, status, body)
		_, err := w.SendMarketing(t.Context(), waToken, "106000001", appcampaigns.MarketingMessage{To: "5519999998888", TemplateName: "x_1"})
		if !errors.Is(err, appcampaigns.ErrWhatsAppUnavailable) || s.calls.Load() != 1 {
			t.Errorf("%s: %v after %d calls; want one call, unavailable", name, err, s.calls.Load())
		}
	}
	w, s := newScripted(t, http.StatusOK, `{"messages":[]}`)
	if _, err := w.SendMarketing(t.Context(), waToken, "106000001", appcampaigns.MarketingMessage{To: "5519999998888"}); !errors.Is(err, appcampaigns.ErrWhatsAppUnavailable) || s.calls.Load() != 1 {
		t.Errorf("an answer naming no message: %v", err)
	}
}

func TestWhatsApp_ReadsAreRetriedOnce(t *testing.T) {
	t.Parallel()
	w, s := newScripted(t, http.StatusServiceUnavailable, `{}`)
	if _, err := w.Numbers(t.Context(), waToken, "105000001"); !errors.Is(err, appcampaigns.ErrWhatsAppUnavailable) || s.calls.Load() != 2 {
		t.Errorf("Numbers: %v after %d calls", err, s.calls.Load())
	}
	w, s = newScripted(t, http.StatusServiceUnavailable, `{}`)
	if _, err := w.CreateTemplate(t.Context(), waToken, "105000001", appcampaigns.TemplateInput{Name: "a_1", Body: "b", Footer: "f"}); err == nil || s.calls.Load() != 1 {
		t.Errorf("CreateTemplate was sent %d times", s.calls.Load())
	}
}

func TestWhatsApp_SendBody(t *testing.T) {
	t.Parallel()
	w, s := newScripted(t, http.StatusOK, `{"messaging_product":"whatsapp","messages":[{"id":"wamid.ABC="}]}`)
	id, err := w.SendMarketing(t.Context(), waToken, "106000001",
		appcampaigns.MarketingMessage{To: "5519999998888", TemplateName: "natal_ab12cd34", FirstName: "Maria"})
	if err != nil || id != "wamid.ABC=" {
		t.Fatalf("SendMarketing = %q, %v", id, err)
	}
	got := s.request()
	for _, want := range []string{
		"POST /v27.0/106000001/marketing_messages?appsecret_proof=", `"messaging_product":"whatsapp"`, `"to":"5519999998888"`,
		`"type":"template"`, `"name":"natal_ab12cd34"`, `"language":{"code":"pt_BR"}`,
		`"components":[{"type":"body","parameters":[{"type":"text","text":"Maria"}]}]`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("request %s lacks %s", got, want)
		}
	}
	_, _ = w.SendMarketing(t.Context(), waToken, "106000001", appcampaigns.MarketingMessage{To: "5519999998888", TemplateName: "plain_1"})
	if strings.Contains(s.request(), "components") {
		t.Errorf("a message with no name sent components: %s", s.request())
	}
	if _, err := w.SendMarketing(t.Context(), waToken, "../x", appcampaigns.MarketingMessage{}); !errors.Is(err, shared.ErrInvalid) {
		t.Errorf("a malformed number id: %v", err)
	}
}

func TestWhatsApp_TemplateBody(t *testing.T) {
	t.Parallel()
	w, s := newScripted(t, http.StatusOK, `{"id":"107000001","status":"PENDING","category":"MARKETING"}`)
	got, err := w.CreateTemplate(t.Context(), waToken, "105000001", appcampaigns.TemplateInput{
		Name: "natal_ab12cd34", Body: "Oi, {{1}}! Chegou.", Footer: campaigns.Footer, Sample: "Maria",
		ButtonLabel: "Ver na loja", ButtonURL: "https://loja.encomendo.com.br/",
	})
	if err != nil || got != (appcampaigns.MetaTemplate{MetaID: "107000001", Status: campaigns.TemplatePending}) {
		t.Fatalf("CreateTemplate = %+v, %v", got, err)
	}
	for _, want := range []string{
		`"category":"MARKETING"`, `"language":"pt_BR"`, `{"type":"BODY","text":"Oi, {{1}}! Chegou.","example":{"body_text":[["Maria"]]}}`,
		`{"type":"FOOTER","text":"Para não receber mais, responda Parar."}`,
		`{"type":"BUTTONS","buttons":[{"type":"URL","text":"Ver na loja","url":"https://loja.encomendo.com.br/"}]}`,
	} {
		if !strings.Contains(s.request(), want) {
			t.Errorf("request %s lacks %s", s.request(), want)
		}
	}
	_, _ = w.CreateTemplate(t.Context(), waToken, "105000001", appcampaigns.TemplateInput{Name: "plain_1", Body: "Chegou.", Footer: "f"})
	if strings.Contains(s.request(), "example") || strings.Contains(s.request(), "BUTTONS") {
		t.Errorf("a plain template sent an example or a button: %s", s.request())
	}
}

func TestWhatsApp_ReadAccountMapsMetaFields(t *testing.T) {
	t.Parallel()
	w, _ := newScripted(t, http.StatusOK, `{"display_phone_number":"+55 19 99999-8888","verified_name":"Alta RPM",
		"name_status":"DECLINED","quality_rating":"YELLOW","whatsapp_business_manager_messaging_limit":"TIER_NEW",
		"platform_type":"CLOUD_API","is_on_biz_app":false}`)
	f, err := w.ReadAccount(t.Context(), waToken, "105000001", "106000001")
	if err != nil {
		t.Fatal(err)
	}
	if f.Info.Phone != "5519999998888" || f.Info.DisplayName != "Alta RPM" || f.Info.NameStatus != campaigns.NameRejected ||
		f.Info.Quality != campaigns.QualityMedium || f.Info.MessagingLimit != 250 || f.Info.BillingReady != nil || f.NeedsRegister {
		t.Errorf("facts = %+v", f)
	}
	w, _ = newScripted(t, http.StatusOK, `{"whatsapp_business_manager_messaging_limit":"TIER_UNLIMITED","platform_type":"NOT_APPLICABLE","primary_funding_id":""}`)
	if f, err = w.ReadAccount(t.Context(), waToken, "105000001", "106000001"); err != nil || f.Info.MessagingLimit != 0 ||
		f.Info.BillingReady == nil || *f.Info.BillingReady || !f.NeedsRegister || f.Info.Quality != campaigns.QualityUnknown ||
		f.Info.NameStatus != campaigns.NamePending {
		t.Errorf("facts = %+v, %v", f, err)
	}
}

func TestWhatsApp_GrantedAccountsTrustsOnlyAValidTokenOfTheApp(t *testing.T) {
	t.Parallel()
	for name, body := range map[string]string{
		"invalid":       `{"data":{"app_id":"` + fakeAppID + `","is_valid":false}}`,
		"another app's": `{"data":{"app_id":"999","is_valid":true,"granular_scopes":[{"scope":"whatsapp_business_management","target_ids":["1"]}]}}`,
	} {
		w, _ := newScripted(t, http.StatusOK, body)
		if _, err := w.GrantedAccounts(t.Context(), waToken); !errors.Is(err, appcampaigns.ErrWhatsAppUnauthorized) {
			t.Errorf("%s token: %v", name, err)
		}
	}
	w, s := newScripted(t, http.StatusOK, `{"data":{"app_id":"`+fakeAppID+`","is_valid":true,"granular_scopes":[
		{"scope":"business_management","target_ids":["7"]},
		{"scope":"whatsapp_business_management","target_ids":["105000001","bad","105000001"]},
		{"scope":"whatsapp_business_messaging","target_ids":["105000002"]}]}}`)
	got, err := w.GrantedAccounts(t.Context(), waToken)
	if err != nil || len(got) != 1 || got[0] != "105000001" {
		t.Errorf("GrantedAccounts = %v, %v", got, err)
	}
	if strings.Contains(s.request(), fakeAppSecret) {
		t.Errorf("the app secret went in the address: %s", s.request())
	}
}

func TestWhatsApp_GoneIsNoErrorOnDeleteAndUnsubscribe(t *testing.T) {
	t.Parallel()
	gone := `{"error":{"message":"x","type":"GraphMethodException","code":100,"error_subcode":33}}`
	w, _ := newScripted(t, http.StatusBadRequest, gone)
	if err := w.DeleteTemplate(t.Context(), waToken, "105000001", "a_1", "107"); err != nil {
		t.Errorf("DeleteTemplate of one gone: %v", err)
	}
	if err := w.Unsubscribe(t.Context(), waToken, "105000001"); err != nil {
		t.Errorf("Unsubscribe of one gone: %v", err)
	}
	if err := w.Subscribe(t.Context(), waToken, "105000001"); err == nil {
		t.Error("Subscribe to one gone answered no error")
	}
}
