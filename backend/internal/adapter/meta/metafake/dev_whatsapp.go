package metafake

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// The WhatsApp levers' errors.
var (
	ErrUnknownTemplate = errors.New("metafake: unknown WhatsApp template")
	ErrUnknownMessage  = errors.New("metafake: unknown WhatsApp message")
	ErrUnknownAccount  = errors.New("metafake: unknown WhatsApp account")
	errBadLever        = errors.New("metafake: bad WhatsApp lever")
)

// WebhookPost is what became of a webhook a lever posted.
type WebhookPost struct {
	Posted    bool `json:"posted"`
	Delivered bool `json:"delivered"`
	Status    int  `json:"status"`
}

// templateEvents are the review events a lever fires, and the status each
// leaves.
var templateEvents = map[string]string{"APPROVED": "APPROVED", "REJECTED": "REJECTED", "PAUSED": "PAUSED", "DISABLED": "DISABLED"}

// ReviewTemplate moves the template with Meta's id as Meta's review does
// (event APPROVED, REJECTED, PAUSED or DISABLED, with reason) and posts the
// signed message_template_status_update webhook.
func (s *Server) ReviewTemplate(ctx context.Context, id, event, reason string) (WebhookPost, error) {
	status, ok := templateEvents[event]
	if !ok {
		return WebhookPost{}, fmt.Errorf("%w: event %q", errBadLever, event)
	}
	s.mu.Lock()
	t := s.wa.templates[id]
	if t == nil || t.Deleted {
		s.mu.Unlock()
		return WebhookPost{}, ErrUnknownTemplate
	}
	t.Status, t.Reason = status, reason
	tid, _ := strconv.ParseInt(t.ID, 10, 64) // the fake's ids are digits
	value := map[string]any{"event": event, "message_template_id": tid, "message_template_name": t.Name,
		"message_template_language": "pt_BR", "reason": firstOf(reason, "NONE")}
	waba := t.WABAID
	s.mu.Unlock()
	return s.postWhatsApp(ctx, waba, "message_template_status_update", value)
}

// messageStatuses are the statuses a lever reports for a sent message.
var messageStatuses = []string{"delivered", "read", "failed"}

// MessageStatus reports a sent message delivered, read or failed (with
// Meta's error code) on the signed messages webhook.
func (s *Server) MessageStatus(ctx context.Context, messageID, status string, code int) (WebhookPost, error) {
	if !slices.Contains(messageStatuses, status) {
		return WebhookPost{}, fmt.Errorf("%w: status %q", errBadLever, status)
	}
	s.mu.Lock()
	i := slices.IndexFunc(s.wa.sends, func(m *WhatsAppSend) bool { return m.MessageID == messageID })
	if i < 0 {
		s.mu.Unlock()
		return WebhookPost{}, ErrUnknownMessage
	}
	m := s.wa.sends[i]
	m.Status = status
	st := map[string]any{"id": m.MessageID, "status": status, "timestamp": strconv.FormatInt(s.now().Unix(), 10), "recipient_id": m.To}
	if status == "failed" {
		st["errors"] = []map[string]any{{"code": firstCode(code), "title": "Fake failure"}}
	}
	value := map[string]any{"messaging_product": "whatsapp",
		"metadata": map[string]string{"phone_number_id": m.PhoneNumberID}, "statuses": []any{st}}
	waba := m.WABAID
	s.mu.Unlock()
	return s.postWhatsApp(ctx, waba, "messages", value)
}

func firstCode(code int) int {
	if code > 0 {
		return code
	}
	return 131000
}

