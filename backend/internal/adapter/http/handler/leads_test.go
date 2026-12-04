package handler_test

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/handler"
	appads "github.com/bergsantana/encomendo/backend/internal/app/ads"
	appleads "github.com/bergsantana/encomendo/backend/internal/app/leads"
	"github.com/bergsantana/encomendo/backend/internal/domain/leads"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

var (
	leadID  = shared.ID{0x01, 0x92, 0xf3, 0xa4, 0xb5, 0xc6, 0x7d, 0x8e, 0x9f, 0xab, 0xcd, 0xef, 0x01, 0x23, 0x45, 0x68}
	leadAt  = time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	yesOpt  = true
	erasure = shared.DateOf(leadAt.AddDate(1, 0, 0), time.UTC)
)

// leadsUseCases answers fixed views, or err, and records what it was asked.
type leadsUseCases struct {
	view    appleads.View
	privacy appleads.PrivacyView
	err     error
	query   appleads.ListQuery
	moved   appleads.MoveInput
}

func (u *leadsUseCases) List(_ context.Context, q appleads.ListQuery, _ shared.PageRequest) (shared.Page[appleads.Summary], error) {
	u.query = q
	return shared.Page[appleads.Summary]{Items: []appleads.Summary{u.view.Summary}, NextCursor: "next"}, u.err
}
func (u *leadsUseCases) Get(context.Context, shared.ID) (appleads.View, error) { return u.view, u.err }
func (u *leadsUseCases) Create(context.Context, appleads.NewInput) (appleads.View, error) {
	return u.view, u.err
}
func (u *leadsUseCases) Correct(context.Context, appleads.CorrectInput) (appleads.View, error) {
	return u.view, u.err
}
func (u *leadsUseCases) Move(_ context.Context, in appleads.MoveInput) (appleads.View, error) {
	u.moved = in
	return u.view, u.err
}
func (u *leadsUseCases) AddNote(context.Context, appleads.NoteInput) (appleads.View, error) {
	return u.view, u.err
}
func (u *leadsUseCases) Anonymize(context.Context, appleads.VersionInput) (appleads.View, error) {
	return u.view, u.err
}
func (u *leadsUseCases) Today(context.Context) (appleads.TodayView, error) {
	return appleads.TodayView{NewCount: 3}, u.err
}
func (u *leadsUseCases) Privacy(context.Context) (appleads.PrivacyView, error) {
	return u.privacy, u.err
}

// fullLead is an Interessado with every field the contract allows.
func fullLead() appleads.View {
	ad := &appleads.Ref{ID: shared.ID{9}, Name: "Banco de couro"}
	order := &appleads.OrderRef{ID: shared.OrderID{7}, Number: "P-0231"}
	return appleads.View{
		Summary: appleads.Summary{
			ID: leadID, Status: leads.StatusNew, Name: "Maria Souza", Phone: "5592991234567",
			WhatsAppURL: "https://wa.me/5592991234567?text=Ol%C3%A1", Source: appleads.Source{Kind: leads.SourceMetaForm, Ad: ad},
			LastActivityAt: leadAt, CreatedAt: leadAt, Version: 2,
		},
		Email: "maria@x.com", Customer: &appleads.Ref{ID: shared.ID{3}, Name: "Maria Cliente"}, AnonymizesOn: &erasure,
		Entries: []appleads.EntryView{
			{Kind: leads.EntryStatus, At: leadAt, By: &appleads.Actor{ID: shared.UserID{4}, Name: "Ana"}, From: leads.StatusNew,
				To: leads.StatusConverted, Order: order},
			{Kind: leads.EntryForm, At: leadAt, Ad: ad, OptIn: &yesOpt,
				Answers: []appleads.AnswerView{{Key: "full_name", Label: "Nome", Value: "Maria Souza"}}},
			{Kind: leads.EntryNote, At: leadAt, Text: "Ligou"},
		},
	}
}

