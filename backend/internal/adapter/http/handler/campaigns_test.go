package handler_test

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3filter"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/handler"
	appcampaigns "github.com/bergsantana/encomendo/backend/internal/app/campaigns"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/campaigns"
	"github.com/bergsantana/encomendo/backend/internal/domain/leads"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

var (
	campaignID = shared.ID{0x01, 0x92, 0xf3, 0xa4, 0xb5, 0xc6, 0x7d, 0x8e, 0x9f, 0xab, 0xcd, 0xef, 0x01, 0x23, 0x45, 0x70}
	templateID = shared.ID{0x01, 0x92, 0xf3, 0xa4, 0xb5, 0xc6, 0x7d, 0x8e, 0x9f, 0xab, 0xcd, 0xef, 0x01, 0x23, 0x45, 0x71}
	campAt     = time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	brl32, _   = shared.NewMoney(32, "BRL")
	brl3200, _ = shared.NewMoney(3200, "BRL")
	campMember = &appcampaigns.Actor{ID: shared.UserID{4}, Name: "Ana"}
)

// campaignsUseCases answers fixed views, or err, and records what it was
// asked.
type campaignsUseCases struct {
	account  appcampaigns.AccountView
	start    appcampaigns.SignupStart
	template appcampaigns.TemplateView
	campaign appcampaigns.CampaignView
	preview  appcampaigns.PreviewView
	news     appcampaigns.NewsView
	err      error
	got      any
	status   string
}

func (u *campaignsUseCases) StartSignup(context.Context) (appcampaigns.SignupStart, error) {
	return u.start, u.err
}
func (u *campaignsUseCases) CompleteSignup(_ context.Context, in appcampaigns.SignupInput) (appcampaigns.AccountView, error) {
	u.got = in
	return u.account, u.err
}
func (u *campaignsUseCases) Account(context.Context) (appcampaigns.AccountView, error) {
	return u.account, u.err
}
func (u *campaignsUseCases) Disconnect(context.Context) error { return u.err }
func (u *campaignsUseCases) Templates(context.Context) ([]appcampaigns.TemplateView, error) {
	return []appcampaigns.TemplateView{u.template}, u.err
}
func (u *campaignsUseCases) CreateTemplate(_ context.Context, in appcampaigns.NewTemplateInput) (appcampaigns.TemplateView, error) {
	u.got = in
	return u.template, u.err
}
func (u *campaignsUseCases) DeleteTemplate(context.Context, shared.ID) error { return u.err }
func (u *campaignsUseCases) Campaigns(_ context.Context, status string, _ shared.PageRequest) (shared.Page[appcampaigns.CampaignView], error) {
	u.status = status
	return shared.Page[appcampaigns.CampaignView]{Items: []appcampaigns.CampaignView{u.campaign}, NextCursor: "next"}, u.err
}
func (u *campaignsUseCases) Preview(_ context.Context, in appcampaigns.PreviewInput) (appcampaigns.PreviewView, error) {
	u.got = in
	return u.preview, u.err
}
func (u *campaignsUseCases) CreateCampaign(_ context.Context, in appcampaigns.CampaignInput) (appcampaigns.CampaignView, error) {
	u.got = in
	return u.campaign, u.err
}
func (u *campaignsUseCases) Campaign(context.Context, shared.ID) (appcampaigns.CampaignView, error) {
	return u.campaign, u.err
}
func (u *campaignsUseCases) UpdateCampaign(_ context.Context, in appcampaigns.UpdateInput) (appcampaigns.CampaignView, error) {
	u.got = in
	return u.campaign, u.err
}
func (u *campaignsUseCases) DeleteCampaign(context.Context, shared.ID) error { return u.err }
func (u *campaignsUseCases) SendCampaign(_ context.Context, in appcampaigns.SendInput) (appcampaigns.CampaignView, error) {
	u.got = in
	return u.campaign, u.err
}
func (u *campaignsUseCases) CancelCampaign(_ context.Context, in appcampaigns.CancelInput) (appcampaigns.CampaignView, error) {
	u.got = in
	return u.campaign, u.err
}
func (u *campaignsUseCases) CustomerNews(context.Context, shared.CustomerID) (appcampaigns.NewsView, error) {
	return u.news, u.err
}
func (u *campaignsUseCases) SetCustomerNews(_ context.Context, _ shared.CustomerID, on bool) (appcampaigns.NewsView, error) {
	u.got = on
	return u.news, u.err
}
func (u *campaignsUseCases) LeadNews(context.Context, shared.ID) (appcampaigns.NewsView, error) {
	return u.news, u.err
}
func (u *campaignsUseCases) SetLeadNews(_ context.Context, _ shared.ID, on bool) (appcampaigns.NewsView, error) {
	u.got = on
	return u.news, u.err
}

