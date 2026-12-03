package mefake

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// account is one connected Melhor Envio account: an OAuth code that is
// exchanged makes a new one, with its own balance, so two stores that connect
// never share a balance or see each other's labels.
type account struct {
	id, name, email string
	balance         int64
	access, refresh string
	revoked         bool
}

// IssueCode makes an authorization code as if an owner had approved the app,
// for a test that skips the browser. Exchange it at /oauth/token.
func (s *Server) IssueCode() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	code := s.token("code-")
	s.codes[code] = true
	return code
}

// authorize approves at once and sends the browser back with a code, as an
// owner who is logged in and taps "Autorizar" would. deny=1 plays the owner
// who refuses, and an unknown client id is refused outright.
func (s *Server) authorize(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if s.opts.ClientID != "" && q.Get("client_id") != s.opts.ClientID {
		http.Error(w, "invalid_client", http.StatusUnauthorized)
		return
	}
	back, err := url.Parse(q.Get("redirect_uri"))
	if err != nil || (back.Scheme != "http" && back.Scheme != "https") || back.Host == "" {
		http.Error(w, "invalid redirect_uri", http.StatusBadRequest)
		return
	}
	v := back.Query()
	if state := q.Get("state"); state != "" {
		v.Set("state", state)
	}
	if q.Get("deny") == "1" {
		v.Set("error", "access_denied")
	} else {
		v.Set("code", s.IssueCode())
	}
	back.RawQuery = v.Encode()
	// The fake sends the browser wherever the app asks, as the real page does
	// for its registered URI; it is a development tool and never exposed.
	http.Redirect(w, r, back.String(), http.StatusFound) //nolint:gosec // dev fake: redirect_uri is the dev app's own
}

type tokenForm struct {
	GrantType    string `json:"grant_type"`
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret"`
	Code         string `json:"code"`
	RefreshToken string `json:"refresh_token"`
}

// tokenEndpoint serves the authorization_code and refresh_token grants. Every
// answer carries a new refresh token; the old one stops working.
func (s *Server) tokenEndpoint(w http.ResponseWriter, r *http.Request) {
	var in tokenForm
	if !readJSON(w, r, &in) {
		return
	}
	if (s.opts.ClientID != "" && in.ClientID != s.opts.ClientID) || (s.opts.ClientSecret != "" && in.ClientSecret != s.opts.ClientSecret) {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid_client", "message": "Client authentication failed"})
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var acc *account
	switch in.GrantType {
	case "authorization_code":
		if !s.codes[in.Code] {
			invalidGrant(w)
			return
		}
		delete(s.codes, in.Code)
		acc = s.newAccount()
	case "refresh_token":
		if acc = s.byRefresh[in.RefreshToken]; acc == nil || acc.revoked {
			invalidGrant(w)
			return
		}
		delete(s.byRefresh, acc.refresh)
		delete(s.byAccess, acc.access)
	default:
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "unsupported_grant_type"})
		return
	}
	acc.access, acc.refresh = s.token("access-"), s.token("refresh-")
	s.byAccess[acc.access], s.byRefresh[acc.refresh] = acc, acc
	writeJSON(w, http.StatusOK, map[string]any{
		"token_type": "Bearer", "expires_in": 30 * 24 * 3600, "access_token": acc.access, "refresh_token": acc.refresh,
	})
}

func invalidGrant(w http.ResponseWriter) {
	writeJSON(w, http.StatusBadRequest, map[string]string{
		"error": "invalid_grant", "error_description": "The provided authorization grant is invalid, expired or revoked.",
	})
}

// newAccount opens an account with the starting balance; the caller holds mu.
func (s *Server) newAccount() *account {
	n := s.next()
	acc := &account{
		id: s.uuid(), name: fmt.Sprintf("Loja Fake %d", n), email: fmt.Sprintf("loja%d@fakemelhorenvio.test", n),
		balance: s.opts.BalanceCents,
	}
	s.accounts[acc.id] = acc
	return acc
}

func (s *Server) me(w http.ResponseWriter, _ *http.Request, acc *account) {
	first, last, _ := strings.Cut(acc.name, " ")
	s.mu.Lock()
	defer s.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"id": acc.id, "firstname": first, "lastname": last, "email": acc.email})
}

func (s *Server) balance(w http.ResponseWriter, _ *http.Request, acc *account) {
	s.mu.Lock()
	defer s.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"balance": json.Number(reais(acc.balance)), "reserve": json.Number("0.00"), "limit": json.Number("0.00")})
}

// reais writes cents as a decimal with two places.
func reais(cents int64) string {
	sign := ""
	if cents < 0 {
		sign, cents = "-", -cents
	}
	return fmt.Sprintf("%s%d.%02d", sign, cents/100, cents%100)
}
