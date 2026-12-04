package meta_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/adapter/meta"
	appads "github.com/bergsantana/encomendo/backend/internal/app/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

func TestCreate_SendsJSONWithItsKeyAndRetriesOnce(t *testing.T) {
	t.Parallel()
	var keys []string
	c, rec, _ := scripted(t, func(n int, r *http.Request) (int, string) {
		keys = append(keys, r.Header.Get("X-Client-Idempotent-Key")+"|"+r.Header.Get("Content-Type"))
		if n == 1 {
			return http.StatusServiceUnavailable, `{"error":{"code":2,"is_transient":true}}`
		}
		return http.StatusOK, `{"id":"120000001"}`
	})
	in := input(newAd(t, ads.KindTraffic, nil, true))
	id, err := c.CreateCampaign(t.Context(), appads.NewSecret(secretToken), in)
	if err != nil || id != "120000001" {
		t.Fatalf("CreateCampaign = %q, %v", id, err)
	}
	reqs := rec.all()
	want := string(in.Key) + "|application/json"
	if len(reqs) != 2 || keys[0] != want || keys[1] != want || reqs[1].path != "/v27.0/act_555/campaigns" {
		t.Fatalf("requests = %+v, keys %v", reqs, keys)
	}
	var body meta.CampaignRequest
	if err := json.Unmarshal([]byte(reqs[1].body), &body); err != nil || body.Status != "PAUSED" || body.SpecialAdCategories == nil {
		t.Errorf("body = %s, %v", reqs[1].body, err)
	}
	if strings.Contains(reqs[1].rawQuery, secretToken) || strings.Contains(reqs[1].body, secretToken) {
		t.Error("the token is in the address or the body")
	}
	in.Key = ""
	if _, err := c.CreateAdSet(t.Context(), appads.NewSecret(secretToken), in); !errors.Is(err, meta.ErrMissingFact) {
		t.Errorf("a create without a key = %v", err)
	}
}

func TestSetDailyBudget_IsSentOnceAndSetStatusRepeats(t *testing.T) {
	t.Parallel()
	c, rec, _ := scripted(t, func(int, *http.Request) (int, string) {
		return http.StatusBadGateway, `bad gateway`
	})
	b, err := ads.NewBudget(mustMoney(t, 3000), mustMoney(t, 600))
	if err != nil {
		t.Fatal(err)
	}
	if err := c.SetDailyBudget(t.Context(), appads.NewSecret(secretToken), "777", b); !errors.Is(err, appads.ErrMetaUnavailable) {
		t.Fatalf("SetDailyBudget = %v", err)
	}
	if n := len(rec.all()); n != 1 {
		t.Errorf("a budget change was sent %d times; a lost answer may have changed it", n)
	}
	if form, _ := url.ParseQuery(rec.all()[0].body); form.Get("daily_budget") != "3000" {
		t.Errorf("budget form = %q", rec.all()[0].body)
	}
	if err := c.SetStatus(t.Context(), appads.NewSecret(secretToken), "888", appads.RunPaused); !errors.Is(err, appads.ErrMetaUnavailable) {
		t.Fatal(err)
	}
	if n := len(rec.all()); n != 3 {
		t.Errorf("SetStatus was sent %d times, want 2", n-1)
	}
	if err := c.SetStatus(t.Context(), appads.NewSecret(secretToken), "888", appads.RunDeleted); !errors.Is(err, shared.ErrInvalid) {
		t.Errorf("SetStatus(DELETED) = %v, want a refusal before Meta", err)
	}
}

func TestDelete_AGoneObjectIsDone(t *testing.T) {
	t.Parallel()
	answers := []string{`{"error":{"code":100,"error_subcode":33,"message":"gone"}}`, `{"error":{"code":100,"message":"no"}}`}
	c, _, _ := scripted(t, func(n int, _ *http.Request) (int, string) { return http.StatusBadRequest, answers[n-1] })
	if err := c.Delete(t.Context(), appads.NewSecret(secretToken), "1"); err != nil {
		t.Errorf("deleting what is gone = %v", err)
	}
	if err := c.Delete(t.Context(), appads.NewSecret(secretToken), "1"); !errors.Is(err, shared.ErrInvalid) {
		t.Errorf("another refusal = %v", err)
	}
}

