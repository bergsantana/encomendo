// Package metafake is an in-memory fake of the parts of Meta that
// adapter/meta calls (ADR 0043): the Facebook Login for Business dialog and
// its code exchange, /me with the client_business_id, the Pages, ad
// accounts and datasets of a business, a Page's token and its leadgen
// subscription, the revoke, and Anúncios' calls: the minimum budget, the
// photo upload, the lead form, the chain's creates (PAUSED only, once per
// X-Client-Idempotent-Key), status and budget changes (4 per hour per ad
// set), deletes, the ad's review and account status, insights, the city
// search and the Conversions API's events (kept to be read on /dev). It serves the dev compose stack (cmd/fakemeta),
// the contract suite of adapter/meta and the API's e2e. It is never part of
// a production image.
//
// Every approved login makes a new business with its own assets, so two
// stores that connect never share a Page. Tokens are checked as Meta does:
// the bearer must be one the fake issued and not revoked, and when Options.
// AppSecret is set its appsecret_proof must match.
package metafake

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"
)

// Options configures a Server. The zero value is a working fake that accepts
// any app.
type Options struct {
	// AppID, AppSecret and LoginConfigID are the app's. When set, the dialog
	// and the token exchange check them, and AppSecret checks every call's
	// appsecret_proof.
	AppID, AppSecret, LoginConfigID string
	// TokenLife, in seconds, is the expires_in of the tokens it issues; zero
	// issues tokens that do not expire, as Meta does for system users.
	TokenLife int64
	// Now is the fake's clock, for the budget limit of an hour; nil is
	// time.Now.
	Now func() time.Time
	// WebhookURL is where SendLead posts the signed leadgen webhook (the
	// API's /api/v1/webhooks/meta), and the WhatsApp levers theirs; empty
	// keeps the lead or the event without posting.
	WebhookURL string
	// WhatsAppConfigID is the Embedded Signup configuration
	// (META_WHATSAPP_CONFIG_ID); when set, the fake signup page checks it.
	WhatsAppConfigID string
}

// business is one Meta business portfolio: a store's, made by an approved
// login.
type business struct {
	id, systemUser string
	pages          []asset
	adAccounts     []adAccount
	datasets       map[string][]asset
}

type asset struct{ ID, Name string }

type adAccount struct{ ID, Name, Currency string }

// token is a token the fake issued: a business's, or a Page's.
type token struct {
	business *business
	page     string // set for a Page token
	revoked  bool
	// wabas are the WhatsApp Business accounts an Embedded Signup token
	// was granted (ADR 0043, phase 5).
	wabas []string
}

// Server is the fake. Its methods are safe for concurrent use.
type Server struct {
	opts Options
	mux  *http.ServeMux

	mu         sync.Mutex
	seq        int
	codes      map[string]bool
	businesses []*business
	tokens     map[string]*token
	subscribed map[string][]string
	broken     bool
	busy       bool
	ads        adsState
	leads      map[string]*lead
	received   []ReceivedEvent
	wa         waState
}

// New builds a Server.
func New(opts Options) *Server {
	s := &Server{opts: opts, codes: map[string]bool{}, tokens: map[string]*token{}, subscribed: map[string][]string{},
		ads: newAdsState(), leads: map[string]*lead{}, wa: newWAState()}
	s.mux = s.routes()
	return s
}

// Handler serves the dialog, the Graph calls and the /dev page.
func (s *Server) Handler() http.Handler { return s.mux }

func (s *Server) routes() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{version}/dialog/oauth", s.dialog)
	mux.HandleFunc("GET /dev/oauth/decide", s.decide)
	mux.HandleFunc("POST /{version}/oauth/access_token", s.exchange)
	mux.HandleFunc("GET /{version}/oauth/access_token", s.exchange)
	mux.HandleFunc("GET /{version}/me", s.graph(s.me))
	mux.HandleFunc("GET /{version}/me/accounts", s.graph(s.pages))
	mux.HandleFunc("GET /{version}/me/adaccounts", s.graph(s.adAccounts))
	mux.HandleFunc("DELETE /{version}/me/permissions", s.graph(s.revoke))
	mux.HandleFunc("GET /{version}/{id}/adspixels", s.graph(s.datasets))
	mux.HandleFunc("GET /{version}/{id}", s.graph(s.object))
	mux.HandleFunc("POST /{version}/{id}", s.graph(s.update))
	mux.HandleFunc("DELETE /{version}/{id}", s.graph(s.remove))
	mux.HandleFunc("POST /{version}/{id}/subscribed_apps", s.graph(s.subscribe))
	mux.HandleFunc("GET /{version}/search", s.graph(s.search))
	mux.HandleFunc("GET /{version}/{id}/minimum_budgets", s.graph(s.minimumBudgets))
	mux.HandleFunc("POST /{version}/{id}/adimages", s.graph(s.adImages))
	mux.HandleFunc("POST /{version}/{id}/leadgen_forms", s.graph(s.leadForms))
	mux.HandleFunc("GET /{version}/{id}/insights", s.graph(s.insights))
	mux.HandleFunc("POST /{version}/{id}/events", s.graph(s.events))
	for edge, kind := range map[string]string{"campaigns": "campaign", "adsets": "adset", "adcreatives": "creative", "ads": "ad"} {
		mux.HandleFunc("POST /{version}/{id}/"+edge, s.graph(s.create(kind)))
	}
	s.whatsAppRoutes(mux)
	s.devRoutes(mux)
	return mux
}

