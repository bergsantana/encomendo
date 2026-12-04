package handler_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	appads "github.com/bergsantana/encomendo/backend/internal/app/ads"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

func (u *adsUseCases) MinimumBudget(_ context.Context, q appads.BudgetQuery) (appads.MinimumBudgetView, error) {
	u.calls++
	u.gotQuery = q
	return u.minimum, u.err
}

func (u *adsUseCases) Cities(_ context.Context, q string) ([]appads.City, error) {
	u.calls++
	u.gotQ = q
	return u.cities, u.err
}

func (u *adsUseCases) List(_ context.Context, f appads.ListFilter, _ shared.PageRequest) (shared.Page[appads.AdSummary], error) {
	u.calls++
	u.gotFilter = f
	return u.page, u.err
}

func (u *adsUseCases) Get(_ context.Context, id shared.ID, p appads.Period) (appads.AdView, error) {
	u.calls++
	u.gotAction, u.gotPeriod = appads.ActionInput{ID: id}, p
	return u.ad, u.err
}

func (u *adsUseCases) Create(_ context.Context, in appads.NewAdInput) (appads.AdView, error) {
	u.calls++
	u.gotNew = in
	return u.ad, u.err
}

func (u *adsUseCases) action(in appads.ActionInput) (appads.AdView, error) {
	u.calls++
	u.gotAction = in
	return u.ad, u.err
}

func (u *adsUseCases) Submit(_ context.Context, in appads.ActionInput) (appads.AdView, error) {
	return u.action(in)
}

func (u *adsUseCases) Discard(_ context.Context, in appads.ActionInput) error {
	_, err := u.action(in)
	return err
}

func (u *adsUseCases) Pause(_ context.Context, in appads.ActionInput) (appads.AdView, error) {
	return u.action(in)
}

func (u *adsUseCases) Resume(_ context.Context, in appads.ActionInput) (appads.AdView, error) {
	return u.action(in)
}

func (u *adsUseCases) End(_ context.Context, in appads.ActionInput) (appads.AdView, error) {
	return u.action(in)
}

func (u *adsUseCases) ChangeBudget(_ context.Context, in appads.BudgetInput) (appads.AdView, error) {
	u.calls++
	u.gotBudget = in
	return u.ad, u.err
}

const adID = "0192f3a4-b5c6-7d8e-9fab-cdef01234567"

var adPath = "/api/v1/admin/ads/" + adID

