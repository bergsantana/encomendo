package metafake_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/meta/metafake"
)

// graphStore is one logged-in business of the fake, called with raw HTTP.
type graphStore struct {
	t       *testing.T
	f       *metafake.Server
	base    string
	c       *http.Client
	token   string
	account string
}

func newGraphStore(t *testing.T, opts metafake.Options) *graphStore {
	t.Helper()
	f, srv, c := serve(t, opts)
	resp, err := c.PostForm(srv.URL+"/v27.0/oauth/access_token", url.Values{"code": {f.IssueCode()}})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	var tok struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&tok); err != nil {
		t.Fatal(err)
	}
	g := &graphStore{t: t, f: f, base: srv.URL + "/v27.0", c: c, token: tok.AccessToken}
	var accounts struct {
		Data []struct{ ID, Currency string }
	}
	g.call(http.MethodGet, "/me/adaccounts", "", "", &accounts)
	g.account = accounts.Data[0].ID
	return g
}

// call sends one Graph call: a JSON body when it starts with "{", else a
// form; with key as X-Client-Idempotent-Key.
func (g *graphStore) call(method, path, body, key string, out any) int {
	g.t.Helper()
	req, err := http.NewRequestWithContext(g.t.Context(), method, g.base+path, strings.NewReader(body))
	if err != nil {
		g.t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+g.token)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if strings.HasPrefix(body, "{") {
		req.Header.Set("Content-Type", "application/json")
	}
	if key != "" {
		req.Header.Set("X-Client-Idempotent-Key", key)
	}
	resp, err := g.c.Do(req)
	if err != nil {
		g.t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, _ := io.ReadAll(resp.Body)
	if out != nil {
		_ = json.Unmarshal(raw, out) // a refusal leaves out empty; the status tells
	}
	return resp.StatusCode
}

func (g *graphStore) create(edge, body, key string) (int, string) {
	g.t.Helper()
	var out struct{ ID string }
	status := g.call(http.MethodPost, "/"+g.account+"/"+edge, body, key, &out)
	return status, out.ID
}

func TestAds_CreatesArePausedAndOncePerKey(t *testing.T) {
	t.Parallel()
	g := newGraphStore(t, metafake.Options{})
	ok := `{"name":"c","status":"PAUSED","special_ad_categories":[]}`
	for label, body := range map[string]string{
		"active":           `{"name":"c","status":"ACTIVE","special_ad_categories":[]}`,
		"no categories":    `{"name":"c","status":"PAUSED"}`,
		"other categories": `{"name":"c","status":"PAUSED","special_ad_categories":["HOUSING"]}`,
		"not json":         `name=c`,
	} {
		if status, _ := g.create("campaigns", body, "k-"+label); status != http.StatusBadRequest {
			t.Errorf("%s: %d", label, status)
		}
	}
	_, first := g.create("campaigns", ok, "ad1:campaign")
	_, again := g.create("campaigns", ok, "ad1:campaign")
	_, other := g.create("campaigns", ok, "ad2:campaign")
	if first == "" || again != first || other == first {
		t.Errorf("ids = %q, %q, %q", first, again, other)
	}
	if status, _ := g.create("adsets", `{"name":"s","status":"PAUSED","campaign_id":"nope","daily_budget":600}`, "x"); status != http.StatusBadRequest {
		t.Errorf("an ad set under no campaign = %d", status)
	}
	if status := g.call(http.MethodPost, "/act_999/campaigns", ok, "", nil); status != http.StatusBadRequest {
		t.Errorf("another business's account = %d", status)
	}
}

func TestAds_BudgetLimitAndArchive(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 4, 15, 0, 0, 0, time.UTC)
	g := newGraphStore(t, metafake.Options{Now: func() time.Time { return now }})
	_, campaign := g.create("campaigns", `{"name":"c","status":"PAUSED","special_ad_categories":[]}`, "c")
	_, adSet := g.create("adsets", `{"name":"s","status":"PAUSED","campaign_id":"`+campaign+`","daily_budget":600}`, "s")
	var refused struct {
		Error struct {
			Subcode int `json:"error_subcode"`
		} `json:"error"`
	}
	for i := range 5 {
		status := g.call(http.MethodPost, "/"+adSet, "daily_budget=70"+string(rune('0'+i)), "", &refused)
		if (i < 4) != (status == http.StatusOK) {
			t.Errorf("change %d = %d", i+1, status)
		}
	}
	if refused.Error.Subcode != 1885650 {
		t.Errorf("the fifth change's subcode = %d", refused.Error.Subcode)
	}
	if info, _ := g.f.Object(adSet); info.Budget != 703 {
		t.Errorf("budget = %d", info.Budget)
	}
	if g.call(http.MethodPost, "/"+campaign, "status=ARCHIVED", "", nil) != http.StatusOK ||
		g.call(http.MethodPost, "/"+campaign, "status=ACTIVE", "", nil) != http.StatusBadRequest {
		t.Error("an archived campaign switched back on")
	}
	if g.call(http.MethodDelete, "/"+campaign, "", "", nil) != http.StatusOK || g.call(http.MethodDelete, "/"+campaign, "", "", nil) != http.StatusBadRequest {
		t.Error("delete, then delete again")
	}
}

