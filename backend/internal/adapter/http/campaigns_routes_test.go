package http

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/handler"
	"github.com/bergsantana/encomendo/backend/internal/adapter/http/middleware"
	"github.com/bergsantana/encomendo/backend/internal/adapter/http/ratelimit"
	"github.com/bergsantana/encomendo/backend/internal/adapter/meta"
	appcampaigns "github.com/bergsantana/encomendo/backend/internal/app/campaigns"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/platform/config"
)

// aCampaignID names a campaign or a template for the routes that name one.
const aCampaignID = "0192f3a4-b5c6-7d8e-9fab-cdef01234570"

// adminCampaignOperations are the admin routes of Campanhas de WhatsApp
// (ADR 0043, phase 5), with a body each use case would accept.
var adminCampaignOperations = []struct{ method, path, body string }{
	{"POST", "/api/v1/admin/campaigns/whatsapp/signup", `{}`},
	{"GET", "/api/v1/admin/campaigns/whatsapp/account", ""},
	{"POST", "/api/v1/admin/campaigns/whatsapp/account", `{"state":"s","code":"c","wabaId":"1","phoneNumberId":"2"}`},
	{"DELETE", "/api/v1/admin/campaigns/whatsapp/account", ""},
	{"GET", "/api/v1/admin/message-templates", ""},
	{"POST", "/api/v1/admin/message-templates", `{"name":"Natal","body":"Oi, {{1}}! Chegou."}`},
	{"DELETE", "/api/v1/admin/message-templates/" + aCampaignID, ""},
	{"GET", "/api/v1/admin/campaigns", ""},
	{"POST", "/api/v1/admin/campaigns", `{"name":"N","templateId":"` + aCampaignID + `","audience":{"kind":"all_consented"}}`},
	{"POST", "/api/v1/admin/campaigns/audience", `{"audience":{"kind":"all_consented"}}`},
	{"GET", "/api/v1/admin/campaigns/" + aCampaignID, ""},
	{"PUT", "/api/v1/admin/campaigns/" + aCampaignID, `{"name":"N","templateId":"` + aCampaignID + `","audience":{"kind":"all_consented"},"version":1}`},
	{"DELETE", "/api/v1/admin/campaigns/" + aCampaignID, ""},
	{"POST", "/api/v1/admin/campaigns/" + aCampaignID + "/send", `{"version":1,"expectedRecipients":3}`},
	{"POST", "/api/v1/admin/campaigns/" + aCampaignID + "/cancel", `{"version":1}`},
	{"GET", "/api/v1/admin/customers/" + aCampaignID + "/whatsapp-news", ""},
	{"PUT", "/api/v1/admin/customers/" + aCampaignID + "/whatsapp-news", `{"subscribed":true}`},
	{"GET", "/api/v1/admin/leads/" + aLeadID + "/whatsapp-news", ""},
	{"PUT", "/api/v1/admin/leads/" + aLeadID + "/whatsapp-news", `{"subscribed":false}`},
}

// campaignsReached is an appcampaigns.UseCases that counts each call and
// refuses it.
type campaignsReached struct{ n *int }

func (u campaignsReached) hit() error { *u.n++; return shared.ErrForbidden }