func money(t *testing.T, cents int64) shared.Money {
	t.Helper()
	m, err := shared.NewMoney(cents, "BRL")
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func civil(t *testing.T, s string) shared.CivilDate {
	t.Helper()
	d, err := shared.ParseCivilDate(s)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// sampleAd is a rejected lead form ad of an item with a day of results.
func sampleAd(t *testing.T, kind ads.Kind, status ads.Status) appads.AdView {
	t.Helper()
	area, err := ads.NewArea("2673660", "Campinas", 10, nil)
	if err != nil {
		t.Fatal(err)
	}
	area, _ = area.WithRegion("São Paulo")
	sched, err := ads.NewSchedule(civil(t, "2026-12-05"), civil(t, "2026-12-14"))
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 12, 4, 15, 0, 0, 0, time.UTC)
	id, _ := shared.ParseID(adID)
	day := ads.Results{Day: civil(t, "2026-12-05"), Spend: money(t, 1500), Reach: 40, Impressions: 70, Clicks: 3, Leads: 2}
	return appads.AdView{
		AdSummary: appads.AdSummary{
			ID: id, Name: "Banco", Kind: kind, Target: appads.TargetView{Target: ads.Target{Kind: ads.TargetItem, ID: shared.ID{7}}, Name: "Banco de couro"},
			Status: status, Issue: ads.IssueBilling, DailyBudget: money(t, 2000), Schedule: sched, SpendToday: money(t, 0),
			SpendTotal: money(t, 1500), KeyResult: appads.KeyResult{Metric: ads.MetricLeads, Count: 2}, ResultsUpdatedAt: at,
			CreatedAt: at, Version: 3,
		},
		RejectionReason: "Texto proibido.",
		Photo: appads.PhotoView{Photo: ads.Photo{Source: ads.PhotoCatalog, ID: shared.PhotoID{8}},
			URL: "https://storage.test/p", ExpiresAt: at.Add(time.Hour)},
		Text: "Banco sob medida.", Creative: ads.Creative{Headline: "Feito à mão", LeadForm: &ads.LeadForm{AsksOptIn: true}},
		Area: area, Plan: &appads.Plan{Days: 10, Total: money(t, 20000)},
		Totals:            ads.Totals{Spend: money(t, 1500), Reach: 40, HasReach: true, Impressions: 70, Clicks: 3, Leads: 2},
		Results:           appads.ResultsView{From: day.Day, To: day.Day, Days: []ads.Results{day}, Totals: ads.Totals{Spend: money(t, 1500), Impressions: 70, Clicks: 3, Leads: 2}},
		BudgetChangesLeft: 0, NextBudgetChangeAt: at.Add(time.Hour), CreatedBy: appads.Actor{ID: shared.UserID{9}, Name: "Ana"},
		UpdatedAt: at,
	}
}

// adServe routes req through the ads handlers as the router mounts them.
func adServe(t *testing.T, uc *adsUseCases, req *http.Request) *httptest.ResponseRecorder {
	t.Helper()
	h := newAds(t, uc, false)
	mux := http.NewServeMux()
	for pattern, fn := range map[string]http.HandlerFunc{
		"GET /api/v1/admin/ads/meta/minimum-budget": h.MinimumBudget, "GET /api/v1/admin/ads/meta/cities": h.Cities,
		"GET /api/v1/admin/ads": h.ListAds, "POST /api/v1/admin/ads": h.CreateAd, "GET /api/v1/admin/ads/{adId}": h.GetAd,
		"POST /api/v1/admin/ads/{adId}/discard": h.DiscardAd, "POST /api/v1/admin/ads/{adId}/submit": h.SubmitAd,
		"POST /api/v1/admin/ads/{adId}/pause": h.PauseAd, "POST /api/v1/admin/ads/{adId}/resume": h.ResumeAd,
		"POST /api/v1/admin/ads/{adId}/end": h.EndAd, "PUT /api/v1/admin/ads/{adId}/budget": h.ChangeAdBudget,
	} {
		mux.HandleFunc(pattern, fn)
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func adRequest(method, path, body, key string) *http.Request {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if key != "" {
		req.Header.Set("Idempotency-Key", key)
	}
	return req
}

const newAdBody = `{"name":"Banco","kind":"lead_form","target":{"kind":"item","id":"` + adID + `"},` +
	`"photo":{"source":"catalog","photoId":"` + adID + `"},"text":"Banco sob medida.",` +
	`"leadForm":{"asksEmail":true},"dailyBudget":{"cents":2000,"currency":"BRL"},` +
	`"area":{"cityKey":"2673660","cityName":"Campinas","region":"São Paulo","radiusKm":10},` +
	`"schedule":{"start":"2026-12-05","end":"2026-12-14"}}`

func TestAds_ServeEveryAdOperation(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		method, path, body string
		status             int
	}{
		{"GET", "/api/v1/admin/ads/meta/minimum-budget?daily=2000&start=2026-12-05&end=2026-12-14", "", 200},
		{"GET", "/api/v1/admin/ads/meta/cities?q=camp", "", 200},
		{"GET", "/api/v1/admin/ads?status=active&limit=5", "", 200},
		{"POST", "/api/v1/admin/ads", newAdBody, 201},
		{"GET", adPath + "?from=2026-12-01&to=2026-12-05", "", 200},
		{"POST", adPath + "/discard", `{"version":3}`, 204},
		{"POST", adPath + "/submit", `{"version":3}`, 200},
		{"POST", adPath + "/pause", `{"version":3}`, 200},
		{"POST", adPath + "/resume", `{"version":3}`, 200},
		{"POST", adPath + "/end", `{"version":3}`, 200},
		{"PUT", adPath + "/budget", `{"dailyBudget":{"cents":3000,"currency":"BRL"},"version":3}`, 200},
	} {
		for _, kind := range []ads.Kind{ads.KindTraffic, ads.KindLeadForm} {
			t.Run(tt.method+" "+tt.path+" "+kind.String(), func(t *testing.T) {
				t.Parallel()
				v := sampleAd(t, kind, ads.StatusRejected)
				uc := &adsUseCases{ad: v, page: shared.Page[appads.AdSummary]{Items: []appads.AdSummary{v.AdSummary}, NextCursor: "c"},
					cities:  []appads.City{{Key: "1", Name: "Campinas", Region: "São Paulo"}},
					minimum: appads.MinimumBudgetView{Minimum: money(t, 600), Plan: &appads.Plan{Days: 10, Total: money(t, 20000)}}}
				req := adRequest(tt.method, tt.path, tt.body, "key-1")
				rec := adServe(t, uc, req)
				if rec.Code != tt.status || uc.calls != 1 {
					t.Fatalf("answered %d after %d calls: %s", rec.Code, uc.calls, rec.Body.String())
				}
				checkContract(t, req, rec)
			})
		}
	}
}

func TestAds_AdWritesOnlyWhatItsKindAndStatusHave(t *testing.T) {
	t.Parallel()
	v := sampleAd(t, ads.KindTraffic, ads.StatusActive)
	v.Issue, v.ResultsUpdatedAt, v.NextBudgetChangeAt, v.Plan = "", time.Time{}, time.Time{}, nil
	v.Photo.URL = ""
	v.EndedAt = time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC) // set by mistake on an active ad: never written
	rec := adServe(t, &adsUseCases{ad: v}, adRequest("GET", adPath, "", ""))
	body := rec.Body.String()
	for _, absent := range []string{"rejectionReason", "leadForm", `"issue"`, "resultsUpdatedAt", "nextBudgetChangeAt", "endedAt",
		`"plan"`, `"url"`, "expiresAt", "welcomeMessage"} {
		if strings.Contains(body, absent) {
			t.Errorf("an active traffic ad writes %s: %s", absent, body)
		}
	}
	if !strings.Contains(body, `"headline":"Feito à mão"`) || !strings.Contains(body, `"region":"São Paulo"`) {
		t.Errorf("body = %s", body)
	}
	// Reach is Meta's own count in the ad's totals, never a sum of days.
	var out struct {
		Totals  map[string]any `json:"totals"`
		Results struct {
			Totals map[string]any `json:"totals"`
		} `json:"results"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Totals["reach"] != float64(40) {
		t.Errorf("whole-life reach = %v", out.Totals["reach"])
	}
	if _, summed := out.Results.Totals["reach"]; summed {
		t.Errorf("a period's totals carry reach: %v", out.Results.Totals)
	}
}

func TestAds_CreateReadsTheForm(t *testing.T) {
	t.Parallel()
	uc := &adsUseCases{ad: sampleAd(t, ads.KindLeadForm, ads.StatusInReview)}
	rec := adServe(t, uc, adRequest("POST", "/api/v1/admin/ads", newAdBody, "key-1"))
	if rec.Code != 201 {
		t.Fatalf("answered %d %s", rec.Code, rec.Body.String())
	}
	in := uc.gotNew
	if in.Key.Key != "key-1" || in.Kind != ads.KindLeadForm || in.Target.Kind != ads.TargetItem || in.Photo.Source != ads.PhotoCatalog ||
		in.Creative.LeadForm == nil || !in.Creative.LeadForm.AsksEmail || in.DailyBudget != money(t, 2000) ||
		in.Area.Region != "São Paulo" || in.Area.RadiusKm != 10 || in.End != civil(t, "2026-12-14") {
		t.Errorf("input = %+v", in)
	}
	rec = adServe(t, uc, adRequest("POST", "/api/v1/admin/ads", newAdBody, ""))
	if rec.Code != 201 || !uc.gotNew.Key.IsZero() {
		t.Errorf("without a key the use case decides: %d, key %+v", rec.Code, uc.gotNew.Key)
	}
}

func TestAds_BadRequests(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct{ method, path, body, field string }{
		"not json":           {"POST", "/api/v1/admin/ads", "nope", "body"},
		"unknown field":      {"POST", "/api/v1/admin/ads", strings.Replace(newAdBody, `"name"`, `"cost":1,"name"`, 1), ""},
		"unknown kind":       {"POST", "/api/v1/admin/ads", strings.Replace(newAdBody, `"lead_form"`, `"sales"`, 1), "kind"},
		"unknown target":     {"POST", "/api/v1/admin/ads", strings.Replace(newAdBody, `"kind":"item"`, `"kind":"shop"`, 1), "target"},
		"page with an id":    {"POST", "/api/v1/admin/ads", strings.Replace(newAdBody, `"kind":"item"`, `"kind":"page"`, 1), "target"},
		"unknown photo":      {"POST", "/api/v1/admin/ads", strings.Replace(newAdBody, `"catalog"`, `"web"`, 1), "photo"},
		"no budget":          {"POST", "/api/v1/admin/ads", strings.Replace(newAdBody, `"dailyBudget":{"cents":2000,"currency":"BRL"},`, ``, 1), "dailyBudget"},
		"bad date":           {"POST", "/api/v1/admin/ads", strings.Replace(newAdBody, `"2026-12-05"`, `"05/12/2026"`, 1), ""},
		"bad key":            {"POST", "/api/v1/admin/ads", newAdBody, "Idempotency-Key"},
		"no version":         {"POST", adPath + "/pause", `{}`, "version"},
		"version zero":       {"POST", adPath + "/end", `{"version":0}`, "version"},
		"budget no money":    {"PUT", adPath + "/budget", `{"version":1}`, "dailyBudget"},
		"bad daily":          {"GET", "/api/v1/admin/ads/meta/minimum-budget?daily=abc&start=x", "", "daily"},
		"bad from":           {"GET", adPath + "?from=yesterday", "", "from"},
		"bad limit":          {"GET", "/api/v1/admin/ads?limit=500", "", "limit"},
		"discard no version": {"POST", adPath + "/discard", `{"version":"3"}`, ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			key := "key-1"
			if name == "bad key" {
				key = "has space"
			}
			uc := &adsUseCases{}
			req := adRequest(tt.method, tt.path, tt.body, key)
			rec := adServe(t, uc, req)
			if rec.Code != 400 || uc.calls != 0 || !strings.Contains(rec.Body.String(), `"field":"`+tt.field) {
				t.Fatalf("answered %d after %d calls: %s", rec.Code, uc.calls, rec.Body.String())
			}
			checkContract(t, req, rec)
		})
	}
	rec := adServe(t, &adsUseCases{}, adRequest("GET", "/api/v1/admin/ads/not-an-id", "", ""))
	if rec.Code != 404 {
		t.Errorf("a bad id: %d", rec.Code)
	}
}

