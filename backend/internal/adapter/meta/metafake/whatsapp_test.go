package metafake_test

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/adapter/meta"
	"github.com/bergsantana/encomendo/backend/internal/adapter/meta/metafake"
	appcampaigns "github.com/bergsantana/encomendo/backend/internal/app/campaigns"
	"github.com/bergsantana/encomendo/backend/internal/domain/campaigns"
)

// postForm posts a /dev lever asking for JSON, and decodes the answer.
func postForm(t *testing.T, base, path string, v url.Values, out any) int {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, base+path, strings.NewReader(v.Encode()))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if out != nil && resp.StatusCode == http.StatusOK {
		if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
			t.Fatal(err)
		}
	}
	return resp.StatusCode
}

// lastChange parses the receiver's last body as WhatsApp changes.
func (rc *receiver) lastChange(t *testing.T) appcampaigns.Change {
	t.Helper()
	rc.mu.Lock()
	defer rc.mu.Unlock()
	if len(rc.bodies) == 0 {
		t.Fatal("no webhook received")
	}
	changes, err := meta.ParseWhatsAppWebhook(rc.bodies[len(rc.bodies)-1])
	if err != nil || len(changes) != 1 {
		t.Fatalf("changes = %+v, %v", changes, err)
	}
	return changes[0]
}

func TestWhatsApp_LeversPostSignedWebhooks(t *testing.T) {
	t.Parallel()
	rc := newReceiver(t, "s3cret")
	_, srv, _ := serve(t, metafake.Options{AppID: "1", AppSecret: "s3cret", WebhookURL: rc.srv.URL})
	cl, err := meta.New(meta.Options{GraphBaseURL: srv.URL, DialogBaseURL: srv.URL, APIVersion: "v27.0", AppID: "1",
		AppSecret: meta.StaticSecret("s3cret"), LoginConfigID: "2", RedirectURL: "http://admin.localhost/cb"})
	if err != nil {
		t.Fatal(err)
	}
	wa := meta.NewWhatsApp(cl)
	var s metafake.Signup
	if postForm(t, srv.URL, "/dev/whatsapp/signup", url.Values{"kind": {"cloud"}}, &s) != http.StatusOK || s.Code == "" {
		t.Fatalf("signup = %+v", s)
	}
	token, err := wa.ExchangeCode(t.Context(), s.Code)
	if err != nil {
		t.Fatal(err)
	}
	if err := wa.Register(t.Context(), token, s.PhoneNumberID, "123456"); err != nil {
		t.Fatal(err)
	}
	tpl, err := wa.CreateTemplate(t.Context(), token, s.WABAID, appcampaigns.TemplateInput{
		Name: "natal_ab12cd34", Body: "Oi, {{1}}!", Footer: campaigns.Footer, Sample: "Maria"})
	if err != nil {
		t.Fatal(err)
	}
	var post metafake.WebhookPost
	postForm(t, srv.URL, "/dev/whatsapp/templates/review", url.Values{"id": {tpl.MetaID}, "event": {"APPROVED"}}, &post)
	if !post.Delivered {
		t.Fatalf("review post = %+v", post)
	}
	if c := rc.lastChange(t); c.Kind != appcampaigns.EventTemplateStatus || c.RefID != tpl.MetaID || c.Status != "APPROVED" ||
		c.WABAID != s.WABAID || c.OccurredAt.IsZero() {
		t.Errorf("template change = %+v", c)
	}
	id, err := wa.SendMarketing(t.Context(), token, s.PhoneNumberID,
		appcampaigns.MarketingMessage{To: "5519999998888", TemplateName: "natal_ab12cd34", FirstName: "Ana"})
	if err != nil {
		t.Fatal(err)
	}
	postForm(t, srv.URL, "/dev/whatsapp/messages/status", url.Values{"id": {id}, "status": {"failed"}, "code": {"131050"}}, &post)
	if c := rc.lastChange(t); c.Kind != appcampaigns.EventMessageStatus || c.RefID != id || c.Status != "failed" || c.ErrorCode != 131050 {
		t.Errorf("status change = %+v", c)
	}
	postForm(t, srv.URL, "/dev/whatsapp/messages/inbound", url.Values{"waba": {s.WABAID}, "from": {"551999998888"}}, &post)
	if c := rc.lastChange(t); c.Kind != appcampaigns.EventStop || c.From != "551999998888" || c.WABAID != s.WABAID {
		t.Errorf("stop change = %+v", c)
	}
	postForm(t, srv.URL, "/dev/whatsapp/quality", url.Values{"waba": {s.WABAID}, "tier": {"TIER_2K"}}, &post)
	if c := rc.lastChange(t); c.Kind != appcampaigns.EventQuality || c.RefID != s.Phone {
		t.Errorf("quality change = %+v", c)
	}
	if f, err := wa.ReadAccount(t.Context(), token, s.WABAID, s.PhoneNumberID); err != nil || f.Info.MessagingLimit != 2000 {
		t.Errorf("after the quality update: %+v, %v", f, err)
	}
	var state metafake.WhatsAppState
	resp, err := http.Get(srv.URL + "/dev/whatsapp")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if err := json.NewDecoder(resp.Body).Decode(&state); err != nil || len(state.Sends) != 1 || state.Sends[0].Status != "failed" ||
		len(state.Accounts) != 1 || !state.Accounts[0].Registered {
		t.Errorf("state = %+v, %v", state, err)
	}
}