func TestMinimumBudget_TakesTheLargerBRLMinimum(t *testing.T) {
	t.Parallel()
	answers := []string{
		`{"data":[{"currency":"USD","min_daily_budget_imp":100,"min_daily_budget_high_freq":500},{"currency":"BRL","min_daily_budget_imp":131,"min_daily_budget_high_freq":654}]}`,
		`{"data":[{"currency":"USD","min_daily_budget_imp":100}]}`,
	}
	c, rec, _ := scripted(t, func(n int, _ *http.Request) (int, string) { return http.StatusOK, answers[n-1] })
	m, err := c.MinimumBudget(t.Context(), appads.NewSecret(secretToken), "act_555")
	if err != nil || m.Cents() != 654 || m.Currency() != "BRL" || rec.all()[0].path != "/v27.0/act_555/minimum_budgets" {
		t.Fatalf("MinimumBudget = %v, %v", m, err)
	}
	if _, err := c.MinimumBudget(t.Context(), appads.NewSecret(secretToken), "act_555"); !errors.Is(err, shared.ErrInvalid) {
		t.Errorf("no BRL row = %v, want a refusal", err)
	}
}

func TestInsights_AsksThePeriodAndLifetimeOneRow(t *testing.T) {
	t.Parallel()
	answers := []string{
		`{"data":[{"date_start":"2026-12-01","spend":"10.50","reach":"40","clicks":"3"}]}`,
		`{"data":[{"date_start":"2026-11-20","spend":"99.99","reach":"300","clicks":"30","actions":[{"action_type":"lead","value":"4"}]}]}`,
		`{"data":[{"date_start":"2026-11-20"},{"date_start":"2026-11-21"}]}`,
	}
	c, rec, _ := scripted(t, func(n int, _ *http.Request) (int, string) { return http.StatusOK, answers[n-1] })
	tok := appads.NewSecret(secretToken)
	days, err := c.Insights(t.Context(), tok, "555", mustDate(t, "2026-12-01"), mustDate(t, "2026-12-02"))
	if err != nil || len(days) != 1 || days[0].Spend.Cents() != 1050 {
		t.Fatalf("Insights = %+v, %v", days, err)
	}
	q, _ := url.ParseQuery(rec.all()[0].rawQuery)
	if q.Get("time_increment") != "1" || q.Get("time_range") != `{"since":"2026-12-01","until":"2026-12-02"}` || !strings.Contains(q.Get("fields"), "actions") {
		t.Errorf("insights query = %v", q)
	}
	life, err := c.Lifetime(t.Context(), tok, "555")
	if err != nil || !life.HasReach || life.Reach != 300 || life.Spend.Cents() != 9999 || life.Leads != 4 {
		t.Errorf("Lifetime = %+v, %v", life, err)
	}
	if q, _ := url.ParseQuery(rec.all()[1].rawQuery); q.Get("date_preset") != "maximum" || q.Get("time_increment") != "" {
		t.Errorf("lifetime query = %v", q)
	}
	if _, err := c.Lifetime(t.Context(), tok, "555"); !errors.Is(err, meta.ErrBadInsights) {
		t.Errorf("two rows for a whole life = %v", err)
	}
	if _, err := c.Insights(t.Context(), tok, "555", mustDate(t, "2026-12-02"), mustDate(t, "2026-12-01")); !errors.Is(err, shared.ErrInvalid) {
		t.Errorf("a period that ends before it starts = %v", err)
	}
}