func TestAds_AdRefusals(t *testing.T) {
	t.Parallel()
	draft := shared.ID{0xd1}
	retry := time.Date(2026, 12, 4, 16, 1, 0, 0, time.UTC)
	for _, tt := range []struct {
		name, method, path, body string
		err                      error
		status                   int
		code, text               string
	}{
		{"off", "GET", "/api/v1/admin/ads", "", appads.ErrMetaOff, 404, "not_found", ""},
		{"no such ad", "GET", adPath, "", appads.ErrAdNotFound, 404, "not_found", ""},
		{"a viewer", "POST", adPath + "/pause", `{"version":1}`, shared.ErrForbidden, 403, "forbidden", ""},
		{"no key", "POST", "/api/v1/admin/ads", newAdBody, appads.ErrIdempotencyKeyRequired, 400, "idempotency_key_required", "Idempotency-Key"},
		{"key reused", "POST", "/api/v1/admin/ads", newAdBody, appshared.ErrIdempotencyKeyReused, 422, "idempotency_key_reused", ""},
		{"key in flight", "POST", "/api/v1/admin/ads", newAdBody, appshared.ErrIdempotencyKeyInFlight, 409, "conflict", ""},
		{"page off the air", "POST", "/api/v1/admin/ads", newAdBody, appads.ErrStoreNotPublished, 409, "store_not_published",
			"Publique a página da loja antes de criar um anúncio de visita."},
		{"still choosing", "POST", "/api/v1/admin/ads", newAdBody, appads.ErrConnectionIncomplete, 409, "meta_not_connected", appads.MsgConnectFinish},
		{"Meta refused the chain", "POST", "/api/v1/admin/ads", newAdBody,
			&appads.DraftKeptError{Ad: draft, Name: "Banco", Err: &appads.RefusedError{Code: 100, Message: "bad"}}, 422, "provider_refused",
			appads.MsgAdRefused},
		{"Meta down on the chain", "POST", "/api/v1/admin/ads", newAdBody,
			&appads.DraftKeptError{Ad: draft, Name: "Banco", Err: fmt.Errorf("x: %w", appads.ErrMetaUnavailable)}, 503, "provider_unavailable",
			`"references":[{"id":"` + draft.String() + `","name":"Banco"}]`},
		{"sending", "POST", adPath + "/submit", `{"version":1}`, ads.ErrSubmitInProgress, 409, "conflict",
			"Este anúncio ainda está sendo enviado. Tente de novo em instantes."},
		{"already sent", "POST", adPath + "/submit", `{"version":1}`, &appads.MoveRefusedError{Title: appads.MsgAlreadySent}, 409,
			"invalid_transition", appads.MsgAlreadySent},
		{"only drafts", "POST", adPath + "/discard", `{"version":1}`, &appads.MoveRefusedError{Title: appads.MsgOnlyDrafts}, 409,
			"invalid_transition", appads.MsgOnlyDrafts},
		{"stale", "POST", adPath + "/end", `{"version":1}`, shared.ErrVersionConflict, 409, "version_conflict", ""},
		{"budget limit", "PUT", adPath + "/budget", `{"dailyBudget":{"cents":3000,"currency":"BRL"},"version":1}`,
			&appads.BudgetLimitError{RetryAt: retry, Title: "A Meta permite mudar o orçamento 4 vezes por hora. Tente de novo às 13:01."},
			409, "budget_change_limit", `"retryAt":"2026-12-04T16:01:00Z"`},
		{"refused by Meta", "POST", adPath + "/pause", `{"version":1}`, &appads.RefusedError{Code: 100}, 422, "provider_refused", appads.MsgMetaRefused},
		{"Meta busy", "GET", "/api/v1/admin/ads/meta/cities", "", appads.ErrMetaBusy, 503, "provider_unavailable", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			req := adRequest(tt.method, tt.path, tt.body, "key-1")
			rec := adServe(t, &adsUseCases{err: tt.err}, req)
			body := rec.Body.String()
			if rec.Code != tt.status || !strings.Contains(body, `"code":"`+tt.code+`"`) || (tt.text != "" && !strings.Contains(body, tt.text)) {
				t.Fatalf("answered %d %s", rec.Code, body)
			}
			if strings.Contains(body, "bad") {
				t.Errorf("Meta's own text reached the answer: %s", body)
			}
			checkContract(t, req, rec)
		})
	}
	if !errors.Is(&appads.MoveRefusedError{}, ads.ErrInvalidTransition) {
		t.Error("a refused move does not match the domain's sentinel")
	}
}