// fullCampaigns is a use case answering every view with every field the
// contract allows.
func fullCampaigns() *campaignsUseCases {
	ready := true
	return &campaignsUseCases{
		start: appcampaigns.SignupStart{AppID: "123", ConfigID: "456", APIVersion: "v27.0", State: "s-1", Coexistence: true, SessionInfoVersion: "3"},
		account: appcampaigns.AccountView{
			State: "connected", CostPerMessage: brl32, Coexistence: true, ConnectedAt: campAt, CheckedAt: campAt,
			Info: campaigns.NumberInfo{Phone: "5511988887777", DisplayName: "Alta RPM", NameStatus: campaigns.NameApproved,
				Quality: campaigns.QualityHigh, MessagingLimit: 250, BillingReady: &ready},
		},
		template: appcampaigns.TemplateView{
			ID: templateID, Name: "Natal", MetaName: "natal_01234570", Body: "Oi, {{1}}! Chegaram os kits.", Footer: campaigns.Footer,
			Preview: "Oi, Maria! Chegaram os kits.", UsesName: true, Status: campaigns.TemplateRejected, RejectionReason: "Texto",
			Button:    &campaigns.Button{Label: "Ver na loja", Target: ads.Target{Kind: ads.TargetKit, ID: shared.ID{5}}, URL: "https://alta.encomendo.com.br/kits/x"},
			CreatedBy: campMember, CreatedAt: campAt, UpdatedAt: campAt,
		},
		campaign: sendingCampaign(),
		preview: appcampaigns.PreviewView{
			Count: campaigns.Count{InAudience: 120, SkippedRecent: 10, SkippedNoName: 10}, CostPerMessage: brl32,
			EstimatedCost: brl3200, SendingDays: 1,
		},
		news: appcampaigns.NewsView{Subscribed: true, History: []appcampaigns.ConsentView{
			{Source: campaigns.ConsentStaff, GivenAt: campAt, GivenBy: campMember},
			{Source: campaigns.ConsentFinalizar, GivenAt: campAt, Order: &appcampaigns.OrderRef{ID: shared.OrderID{7}, Number: 231},
				ClosedAt: campAt, CloseSource: campaigns.CloseReplyStop},
			{Source: campaigns.ConsentLeadForm, GivenAt: campAt, Lead: shared.ID{8}, ClosedAt: campAt,
				CloseSource: campaigns.CloseStaff, ClosedBy: campMember},
		}},
	}
}

func sendingCampaign() appcampaigns.CampaignView {
	return appcampaigns.CampaignView{
		ID: campaignID, Name: "Natal", Status: campaigns.CampaignSending,
		Template: appcampaigns.TemplateRef{ID: templateID, Name: "Natal", Status: campaigns.TemplateApproved, Preview: "Oi, Maria!"},
		Audience: campaigns.Audience{Kind: campaigns.AudienceRecentCustomers, Days: 30},
		Results: &appcampaigns.ResultsView{
			Count: campaigns.Count{InAudience: 120, SkippedRecent: 10, SkippedNoName: 10}, Waiting: 40, Sent: 60, Delivered: 50,
			Read: 30, Failed: 5, NotSent: 0, Stops: 1, CostPerMessage: brl32, EstimatedCost: brl3200,
			Failures: appcampaigns.Failures{NotOnWhatsApp: 2, StoppedOffers: 1, MetaLimit: 1, Other: 1}, UpdatedAt: campAt,
		},
		Issue: campaigns.IssueBilling, NextSendAt: campAt.Add(time.Hour), WaitReason: campaigns.WaitDailyLimit, SentSoFar: 65,
		CreatedBy: campMember, StartedBy: campMember, StartedAt: campAt, CreatedAt: campAt, Version: 3,
	}
}