func TestWhatsApp_LeversRefuseUnknownObjects(t *testing.T) {
	t.Parallel()
	_, srv, _ := serve(t, metafake.Options{})
	for path, v := range map[string]url.Values{
		"/dev/whatsapp/templates/review": {"id": {"999"}, "event": {"APPROVED"}},
		"/dev/whatsapp/messages/status":  {"id": {"wamid.X"}, "status": {"read"}},
		"/dev/whatsapp/messages/inbound": {"waba": {"999"}, "from": {"5519999998888"}},
		"/dev/whatsapp/quality":          {"waba": {"999"}},
	} {
		if got := postForm(t, srv.URL, path, v, nil); got != http.StatusNotFound {
			t.Errorf("%s: %d, want 404", path, got)
		}
	}
	if got := postForm(t, srv.URL, "/dev/whatsapp/messages/inbound", url.Values{"from": {"12"}}, nil); got != http.StatusBadRequest {
		t.Errorf("a bad number: %d", got)
	}
}

func TestWhatsApp_SignupPageAndSDK(t *testing.T) {
	t.Parallel()
	_, srv, c := serve(t, metafake.Options{AppID: "1", WhatsAppConfigID: "77"})
	a, body := get(t, c, srv.URL+"/sdk.js")
	if a.StatusCode != http.StatusOK || !strings.Contains(a.Header.Get("Content-Type"), "javascript") || !strings.Contains(body, "window.FB") {
		t.Errorf("sdk.js = %d %s", a.StatusCode, a.Header.Get("Content-Type"))
	}
	a, body = get(t, c, srv.URL+"/dev/whatsapp/signup?app_id=1&config_id=77&feature=whatsapp_business_app_onboarding")
	if a.StatusCode != http.StatusOK || !strings.Contains(body, "WA_EMBEDDED_SIGNUP") || !strings.Contains(body, `data-kind="coexistence"`) {
		t.Errorf("signup page = %d", a.StatusCode)
	}
	if _, body = get(t, c, srv.URL+"/dev/whatsapp/signup?app_id=1&config_id=77"); strings.Contains(body, `data-kind="coexistence"`) {
		t.Error("coexistence offered without its featureType")
	}
	if a, _ = get(t, c, srv.URL+"/dev/whatsapp/signup?app_id=1&config_id=78"); a.StatusCode != http.StatusBadRequest {
		t.Errorf("another configuration: %d", a.StatusCode)
	}
	if a, body = get(t, c, srv.URL+"/dev"); a.StatusCode != http.StatusOK || !strings.Contains(body, "WhatsApp (campanhas)") {
		t.Errorf("/dev = %d", a.StatusCode)
	}
}