func TestSearchCities_AsksBrazilianCities(t *testing.T) {
	t.Parallel()
	c, rec, _ := scripted(t, func(int, *http.Request) (int, string) {
		return http.StatusOK, `{"data":[{"key":"1","name":"Campinas","type":"city","region":"São Paulo"},{"key":"2","name":"SP","type":"region"},{"key":"3","name":"Campo Grande","type":"city","region":"Mato Grosso do Sul"}]}`
	})
	got, err := c.SearchCities(t.Context(), appads.NewSecret(secretToken), " camp ", 1)
	if err != nil || len(got) != 1 || got[0] != (appads.City{Key: "1", Name: "Campinas", Region: "São Paulo"}) {
		t.Fatalf("SearchCities = %+v, %v", got, err)
	}
	q, _ := url.ParseQuery(rec.all()[0].rawQuery)
	if q.Get("type") != "adgeolocation" || q.Get("country_code") != "BR" || q.Get("q") != "camp" || q.Get("location_types") != `["city"]` {
		t.Errorf("search query = %v", q)
	}
	if none, err := c.SearchCities(t.Context(), appads.NewSecret(secretToken), "  ", 10); err != nil || len(none) != 0 || len(rec.all()) != 1 {
		t.Errorf("an empty query = %v, %v; want no call", none, err)
	}
}

func TestNewLeadFormRequest(t *testing.T) {
	t.Parallel()
	form := appads.LeadForm{Name: "Kit Natal", PrivacyURL: "https://moto.encomendo.com.br/privacidade",
		ThankYouURL: "https://moto.encomendo.com.br/", AsksEmail: true, AsksOptIn: true,
		OptInText: "Quero receber novidades da loja pelo WhatsApp"}
	req, err := meta.NewLeadFormRequest(form)
	if err != nil {
		t.Fatal(err)
	}
	golden(t, "lead_form_form.json", req)
	plain, err := meta.NewLeadFormRequest(appads.LeadForm{Name: "x", PrivacyURL: "https://a/p", ThankYouURL: "https://a/"})
	if err != nil || len(plain.Questions) != 2 || plain.CustomDisclaimer != nil {
		t.Errorf("a form without email or opt-in = %+v, %v", plain, err)
	}
	for _, edit := range []func(*appads.LeadForm){
		func(f *appads.LeadForm) { f.Name = "" }, func(f *appads.LeadForm) { f.PrivacyURL = "" },
		func(f *appads.LeadForm) { f.ThankYouURL = "" },
	} {
		f := form
		edit(&f)
		if _, err := meta.NewLeadFormRequest(f); !errors.Is(err, meta.ErrMissingFact) {
			t.Errorf("%+v: %v", f, err)
		}
	}
}

func TestUploadImage_SendsWebPAsJPEG(t *testing.T) {
	t.Parallel()
	c, rec, _ := scripted(t, func(int, *http.Request) (int, string) {
		return http.StatusOK, `{"images":{"capa.jpg":{"hash":"h123"}}}`
	})
	webp, err := os.ReadFile("testdata/photo.webp")
	if err != nil {
		t.Fatal(err)
	}
	hash, err := c.UploadImage(t.Context(), appads.NewSecret(secretToken), "act_555", appads.Image{Name: "capa", Data: webp})
	if err != nil || hash != "h123" {
		t.Fatalf("UploadImage = %q, %v", hash, err)
	}
	form, _ := url.ParseQuery(rec.all()[0].body)
	if form.Get("name") != "capa.jpg" || !strings.HasPrefix(form.Get("bytes"), "/9j/") {
		t.Errorf("upload form: name %q, bytes start %.8q (want a base64 JPEG)", form.Get("name"), form.Get("bytes"))
	}
}

func TestClient_BusyAnswerCarriesMetasWait(t *testing.T) {
	t.Parallel()
	c, fake := newClient(t)
	l, err := c.ExchangeCode(t.Context(), fake.IssueCode())
	if err != nil {
		t.Fatal(err)
	}
	fake.Busy(true)
	_, err = c.MinimumBudget(t.Context(), l.Access, "act_55500001")
	if !errors.Is(err, appads.ErrMetaBusy) || appads.RetryAfter(err).Minutes() != 7 {
		t.Errorf("busy = %v, retry after %s", err, appads.RetryAfter(err))
	}
}
