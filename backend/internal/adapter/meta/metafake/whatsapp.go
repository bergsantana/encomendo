package metafake

import (
	"crypto/hmac"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
)

// SignupKind is the kind of WhatsApp account a signup onboards (the same
// names as app/campaigns/fake).
type SignupKind string

// The kinds the signup page offers.
const (
	// SignupCloud is a number onboarded to the Cloud API only: it must be
	// registered before it sends.
	SignupCloud SignupKind = "cloud"
	// SignupCoexistence keeps the number in the WhatsApp Business app.
	SignupCoexistence SignupKind = "coexistence"
	// SignupNoBilling is an account with no payment method.
	SignupNoBilling SignupKind = "no_billing"
)

// The people the fake refuses a marketing message to (as
// app/campaigns/fake).
const (
	PhoneNotOnWhatsApp = "5511999990001"
	PhoneStoppedOffers = "5511999990002"
	PhonePersonLimit   = "5511999990003"
)

// Signup is an onboarded account: the code the popup gives and the ids it
// posts.
type Signup struct {
	Code          string `json:"code"`
	WABAID        string `json:"wabaId"`
	PhoneNumberID string `json:"phoneNumberId"`
	Phone         string `json:"phone"`
	Kind          string `json:"kind"`
}

type waAccount struct {
	id         string
	billing    *bool
	numbers    []string
	subscribed bool
}

type waNumber struct {
	id, waba, phone, name string
	coexistence           bool
	registered            bool
	quality, limit        string
}

// WhatsAppTemplate is a template as the fake holds it.
type WhatsAppTemplate struct {
	ID          string `json:"id"`
	WABAID      string `json:"wabaId"`
	Name        string `json:"name"`
	Status      string `json:"status"`
	Reason      string `json:"reason,omitempty"`
	Body        string `json:"body"`
	Footer      string `json:"footer"`
	Sample      string `json:"sample,omitempty"`
	ButtonLabel string `json:"buttonLabel,omitempty"`
	ButtonURL   string `json:"buttonUrl,omitempty"`
	Deleted     bool   `json:"deleted"`
}

// WhatsAppSend is one marketing message the fake took, readable on
// GET /dev/whatsapp for the e2e.
type WhatsAppSend struct {
	MessageID     string `json:"messageId"`
	WABAID        string `json:"wabaId"`
	PhoneNumberID string `json:"phoneNumberId"`
	To            string `json:"to"`
	Template      string `json:"template"`
	FirstName     string `json:"firstName,omitempty"`
	Status        string `json:"status"`
}

type waState struct {
	codes     map[string]string // code -> waba
	accounts  map[string]*waAccount
	numbers   map[string]*waNumber
	templates map[string]*WhatsAppTemplate // by id
	sends     []*WhatsAppSend
}

func newWAState() waState {
	return waState{
		codes: map[string]string{}, accounts: map[string]*waAccount{}, numbers: map[string]*waNumber{},
		templates: map[string]*WhatsAppTemplate{},
	}
}

// IssueSignup onboards a new WhatsApp account of kind with one number, as
// Embedded Signup does, and returns the code and ids the popup gives. An
// unknown kind is a Cloud API number.
func (s *Server) IssueSignup(kind SignupKind) Signup {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := s.next()
	yes, no := true, false
	acc := &waAccount{id: fmt.Sprintf("1050%05d", n), billing: &yes}
	if kind == SignupNoBilling {
		acc.billing = &no
	}
	num := &waNumber{
		id: fmt.Sprintf("1060%05d", n), waba: acc.id, phone: fmt.Sprintf("+55 11 9%04d-%04d", 7000+n/10000, n%10000),
		name: fmt.Sprintf("Loja Fake %d", n), coexistence: kind == SignupCoexistence, quality: "GREEN", limit: "TIER_250",
	}
	acc.numbers = []string{num.id}
	s.wa.accounts[acc.id], s.wa.numbers[num.id] = acc, num
	code := randomText("es-code-")
	s.wa.codes[code] = acc.id
	if kind != SignupCoexistence && kind != SignupNoBilling {
		kind = SignupCloud
	}
	return Signup{Code: code, WABAID: acc.id, PhoneNumberID: num.id, Phone: digits(num.phone), Kind: string(kind)}
}

// signupToken makes a new business holding the account, with a token
// granted that account only; the caller holds mu.
func (s *Server) signupToken(waba string) string {
	b := s.newBusiness()
	access := randomText("EAAWfake")
	s.tokens[access] = &token{business: b, wabas: []string{waba}}
	return access
}

func digits(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, s)
}

// isWABA reports whether id is a WhatsApp Business account of the fake.
func (s *Server) isWABA(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.wa.accounts[id] != nil
}

func (s *Server) whatsAppRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /{version}/debug_token", s.debugToken)
	mux.HandleFunc("GET /{version}/{id}/phone_numbers", s.graph(s.waNumbers))
	mux.HandleFunc("POST /{version}/{id}/register", s.graph(s.waRegister))
	mux.HandleFunc("DELETE /{version}/{id}/subscribed_apps", s.graph(func(w http.ResponseWriter, r *http.Request, t *token) {
		s.waSubscribe(w, r.PathValue("id"), t, false)
	}))
	mux.HandleFunc("POST /{version}/{id}/message_templates", s.graph(s.waCreateTemplate))
	mux.HandleFunc("GET /{version}/{id}/message_templates", s.graph(s.waFindTemplates))
	mux.HandleFunc("DELETE /{version}/{id}/message_templates", s.graph(s.waDeleteTemplate))
	mux.HandleFunc("POST /{version}/{id}/marketing_messages", s.graph(s.waSend))
	s.devWhatsAppRoutes(mux)
}

