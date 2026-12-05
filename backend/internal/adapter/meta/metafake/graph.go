package metafake

import (
	"net/http"
	"slices"
	"strconv"
)

// me is GET /{version}/me: the system user and its business.
func (s *Server) me(w http.ResponseWriter, _ *http.Request, t *token) {
	if t.page != "" {
		writeJSON(w, http.StatusOK, map[string]any{"id": t.page})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": t.business.systemUser, "client_business_id": t.business.id})
}

// businessOf refuses a Page token where the business's is needed.
func businessOf(w http.ResponseWriter, t *token) *business {
	if t.page != "" {
		graphError(w, http.StatusBadRequest, 200, "OAuthException", "A Page access token is not allowed here.")
		return nil
	}
	return t.business
}

// page writes one page of a list by limit and the after cursor (an index).
func page(w http.ResponseWriter, r *http.Request, items []map[string]any) {
	limit, err := strconv.Atoi(r.URL.Query().Get("limit"))
	if err != nil || limit <= 0 {
		limit = 25
	}
	from, _ := strconv.Atoi(r.URL.Query().Get("after")) // a missing or bad cursor starts at the top
	from = min(max(from, 0), len(items))
	to := min(from+limit, len(items))
	out := map[string]any{"data": items[from:to]}
	if to < len(items) {
		after := strconv.Itoa(to)
		out["paging"] = map[string]any{"cursors": map[string]string{"after": after}, "next": "https://graph.fake/next?after=" + after}
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) pages(w http.ResponseWriter, r *http.Request, t *token) {
	b := businessOf(w, t)
	if b == nil {
		return
	}
	s.mu.Lock()
	items := make([]map[string]any, 0, len(b.pages))
	for _, p := range b.pages {
		items = append(items, map[string]any{"id": p.ID, "name": p.Name})
	}
	s.mu.Unlock()
	page(w, r, items)
}

func (s *Server) adAccounts(w http.ResponseWriter, r *http.Request, t *token) {
	b := businessOf(w, t)
	if b == nil {
		return
	}
	s.mu.Lock()
	items := make([]map[string]any, 0, len(b.adAccounts))
	for _, a := range b.adAccounts {
		items = append(items, map[string]any{"id": a.ID, "name": a.Name, "currency": a.Currency, "account_status": 1})
	}
	s.mu.Unlock()
	page(w, r, items)
}

func (s *Server) datasets(w http.ResponseWriter, r *http.Request, t *token) {
	b := businessOf(w, t)
	if b == nil {
		return
	}
	id := r.PathValue("id")
	s.mu.Lock()
	known := slices.ContainsFunc(b.adAccounts, func(a adAccount) bool { return a.ID == id })
	items := []map[string]any{}
	for _, d := range b.datasets[id] {
		items = append(items, map[string]any{"id": d.ID, "name": d.Name})
	}
	s.mu.Unlock()
	if !known {
		graphError(w, http.StatusBadRequest, 100, "GraphMethodException", "Unsupported get request.")
		return
	}
	page(w, r, items)
}

// object is GET /{version}/{id}: a lead (with its Page's token), a Page
// (with its token when fields=access_token), an ad account's status, an
// ad's review, a lead form's privacy link, or any other object the fake
// made.
func (s *Server) object(w http.ResponseWriter, r *http.Request, t *token) {
	if s.readLead(w, r.PathValue("id"), t) || s.readWhatsApp(w, r.PathValue("id"), t) {
		return
	}
	b := businessOf(w, t)
	if b == nil {
		return
	}
	id := r.PathValue("id")
	s.mu.Lock()
	defer s.mu.Unlock()
	if isAccount(b, id) {
		s.readAccount(w, id)
		return
	}
	if o := s.ads.objects[id]; o != nil && o.business == b {
		if o.Kind == "ad" {
			s.readAd(w, o)
			return
		}
		out := map[string]any{"id": o.ID, "status": o.Status}
		if o.Kind == "leadform" {
			out["privacy_policy"] = map[string]string{"url": o.PrivacyURL}
		}
		writeJSON(w, http.StatusOK, out)
		return
	}
	i := slices.IndexFunc(b.pages, func(p asset) bool { return p.ID == id })
	if i < 0 {
		graphErrorSub(w, http.StatusBadRequest, 100, 33, "Unsupported get request.")
		return
	}
	out := map[string]any{"id": id, "name": b.pages[i].Name}
	if r.URL.Query().Get("fields") == "access_token" {
		pageToken := randomText("EAAPfake")
		s.tokens[pageToken] = &token{business: b, page: id}
		out["access_token"] = pageToken
	}
	writeJSON(w, http.StatusOK, out)
}

// subscribe is POST /{version}/{page}/subscribed_apps: only the Page's own
// token subscribes it, as Meta asks.
func (s *Server) subscribe(w http.ResponseWriter, r *http.Request, t *token) {
	id := r.PathValue("id")
	if s.isWABA(id) {
		s.waSubscribe(w, id, t, true)
		return
	}
	if t.page != id {
		graphError(w, http.StatusForbidden, 210, "OAuthException", "This call requires a Page access token.")
		return
	}
	if err := r.ParseForm(); err != nil {
		graphError(w, http.StatusBadRequest, 100, "OAuthException", "Malformed request.")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, f := range r.Form["subscribed_fields"] {
		if !slices.Contains(s.subscribed[id], f) {
			s.subscribed[id] = append(s.subscribed[id], f)
		}
	}
	writeJSON(w, http.StatusOK, map[string]bool{"success": true})
}

// revoke is DELETE /{version}/me/permissions: the business's tokens and its
// Pages' stop working.
func (s *Server) revoke(w http.ResponseWriter, _ *http.Request, t *token) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, other := range s.tokens {
		if other.business == t.business {
			other.revoked = true
		}
	}
	writeJSON(w, http.StatusOK, map[string]bool{"success": true})
}