func TestAds_QueriesReachTheUseCases(t *testing.T) {
	t.Parallel()
	uc := &adsUseCases{}
	adServe(t, uc, adRequest("GET", "/api/v1/admin/ads/meta/minimum-budget?daily=2000&start=2026-12-05", "", ""))
	if uc.gotQuery.Daily == nil || *uc.gotQuery.Daily != 2000 || uc.gotQuery.Start != civil(t, "2026-12-05") || !uc.gotQuery.End.IsZero() {
		t.Errorf("query = %+v", uc.gotQuery)
	}
	adServe(t, uc, adRequest("GET", "/api/v1/admin/ads/meta/cities", "", ""))
	if uc.gotQ != "" {
		t.Errorf("q = %q", uc.gotQ)
	}
	adServe(t, uc, adRequest("GET", "/api/v1/admin/ads?status=paused", "", ""))
	if uc.gotFilter.Status != ads.StatusPaused {
		t.Errorf("filter = %+v", uc.gotFilter)
	}
	adServe(t, uc, adRequest("GET", adPath+"?from=2026-12-01&to=2026-12-03", "", ""))
	if uc.gotPeriod.From != civil(t, "2026-12-01") || uc.gotPeriod.To != civil(t, "2026-12-03") || uc.gotAction.ID.String() != adID {
		t.Errorf("period = %+v of %s", uc.gotPeriod, uc.gotAction.ID)
	}
	adServe(t, uc, adRequest("PUT", adPath+"/budget", `{"dailyBudget":{"cents":3000,"currency":"BRL"},"version":4}`, ""))
	if uc.gotBudget.Version != 4 || uc.gotBudget.Daily != money(t, 3000) {
		t.Errorf("budget = %+v", uc.gotBudget)
	}
}

// An ended ad says when it ended ("Encerrado em {data}"), as the contract's
// Ad.endedAt.
func TestAds_EndedAdWritesWhenItEnded(t *testing.T) {
	t.Parallel()
	v := sampleAd(t, ads.KindWhatsApp, ads.StatusEnded)
	v.Creative = ads.Creative{WelcomeMessage: "Olá!"}
	v.EndedAt = time.Date(2026, 12, 15, 3, 0, 0, 0, time.UTC)
	req := adRequest("GET", adPath, "", "")
	rec := adServe(t, &adsUseCases{ad: v}, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"endedAt":"2026-12-15T03:00:00Z"`) {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	checkContract(t, req, rec)
}