func leadsMux(t *testing.T, uc *leadsUseCases) *http.ServeMux {
	t.Helper()
	h, err := handler.NewLeads(uc, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	p, err := handler.NewStorePrivacy(uc, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	const lead = "/api/v1/admin/leads/{leadId}"
	for pattern, fn := range map[string]http.HandlerFunc{
		"GET /api/v1/admin/leads": h.List, "POST /api/v1/admin/leads": h.Create, "GET /api/v1/admin/leads/today": h.Today,
		"GET " + lead: h.Get, "PUT " + lead: h.Update, "POST " + lead + "/status": h.Move, "POST " + lead + "/notes": h.AddNote,
		"POST " + lead + "/anonymize": h.Anonymize, "GET /api/v1/store/privacy": p.Get,
	} {
		mux.HandleFunc(pattern, fn)
	}
	return mux
}

func serveLead(t *testing.T, uc *leadsUseCases, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	leadsMux(t, uc).ServeHTTP(rec, req)
	checkContract(t, httptest.NewRequest(method, path, strings.NewReader(body)), rec)
	return rec
}

func TestLeads_AnswersFitTheContract(t *testing.T) {
	t.Parallel()
	lead := "/api/v1/admin/leads/" + leadID.String()
	for _, c := range []struct {
		method, path, body string
		want               int
	}{
		{"GET", "/api/v1/admin/leads?status=new&q=mar&adId=" + leadID.String(), "", 200},
		{"POST", "/api/v1/admin/leads", `{"name":"Maria","phone":"(92) 99123-4567","email":"m@x.com","note":"Direct"}`, 201},
		{"GET", "/api/v1/admin/leads/today", "", 200},
		{"GET", lead, "", 200},
		{"PUT", lead, `{"name":"Maria","email":null,"version":2}`, 200},
		{"POST", lead + "/status", `{"status":"talking","version":2}`, 200},
		{"POST", lead + "/notes", `{"text":"Ligou"}`, 201},
		{"POST", lead + "/anonymize", `{"version":2}`, 200},
	} {
		uc := &leadsUseCases{view: fullLead()}
		if rec := serveLead(t, uc, c.method, c.path, c.body); rec.Code != c.want {
			t.Errorf("%s %s: %d %s, want %d", c.method, c.path, rec.Code, rec.Body.String(), c.want)
		}
	}
	uc := &leadsUseCases{view: fullLead()}
	serveLead(t, uc, "GET", "/api/v1/admin/leads?status=lost&q=1234", "")
	if uc.query.Status != leads.StatusLost || uc.query.Search != "1234" {
		t.Errorf("the list was asked %+v", uc.query)
	}
}

func TestLeads_AnErasedLeadCarriesNoPersonalData(t *testing.T) {
	t.Parallel()
	v := fullLead()
	at := leadAt
	v.Anonymized, v.Name, v.Phone, v.WhatsAppURL, v.Email, v.Customer, v.AnonymizesOn, v.AnonymizedAt = true, "", "", "", "", nil, nil, &at
	v.Entries = []appleads.EntryView{{Kind: leads.EntryAnonymized, At: leadAt}}
	rec := serveLead(t, &leadsUseCases{view: v}, "GET", "/api/v1/admin/leads/"+leadID.String(), "")
	got := decodeObject(t, rec.Body.Bytes())
	for _, field := range []string{"name", "phone", "email", "whatsappUrl", "customer", "anonymizesOn"} {
		if _, ok := got[field]; ok {
			t.Errorf("an erased lead answered %s: %s", field, rec.Body.String())
		}
	}
}

func TestLeads_Refusals(t *testing.T) {
	t.Parallel()
	lead := "/api/v1/admin/leads/" + leadID.String()
	for name, c := range map[string]struct {
		err                error
		method, path, body string
		status             int
		code               string
	}{
		"phone taken": {&appleads.PhoneTakenError{Lead: appleads.Ref{ID: leadID, Name: "Maria"}}, "POST", "/api/v1/admin/leads",
			`{"name":"Ana","phone":"92991234567"}`, 409, "phone_taken"},
		"erased":    {leads.ErrAnonymized, "POST", lead + "/notes", `{"text":"x"}`, 409, "lead_anonymized"},
		"converted": {&leads.TransitionError{Title: leads.MsgConverted}, "POST", lead + "/status", `{"status":"lost","version":1}`, 409, "invalid_transition"},
		"stale":     {shared.ErrVersionConflict, "PUT", lead, `{"name":"A","email":"","version":1}`, 409, "version_conflict"},
		"not found": {appleads.ErrLeadNotFound, "GET", lead, "", 404, "not_found"},
		"forbidden": {shared.ErrForbidden, "POST", lead + "/anonymize", `{"version":1}`, 403, "forbidden"},
		"bad field": {shared.NewValidationError(shared.FieldError{Field: "phone", Message: leads.MsgPhoneInvalid}), "POST",
			"/api/v1/admin/leads", `{"name":"Ana","phone":"1"}`, 400, "invalid"},
	} {
		rec := serveLead(t, &leadsUseCases{err: c.err}, c.method, c.path, c.body)
		if rec.Code != c.status || !strings.Contains(rec.Body.String(), `"code":"`+c.code+`"`) {
			t.Errorf("%s: %d %s, want %d %s", name, rec.Code, rec.Body.String(), c.status, c.code)
		}
	}
	rec := serveLead(t, &leadsUseCases{err: &appleads.PhoneTakenError{Lead: appleads.Ref{ID: leadID, Name: "Maria"}}}, "POST",
		"/api/v1/admin/leads", `{"name":"Ana","phone":"92991234567"}`)
	if !strings.Contains(rec.Body.String(), leadID.String()) || !strings.Contains(rec.Body.String(), appleads.MsgPhoneTaken) {
		t.Errorf("phone_taken names no Interessado: %s", rec.Body.String())
	}
	if rec := serveLead(t, &leadsUseCases{}, "POST", lead+"/status", `{"status":"talking","version":1,"extra":1}`); rec.Code != 400 {
		t.Errorf("an unknown field: %d", rec.Code)
	}
	if rec := serveLead(t, &leadsUseCases{}, "GET", "/api/v1/admin/leads?adId=nope", ""); rec.Code != 400 {
		t.Errorf("a bad adId: %d", rec.Code)
	}
}

// Rule 7: the privacy notice carries the store's public data only, and the
// schema refuses any other field.
func TestStorePrivacy_FitsTheContract(t *testing.T) {
	t.Parallel()
	uc := &leadsUseCases{privacy: appleads.PrivacyView{
		StoreName: "Alta RPM", CNPJ: "11222333000181", WhatsApp: "5592991234567", WhatsAppURL: "https://wa.me/5592991234567",
		Email: "loja@a.com", UpdatedOn: appleads.PrivacyUpdatedOn(), RetentionMonths: appleads.RetentionMonths,
	}}
	rec := serveLead(t, uc, "GET", "/api/v1/store/privacy", "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"updatedOn":"2026-12-04"`) || !strings.Contains(rec.Body.String(), `"retentionMonths":12`) {
		t.Errorf("privacy = %d %s", rec.Code, rec.Body.String())
	}
	none := serveLead(t, &leadsUseCases{privacy: appleads.PrivacyView{StoreName: "Loja", UpdatedOn: appleads.PrivacyUpdatedOn(), RetentionMonths: 12}},
		"GET", "/api/v1/store/privacy", "")
	if strings.Contains(none.Body.String(), "cnpj") || strings.Contains(none.Body.String(), "whatsapp") {
		t.Errorf("a store with no CNPJ or WhatsApp: %s", none.Body.String())
	}
}

func TestAdsSettings_FitTheContract(t *testing.T) {
	t.Parallel()
	uc := &adsUseCases{settings: appads.SettingsView{
		PrivacyURL: "https://loja.com/privacidade", PrivacyPageURL: "https://alta.encomendo.com.br/privacidade",
		FormPrivacyURL: "https://loja.com/privacidade", Version: 1,
	}}
	h := newAds(t, uc, false)
	for _, c := range []struct {
		method, body string
		serve        http.HandlerFunc
	}{
		{"GET", "", h.GetSettings},
		{"PUT", `{"privacyUrl":"https://loja.com/privacidade","version":0}`, h.SaveSettings},
		{"PUT", `{"privacyUrl":null,"version":1}`, h.SaveSettings},
	} {
		req := httptest.NewRequest(c.method, "/api/v1/admin/ads/settings", strings.NewReader(c.body))
		rec := httptest.NewRecorder()
		c.serve(rec, req)
		checkContract(t, httptest.NewRequest(c.method, "/api/v1/admin/ads/settings", strings.NewReader(c.body)), rec)
		if rec.Code != 200 {
			t.Errorf("%s: %d %s", c.method, rec.Code, rec.Body.String())
		}
	}
	if uc.saved.PrivacyURL != nil || uc.saved.Version != 1 {
		t.Errorf("the last save asked %+v, want no link at version 1", uc.saved)
	}
}