func campaignsMux(t *testing.T, uc *campaignsUseCases) *http.ServeMux {
	t.Helper()
	h, err := handler.NewCampaigns(uc, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	const (
		wa       = "/api/v1/admin/campaigns/whatsapp"
		tpl      = "/api/v1/admin/message-templates"
		base     = "/api/v1/admin/campaigns"
		campaign = base + "/{campaignId}"
	)
	mux := http.NewServeMux()
	for pattern, fn := range map[string]http.HandlerFunc{
		"POST " + wa + "/signup": h.StartSignup, "GET " + wa + "/account": h.GetAccount, "POST " + wa + "/account": h.CompleteSignup,
		"DELETE " + wa + "/account": h.Disconnect, "GET " + tpl: h.ListTemplates, "POST " + tpl: h.CreateTemplate,
		"DELETE " + tpl + "/{templateId}": h.DeleteTemplate, "GET " + base: h.ListCampaigns, "POST " + base: h.CreateCampaign,
		"POST " + base + "/audience": h.PreviewAudience, "GET " + campaign: h.GetCampaign, "PUT " + campaign: h.UpdateCampaign,
		"DELETE " + campaign: h.DeleteCampaign, "POST " + campaign + "/send": h.SendCampaign, "POST " + campaign + "/cancel": h.CancelCampaign,
		"GET /api/v1/admin/customers/{customerId}/whatsapp-news": h.GetCustomerNews,
		"PUT /api/v1/admin/customers/{customerId}/whatsapp-news": h.SetCustomerNews,
		"GET /api/v1/admin/leads/{leadId}/whatsapp-news":         h.GetLeadNews,
		"PUT /api/v1/admin/leads/{leadId}/whatsapp-news":         h.SetLeadNews,
	} {
		mux.HandleFunc(pattern, fn)
	}
	return mux
}

func campaignRequest(method, path, body, key string) *http.Request {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if key != "" {
		req.Header.Set("Idempotency-Key", key)
	}
	return req
}

// serveCampaign serves one request, after checking the request fits the
// contract, and checks the answer does too.
func serveCampaign(t *testing.T, uc *campaignsUseCases, method, path, body, key string) *httptest.ResponseRecorder {
	t.Helper()
	checkCampaignRequest(t, campaignRequest(method, path, body, key))
	rec := httptest.NewRecorder()
	campaignsMux(t, uc).ServeHTTP(rec, campaignRequest(method, path, body, key))
	checkContract(t, campaignRequest(method, path, body, key), rec)
	return rec
}

// checkCampaignRequest fails t unless req is a request the contract
// accepts, so the tests below send only what the admin may.
func checkCampaignRequest(t *testing.T, req *http.Request) {
	t.Helper()
	router, err := loadSpec()
	if err != nil {
		t.Fatal(err)
	}
	route, params, err := router.FindRoute(req)
	if err != nil {
		t.Fatalf("%s %s is not in the contract: %v", req.Method, req.URL.Path, err)
	}
	opts := &openapi3filter.Options{AuthenticationFunc: openapi3filter.NoopAuthenticationFunc}
	in := &openapi3filter.RequestValidationInput{Request: req, PathParams: params, Route: route, Options: opts}
	if err := openapi3filter.ValidateRequest(context.Background(), in); err != nil {
		t.Fatalf("%s %s: the contract refuses the request: %v", req.Method, req.URL.Path, err)
	}
}

const (
	templateBody = `{"name":"Natal","body":"Oi, {{1}}! Chegaram os kits.","button":{"label":"Ver na loja","target":{"kind":"kit","id":"0192f3a4-b5c6-7d8e-9fab-cdef01234571"}}}`
	campaignBody = `{"name":"Natal","templateId":"0192f3a4-b5c6-7d8e-9fab-cdef01234571","audience":{"kind":"leads","leadStatus":"talking"}}`
)

func TestCampaigns_AnswersFitTheContract(t *testing.T) {
	t.Parallel()
	campaign := "/api/v1/admin/campaigns/" + campaignID.String()
	for _, c := range []struct {
		method, path, body, key string
		want                    int
	}{
		{"POST", "/api/v1/admin/campaigns/whatsapp/signup", `{}`, "", 200},
		{"GET", "/api/v1/admin/campaigns/whatsapp/account", "", "", 200},
		{"POST", "/api/v1/admin/campaigns/whatsapp/account", `{"state":"s-1","code":"c","wabaId":"11","phoneNumberId":"22"}`, "", 200},
		{"DELETE", "/api/v1/admin/campaigns/whatsapp/account", "", "", 204},
		{"GET", "/api/v1/admin/message-templates", "", "", 200},
		{"POST", "/api/v1/admin/message-templates", templateBody, "k-1", 201},
		{"DELETE", "/api/v1/admin/message-templates/" + templateID.String(), "", "", 204},
		{"GET", "/api/v1/admin/campaigns?status=sending&limit=10", "", "", 200},
		{"POST", "/api/v1/admin/campaigns", campaignBody, "", 201},
		{"POST", "/api/v1/admin/campaigns/audience", `{"audience":{"kind":"all_consented"},"templateId":"0192f3a4-b5c6-7d8e-9fab-cdef01234571"}`, "", 200},
		{"GET", campaign, "", "", 200},
		{"PUT", campaign, `{"name":"Natal","templateId":"0192f3a4-b5c6-7d8e-9fab-cdef01234571","audience":{"kind":"recent_customers","days":30},"version":1}`, "", 200},
		{"DELETE", campaign, "", "", 204},
		{"POST", campaign + "/send", `{"version":1,"expectedRecipients":100}`, "k-2", 200},
		{"POST", campaign + "/cancel", `{"version":3}`, "", 200},
		{"GET", "/api/v1/admin/customers/" + leadID.String() + "/whatsapp-news", "", "", 200},
		{"PUT", "/api/v1/admin/customers/" + leadID.String() + "/whatsapp-news", `{"subscribed":true}`, "", 200},
		{"GET", "/api/v1/admin/leads/" + leadID.String() + "/whatsapp-news", "", "", 200},
		{"PUT", "/api/v1/admin/leads/" + leadID.String() + "/whatsapp-news", `{"subscribed":false}`, "", 200},
	} {
		if rec := serveCampaign(t, fullCampaigns(), c.method, c.path, c.body, c.key); rec.Code != c.want {
			t.Errorf("%s %s: %d %s, want %d", c.method, c.path, rec.Code, rec.Body.String(), c.want)
		}
	}
}

func TestCampaigns_InputsReachTheUseCases(t *testing.T) {
	t.Parallel()
	uc := fullCampaigns()
	serveCampaign(t, uc, "POST", "/api/v1/admin/message-templates", templateBody, "k-1")
	tpl, _ := uc.got.(appcampaigns.NewTemplateInput)
	if tpl.Key.Key != "k-1" || tpl.Key.RequestHash == [32]byte{} || tpl.Button == nil || tpl.Button.Target.Kind != ads.TargetKit || tpl.Name != "Natal" {
		t.Errorf("template input = %+v", tpl)
	}
	serveCampaign(t, uc, "POST", "/api/v1/admin/campaigns", campaignBody, "")
	in, _ := uc.got.(appcampaigns.CampaignInput)
	if in.Template != templateID || in.Audience.Kind != campaigns.AudienceLeads || in.Audience.LeadStatus != leads.StatusTalking {
		t.Errorf("campaign input = %+v", in)
	}
	serveCampaign(t, uc, "POST", "/api/v1/admin/campaigns/"+campaignID.String()+"/send", `{"version":2,"expectedRecipients":100}`, "k-2")
	send, _ := uc.got.(appcampaigns.SendInput)
	if send.ID != campaignID || send.Version != 2 || send.Expected != 100 || send.Key.Key != "k-2" {
		t.Errorf("send input = %+v", send)
	}
	serveCampaign(t, uc, "GET", "/api/v1/admin/campaigns?status=draft", "", "")
	if uc.status != "draft" {
		t.Errorf("the list was asked %q", uc.status)
	}
	serveCampaign(t, uc, "PUT", "/api/v1/admin/leads/"+leadID.String()+"/whatsapp-news", `{"subscribed":true}`, "")
	if on, _ := uc.got.(bool); !on {
		t.Error("subscribed true did not reach the use case")
	}
}

func TestCampaigns_ShapesFollowTheirState(t *testing.T) {
	t.Parallel()
	uc := fullCampaigns()
	uc.start.Coexistence = false
	rec := serveCampaign(t, uc, "POST", "/api/v1/admin/campaigns/whatsapp/signup", `{}`, "")
	if strings.Contains(rec.Body.String(), "featureType") || !strings.Contains(rec.Body.String(), `"sessionInfoVersion":"3"`) ||
		rec.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("signup without coexistence: %s", rec.Body.String())
	}
	uc.account = appcampaigns.AccountView{State: appcampaigns.AccountNone, CostPerMessage: brl32}
	rec = serveCampaign(t, uc, "GET", "/api/v1/admin/campaigns/whatsapp/account", "", "")
	if got := decodeObject(t, rec.Body.Bytes()); len(got) != 2 {
		t.Errorf("no account answers state and price only: %s", rec.Body.String())
	}
	uc = fullCampaigns()
	uc.account.Info.MessagingLimit, uc.account.Info.BillingReady = 0, nil
	rec = serveCampaign(t, uc, "GET", "/api/v1/admin/campaigns/whatsapp/account", "", "")
	if !strings.Contains(rec.Body.String(), `"messagingLimit":null`) || strings.Contains(rec.Body.String(), "billingReady") {
		t.Errorf("no limit, billing unknown: %s", rec.Body.String())
	}
	uc.campaign.Status, uc.campaign.NextSendAt, uc.campaign.Results, uc.campaign.Issue = campaigns.CampaignDraft, time.Time{}, nil, ""
	p := uc.preview
	uc.campaign.Preview = &p
	rec = serveCampaign(t, uc, "GET", "/api/v1/admin/campaigns/"+campaignID.String(), "", "")
	for _, absent := range []string{"waitReason", "sentSoFar", "nextSendAt", "results"} {
		if strings.Contains(rec.Body.String(), absent) {
			t.Errorf("a draft answered %s: %s", absent, rec.Body.String())
		}
	}
	if !strings.Contains(rec.Body.String(), `"preview":{`) || !strings.Contains(rec.Body.String(), `"messagingLimit":null`) {
		t.Errorf("a draft has no preview: %s", rec.Body.String())
	}
	rec = serveCampaign(t, fullCampaigns(), "GET", "/api/v1/admin/campaigns/"+campaignID.String(), "", "")
	if !strings.Contains(rec.Body.String(), `"waitReason":"daily_limit"`) || !strings.Contains(rec.Body.String(), `"sentSoFar":65`) {
		t.Errorf("a sending campaign: %s", rec.Body.String())
	}
}

