package metafake_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/adapter/meta"
	"github.com/bergsantana/encomendo/backend/internal/adapter/meta/metafake"
)

// receiver is the API's webhook as the fake posts to it: it keeps the
// bodies whose signature holds.
type receiver struct {
	mu     sync.Mutex
	bodies [][]byte
	srv    *httptest.Server
}

func newReceiver(t *testing.T, secret string) *receiver {
	t.Helper()
	rc := &receiver{}
	rc.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		if !meta.VerifySignature(raw, r.Header.Get("X-Hub-Signature-256"), secret) {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		rc.mu.Lock()
		rc.bodies = append(rc.bodies, raw)
		rc.mu.Unlock()
	}))
	t.Cleanup(rc.srv.Close)
	return rc
}

func TestSendLead_PostsASignedLeadgenWebhook(t *testing.T) {
	t.Parallel()
	rc := newReceiver(t, "s3cret")
	f, srv, _ := serve(t, metafake.Options{AppSecret: "s3cret", WebhookURL: rc.srv.URL})
	cl, err := meta.New(meta.Options{GraphBaseURL: srv.URL, DialogBaseURL: srv.URL, APIVersion: "v27.0", AppID: "1",
		AppSecret: meta.StaticSecret("s3cret"), LoginConfigID: "2", RedirectURL: "http://admin.localhost/cb"})
	if err != nil {
		t.Fatal(err)
	}
	login, err := cl.ExchangeCode(t.Context(), f.IssueCode())
	if err != nil {
		t.Fatal(err)
	}
	pages, err := cl.ListPages(t.Context(), login.Access)
	if err != nil {
		t.Fatal(err)
	}
	page := pages[0].ID
	yes := true
	sent, err := f.SendLead(t.Context(), metafake.LeadInput{PageID: page, FormID: "611", AdID: "9001", Name: "Maria",
		Phone: "+5592991234567", Email: "m@x.com", OptIn: &yes})
	if err != nil || !sent.Delivered || sent.Status != http.StatusOK || sent.LeadgenID == "" {
		t.Fatalf("SendLead = %+v, %v", sent, err)
	}
	changes, err := meta.ParseWebhook(rc.bodies[0])
	if err != nil || len(changes) != 1 || changes[0].LeadgenID != sent.LeadgenID || changes[0].PageID != page ||
		changes[0].MetaAdID != "9001" || changes[0].CreatedAt.IsZero() {
		t.Fatalf("webhook = %s → %+v, %v", rc.bodies[0], changes, err)
	}
	lead, err := cl.FetchLead(t.Context(), login.Access, page, sent.LeadgenID)
	if err != nil || lead.FormID != "611" || lead.MetaAdID != "9001" || len(lead.Fields) != 3 || lead.OptIn == nil || !*lead.OptIn ||
		lead.CreatedAt.IsZero() {
		t.Errorf("FetchLead = %+v, %v", lead, err)
	}
}

func TestLead_OnlyThePagesTokenReadsIt(t *testing.T) {
	t.Parallel()
	g := newGraphStore(t, metafake.Options{})
	sent, err := g.f.SendLead(t.Context(), metafake.LeadInput{Name: "Maria", Phone: "92991234567"})
	if err != nil {
		t.Fatal(err)
	}
	if status := g.call(http.MethodGet, "/"+sent.LeadgenID, "", "", nil); status != http.StatusBadRequest {
		t.Errorf("the business token read the lead: %d", status)
	}
}

func TestSendLead_WithoutAWebhookOrAPage(t *testing.T) {
	t.Parallel()
	f := metafake.New(metafake.Options{})
	if _, err := f.SubmitLead(metafake.LeadInput{PageID: "1", Name: "A", Phone: "1"}); !errors.Is(err, metafake.ErrUnknownPage) {
		t.Errorf("an unknown page: %v", err)
	}
	g := newGraphStore(t, metafake.Options{})
	sent, err := g.f.SendLead(t.Context(), metafake.LeadInput{Name: "Maria", Phone: "92991234567"})
	if err != nil || sent.LeadgenID == "" || sent.Delivered {
		t.Errorf("no webhook URL: %+v, %v", sent, err)
	}
}

func TestDev_LeadsAndLeadForms(t *testing.T) {
	t.Parallel()
	rc := newReceiver(t, "")
	f, srv, c := serve(t, metafake.Options{WebhookURL: rc.srv.URL})
	post := func() (int, metafake.SentLead) {
		body, _ := json.Marshal(metafake.LeadInput{Name: "Maria", Phone: "92991234567"})
		resp, err := c.Post(srv.URL+"/dev/leads", "application/json", bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = resp.Body.Close() }()
		var out metafake.SentLead
		_ = json.NewDecoder(resp.Body).Decode(&out) // a refusal has no JSON; the status tells
		return resp.StatusCode, out
	}
	if status, _ := post(); status != http.StatusNotFound {
		t.Errorf("a lead before any business: %d", status)
	}
	resp, err := c.PostForm(srv.URL+"/v27.0/oauth/access_token", url.Values{"code": {f.IssueCode()}})
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	// The receiver checks no signature without a secret: VerifySignature
	// refuses an empty one, so the post answers 401 and is not delivered.
	if status, out := post(); status != http.StatusOK || out.LeadgenID == "" || out.Status != http.StatusUnauthorized || out.Delivered {
		t.Errorf("/dev/leads = %d %+v", status, out)
	}
	forms, _ := get(t, c, srv.URL+"/dev/leadforms")
	if forms.StatusCode != http.StatusOK {
		t.Errorf("/dev/leadforms = %d", forms.StatusCode)
	}
	if page, body := get(t, c, srv.URL+"/dev"); page.StatusCode != http.StatusOK || !strings.Contains(body, "Enviar formulário de teste") {
		t.Errorf("/dev = %d", page.StatusCode)
	}
}

func TestLeadForm_KeepsThePrivacyLink(t *testing.T) {
	t.Parallel()
	g := newGraphStore(t, metafake.Options{})
	var pages struct{ Data []struct{ ID string } }
	g.call(http.MethodGet, "/me/accounts", "", "", &pages)
	page := pages.Data[0].ID
	var tok struct {
		AccessToken string `json:"access_token"`
	}
	g.call(http.MethodGet, "/"+page+"?fields=access_token", "", "", &tok)
	business := g.token
	g.token = tok.AccessToken
	var out struct{ ID string }
	form := `{"name":"F","privacy_policy":{"url":"https://loja.com/p"},"questions":[{"type":"FULL_NAME"},{"type":"PHONE"}]}`
	if status := g.call(http.MethodPost, "/"+page+"/leadgen_forms", form, "k1", &out); status != http.StatusOK {
		t.Fatalf("leadgen_forms = %d", status)
	}
	forms := g.f.LeadForms()
	if len(forms) != 1 || forms[0].ID != out.ID || forms[0].PageID != page || forms[0].PrivacyURL != "https://loja.com/p" {
		t.Errorf("forms = %+v", forms)
	}
	g.token = business
	var read struct {
		PrivacyPolicy struct{ URL string } `json:"privacy_policy"`
	}
	if g.call(http.MethodGet, "/"+out.ID, "", "", &read); read.PrivacyPolicy.URL != "https://loja.com/p" {
		t.Errorf("GET the form = %+v", read)
	}
}
