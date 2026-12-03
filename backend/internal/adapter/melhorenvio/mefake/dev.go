package mefake

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/melhorenvio"
)

// The webhook events the fake plays, with the status each leaves the label in.
var events = map[string]struct{ event, status string }{
	"posted":      {"order.posted", statusPosted},
	"delivered":   {"order.delivered", statusDelivered},
	"undelivered": {"order.undelivered", statusUndelivered},
	"cancelled":   {"order.cancelled", statusCanceled},
}

func (s *Server) devRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /dev", s.devPage)
	mux.HandleFunc("POST /dev/balance", s.devBalance)
	mux.HandleFunc("POST /dev/accounts/{id}/revoke", s.devRevoke)
	mux.HandleFunc("POST /dev/orders/{id}/event", s.devEvent)
}

// ErrNoSuchOrder means the fake has no label with that id.
var ErrNoSuchOrder = errors.New("mefake: no such order")

// Event plays what Melhor Envio does on its own: kind is "posted",
// "delivered", "undelivered" or "cancelled". With apply the label moves to the
// status the event names (a posted label gets code, or a made-up one, as its
// tracking code); without it the webhook is sent for a label that did not
// move, which is what a forged or early event looks like. The webhook is then
// signed and posted to Options.WebhookURL when it is set. It returns whether
// the webhook was delivered.
func (s *Server) Event(ctx context.Context, id, kind, code string, apply bool) (delivered bool, err error) {
	ev, ok := events[kind]
	if !ok {
		return false, fmt.Errorf("mefake: unknown event %q", kind)
	}
	s.mu.Lock()
	o := s.orders[id]
	if o == nil {
		s.mu.Unlock()
		return false, ErrNoSuchOrder
	}
	now := s.opts.Now().UTC()
	if apply {
		o.status = ev.status
		switch kind {
		case "posted":
			o.postedAt = now
			if code == "" {
				code = "AA" + fmt.Sprintf("%09d", s.next()) + "BR"
			}
			o.tracking = code
		case "delivered":
			o.deliveredAt = now
		case "cancelled":
			o.canceledAt = now
		}
	}
	body := s.webhookBody(o, ev, now)
	url := s.opts.WebhookURL
	s.mu.Unlock()
	return s.deliver(ctx, url, ev.event, body), nil
}

// webhookBody is Melhor Envio's event for the label, as it stands now; the
// caller holds mu.
func (s *Server) webhookBody(o *order, ev struct{ event, status string }, now time.Time) []byte {
	data := s.orderJSON(o)
	data["status"] = ev.status
	data["updated_at"] = s.stamp(now)
	b, _ := json.Marshal(map[string]any{"event": ev.event, "data": data}) // plain maps and strings
	return b
}

// deliver signs and posts the body, recording the attempt; it reports whether
// the API took it. With no URL it only records.
func (s *Server) deliver(ctx context.Context, url, event string, body []byte) bool {
	sig := melhorenvio.Sign(s.secret(), body)
	d := Delivery{URL: url, Event: event, Signature: sig, Body: body}
	if url != "" {
		d.Err = s.opts.Send(ctx, url, sig, body)
	}
	s.mu.Lock()
	s.deliveries = append(s.deliveries, d)
	s.mu.Unlock()
	return url != "" && d.Err == nil
}

// Deliveries returns every webhook the fake sent, oldest first.
func (s *Server) Deliveries() []Delivery {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Delivery(nil), s.deliveries...)
}

// SetBalance sets the balance, in cents, of every account (accountID empty)
// or of one. It returns false when that account does not exist.
func (s *Server) SetBalance(cents int64, accountID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if accountID == "" {
		for _, a := range s.accounts {
			a.balance = cents
		}
		s.opts.BalanceCents = cents
		return true
	}
	a := s.accounts[accountID]
	if a == nil {
		return false
	}
	a.balance = cents
	return true
}

// Revoke makes the account's tokens stop working, as when its owner revokes
// the app: every call is then 401 and the refresh token is refused.
func (s *Server) Revoke(accountID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	a := s.accounts[accountID]
	if a == nil {
		return false
	}
	a.revoked = true
	return true
}

// RevokeAll revokes every account.
func (s *Server) RevokeAll() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, a := range s.accounts {
		a.revoked = true
	}
}