func firstOf(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

var waIDPattern = regexp.MustCompile(`^[0-9]{10,15}$`)

// InboundMessage posts a text the person from sent to the account's number
// (the newest account when waba is empty), as the messages webhook: "Parar"
// is a stop; from may be a mobile without its ninth digit.
func (s *Server) InboundMessage(ctx context.Context, waba, from, text string) (WebhookPost, error) {
	if !waIDPattern.MatchString(from) || text == "" {
		return WebhookPost{}, fmt.Errorf("%w: from must be 10 to 15 digits, and the text not empty", errBadLever)
	}
	s.mu.Lock()
	waba, err := s.accountOrNewest(waba)
	if err != nil {
		s.mu.Unlock()
		return WebhookPost{}, err
	}
	pnid := s.wa.accounts[waba].numbers[0]
	value := map[string]any{"messaging_product": "whatsapp", "metadata": map[string]string{"phone_number_id": pnid},
		"contacts": []any{map[string]any{"wa_id": from, "profile": map[string]string{"name": "Pessoa Fake"}}},
		"messages": []any{map[string]any{"from": from, "id": randomText("wamid.IN"), "type": "text",
			"timestamp": strconv.FormatInt(s.now().Unix(), 10), "text": map[string]string{"body": text}}}}
	s.mu.Unlock()
	return s.postWhatsApp(ctx, waba, "messages", value)
}

// QualityUpdate sets the account's number to the messaging limit tier
// (TIER_250, TIER_2K, …) and posts phone_number_quality_update.
func (s *Server) QualityUpdate(ctx context.Context, waba, tier string) (WebhookPost, error) {
	s.mu.Lock()
	waba, err := s.accountOrNewest(waba)
	if err != nil {
		s.mu.Unlock()
		return WebhookPost{}, err
	}
	n := s.wa.numbers[s.wa.accounts[waba].numbers[0]]
	n.limit = firstOf(tier, "TIER_2K")
	value := map[string]any{"display_phone_number": digits(n.phone), "event": "UPGRADE", "current_limit": n.limit}
	s.mu.Unlock()
	return s.postWhatsApp(ctx, waba, "phone_number_quality_update", value)
}

// SetWhatsAppBilling sets what the fake says of the account's payment
// method: nil is "Meta does not say".
func (s *Server) SetWhatsAppBilling(waba string, ready *bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	a := s.wa.accounts[waba]
	if a == nil {
		return ErrUnknownAccount
	}
	a.billing = ready
	return nil
}

// accountOrNewest returns waba when the fake has it, or the newest account
// for ""; the caller holds mu.
func (s *Server) accountOrNewest(waba string) (string, error) {
	if waba == "" {
		for id := range s.wa.accounts {
			waba = max(waba, id)
		}
	}
	if s.wa.accounts[waba] == nil {
		return "", ErrUnknownAccount
	}
	return waba, nil
}

// postWhatsApp posts one signed whatsapp_business_account change for waba
// to Options.WebhookURL; with none, nothing is posted.
func (s *Server) postWhatsApp(ctx context.Context, waba, field string, value any) (WebhookPost, error) {
	if s.opts.WebhookURL == "" {
		return WebhookPost{}, nil
	}
	body, err := json.Marshal(map[string]any{"object": "whatsapp_business_account", "entry": []any{map[string]any{
		"id": waba, "time": s.now().Unix(), "changes": []any{map[string]any{"field": field, "value": value}},
	}}})
	if err != nil {
		return WebhookPost{}, err
	}
	status, err := s.post(ctx, body)
	return WebhookPost{Posted: true, Delivered: err == nil && status == http.StatusOK, Status: status}, err
}

func (s *Server) devWhatsAppRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /sdk.js", s.sdk)
	mux.HandleFunc("GET /dev/whatsapp/signup", s.signupPage)
	mux.HandleFunc("POST /dev/whatsapp/signup", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, s.IssueSignup(SignupKind(r.FormValue("kind"))))
	})
	mux.HandleFunc("GET /dev/whatsapp", s.devWhatsAppState)
	mux.HandleFunc("POST /dev/whatsapp/templates/review", s.devLever(func(r *http.Request) (WebhookPost, error) {
		return s.ReviewTemplate(r.Context(), r.FormValue("id"), r.FormValue("event"), strings.TrimSpace(r.FormValue("reason")))
	}))
	mux.HandleFunc("POST /dev/whatsapp/messages/status", s.devLever(func(r *http.Request) (WebhookPost, error) {
		code, _ := strconv.Atoi(r.FormValue("code")) // empty or bad is Meta's generic code
		return s.MessageStatus(r.Context(), r.FormValue("id"), r.FormValue("status"), code)
	}))
	mux.HandleFunc("POST /dev/whatsapp/messages/inbound", s.devLever(func(r *http.Request) (WebhookPost, error) {
		return s.InboundMessage(r.Context(), r.FormValue("waba"), digits(r.FormValue("from")), firstOf(r.FormValue("text"), "Parar"))
	}))
	mux.HandleFunc("POST /dev/whatsapp/quality", s.devLever(func(r *http.Request) (WebhookPost, error) {
		return s.QualityUpdate(r.Context(), r.FormValue("waba"), r.FormValue("tier"))
	}))
	mux.HandleFunc("POST /dev/whatsapp/billing", s.devLever(func(r *http.Request) (WebhookPost, error) {
		var ready *bool
		if v := r.FormValue("ready"); v != "" {
			b := v == "1"
			ready = &b
		}
		return WebhookPost{}, s.SetWhatsAppBilling(r.FormValue("waba"), ready)
	}))
}

// devLever runs a WhatsApp lever: JSON for a caller that accepts it (the
// e2e), a redirect back to /dev otherwise; 404 for an unknown object, 400
// for a bad value.
func (s *Server) devLever(fn func(r *http.Request) (WebhookPost, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		out, err := fn(r)
		switch {
		case errors.Is(err, ErrUnknownTemplate), errors.Is(err, ErrUnknownMessage), errors.Is(err, ErrUnknownAccount):
			http.Error(w, err.Error(), http.StatusNotFound)
		case err != nil && !out.Posted:
			http.Error(w, err.Error(), http.StatusBadRequest)
		case strings.Contains(r.Header.Get("Accept"), "application/json"):
			writeJSON(w, http.StatusOK, out)
		default:
			http.Redirect(w, r, "/dev", http.StatusSeeOther)
		}
	}
}

