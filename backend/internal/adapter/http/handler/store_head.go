package handler

import (
	"html"
	"net/http"
	"strings"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/handler/dto"
	"github.com/bergsantana/encomendo/backend/internal/app/storefront"
)

// defaultHead is Encomendo's own tags: what an unknown or unpublished store,
// a rate limit and any failure answer (ADR 0033, Meta tags).
const defaultHead = "<title>Encomendo</title>\n" +
	"<meta name=\"description\" content=\"Peça sob encomenda e acompanhe seu pedido.\">\n" +
	"<meta property=\"og:title\" content=\"Encomendo\">\n" +
	"<meta property=\"og:description\" content=\"Peça sob encomenda e acompanhe seu pedido.\">\n"

// Head is GET /api/v1/store/head: the store's <title> and Open Graph tags as
// an HTML fragment, which nginx's SSI include puts in the store app's
// <head>. Every value is the store owner's text, so every one is escaped; it
// answers 200 with a fragment whatever happens, because nginx turns any
// other status into an empty one. The router runs it under HeadFallback,
// which does the same for what happens before this handler.
func (s *Store) Head(w http.ResponseWriter, r *http.Request) {
	v, err := s.uc.Head(r.Context())
	if err != nil {
		s.log.ErrorContext(r.Context(), "store head failed; answering the default tags", "err", err)
		writeHead(w, defaultHead)
		return
	}
	writeHead(w, renderHead(v))
}

// renderHead writes v as tags. og:url and og:image are absolute, built from
// the slug the store resolved to, never from the request's Host.
func renderHead(v storefront.HeadView) string {
	if v.Default {
		return defaultHead
	}
	var b strings.Builder
	title, desc := html.EscapeString(v.Title), html.EscapeString(v.Description)
	b.WriteString("<title>" + title + "</title>\n")
	b.WriteString("<meta name=\"description\" content=\"" + desc + "\">\n")
	b.WriteString("<meta property=\"og:title\" content=\"" + title + "\">\n")
	b.WriteString("<meta property=\"og:description\" content=\"" + desc + "\">\n")
	if v.URL != "" {
		b.WriteString("<meta property=\"og:url\" content=\"" + html.EscapeString(v.URL) + "\">\n")
	}
	if v.Image != nil && v.URL != "" {
		img := strings.TrimSuffix(v.URL, "/") + dto.StorePhotoPath(*v.Image)
		b.WriteString("<meta property=\"og:image\" content=\"" + html.EscapeString(img) + "\">\n")
	}
	return b.String()
}

func writeHead(w http.ResponseWriter, fragment string) {
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	// The status line is sent; a failed write means nginx went away.
	_, _ = w.Write([]byte(fragment))
}

// HeadFallback wraps the head route's chain (rate limit, store resolution)
// so that any answer it makes before the handler runs (429, an unknown or
// suspended store, a failure) becomes the default tags with status 200.
// Headers the refused answer set, Retry-After included, are dropped.
func HeadFallback(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		g := &headGuard{w: w, header: http.Header{}}
		next.ServeHTTP(g, r)
		if g.refused {
			writeHead(w, defaultHead)
		}
	})
}

// headGuard passes a 200 through and swallows anything else.
type headGuard struct {
	w       http.ResponseWriter
	header  http.Header
	started bool
	refused bool
}

func (g *headGuard) Header() http.Header { return g.header }

func (g *headGuard) WriteHeader(code int) {
	if g.started {
		return
	}
	g.started = true
	if code != http.StatusOK {
		g.refused = true
		return
	}
	for k, v := range g.header {
		g.w.Header()[k] = v
	}
	g.w.WriteHeader(code)
}

func (g *headGuard) Write(b []byte) (int, error) {
	if !g.started {
		g.WriteHeader(http.StatusOK)
	}
	if g.refused {
		return len(b), nil
	}
	return g.w.Write(b)
}