// next returns the next number of the fake's counter; the caller holds mu.
func (s *Server) next() int { s.seq++; return s.seq }

func randomText(prefix string) string {
	var b [12]byte
	_, _ = rand.Read(b[:]) // crypto/rand does not fail on supported platforms; the token is a dev fake's
	return prefix + hex.EncodeToString(b[:])
}

// newBusiness makes a business with a Page, an ad account in BRL with a
// dataset, and one in dollars; the caller holds mu.
func (s *Server) newBusiness() *business {
	n := s.next()
	b := &business{
		id: fmt.Sprintf("42%05d", n), systemUser: fmt.Sprintf("61%05d", n),
		pages: []asset{{ID: fmt.Sprintf("1002%05d", n), Name: fmt.Sprintf("Página Fake %d", n)}},
		adAccounts: []adAccount{
			{ID: fmt.Sprintf("act_555%05d", n), Name: fmt.Sprintf("Conta Fake %d", n), Currency: "BRL"},
			{ID: fmt.Sprintf("act_777%05d", n), Name: fmt.Sprintf("Conta USD %d", n), Currency: "USD"},
		},
		datasets: map[string][]asset{},
	}
	b.datasets[b.adAccounts[0].ID] = []asset{{ID: fmt.Sprintf("9001%05d", n), Name: fmt.Sprintf("Conjunto Fake %d", n)}}
	s.businesses = append(s.businesses, b)
	return b
}

// IssueCode makes an authorization code as if a Dono had approved the
// login, for a test that skips the browser.
func (s *Server) IssueCode() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	code := randomText("code-")
	s.codes[code] = true
	return code
}

// RevokeAll makes every token the fake issued fail, as a Dono who removed
// the app in Meta does.
func (s *Server) RevokeAll() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, t := range s.tokens {
		t.revoked = true
	}
}

// Break makes every Graph call answer 503 (on), or heals it (off).
func (s *Server) Break(on bool) { s.mu.Lock(); s.broken = on; s.mu.Unlock() }

// Busy makes every Graph call answer the business-use-case limit, code
// 80004 (on), or heals it (off).
func (s *Server) Busy(on bool) { s.mu.Lock(); s.busy = on; s.mu.Unlock() }

// Subscribed returns the fields the Page is subscribed to.
func (s *Server) Subscribed(pageID string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string{}, s.subscribed[pageID]...)
}

// graphError writes Meta's error body.
func graphError(w http.ResponseWriter, status, code int, kind, message string) {
	writeJSON(w, status, map[string]any{"error": map[string]any{
		"message": message, "type": kind, "code": code, "fbtrace_id": "FakeTrace",
	}})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v) // the client left; nothing to do
}

// graph wraps a Graph handler: the fake's outage and limit levers, then the
// bearer token and its appsecret_proof.
func (s *Server) graph(h func(http.ResponseWriter, *http.Request, *token)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		broken, busy := s.broken, s.busy
		s.mu.Unlock()
		switch {
		case broken:
			http.Error(w, "fake meta is down", http.StatusServiceUnavailable)
			return
		case busy:
			// The wait Meta estimates, in minutes, by ad account (check 23).
			w.Header().Set("X-Business-Use-Case-Usage",
				`{"0":[{"type":"ads_management","call_count":100,"estimated_time_to_regain_access":7}]}`)
			graphError(w, http.StatusBadRequest, 80004, "OAuthException", "There have been too many calls to this ad-account.")
			return
		}
		bearer, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		s.mu.Lock()
		t := s.tokens[bearer]
		s.mu.Unlock()
		if bearer == "" || t == nil || t.revoked {
			graphError(w, http.StatusUnauthorized, 190, "OAuthException", "Error validating access token.")
			return
		}
		if s.opts.AppSecret != "" && !hmac.Equal([]byte(r.URL.Query().Get("appsecret_proof")), []byte(proof(s.opts.AppSecret, bearer))) {
			graphError(w, http.StatusBadRequest, 100, "GraphMethodException", "Invalid appsecret_proof provided in the API argument")
			return
		}
		h(w, r, t)
	}
}

// proof is the appsecret_proof of token under secret.
func proof(secret, token string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(token))
	return hex.EncodeToString(mac.Sum(nil))
}
