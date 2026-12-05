package metafake

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
)

// decodeJSON reads a JSON body of at most 1 MB.
func decodeJSON(w http.ResponseWriter, r *http.Request, v any) error {
	return json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(v)
}

var templateNamePattern = regexp.MustCompile(`^[a-z0-9_]{1,512}$`)

type templateComponent struct {
	Type    string `json:"type"`
	Text    string `json:"text"`
	Example *struct {
		BodyText [][]string `json:"body_text"`
	} `json:"example"`
	Buttons []struct {
		Type string `json:"type"`
		Text string `json:"text"`
		URL  string `json:"url"`
	} `json:"buttons"`
}

type templateCreate struct {
	Name       string              `json:"name"`
	Language   string              `json:"language"`
	Category   string              `json:"category"`
	Components []templateComponent `json:"components"`
}

// template reads a create's body into a template, or says what Meta would
// refuse.
func (c templateCreate) template(waba string) (*WhatsAppTemplate, string) {
	t := &WhatsAppTemplate{WABAID: waba, Name: c.Name, Status: "PENDING"}
	for _, comp := range c.Components {
		switch comp.Type {
		case "BODY":
			t.Body = comp.Text
			if comp.Example != nil && len(comp.Example.BodyText) == 1 && len(comp.Example.BodyText[0]) == 1 {
				t.Sample = comp.Example.BodyText[0][0]
			}
		case "FOOTER":
			t.Footer = comp.Text
		case "BUTTONS":
			if len(comp.Buttons) != 1 || comp.Buttons[0].Type != "URL" || comp.Buttons[0].Text == "" ||
				!strings.HasPrefix(comp.Buttons[0].URL, "http") {
				return nil, "Invalid button."
			}
			t.ButtonLabel, t.ButtonURL = comp.Buttons[0].Text, comp.Buttons[0].URL
		}
	}
	switch {
	case !templateNamePattern.MatchString(c.Name) || c.Language != "pt_BR" || c.Category != "MARKETING":
		return nil, "Invalid name, language or category."
	case strings.TrimSpace(t.Body) == "" || t.Footer == "":
		return nil, "A body and a footer are required."
	case strings.Contains(t.Body, "{{1}}") && t.Sample == "":
		return nil, "The body's variable needs an example."
	}
	return t, ""
}

// waCreateTemplate is POST /{version}/{waba}/message_templates: a name
// already used in the account is refused (subcode 2388023, check 32).
func (s *Server) waCreateTemplate(w http.ResponseWriter, r *http.Request, t *token) {
	var body templateCreate
	if err := decodeJSON(w, r, &body); err != nil {
		graphError(w, http.StatusBadRequest, 100, "OAuthException", "Malformed request.")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	a := s.account(w, t, r.PathValue("id"))
	if a == nil {
		return
	}
	tpl, why := body.template(a.id)
	if why != "" {
		graphError(w, http.StatusBadRequest, 100, "OAuthException", why)
		return
	}
	if s.liveTemplate(a.id, tpl.Name) != nil {
		graphErrorSub(w, http.StatusBadRequest, 100, 2388023, "Message template already exists in this language.")
		return
	}
	tpl.ID = fmt.Sprintf("1070%05d", s.next())
	s.wa.templates[tpl.ID] = tpl
	writeJSON(w, http.StatusOK, map[string]string{"id": tpl.ID, "status": tpl.Status, "category": "MARKETING"})
}

// liveTemplate returns the account's template with name, not deleted; the
// caller holds mu.
func (s *Server) liveTemplate(waba, name string) *WhatsAppTemplate {
	for _, t := range s.wa.templates {
		if t.WABAID == waba && t.Name == name && !t.Deleted {
			return t
		}
	}
	return nil
}

// waFindTemplates is GET /{version}/{waba}/message_templates?name=: like
// Meta, the name filter matches its start, not only the whole name.
func (s *Server) waFindTemplates(w http.ResponseWriter, r *http.Request, t *token) {
	s.mu.Lock()
	a := s.account(w, t, r.PathValue("id"))
	var items []map[string]any
	if a != nil {
		prefix := r.URL.Query().Get("name")
		for _, tpl := range s.wa.templates {
			if tpl.WABAID == a.id && !tpl.Deleted && strings.HasPrefix(tpl.Name, prefix) {
				reason := tpl.Reason
				if reason == "" {
					reason = "NONE"
				}
				items = append(items, map[string]any{"id": tpl.ID, "name": tpl.Name, "status": tpl.Status, "rejected_reason": reason})
			}
		}
	}
	s.mu.Unlock()
	if a != nil {
		page(w, r, items)
	}
}

// waDeleteTemplate is DELETE /{version}/{waba}/message_templates?name=&hsm_id=:
// a template gone answers code 100, subcode 33.
func (s *Server) waDeleteTemplate(w http.ResponseWriter, r *http.Request, t *token) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a := s.account(w, t, r.PathValue("id"))
	if a == nil {
		return
	}
	q := r.URL.Query()
	tpl := s.liveTemplate(a.id, q.Get("name"))
	if tpl == nil || (q.Get("hsm_id") != "" && q.Get("hsm_id") != tpl.ID) {
		unsupported(w)
		return
	}
	tpl.Deleted = true
	writeJSON(w, http.StatusOK, map[string]bool{"success": true})
}