// phoneShaped finds a Brazilian WhatsApp number anywhere in an answer.
var phoneShaped = regexp.MustCompile(`55[1-9]{2}9?[0-9]{8}`)

// Rule 7 and ADR 0043: no campaign or template answer names the people a
// campaign reaches, and none carries a token or Meta's account ids. Only the
// store's own number is on the account.
func TestCampaigns_NoAnswerListsAPerson(t *testing.T) {
	t.Parallel()
	campaign := "/api/v1/admin/campaigns/" + campaignID.String()
	for _, c := range []struct{ method, path, body, key string }{
		{"GET", "/api/v1/admin/message-templates", "", ""},
		{"GET", "/api/v1/admin/campaigns", "", ""},
		{"POST", "/api/v1/admin/campaigns/audience", `{"audience":{"kind":"all_consented"}}`, ""},
		{"GET", campaign, "", ""},
		{"POST", campaign + "/send", `{"version":1,"expectedRecipients":100}`, "k"},
		{"POST", campaign + "/cancel", `{"version":3}`, ""},
	} {
		body := serveCampaign(t, fullCampaigns(), c.method, c.path, c.body, c.key).Body.String()
		if phoneShaped.MatchString(body) || strings.Contains(body, "token") || strings.Contains(body, "waba") {
			t.Errorf("%s %s: %s", c.method, c.path, body)
		}
	}
	body := serveCampaign(t, fullCampaigns(), "GET", "/api/v1/admin/campaigns/whatsapp/account", "", "").Body.String()
	if strings.Contains(body, "token") || strings.Contains(body, "waba") || strings.Contains(body, "phoneNumberId") {
		t.Errorf("the account: %s", body)
	}
}

