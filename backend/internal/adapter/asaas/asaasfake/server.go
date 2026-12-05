package asaasfake

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/http"
	"sort"
	"sync"
	"time"
)

// Options configures a Server. The zero value is a working fake.
type Options struct {
	// ParentKey is the key POST /v3/accounts needs; empty accepts any
	// non-empty key.
	ParentKey string
	// Now is the clock; nil is time.Now.
	Now func() time.Time
	// PublicURL is the address invoice URLs name, as a browser reaches the
	// fake; empty derives it from each request's Host.
	PublicURL string
	// Deliver posts a webhook; nil does it over HTTP with a 5 s timeout.
	// Tests replace it to record or to serve the event in process.
	Deliver func(ctx context.Context, url, token string, body []byte) error
	// KeyAtRoot answers an account with its key at the root (apiKey) instead
	// of accessToken.apiKey, the older shape.
	KeyAtRoot bool
	// NoFees makes GET /myAccount/fees answer 404, as an account whose fees
	// the API does not give.
	NoFees bool
	// NoAnticipation makes the anticipation endpoints answer 404.
	NoAnticipation bool
	// AnticipationFees replaces the monthly anticipation rates GET
	// /myAccount/fees answers; nil answers 2,49% for 1x and 2,00% for
	// installments.
	AnticipationFees *AnticipationFees
	// NoAnticipationFees leaves the anticipation rates out of GET
	// /myAccount/fees, as an account whose rates Asaas does not report, so
	// the server prices with its own table (ADR 0048 choice F).
	NoAnticipationFees bool
	// IgnoreSuccessURL turns off the check that callback.successUrl is on
	// the account's site.
	IgnoreSuccessURL bool
	// MinPaymentCents is the least a payment may be; zero is 500.
	MinPaymentCents int64
	// KeepPaymentsOnSubscriptionDelete makes deleting a subscription leave
	// its pending payments alone; by default Asaas's assumed behaviour is
	// modelled and they are deleted (adapter/asaas billing_assumptions.go,
	// check B3).
	KeepPaymentsOnSubscriptionDelete bool
}

// AnticipationFees are monthly anticipation rates in basis points (249 is
// 2,49% ao mês), for a card in 1x and in installments.
type AnticipationFees struct{ OneBP, InstallmentBP int }

// Server is the fake. Its methods are safe for concurrent use.
type Server struct {
	opts Options
	mux  *http.ServeMux

	mu           sync.Mutex
	seq          uint64
	accounts     map[string]*account
	parent       *account // Encomendo's own account, reached with Options.ParentKey
	subs         map[string]*subscription
	subOrder     []string // subscription ids in creation order
	byKey        map[string]*account
	payments     map[string]*payment
	order        []string // payment ids in creation order
	installments map[string][]string
	deliveries   []Delivery
	queue        []delivery
	seenBase     string
}

// Delivery records one webhook the fake sent.
type Delivery struct {
	AccountID string
	URL       string
	Event     string
	Body      []byte
	Err       error
}

type delivery struct {
	accountID  string
	url, token string
	event      string
	body       []byte
}

// New builds a Server.
func New(opts Options) *Server {
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.MinPaymentCents == 0 {
		opts.MinPaymentCents = 500
	}
	if opts.Deliver == nil {
		opts.Deliver = httpDeliver
	}
	s := &Server{
		opts: opts, accounts: map[string]*account{}, byKey: map[string]*account{},
		payments: map[string]*payment{}, installments: map[string][]string{}, subs: map[string]*subscription{},
	}
	s.parent = &account{id: s.uuid(), walletID: s.uuid(), name: "Encomendo (conta principal)", customers: map[string]customer{}}
	s.mux = s.routes()
	return s
}

// Handler serves the API under /v3, the dev pages and the invoice pages.
func (s *Server) Handler() http.Handler { return s.mux }

// zone is Brasília time, where Asaas dates its objects.
var zone = func() *time.Location {
	if l, err := time.LoadLocation("America/Sao_Paulo"); err == nil {
		return l
	}
	return time.FixedZone("America/Sao_Paulo", -3*3600)
}()

func (s *Server) today() time.Time {
	y, m, d := s.opts.Now().In(zone).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, zone)
}

// next returns the next number of the fake's counter; the caller holds mu.
func (s *Server) next() uint64 { s.seq++; return s.seq }

func (s *Server) newID(prefix string) string {
	return fmt.Sprintf("%s%014x", prefix, s.next()*0x9E3779B97F4A7C15>>16)
}

func (s *Server) uuid() string {
	return fmt.Sprintf("00000000-0000-4000-8000-%012x", s.next())
}

func randomKey() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b) // crypto/rand does not fail on supported platforms
	return "$aact_hmlg_fake_" + hex.EncodeToString(b)
}

// flush sends the webhooks the last operation queued. It must be called
// with mu released: a receiver may call the fake back while it handles the
// event, as the worker does to read a payment.
func (s *Server) flush() {
	s.mu.Lock()
	q := s.queue
	s.queue = nil
	s.mu.Unlock()
	for _, d := range q {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		err := s.opts.Deliver(ctx, d.url, d.token, d.body)
		cancel()
		s.mu.Lock()
		s.deliveries = append(s.deliveries, Delivery{AccountID: d.accountID, URL: d.url, Event: d.event, Body: bytes.Clone(d.body), Err: err})
		s.mu.Unlock()
	}
}

// enqueue queues an event for every webhook of acc that is on and asks for
// it (a subaccount has one, the parent any it registered); mu is held.
func (s *Server) enqueue(acc *account, event string, extra map[string]any) {
	hooks := acc.hooks
	if acc != s.parent {
		hooks = []hookEntry{{webhook: acc.webhook}}
	}
	var targets []webhook
	for _, h := range hooks {
		if h.url != "" && h.enabled && contains(h.events, event) {
			targets = append(targets, h.webhook)
		}
	}
	if len(targets) == 0 {
		return
	}
	body := map[string]any{
		"id":          fmt.Sprintf("evt_%032x&%d", s.next(), s.seq),
		"event":       event,
		"dateCreated": s.opts.Now().In(zone).Format("2006-01-02 15:04:05"),
		"account":     map[string]any{"id": acc.id, "ownerId": nil},
	}
	for k, v := range extra {
		body[k] = v
	}
	raw, err := marshal(body)
	if err != nil {
		return
	}
	for _, w := range targets {
		s.queue = append(s.queue, delivery{accountID: acc.id, url: w.url, token: w.token, event: event, body: raw})
	}
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// Deliveries returns the webhooks sent so far, oldest first.
func (s *Server) Deliveries() []Delivery {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Delivery(nil), s.deliveries...)
}

// AccountInfo is an account as the dev pages and tests see it.
type AccountInfo struct {
	ID, WalletID, Name, Email, Site, APIKey, General string
	WebhookURL, WebhookToken                         string
	Anticipation                                     bool
}

// Accounts lists the accounts, oldest first.
func (s *Server) Accounts() []AccountInfo {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]AccountInfo, 0, len(s.accounts))
	for _, a := range s.accounts {
		out = append(out, AccountInfo{
			ID: a.id, WalletID: a.walletID, Name: a.name, Email: a.email, Site: a.site, APIKey: a.apiKey,
			General: a.general, WebhookURL: a.webhook.url, WebhookToken: a.webhook.token, Anticipation: a.anticipation,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}