func TestAds_SearchFoldsAccents(t *testing.T) {
	t.Parallel()
	g := newGraphStore(t, metafake.Options{})
	var out struct {
		Data []struct{ Name, Region string }
	}
	q := url.Values{"type": {"adgeolocation"}, "location_types": {`["city"]`}, "country_code": {"BR"}, "q": {"GOIA"}}
	if status := g.call(http.MethodGet, "/search?"+q.Encode(), "", "", &out); status != http.StatusOK || len(out.Data) != 1 || out.Data[0].Name != "Goiânia" {
		t.Errorf("search = %d %+v", status, out)
	}
	q.Set("country_code", "US")
	if status := g.call(http.MethodGet, "/search?"+q.Encode(), "", "", nil); status != http.StatusBadRequest {
		t.Errorf("a search outside Brazil = %d", status)
	}
}

func TestAds_LeadFormNeedsThePageTokenAndAnUncheckedBox(t *testing.T) {
	t.Parallel()
	g := newGraphStore(t, metafake.Options{})
	var pages struct{ Data []struct{ ID string } }
	g.call(http.MethodGet, "/me/accounts", "", "", &pages)
	page := pages.Data[0].ID
	form := `{"name":"f","privacy_policy":{"url":"https://a/p"},"questions":[{"type":"FULL_NAME"},{"type":"PHONE"}]}`
	if status := g.call(http.MethodPost, "/"+page+"/leadgen_forms", form, "k", nil); status != http.StatusForbidden {
		t.Errorf("with the business token = %d", status)
	}
	var tok struct {
		AccessToken string `json:"access_token"`
	}
	g.call(http.MethodGet, "/"+page+"?fields=access_token", "", "", &tok)
	g.token = tok.AccessToken
	var first, again struct{ ID string }
	g.call(http.MethodPost, "/"+page+"/leadgen_forms", form, "k", &first)
	g.call(http.MethodPost, "/"+page+"/leadgen_forms", form, "k", &again)
	if first.ID == "" || again.ID != first.ID {
		t.Errorf("forms = %q, %q", first.ID, again.ID)
	}
	checked := `{"name":"f","privacy_policy":{"url":"https://a/p"},"questions":[{"type":"FULL_NAME"},{"type":"PHONE"}],` +
		`"custom_disclaimer":{"checkboxes":[{"is_checked_by_default":true}]}}`
	if status := g.call(http.MethodPost, "/"+page+"/leadgen_forms", checked, "k2", nil); status != http.StatusBadRequest {
		t.Errorf("a pre-checked opt-in = %d", status)
	}
}

func TestDevPage_AdLevers(t *testing.T) {
	t.Parallel()
	g := newGraphStore(t, metafake.Options{})
	if err := g.f.ApproveAd("nope"); err == nil {
		t.Error("approved an unknown ad")
	}
	post := func(path string, form url.Values) int {
		resp, err := g.c.PostForm(strings.TrimSuffix(g.base, "/v27.0")+path, form)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		return resp.StatusCode
	}
	if post("/dev/ads/approve", url.Values{"id": {"nope"}}) != http.StatusBadRequest ||
		post("/dev/ads/results", url.Values{"id": {"nope"}, "day": {"2026-12-04"}}) != http.StatusBadRequest {
		t.Error("a lever on an unknown ad went through")
	}
	if post("/dev/accounts/status", url.Values{"account": {g.account}, "status": {"2"}}) != http.StatusSeeOther {
		t.Error("the account lever failed")
	}
	var acct struct {
		Status int `json:"account_status"`
	}
	g.call(http.MethodGet, "/"+g.account+"?fields=account_status", "", "", &acct)
	if acct.Status != 2 {
		t.Errorf("account_status = %d", acct.Status)
	}
	resp, page := get(t, g.c, strings.TrimSuffix(g.base, "/v27.0")+"/dev")
	if resp.StatusCode != http.StatusOK || !strings.Contains(page, "Anúncios") {
		t.Errorf("dev page = %d", resp.StatusCode)
	}
}
