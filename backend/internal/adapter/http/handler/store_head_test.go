package handler_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/handler"
	"github.com/bergsantana/encomendo/backend/internal/app/storefront"
)

// hostile is what a store owner may type, which the page puts in a fragment
// that nginx includes in every store page's <head>.
const (
	hostileName = `</title><script>alert(1)</script>`
	hostileDesc = `"><meta http-equiv="refresh" content="0;url=https://evil.example"> & more 'quotes'`
)

func headOf(t *testing.T, v storefront.HeadView) (*httptest.ResponseRecorder, string) {
	t.Helper()
	s := newStoreHarness(t)
	s.uc.head = v
	rec, r := s.serve(t, spRequest{method: "GET", path: "/api/v1/store/head"})
	checkContract(t, r, rec)
	return rec, rec.Body.String()
}

// Every value of the fragment is the store owner's text and is escaped: none
// can close the title, open a tag or an attribute, or add a meta refresh.
func TestStoreHead_Escapes(t *testing.T) {
	t.Parallel()
	logo := spPhoto
	rec, body := headOf(t, storefront.HeadView{
		Title: hostileName, Description: hostileDesc, Image: &logo, URL: "https://altarpm.encomendo.com.br",
	})
	if rec.Code != 200 || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/html") {
		t.Fatalf("%d %q", rec.Code, rec.Header().Get("Content-Type"))
	}
	for _, raw := range []string{"<script", "</title><", `"><meta`, "<meta http-equiv", "'quotes'"} {
		if strings.Contains(body, raw) {
			t.Errorf("the fragment holds %q unescaped:\n%s", raw, body)
		}
	}
	for _, want := range []string{
		"<title>&lt;/title&gt;&lt;script&gt;alert(1)&lt;/script&gt;</title>",
		`content="&#34;&gt;&lt;meta http-equiv=&#34;refresh`,
		`<meta property="og:url" content="https://altarpm.encomendo.com.br">`,
		`<meta property="og:image" content="https://altarpm.encomendo.com.br/api/v1/store/photos/` + spPhoto.String() + `">`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("the fragment lacks %q:\n%s", want, body)
		}
	}
	// One tag per line, and exactly one title: nothing the owner typed adds a tag.
	if n := strings.Count(body, "<title>"); n != 1 {
		t.Errorf("%d titles", n)
	}
	if n := strings.Count(body, "<meta "); n != 5 {
		t.Errorf("%d meta tags, want description, og:title, og:description, og:url and og:image:\n%s", n, body)
	}
}

// An unknown or unpublished store gets Encomendo's own tags, and a failure
// of the use case does too: the head is never an error, because nginx turns
// any other status into an empty fragment.
func TestStoreHead_DefaultsAndNeverAnError(t *testing.T) {
	t.Parallel()
	_, body := headOf(t, storefront.HeadView{Title: "Encomendo", Description: "x", Default: true})
	if !strings.Contains(body, "<title>Encomendo</title>") || strings.Contains(body, "og:url") {
		t.Errorf("default head = %s", body)
	}
	s := newStoreHarness(t)
	s.uc.err = http.ErrAbortHandler // any failure
	rec, r := s.serve(t, spRequest{method: "GET", path: "/api/v1/store/head"})
	checkContract(t, r, rec)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "<title>Encomendo</title>") {
		t.Errorf("a failing head = %d %s", rec.Code, rec.Body.String())
	}
}

// HeadFallback turns whatever refuses the request before the handler (a rate
// limit, an unknown or suspended store) into the default tags, with 200 and
// none of the refusal's headers.
func TestHeadFallback_AnyRefusalIsTheDefaultTags(t *testing.T) {
	t.Parallel()
	for name, refuse := range map[string]func(http.ResponseWriter){
		"429": func(w http.ResponseWriter) {
			w.Header().Set("Retry-After", "30")
			w.WriteHeader(http.StatusTooManyRequests)
		},
		"404": func(w http.ResponseWriter) {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"code":"store_not_found"}`))
		},
		"500": func(w http.ResponseWriter) { w.WriteHeader(http.StatusInternalServerError) },
	} {
		h := handler.HeadFallback(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { refuse(w) }))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/v1/store/head", nil))
		if rec.Code != 200 || !strings.Contains(rec.Body.String(), "<title>Encomendo</title>") || rec.Header().Get("Retry-After") != "" ||
			!strings.HasPrefix(rec.Header().Get("Content-Type"), "text/html") || strings.Contains(rec.Body.String(), "store_not_found") {
			t.Errorf("%s: %d %q %v", name, rec.Code, rec.Body.String(), rec.Header())
		}
	}
	// The handler's own 200 passes through.
	s := newStoreHarness(t)
	s.uc.head = storefront.HeadView{Title: "Alta RPM", Description: "d", URL: "https://altarpm.encomendo.com.br"}
	h := handler.HeadFallback(http.HandlerFunc(s.h.Head))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/v1/store/head", nil))
	if !strings.Contains(rec.Body.String(), "<title>Alta RPM</title>") {
		t.Errorf("the store's own head = %q", rec.Body.String())
	}
}