type marketingSend struct {
	Product  string `json:"messaging_product"`
	To       string `json:"to"`
	Type     string `json:"type"`
	Template struct {
		Name     string `json:"name"`
		Language struct {
			Code string `json:"code"`
		} `json:"language"`
		Components []struct {
			Type       string `json:"type"`
			Parameters []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"parameters"`
		} `json:"components"`
	} `json:"template"`
}

// firstName is the body's one text parameter, "" for none.
func (m marketingSend) firstName() (string, bool) {
	var name string
	for _, c := range m.Template.Components {
		if c.Type != "body" || len(c.Parameters) != 1 || c.Parameters[0].Type != "text" {
			return "", false
		}
		name = c.Parameters[0].Text
	}
	return name, true
}

var waRecipient = regexp.MustCompile(`^55[1-9]{2}[0-9]{8,9}$`)

// waSend is POST /{version}/{phone_number_id}/marketing_messages, the
// Marketing Messages API: it answers Meta's refusals (check 31) and keeps
// what it took.
func (s *Server) waSend(w http.ResponseWriter, r *http.Request, t *token) {
	var m marketingSend
	if err := decodeJSON(w, r, &m); err != nil || m.Product != "whatsapp" || m.Type != "template" ||
		m.Template.Language.Code != "pt_BR" || !waRecipient.MatchString(m.To) {
		graphError(w, http.StatusBadRequest, 100, "OAuthException", "Invalid parameter.")
		return
	}
	first, ok := m.firstName()
	s.mu.Lock()
	defer s.mu.Unlock()
	n := s.number(w, t, r.PathValue("id"))
	if n == nil {
		return
	}
	if code, why := s.refusal(n, m, first, ok); code != 0 {
		graphError(w, http.StatusBadRequest, code, "OAuthException", why)
		return
	}
	send := &WhatsAppSend{MessageID: randomText("wamid.FAKE"), WABAID: n.waba, PhoneNumberID: n.id, To: m.To,
		Template: m.Template.Name, FirstName: first, Status: "sent"}
	s.wa.sends = append(s.wa.sends, send)
	writeJSON(w, http.StatusOK, map[string]any{
		"messaging_product": "whatsapp", "contacts": []map[string]string{{"input": m.To, "wa_id": m.To}},
		"messages": []map[string]string{{"id": send.MessageID}},
	})
}

// refusal is Meta's code and text for a send it refuses, 0 for none; the
// caller holds mu.
func (s *Server) refusal(n *waNumber, m marketingSend, first string, paramsOK bool) (int, string) {
	tpl := s.liveTemplate(n.waba, m.Template.Name)
	a := s.wa.accounts[n.waba]
	switch {
	case !n.registered && !n.coexistence:
		return 133010, "Phone number not registered."
	case tpl == nil || tpl.Status == "PENDING" || tpl.Status == "REJECTED":
		return 132001, "Template name does not exist in the translation."
	case tpl.Status == "PAUSED":
		return 132015, "Template is paused."
	case tpl.Status == "DISABLED":
		return 132016, "Template has been disabled."
	case !paramsOK || strings.Contains(tpl.Body, "{{1}}") != (first != ""):
		return 132000, "Number of parameters does not match the expected number of params."
	case a.billing != nil && !*a.billing:
		return 131042, "Business eligibility payment issue."
	}
	switch m.To {
	case PhoneNotOnWhatsApp:
		return 131026, "Message undeliverable."
	case PhoneStoppedOffers:
		return 131050, "User has stopped receiving marketing messages from this business."
	case PhonePersonLimit:
		return 131049, "Meta chose not to deliver: per-user marketing limit."
	}
	return 0, ""
}

// WhatsAppSends returns the marketing messages the fake took, in order.
func (s *Server) WhatsAppSends() []WhatsAppSend {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]WhatsAppSend, 0, len(s.wa.sends))
	for _, m := range s.wa.sends {
		out = append(out, *m)
	}
	return out
}

// WhatsAppTemplates returns the templates, deleted ones included.
func (s *Server) WhatsAppTemplates() []WhatsAppTemplate {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]WhatsAppTemplate, 0, len(s.wa.templates))
	for _, t := range s.wa.templates {
		out = append(out, *t)
	}
	slices.SortFunc(out, func(a, b WhatsAppTemplate) int { return strings.Compare(a.ID, b.ID) })
	return out
}
