package mefake

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/melhorenvio"
)

// Options configures a Server. The zero value is a working fake.
type Options struct {
	// ClientID and ClientSecret are the app's credentials. When set, the
	// authorize and token endpoints check them; ClientSecret also signs the
	// webhooks. Empty accepts any, and signs with an empty key (which
	// VerifySignature refuses), so set it wherever webhooks matter.
	ClientID, ClientSecret string
	// PublicURL is the address a browser reaches the fake at, for label
	// addresses; empty derives it from each request's Host.
	PublicURL string
	// WebhookURL is where /dev events are posted, signed; empty only records
	// them (Deliveries).
	WebhookURL string
	// BalanceCents is what each new account starts with; zero is R$ 500,00.
	BalanceCents int64
	// Now is the clock; nil is time.Now.
	Now func() time.Time
	// Send posts a webhook; nil does it over HTTP with a 5 s timeout. Tests
	// replace it to record or to serve the event in process.
	Send func(ctx context.Context, url, signature string, body []byte) error
}

// Delivery records one webhook the fake sent.
type Delivery struct {
	URL, Event, Signature string
	Body                  []byte
	Err                   error
}

// Server is the fake. Its methods are safe for concurrent use.
type Server struct {
	opts Options
	mux  *http.ServeMux

	mu         sync.Mutex
	seq        uint64
	codes      map[string]bool
	accounts   map[string]*account
	byAccess   map[string]*account
	byRefresh  map[string]*account
	orders     map[string]*order
	deliveries []Delivery
}

// New builds a Server.
func New(opts Options) *Server {
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.BalanceCents == 0 {
		opts.BalanceCents = 50000
	}
	if opts.Send == nil {
		opts.Send = httpSend
	}
	s := &Server{
		opts: opts, codes: map[string]bool{}, accounts: map[string]*account{}, byAccess: map[string]*account{},
		byRefresh: map[string]*account{}, orders: map[string]*order{},
	}
	s.mux = s.routes()
	return s
}

// Handler serves OAuth, the API, the dev endpoints and the label PDFs.
func (s *Server) Handler() http.Handler { return s.mux }

// zone is Brasília time, where Melhor Envio dates its objects.
var zone = func() *time.Location {
	if l, err := time.LoadLocation("America/Sao_Paulo"); err == nil {
		return l
	}
	return time.FixedZone("America/Sao_Paulo", -3*3600)
}()

// stampLayout is how the fake writes a time, as the API does: Brasília time
// with no offset.
const stampLayout = "2006-01-02 15:04:05"

func (s *Server) stamp(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return t.In(zone).Format(stampLayout)
}

// next returns the next number of the fake's counter; the caller holds mu.
func (s *Server) next() uint64 { s.seq++; return s.seq }

func (s *Server) uuid() string { return fmt.Sprintf("00000000-0000-4000-8000-%012x", s.next()) }

func (s *Server) token(prefix string) string {
	var b [12]byte
	_, _ = rand.Read(b[:]) // crypto/rand does not fail on supported platforms; the token is a dev fake's
	return prefix + hex.EncodeToString(b[:])
}

func (s *Server) routes() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /oauth/authorize", s.authorize)
	mux.HandleFunc("POST /oauth/token", s.tokenEndpoint)
	mux.HandleFunc("GET /api/v2/me", s.auth(s.me))
	mux.HandleFunc("GET /api/v2/me/balance", s.auth(s.balance))
	mux.HandleFunc("POST /api/v2/me/shipment/calculate", s.auth(s.calculate))
	mux.HandleFunc("POST /api/v2/me/cart", s.auth(s.addToCart))
	mux.HandleFunc("GET /api/v2/me/cart", s.auth(s.listCart))
	mux.HandleFunc("DELETE /api/v2/me/cart/{id}", s.auth(s.removeFromCart))
	mux.HandleFunc("GET /api/v2/me/orders/{id}", s.auth(s.getOrder))
	mux.HandleFunc("POST /api/v2/me/shipment/checkout", s.auth(s.checkout))
	mux.HandleFunc("POST /api/v2/me/shipment/generate", s.auth(s.generate))
	mux.HandleFunc("POST /api/v2/me/shipment/print", s.auth(s.print))
	mux.HandleFunc("POST /api/v2/me/shipment/tracking", s.auth(s.tracking))
	mux.HandleFunc("POST /api/v2/me/shipment/cancel", s.auth(s.cancel))
	mux.HandleFunc("GET /labels/{name}", s.label)
	s.devRoutes(mux)
	return mux
}

// auth wraps a handler that needs an account: the bearer token must be one
// the fake issued and the account not revoked.
func (s *Server) auth(h func(http.ResponseWriter, *http.Request, *account)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		s.mu.Lock()
		acc := s.byAccess[token]
		revoked := acc == nil || acc.revoked
		s.mu.Unlock()
		if !ok || revoked {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"message": "Unauthenticated."})
			return
		}
		h(w, r, acc)
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	b, err := json.Marshal(v)
	if err != nil {
		http.Error(w, "encode", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(b) // the client went away; nothing to do
}

// refuse answers a 422 in Melhor Envio's {message, errors} shape.
func refuse(w http.ResponseWriter, message string, fields map[string][]string) {
	body := map[string]any{"message": message}
	if len(fields) > 0 {
		body["errors"] = fields
	}
	writeJSON(w, http.StatusUnprocessableEntity, body)
}

func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	if err := dec.Decode(v); err != nil {
		refuse(w, "The given data was invalid.", nil)
		return false
	}
	return true
}

func (s *Server) publicURL(r *http.Request) string {
	if s.opts.PublicURL != "" {
		return strings.TrimRight(s.opts.PublicURL, "/")
	}
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}

func httpSend(ctx context.Context, url, signature string, body []byte) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Melhor Envio (fake)")
	req.Header.Set(melhorenvio.SignatureHeader, signature)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }() // the answer is not read
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("the API answered %d", resp.StatusCode)
	}
	return nil
}

// secret is the key webhooks are signed with.
func (s *Server) secret() melhorenvio.SecretValue {
	return melhorenvio.StaticSecret(s.opts.ClientSecret)
}