func TestCampaigns_Refusals(t *testing.T) {
	t.Parallel()
	campaign := "/api/v1/admin/campaigns/" + campaignID.String()
	send := campaign + "/send"
	sendBody := `{"version":1,"expectedRecipients":100}`
	for name, c := range map[string]struct {
		err                     error
		method, path, body, key string
		status                  int
		code                    string
	}{
		"no account":   {appcampaigns.ErrNotConnected, "POST", send, sendBody, "k", 409, "whatsapp_not_connected"},
		"reconnect":    {&campaigns.AccountRefusal{Reconnect: true, Title: campaigns.MsgReconnect}, "POST", send, sendBody, "k", 409, "whatsapp_not_connected"},
		"token":        {appcampaigns.ErrWhatsAppUnauthorized, "POST", "/api/v1/admin/message-templates", templateBody, "k", 409, "whatsapp_not_connected"},
		"billing":      {&campaigns.AccountRefusal{Title: campaigns.MsgNoBilling}, "POST", send, sendBody, "k", 409, "whatsapp_not_ready"},
		"template":     {&campaigns.TemplateRefusal{Title: "Este modelo foi pausado pela Meta."}, "POST", send, sendBody, "k", 409, "template_not_approved"},
		"in use":       {&appcampaigns.TemplateInUseError{Campaigns: []appcampaigns.Ref{{ID: campaignID, Name: "Natal"}}}, "DELETE", "/api/v1/admin/message-templates/" + templateID.String(), "", "", 409, "template_in_use"},
		"sending":      {appcampaigns.ErrCampaignSending, "POST", send, sendBody, "k", 409, "campaign_sending"},
		"changed":      {&appcampaigns.AudienceChangedError{Preview: fullCampaigns().preview}, "POST", send, sendBody, "k", 409, "audience_changed"},
		"sent":         {&appcampaigns.MoveRefusedError{Title: appcampaigns.MsgAlreadySent}, "PUT", campaign, `{"name":"N","templateId":"0192f3a4-b5c6-7d8e-9fab-cdef01234571","audience":{"kind":"all_consented"},"version":1}`, "", 409, "invalid_transition"},
		"stale":        {shared.ErrVersionConflict, "POST", campaign + "/cancel", `{"version":1}`, "", 409, "version_conflict"},
		"not on air":   {appcampaigns.ErrStoreNotPublished, "POST", "/api/v1/admin/message-templates", templateBody, "k", 409, "store_not_published"},
		"in flight":    {appshared.ErrIdempotencyKeyInFlight, "POST", "/api/v1/admin/message-templates", templateBody, "k", 409, "conflict"},
		"meta refused": {&appcampaigns.ProviderRefusedError{Title: appcampaigns.MsgTemplateRefused, Err: &appcampaigns.Refusal{Code: 100, Message: "Invalid parameter"}}, "POST", "/api/v1/admin/message-templates", templateBody, "k", 422, "provider_refused"},
		"signup refused": {&appcampaigns.ProviderRefusedError{Title: appcampaigns.MsgSignupRefused, Err: &appcampaigns.Refusal{Code: 100}},
			"POST", "/api/v1/admin/campaigns/whatsapp/account", `{"state":"s","code":"c","wabaId":"1","phoneNumberId":"2"}`, "", 422, "provider_refused"},
		"meta down": {appcampaigns.ErrWhatsAppUnavailable, "POST", "/api/v1/admin/campaigns/whatsapp/account", `{"state":"s","code":"c","wabaId":"1","phoneNumberId":"2"}`, "", 503, "provider_unavailable"},
		"meta busy": {appcampaigns.ErrWhatsAppBusy, "DELETE", "/api/v1/admin/message-templates/" + templateID.String(), "", "", 503, "provider_unavailable"},
		"expired":   {appcampaigns.ErrSignupExpired, "POST", "/api/v1/admin/campaigns/whatsapp/account", `{"state":"s","code":"c","wabaId":"1","phoneNumberId":"2"}`, "", 400, "invalid"},
		"taken":     {appcampaigns.ErrNumberTaken, "POST", "/api/v1/admin/campaigns/whatsapp/account", `{"state":"s","code":"c","wabaId":"1","phoneNumberId":"2"}`, "", 400, "invalid"},
		"erased":    {appcampaigns.ErrLeadErased, "PUT", "/api/v1/admin/leads/" + leadID.String() + "/whatsapp-news", `{"subscribed":true}`, "", 409, "lead_anonymized"},
		"off":       {appcampaigns.ErrCampaignsOff, "GET", "/api/v1/admin/campaigns", "", "", 404, "not_found"},
		"not found": {appcampaigns.ErrCampaignNotFound, "GET", campaign, "", "", 404, "not_found"},
		"forbidden": {shared.ErrForbidden, "POST", campaign + "/cancel", `{"version":1}`, "", 403, "forbidden"},
	} {
		uc := fullCampaigns()
		uc.err = c.err
		rec := serveCampaign(t, uc, c.method, c.path, c.body, c.key)
		if rec.Code != c.status || !strings.Contains(rec.Body.String(), `"code":"`+c.code+`"`) {
			t.Errorf("%s: %d %s, want %d %s", name, rec.Code, rec.Body.String(), c.status, c.code)
		}
		if strings.Contains(rec.Body.String(), "Invalid parameter") {
			t.Errorf("%s: Meta's own text reached the answer: %s", name, rec.Body.String())
		}
	}
	// A send without its key: the contract requires the header, so only the
	// answer is checked.
	noKey := fullCampaigns()
	noKey.err = appcampaigns.ErrIdempotencyKeyRequired
	rec := httptest.NewRecorder()
	campaignsMux(t, noKey).ServeHTTP(rec, campaignRequest("POST", send, sendBody, ""))
	checkContract(t, campaignRequest("POST", send, sendBody, ""), rec)
	if rec.Code != 400 || !strings.Contains(rec.Body.String(), `"code":"idempotency_key_required"`) {
		t.Errorf("no key: %d %s", rec.Code, rec.Body.String())
	}
	uc := fullCampaigns()
	uc.err = &appcampaigns.AudienceChangedError{Preview: uc.preview}
	rec = serveCampaign(t, uc, "POST", send, sendBody, "k")
	if !strings.Contains(rec.Body.String(), `"audiencePreview":{"inAudience":120`) {
		t.Errorf("audience_changed holds no preview: %s", rec.Body.String())
	}
	uc.err = &appcampaigns.TemplateInUseError{Campaigns: []appcampaigns.Ref{{ID: campaignID, Name: "Natal"}}}
	rec = serveCampaign(t, uc, "DELETE", "/api/v1/admin/message-templates/"+templateID.String(), "", "")
	if !strings.Contains(rec.Body.String(), campaignID.String()) {
		t.Errorf("template_in_use names no campaign: %s", rec.Body.String())
	}
}