// WhatsAppState is GET /dev/whatsapp: the accounts, templates and sends.
type WhatsAppState struct {
	Accounts  []WhatsAppAccountInfo `json:"accounts"`
	Templates []WhatsAppTemplate    `json:"templates"`
	Sends     []WhatsAppSend        `json:"sends"`
}

// WhatsAppAccountInfo is one account with its number.
type WhatsAppAccountInfo struct {
	WABAID        string `json:"wabaId"`
	PhoneNumberID string `json:"phoneNumberId"`
	Phone         string `json:"phone"`
	Coexistence   bool   `json:"coexistence"`
	Registered    bool   `json:"registered"`
	Subscribed    bool   `json:"subscribed"`
	Billing       *bool  `json:"billing"`
	Limit         string `json:"limit"`
}

// WhatsApp returns the fake's WhatsApp side, sorted by id.
func (s *Server) WhatsApp() WhatsAppState {
	out := WhatsAppState{Templates: s.WhatsAppTemplates(), Sends: s.WhatsAppSends(), Accounts: []WhatsAppAccountInfo{}}
	s.mu.Lock()
	for _, a := range s.wa.accounts {
		n := s.wa.numbers[a.numbers[0]]
		out.Accounts = append(out.Accounts, WhatsAppAccountInfo{WABAID: a.id, PhoneNumberID: n.id, Phone: digits(n.phone),
			Coexistence: n.coexistence, Registered: n.registered, Subscribed: a.subscribed, Billing: a.billing, Limit: n.limit})
	}
	s.mu.Unlock()
	slices.SortFunc(out.Accounts, func(a, b WhatsAppAccountInfo) int { return strings.Compare(a.WABAID, b.WABAID) })
	return out
}

func (s *Server) devWhatsAppState(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.WhatsApp())
}

var devWhatsAppSection = template.Must(template.New("whatsapp").Parse(`<h2>WhatsApp (campanhas)</h2>
<p>Contas conectadas pelo Embedded Signup falso (<a href="/dev/whatsapp/signup">página</a>, SDK em <code>/sdk.js</code>); tudo em JSON em <a href="/dev/whatsapp">/dev/whatsapp</a>.</p>
<table><tr><th>Conta</th><th>Número</th><th>Coexistência</th><th>Registrado</th><th>Inscrito</th><th>Limite</th></tr>
{{range .Accounts}}<tr><td>{{.WABAID}}</td><td>{{.Phone}}</td><td>{{.Coexistence}}</td><td>{{.Registered}}</td><td>{{.Subscribed}}</td><td>{{.Limit}}</td></tr>{{end}}</table>
<h3>Modelos</h3>
<table><tr><th>Id</th><th>Nome</th><th>Status</th><th>Revisão</th></tr>
{{range .Templates}}{{if not .Deleted}}<tr><td>{{.ID}}</td><td>{{.Name}}</td><td>{{.Status}}</td><td>
{{$id := .ID}}{{range $e := $.Events}}<form method="post" action="/dev/whatsapp/templates/review"><input type="hidden" name="id" value="{{$id}}"><input type="hidden" name="event" value="{{$e}}">{{if eq $e "REJECTED"}}<input name="reason" value="INVALID_FORMAT" size="12">{{end}}<button>{{$e}}</button></form>{{end}}
</td></tr>{{end}}{{end}}</table>
<h3>Mensagens enviadas</h3>
<table><tr><th>Id</th><th>Para</th><th>Modelo</th><th>Status</th><th>Mudar</th></tr>
{{range .Sends}}<tr><td>{{.MessageID}}</td><td>{{.To}}</td><td>{{.Template}}</td><td>{{.Status}}</td><td>
{{$id := .MessageID}}{{range $st := $.Statuses}}<form method="post" action="/dev/whatsapp/messages/status"><input type="hidden" name="id" value="{{$id}}"><input type="hidden" name="status" value="{{$st}}">{{if eq $st "failed"}}<input name="code" value="131050" size="7">{{end}}<button>{{$st}}</button></form>{{end}}
</td></tr>{{end}}</table>
<h3>Resposta de uma pessoa</h3>
<form method="post" action="/dev/whatsapp/messages/inbound"><input name="waba" placeholder="conta (vazio: a mais nova)" size="18"><input name="from" placeholder="WhatsApp (12 ou 13 dígitos)" size="16"><input name="text" value="Parar" size="10"><button>Enviar resposta</button></form>
<form method="post" action="/dev/whatsapp/quality"><input name="waba" placeholder="conta (vazio: a mais nova)" size="18"><input name="tier" value="TIER_2K" size="10"><button>Mudar o limite</button></form>`))

// devWhatsAppHTML is the /dev page's WhatsApp section.
func (s *Server) devWhatsAppHTML() (template.HTML, error) {
	var b strings.Builder
	data := struct {
		WhatsAppState
		Events, Statuses []string
	}{s.WhatsApp(), []string{"APPROVED", "REJECTED", "PAUSED", "DISABLED"}, messageStatuses}
	if err := devWhatsAppSection.Execute(&b, data); err != nil {
		return "", err
	}
	return template.HTML(b.String()), nil //nolint:gosec // G203: the output of html/template, already escaped
}