func (u campaignsReached) StartSignup(context.Context) (appcampaigns.SignupStart, error) {
	return appcampaigns.SignupStart{}, u.hit()
}
func (u campaignsReached) CompleteSignup(context.Context, appcampaigns.SignupInput) (appcampaigns.AccountView, error) {
	return appcampaigns.AccountView{}, u.hit()
}
func (u campaignsReached) Account(context.Context) (appcampaigns.AccountView, error) {
	return appcampaigns.AccountView{}, u.hit()
}
func (u campaignsReached) Disconnect(context.Context) error { return u.hit() }
func (u campaignsReached) Templates(context.Context) ([]appcampaigns.TemplateView, error) {
	return nil, u.hit()
}
func (u campaignsReached) CreateTemplate(context.Context, appcampaigns.NewTemplateInput) (appcampaigns.TemplateView, error) {
	return appcampaigns.TemplateView{}, u.hit()
}
func (u campaignsReached) DeleteTemplate(context.Context, shared.ID) error { return u.hit() }
func (u campaignsReached) Campaigns(context.Context, string, shared.PageRequest) (shared.Page[appcampaigns.CampaignView], error) {
	return shared.Page[appcampaigns.CampaignView]{}, u.hit()
}
func (u campaignsReached) Preview(context.Context, appcampaigns.PreviewInput) (appcampaigns.PreviewView, error) {
	return appcampaigns.PreviewView{}, u.hit()
}
func (u campaignsReached) CreateCampaign(context.Context, appcampaigns.CampaignInput) (appcampaigns.CampaignView, error) {
	return appcampaigns.CampaignView{}, u.hit()
}
func (u campaignsReached) Campaign(context.Context, shared.ID) (appcampaigns.CampaignView, error) {
	return appcampaigns.CampaignView{}, u.hit()
}
func (u campaignsReached) UpdateCampaign(context.Context, appcampaigns.UpdateInput) (appcampaigns.CampaignView, error) {
	return appcampaigns.CampaignView{}, u.hit()
}
func (u campaignsReached) DeleteCampaign(context.Context, shared.ID) error { return u.hit() }
func (u campaignsReached) SendCampaign(context.Context, appcampaigns.SendInput) (appcampaigns.CampaignView, error) {
	return appcampaigns.CampaignView{}, u.hit()
}
func (u campaignsReached) CancelCampaign(context.Context, appcampaigns.CancelInput) (appcampaigns.CampaignView, error) {
	return appcampaigns.CampaignView{}, u.hit()
}
func (u campaignsReached) CustomerNews(context.Context, shared.CustomerID) (appcampaigns.NewsView, error) {
	return appcampaigns.NewsView{}, u.hit()
}
func (u campaignsReached) SetCustomerNews(context.Context, shared.CustomerID, bool) (appcampaigns.NewsView, error) {
	return appcampaigns.NewsView{}, u.hit()
}
func (u campaignsReached) LeadNews(context.Context, shared.ID) (appcampaigns.NewsView, error) {
	return appcampaigns.NewsView{}, u.hit()
}
func (u campaignsReached) SetLeadNews(context.Context, shared.ID, bool) (appcampaigns.NewsView, error) {
	return appcampaigns.NewsView{}, u.hit()
}

func campaignRequest(method, path, body, token string) *http.Request {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Idempotency-Key", "k-1")
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	return r
}

// While campaigns are not served every campaigns route answers 404, but
// only after authn and the suspended-store check, like every admin route.
func TestRouter_CampaignRoutesOffStillAuthenticate(t *testing.T) {
	t.Parallel()
	for _, op := range adminCampaignOperations {
		t.Run(op.method+" "+op.path, func(t *testing.T) {
			t.Parallel()
			checks := 0
			rec := httptest.NewRecorder()
			adminRouterWith(t, &tenancyReached{}, suspended{calls: &checks}).ServeHTTP(rec, campaignRequest(op.method, op.path, op.body, ""))
			if rec.Code != http.StatusUnauthorized || checks != 0 {
				t.Errorf("without a token: %d after %d checks, want 401", rec.Code, checks)
			}
			rec = httptest.NewRecorder()
			adminRouterWith(t, &tenancyReached{}, suspended{calls: &checks}).ServeHTTP(rec, campaignRequest(op.method, op.path, op.body, "staff"))
			if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), `"tenant_suspended"`) {
				t.Errorf("suspended store: %d %s", rec.Code, rec.Body.String())
			}
			rec = httptest.NewRecorder()
			adminRouterWith(t, &tenancyReached{}, activeStores{}).ServeHTTP(rec, campaignRequest(op.method, op.path, op.body, "staff"))
			if rec.Code != http.StatusNotFound {
				t.Errorf("active store: %d, want 404", rec.Code)
			}
		})
	}
}