func TestCampaigns_BadRequests(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct{ method, path, body string }{
		"bad status":      {"GET", "/api/v1/admin/campaigns?status=nope", ""},
		"bad waba":        {"POST", "/api/v1/admin/campaigns/whatsapp/account", `{"state":"s","code":"c","wabaId":"x1","phoneNumberId":"2"}`},
		"no subscribed":   {"PUT", "/api/v1/admin/leads/" + leadID.String() + "/whatsapp-news", `{}`},
		"unknown field":   {"POST", "/api/v1/admin/campaigns", `{"name":"N","templateId":"0192f3a4-b5c6-7d8e-9fab-cdef01234571","audience":{"kind":"all_consented"},"x":1}`},
		"bad target":      {"POST", "/api/v1/admin/message-templates", `{"name":"N","body":"b","button":{"label":"Ver","target":{"kind":"kit"}}}`},
		"no expected":     {"POST", "/api/v1/admin/campaigns/" + campaignID.String() + "/send", `{"version":1}`},
		"no version":      {"POST", "/api/v1/admin/campaigns/" + campaignID.String() + "/cancel", `{}`},
		"bad signup body": {"POST", "/api/v1/admin/campaigns/whatsapp/signup", `{"x":1}`},
	} {
		uc := fullCampaigns()
		rec := httptest.NewRecorder()
		campaignsMux(t, uc).ServeHTTP(rec, campaignRequest(c.method, c.path, c.body, "k"))
		checkContract(t, campaignRequest(c.method, c.path, c.body, "k"), rec)
		if rec.Code != 400 || uc.got != nil {
			t.Errorf("%s: %d %s, reached %v", name, rec.Code, rec.Body.String(), uc.got)
		}
	}
	rec := httptest.NewRecorder()
	campaignsMux(t, fullCampaigns()).ServeHTTP(rec, campaignRequest("GET", "/api/v1/admin/campaigns/nope", "", ""))
	if rec.Code != 404 {
		t.Errorf("a campaign id that is no id: %d", rec.Code)
	}
}