// unsupported is Meta's "object does not exist or no permission".
func unsupported(w http.ResponseWriter) {
	graphErrorSub(w, http.StatusBadRequest, 100, 33, "Unsupported request. Object does not exist or missing permissions.")
}

// account returns the account the token was granted, or answers Meta's
// refusal; the caller holds mu.
func (s *Server) account(w http.ResponseWriter, t *token, id string) *waAccount {
	a := s.wa.accounts[id]
	if a == nil || !slices.Contains(t.wabas, id) {
		unsupported(w)
		return nil
	}
	return a
}

// number returns a number of an account the token was granted; the caller
// holds mu.
func (s *Server) number(w http.ResponseWriter, t *token, id string) *waNumber {
	n := s.wa.numbers[id]
	if n == nil || !slices.Contains(t.wabas, n.waba) {
		unsupported(w)
		return nil
	}
	return n
}

// debugToken is GET /{version}/debug_token, read with the app's token
// (app id|app secret) and its appsecret_proof: the input token's app,
// validity and granular scopes.
func (s *Server) debugToken(w http.ResponseWriter, r *http.Request) {
	bearer, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	appToken := s.opts.AppID + "|" + s.opts.AppSecret
	if s.opts.AppID != "" && (bearer != appToken ||
		!hmac.Equal([]byte(r.URL.Query().Get("appsecret_proof")), []byte(proof(s.opts.AppSecret, bearer)))) {
		graphError(w, http.StatusBadRequest, 190, "OAuthException", "Invalid OAuth access token - Cannot parse access token.")
		return
	}
	s.mu.Lock()
	t := s.tokens[r.URL.Query().Get("input_token")]
	s.mu.Unlock()
	data := map[string]any{"app_id": s.opts.AppID, "is_valid": t != nil && !t.revoked}
	if t != nil && len(t.wabas) > 0 {
		data["granular_scopes"] = []map[string]any{
			{"scope": "whatsapp_business_management", "target_ids": t.wabas},
			{"scope": "whatsapp_business_messaging", "target_ids": t.wabas},
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": data})
}

// readWhatsApp answers GET /{version}/{id} for a number or an account of
// the fake, and reports whether it answered.
func (s *Server) readWhatsApp(w http.ResponseWriter, id string, t *token) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if n := s.wa.numbers[id]; n != nil {
		if s.number(w, t, id) == nil {
			return true
		}
		platform := "NOT_APPLICABLE"
		if n.registered {
			platform = "CLOUD_API"
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"id": n.id, "display_phone_number": n.phone, "verified_name": n.name, "name_status": "APPROVED",
			"quality_rating": n.quality, "whatsapp_business_manager_messaging_limit": n.limit,
			"platform_type": platform, "is_on_biz_app": n.coexistence,
		})
		return true
	}
	if a := s.wa.accounts[id]; a != nil {
		if s.account(w, t, id) == nil {
			return true
		}
		out := map[string]any{"id": a.id, "name": "WhatsApp Fake " + a.id}
		if a.billing != nil {
			funding := ""
			if *a.billing {
				funding = "fund-" + a.id
			}
			out["primary_funding_id"] = funding
		}
		writeJSON(w, http.StatusOK, out)
		return true
	}
	return false
}

func (s *Server) waNumbers(w http.ResponseWriter, r *http.Request, t *token) {
	s.mu.Lock()
	a := s.account(w, t, r.PathValue("id"))
	var items []map[string]any
	if a != nil {
		for _, id := range a.numbers {
			items = append(items, map[string]any{"id": id, "display_phone_number": s.wa.numbers[id].phone})
		}
	}
	s.mu.Unlock()
	if a != nil {
		page(w, r, items)
	}
}

var pinPattern = regexp.MustCompile(`^[0-9]{6}$`)

func (s *Server) waRegister(w http.ResponseWriter, r *http.Request, t *token) {
	var body struct {
		Product string `json:"messaging_product"`
		PIN     string `json:"pin"`
	}
	if err := decodeJSON(w, r, &body); err != nil || body.Product != "whatsapp" || !pinPattern.MatchString(body.PIN) {
		graphError(w, http.StatusBadRequest, 100, "OAuthException", "Invalid parameter: messaging_product and a 6-digit pin.")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if n := s.number(w, t, r.PathValue("id")); n != nil {
		n.registered = true
		writeJSON(w, http.StatusOK, map[string]bool{"success": true})
	}
}

// waSubscribe is POST (on) or DELETE (off) /{version}/{waba}/subscribed_apps.
func (s *Server) waSubscribe(w http.ResponseWriter, id string, t *token, on bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if a := s.account(w, t, id); a != nil {
		a.subscribed = on
		writeJSON(w, http.StatusOK, map[string]bool{"success": true})
	}
}

// WhatsAppSubscribed reports whether the app is subscribed to the account.
func (s *Server) WhatsAppSubscribed(waba string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	a := s.wa.accounts[waba]
	return a != nil && a.subscribed
}

// WhatsAppRegistered reports whether the number was registered.
func (s *Server) WhatsAppRegistered(phoneNumberID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := s.wa.numbers[phoneNumberID]
	return n != nil && n.registered
}