// While campaigns are served every route reaches its use case behind authn.
func TestRouter_CampaignRoutesOnReachTheirUseCases(t *testing.T) {
	t.Parallel()
	log := slog.New(slog.DiscardHandler)
	calls := 0
	c, err := handler.NewCampaigns(campaignsReached{n: &calls}, log)
	if err != nil {
		t.Fatal(err)
	}
	router, err := NewRouter(log, Handlers{Health: handler.NewHealth(log, 0), Campaigns: c},
		RouterOptions{Authn: middleware.NewAuthn(tokens{}, openDenylist{}, log), Stores: activeStores{}, RateLimits: routerLimits(&countingLimiter{}), Plans: everyPlan{}})
	if err != nil {
		t.Fatal(err)
	}
	for _, op := range adminCampaignOperations {
		before := calls
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, campaignRequest(op.method, op.path, op.body, "staff"))
		if rec.Code != http.StatusForbidden || calls != before+1 {
			t.Errorf("%s %s: %d %s after %d calls, want the use case's 403", op.method, op.path, rec.Code, rec.Body.String(), calls-before)
		}
		rec = httptest.NewRecorder()
		router.ServeHTTP(rec, campaignRequest(op.method, op.path, op.body, ""))
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("%s %s without a token: %d", op.method, op.path, rec.Code)
		}
	}
}

// Rule 7: campaigns, templates and aceites are staff data. Every campaigns
// route is an admin route, and no store page route serves one.
func TestRouter_CampaignRoutesAreAdminOnly(t *testing.T) {
	t.Parallel()
	for pattern := range campaignsRoutes(&handler.Campaigns{}) {
		if !strings.Contains(pattern, " /api/v1/admin/") {
			t.Errorf("a campaigns route outside the admin: %s", pattern)
		}
	}
	for _, rt := range storeRoutes(&handler.Store{}, storeExtras{payments: &handler.StorePayments{}, privacy: &handler.StorePrivacy{}}) {
		for _, word := range []string{"campaign", "template", "whatsapp-news", "whatsapp/"} {
			if strings.Contains(rt.pattern, word) {
				t.Errorf("a store route serves %s: %s", word, rt.pattern)
			}
		}
	}
}

// "Conectar o WhatsApp" counts whatsapp-signup per IP before authn, on its
// start and its completion only.
func TestRouter_WhatsAppSignupHasItsOwnRule(t *testing.T) {
	t.Parallel()
	_, table := everyRouter(t, &countingLimiter{})
	for _, rt := range table {
		has := false
		for _, r := range rt.rules {
			has = has || r.Name == ratelimit.WhatsAppSignupByIP.Name
		}
		want := rt.pattern == "POST /api/v1/admin/campaigns/whatsapp/signup" || rt.pattern == "POST /api/v1/admin/campaigns/whatsapp/account"
		if has != want {
			t.Errorf("%s: whatsapp-signup %v, want %v", rt.pattern, has, want)
		}
	}
}

// whatsAppInbox records the WhatsApp changes it is offered and answers err.
type whatsAppInbox struct {
	got []appcampaigns.Change
	err error
}

func (r *whatsAppInbox) Store(_ context.Context, c appcampaigns.Change) (appcampaigns.WebhookOutcome, error) {
	r.got = append(r.got, c)
	return appcampaigns.WebhookStored, r.err
}

// whatsAppWebhookRouter is Meta's webhook with the WhatsApp side on when
// inbox is not nil.
func whatsAppWebhookRouter(t *testing.T, leads *recordingInbox, inbox *whatsAppInbox) http.Handler {
	t.Helper()
	log := slog.New(slog.DiscardHandler)
	p, err := ratelimit.NewPseudonyms([]byte(strings.Repeat("k", ratelimit.MinKeyLength)))
	if err != nil {
		t.Fatal(err)
	}
	d := handler.MetaWebhookDeps{
		Inbox: leads, Verify: func(b []byte, s string) bool { return meta.VerifySignature(b, s, metaSecret) },
		Parse: meta.ParseWebhook, VerifyToken: "the-verify-token", Limiter: &countingLimiter{},
		ClientIP: ratelimit.NewClientIP(config.DefaultTrustedProxies()), Pseudonyms: p, Log: log,
	}
	if inbox != nil {
		d.WhatsAppInbox, d.ParseWhatsApp = inbox, meta.ParseWhatsAppWebhook
	}
	h, err := handler.NewMetaWebhook(d)
	if err != nil {
		t.Fatal(err)
	}
	router, err := NewRouter(log, Handlers{Health: handler.NewHealth(log, 0), MetaWebhook: h}, RouterOptions{RateLimits: routerLimits(&countingLimiter{})})
	if err != nil {
		t.Fatal(err)
	}
	return router
}

