package metafake

import (
	"html/template"
	"net/http"
	"net/url"
)

// dialogPage is the fake's Facebook Login for Business dialog: it names the
// app and offers "Autorizar" and "Cancelar", each a link back through
// /dev/oauth/decide.
var dialogPage = template.Must(template.New("dialog").Parse(`<!doctype html>
<html lang="pt-BR"><head><meta charset="utf-8"><title>Meta (FAKE)</title>
<style>body{font-family:sans-serif;max-width:32rem;margin:3rem auto}a{display:inline-block;margin:.5rem 1rem .5rem 0;padding:.6rem 1rem;border:1px solid #1877f2;border-radius:6px;text-decoration:none}a.ok{background:#1877f2;color:#fff}</style>
</head><body>
<p><strong>FAKE META — desenvolvimento.</strong> Não é a Meta.</p>
<h1>Conectar sua empresa ao Encomendo</h1>
<p>O app {{.App}} quer gerenciar anúncios, páginas e cadastros de formulários da sua empresa.</p>
<a class="ok" id="approve" href="{{.Approve}}">Autorizar</a>
<a id="deny" href="{{.Deny}}">Cancelar</a>
</body></html>`))

// dialog is GET /{version}/dialog/oauth: an unknown app or configuration is
// refused outright, as Meta does; otherwise the page asks the Dono.
func (s *Server) dialog(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if (s.opts.AppID != "" && q.Get("client_id") != s.opts.AppID) ||
		(s.opts.LoginConfigID != "" && q.Get("config_id") != s.opts.LoginConfigID) || q.Get("response_type") != "code" {
		http.Error(w, "invalid app, configuration or response type", http.StatusBadRequest)
		return
	}
	back, err := url.Parse(q.Get("redirect_uri"))
	if err != nil || (back.Scheme != "http" && back.Scheme != "https") || back.Host == "" {
		http.Error(w, "invalid redirect_uri", http.StatusBadRequest)
		return
	}
	decide := func(approve string) string {
		return "/dev/oauth/decide?" + url.Values{"approve": {approve}, "redirect_uri": {back.String()}, "state": {q.Get("state")}}.Encode()
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = dialogPage.Execute(w, map[string]string{"App": q.Get("client_id"), "Approve": decide("1"), "Deny": decide("0")}) // the browser left; nothing to do
}

// decide sends the browser back to the app with a code, or with Meta's
// access_denied when the Dono cancelled.
func (s *Server) decide(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	back, err := url.Parse(q.Get("redirect_uri"))
	if err != nil || (back.Scheme != "http" && back.Scheme != "https") || back.Host == "" {
		http.Error(w, "invalid redirect_uri", http.StatusBadRequest)
		return
	}
	v := back.Query()
	if state := q.Get("state"); state != "" {
		v.Set("state", state)
	}
	if q.Get("approve") == "1" {
		v.Set("code", s.IssueCode())
	} else {
		v.Set("error", "access_denied")
		v.Set("error_reason", "user_denied")
	}
	back.RawQuery = v.Encode()
	// The fake sends the browser wherever the app asked, as Meta does for its
	// registered URI; it is a development tool and never exposed.
	http.Redirect(w, r, back.String(), http.StatusFound) //nolint:gosec // dev fake: redirect_uri is the dev app's own
}

// exchange is /{version}/oauth/access_token: a code serves once and makes a
// new business with its system user's token.
func (s *Server) exchange(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		graphError(w, http.StatusBadRequest, 100, "OAuthException", "Malformed request.")
		return
	}
	if (s.opts.AppID != "" && r.Form.Get("client_id") != s.opts.AppID) ||
		(s.opts.AppSecret != "" && r.Form.Get("client_secret") != s.opts.AppSecret) {
		graphError(w, http.StatusBadRequest, 101, "OAuthException", "Error validating client secret.")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	code := r.Form.Get("code")
	if waba, ok := s.wa.codes[code]; ok {
		delete(s.wa.codes, code)
		writeJSON(w, http.StatusOK, map[string]any{"access_token": s.signupToken(waba), "token_type": "bearer"})
		return
	}
	if !s.codes[code] {
		graphError(w, http.StatusBadRequest, 100, "OAuthException", "This authorization code has been used.")
		return
	}
	delete(s.codes, code)
	b := s.newBusiness()
	access := randomText("EAAMfake")
	s.tokens[access] = &token{business: b}
	out := map[string]any{"access_token": access, "token_type": "bearer"}
	if s.opts.TokenLife > 0 {
		out["expires_in"] = s.opts.TokenLife
	}
	writeJSON(w, http.StatusOK, out)
}