func (s *Server) devBalance(w http.ResponseWriter, r *http.Request) {
	cents, err := strconv.ParseInt(r.URL.Query().Get("cents"), 10, 64)
	if err != nil || cents < 0 {
		http.Error(w, "cents must be a non-negative integer", http.StatusBadRequest)
		return
	}
	if !s.SetBalance(cents, r.URL.Query().Get("account")) {
		http.Error(w, "no such account", http.StatusNotFound)
		return
	}
	devAnswer(w, r, map[string]any{"balanceCents": cents})
}

func (s *Server) devRevoke(w http.ResponseWriter, r *http.Request) {
	if !s.Revoke(r.PathValue("id")) {
		http.Error(w, "no such account", http.StatusNotFound)
		return
	}
	devAnswer(w, r, map[string]any{"revoked": true})
}

// devEvent plays /dev/orders/{id}/event?event=posted&code=...&apply=false.
func (s *Server) devEvent(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	apply := q.Get("apply") != "false"
	delivered, err := s.Event(r.Context(), r.PathValue("id"), q.Get("event"), q.Get("code"), apply)
	switch {
	case errors.Is(err, ErrNoSuchOrder):
		http.Error(w, err.Error(), http.StatusNotFound)
	case err != nil:
		http.Error(w, err.Error(), http.StatusBadRequest)
	default:
		devAnswer(w, r, map[string]any{"event": q.Get("event"), "applied": apply, "delivered": delivered})
	}
}

// devAnswer answers JSON, or sends a browser that posted a form back to the
// page.
func devAnswer(w http.ResponseWriter, r *http.Request, v map[string]any) {
	if strings.Contains(r.Header.Get("Accept"), "text/html") {
		http.Redirect(w, r, "/dev", http.StatusSeeOther)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

type devAccount struct {
	ID, Name, Email, Balance string
	Revoked                  bool
}

type devOrder struct {
	ID, Protocol, Status, Tracking, Price, Account string
	Service                                        string
}

var devTemplate = template.Must(template.New("dev").Parse(`<!doctype html>
<html lang="pt-BR"><meta charset="utf-8"><title>Melhor Envio (fake)</title>
<style>body{font:14px system-ui;margin:2rem;max-width:70rem}td,th{padding:.25rem .6rem;text-align:left}code{background:#eee;padding:0 .2rem}</style>
<h1>Melhor Envio (fake)</h1>
<p>Desenvolvimento: não é o Melhor Envio. Nada aqui é autenticado.</p>
<h2>Contas</h2>
<table><tr><th>Conta</th><th>Saldo</th><th></th></tr>
{{range .Accounts}}<tr><td>{{.Name}} &lt;{{.Email}}&gt; <code>{{.ID}}</code>{{if .Revoked}} (revogada){{end}}</td><td>R$ {{.Balance}}</td>
<td><form method="post" action="/dev/balance?account={{.ID}}&cents=0"><button>Zerar saldo</button></form>
<form method="post" action="/dev/balance?account={{.ID}}&cents=50000"><button>Saldo R$ 500</button></form>
<form method="post" action="/dev/accounts/{{.ID}}/revoke"><button>Revogar</button></form></td></tr>{{else}}<tr><td>Nenhuma conta conectada.</td></tr>{{end}}</table>
<h2>Etiquetas</h2>
<table><tr><th>Etiqueta</th><th>Status</th><th>Preço</th><th>Código</th><th></th></tr>
{{range .Orders}}<tr><td><code>{{.ID}}</code> {{.Protocol}}</td><td>{{.Status}}</td><td>R$ {{.Price}}</td><td>{{.Tracking}}</td>
<td>{{$id := .ID}}{{range $.Events}}<form method="post" action="/dev/orders/{{$id}}/event?event={{.}}" style="display:inline"><button>{{.}}</button></form> {{end}}</td></tr>{{else}}<tr><td>Nenhuma etiqueta.</td></tr>{{end}}</table>
</html>`))

func (s *Server) devPage(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	var accounts []devAccount
	for _, a := range s.accounts {
		accounts = append(accounts, devAccount{ID: a.id, Name: a.name, Email: a.email, Balance: reais(a.balance), Revoked: a.revoked})
	}
	var orders []devOrder
	for _, o := range s.orders {
		orders = append(orders, devOrder{
			ID: o.id, Protocol: o.protocol, Status: o.status, Tracking: o.tracking, Price: reais(o.price),
			Service: strconv.Itoa(o.service),
		})
	}
	s.mu.Unlock()
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := devTemplate.Execute(w, map[string]any{
		"Accounts": accounts, "Orders": orders, "Events": []string{"posted", "delivered", "undelivered", "cancelled"},
	}); err != nil {
		http.Error(w, "render", http.StatusInternalServerError)
	}
}