// whatsAppBody is a delivery of one store's account: a status, a "Parar"
// from a person, a reply that is no stop, and a template review.
const whatsAppBody = `{"object":"whatsapp_business_account","entry":[{"id":"8888","time":1764849600,"changes":[` +
	`{"field":"messages","value":{"messaging_product":"whatsapp","metadata":{"phone_number_id":"9999"},` +
	`"statuses":[{"id":"wamid.AAA","status":"delivered","timestamp":"1764849600","recipient_id":"5511988887777"}],` +
	`"messages":[{"from":"551188887777","id":"wamid.BBB","timestamp":"1764849600","type":"text","text":{"body":"Parar"}},` +
	`{"from":"5511977776666","id":"wamid.CCC","timestamp":"1764849600","type":"text","text":{"body":"Quanto custa o kit?"}}]}},` +
	`{"field":"message_template_status_update","value":{"event":"APPROVED","message_template_id":12345,"reason":"NONE"}}]}]}`

func postMeta(router http.Handler, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/meta", strings.NewReader(body))
	r.Header.Set("X-Hub-Signature-256", meta.Sign([]byte(body), metaSecret))
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, r)
	return rec
}

func TestRouter_MetaWebhookStoresWhatsAppChanges(t *testing.T) {
	t.Parallel()
	inbox := &whatsAppInbox{}
	leads := &recordingInbox{}
	if rec := postMeta(whatsAppWebhookRouter(t, leads, inbox), whatsAppBody); rec.Code != http.StatusOK || rec.Body.Len() != 0 {
		t.Fatalf("a signed delivery: %d %q", rec.Code, rec.Body.String())
	}
	kinds := map[appcampaigns.EventKind]int{}
	for _, c := range inbox.got {
		kinds[c.Kind]++
		if c.WABAID != "8888" {
			t.Errorf("a change of account %q", c.WABAID)
		}
		// Encomendo is not an inbox: the reply that is no stop is never
		// stored, and a status never carries the recipient (rule 7).
		if c.RefID == "wamid.CCC" || c.From == "5511977776666" || c.From == "5511988887777" {
			t.Errorf("stored %+v", c)
		}
	}
	if kinds[appcampaigns.EventMessageStatus] != 1 || kinds[appcampaigns.EventStop] != 1 || kinds[appcampaigns.EventTemplateStatus] != 1 || len(leads.got) != 0 {
		t.Errorf("stored %+v (leads %d)", inbox.got, len(leads.got))
	}
	// With campaigns off a WhatsApp delivery is answered 200 and dropped.
	off := &recordingInbox{}
	if rec := postMeta(whatsAppWebhookRouter(t, off, nil), whatsAppBody); rec.Code != http.StatusOK || len(off.got) != 0 {
		t.Errorf("campaigns off: %d, %d leads", rec.Code, len(off.got))
	}
	if rec := postMeta(whatsAppWebhookRouter(t, &recordingInbox{}, &whatsAppInbox{err: errors.New("database down")}), whatsAppBody); rec.Code != http.StatusInternalServerError {
		t.Errorf("an inbox that failed: %d, want 500 so Meta retries", rec.Code)
	}
	if rec := postMeta(whatsAppWebhookRouter(t, &recordingInbox{}, &whatsAppInbox{err: shared.ErrInvalid}), whatsAppBody); rec.Code != http.StatusOK {
		t.Errorf("changes the inbox refused: %d, want 200 (dropped)", rec.Code)
	}
}

func TestNewMetaWebhook_WhatsAppDepsBothOrNone(t *testing.T) {
	t.Parallel()
	p, _ := ratelimit.NewPseudonyms([]byte(strings.Repeat("k", ratelimit.MinKeyLength)))
	_, err := handler.NewMetaWebhook(handler.MetaWebhookDeps{
		Inbox: &recordingInbox{}, Verify: func([]byte, string) bool { return true }, Parse: meta.ParseWebhook,
		VerifyToken: "the-verify-token", Limiter: &countingLimiter{}, Pseudonyms: p, Log: slog.New(slog.DiscardHandler),
		WhatsAppInbox: &whatsAppInbox{},
	})
	if err == nil {
		t.Error("an inbox with no parser was accepted")
	}
}
