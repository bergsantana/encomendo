package fake

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"

	appcampaigns "github.com/bergsantana/encomendo/backend/internal/app/campaigns"
	"github.com/bergsantana/encomendo/backend/internal/domain/campaigns"
)

// The people a WhatsApp fake (and metafake, with the same numbers) refuses
// a marketing message to, each for one of the reasons the sender acts on.
const (
	PhoneNotOnWhatsApp = "5511999990001"
	PhoneStoppedOffers = "5511999990002"
	PhonePersonLimit   = "5511999990003"
)

// SignupKind is the kind of WhatsApp account a signup code onboards.
type SignupKind string

// The kinds a test can onboard.
const (
	// SignupCloud is a number onboarded to the Cloud API only: Meta asks it
	// to be registered before it sends.
	SignupCloud SignupKind = "cloud"
	// SignupCoexistence is a number that stays in the WhatsApp Business app.
	SignupCoexistence SignupKind = "coexistence"
	// SignupNoBilling is an account with no payment method at Meta.
	SignupNoBilling SignupKind = "no_billing"
)

// Signup is what IssueSignup onboarded: the code the popup gives and the ids
// it posts.
type Signup struct {
	Code          string
	WABAID        string
	PhoneNumberID string
	Phone         string
}

// Sent is one marketing message the fake took.
type Sent struct {
	PhoneNumberID string
	Message       appcampaigns.MarketingMessage
	MessageID     string
}

type waAccount struct {
	id         string
	billing    *bool
	numbers    []string
	subscribed bool
	templates  map[string]*waTemplate // by name
}

type waNumber struct {
	id, waba   string
	facts      appcampaigns.AccountFacts
	registered string
}

type waTemplate struct {
	ref  appcampaigns.MetaTemplate
	in   appcampaigns.TemplateInput
	gone bool
}

// WhatsApp is an appcampaigns.WhatsApp in memory. IssueSignup onboards an
// account as Embedded Signup would; each exchanged code makes a token
// granted that account only. Review moves a template as Meta's review does;
// Revoke plays a token Meta refused; Fail scripts an error on one method,
// once or for every call.
type WhatsApp struct {
	mu       sync.Mutex
	seq      int
	codes    map[string]string   // code -> waba
	tokens   map[string][]string // token -> granted wabas
	revoked  map[string]bool
	accounts map[string]*waAccount
	numbers  map[string]*waNumber
	sends    []Sent
	fail     map[string][]failure
	calls    map[string]int
}

type failure struct {
	err  error
	once bool
}

var _ appcampaigns.WhatsApp = (*WhatsApp)(nil)

// NewWhatsApp returns an empty fake.
func NewWhatsApp() *WhatsApp {
	return &WhatsApp{
		codes: map[string]string{}, tokens: map[string][]string{}, revoked: map[string]bool{},
		accounts: map[string]*waAccount{}, numbers: map[string]*waNumber{}, fail: map[string][]failure{},
		calls: map[string]int{},
	}
}

// IssueSignup onboards a new WhatsApp account of kind with one number, and
// returns the code and ids Meta's popup would give.
func (w *WhatsApp) IssueSignup(kind SignupKind) Signup {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.seq++
	n := w.seq
	yes, no := true, false
	acc := &waAccount{id: fmt.Sprintf("1050%05d", n), billing: &yes, templates: map[string]*waTemplate{}}
	if kind == SignupNoBilling {
		acc.billing = &no
	}
	num := &waNumber{id: fmt.Sprintf("1060%05d", n), waba: acc.id}
	num.facts = appcampaigns.AccountFacts{
		Info: campaigns.NumberInfo{
			Phone: fmt.Sprintf("55119%08d", 70000000+n), DisplayName: fmt.Sprintf("Loja Fake %d", n),
			NameStatus: campaigns.NameApproved, Quality: campaigns.QualityHigh, MessagingLimit: 250,
		},
		Coexistence: kind == SignupCoexistence, NeedsRegister: kind != SignupCoexistence,
	}
	acc.numbers = []string{num.id}
	w.accounts[acc.id], w.numbers[num.id] = acc, num
	code := fmt.Sprintf("es-code-%d", n)
	w.codes[code] = acc.id
	return Signup{Code: code, WABAID: acc.id, PhoneNumberID: num.id, Phone: num.facts.Info.Phone}
}

// Fail makes the next call of method (a WhatsApp method's name) return err;
// with always, every call does until Heal.
func (w *WhatsApp) Fail(method string, err error, always bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.fail[method] = append(w.fail[method], failure{err: err, once: !always})
}

// Heal drops every scripted error.
func (w *WhatsApp) Heal() { w.mu.Lock(); w.fail = map[string][]failure{}; w.mu.Unlock() }

// Revoke makes every token Meta issued fail as refused.
func (w *WhatsApp) Revoke() {
	w.mu.Lock()
	defer w.mu.Unlock()
	for t := range w.tokens {
		w.revoked[t] = true
	}
}

// Review moves the template with Meta's id to status, with Meta's reason,
// as Meta's review does.
func (w *WhatsApp) Review(metaID string, status campaigns.TemplateStatus, reason string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, a := range w.accounts {
		for _, t := range a.templates {
			if t.ref.MetaID == metaID && !t.gone {
				t.ref.Status, t.ref.Reason = status, reason
				return nil
			}
		}
	}
	return fmt.Errorf("fake whatsapp: no template %s", metaID)
}

// SetFacts changes what Meta says of a number.
func (w *WhatsApp) SetFacts(phoneNumberID string, f appcampaigns.AccountFacts) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if n := w.numbers[phoneNumberID]; n != nil {
		n.facts = f
	}
}

// SetBilling changes what Meta says of the account's payment method; nil
// is "Meta does not say".
func (w *WhatsApp) SetBilling(wabaID string, ready *bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if a := w.accounts[wabaID]; a != nil {
		a.billing = ready
	}
}

// Sends returns the messages the fake took, in order.
func (w *WhatsApp) Sends() []Sent {
	w.mu.Lock()
	defer w.mu.Unlock()
	return slices.Clone(w.sends)
}

// Calls returns how many times method was called.
func (w *WhatsApp) Calls(method string) int { w.mu.Lock(); defer w.mu.Unlock(); return w.calls[method] }

// Subscribed reports whether the app is subscribed to the account.
func (w *WhatsApp) Subscribed(wabaID string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	a := w.accounts[wabaID]
	return a != nil && a.subscribed
}

// Registered returns the PIN the number was registered with, "" if none.
func (w *WhatsApp) Registered(phoneNumberID string) string {
	w.mu.Lock()
	defer w.mu.Unlock()
	if n := w.numbers[phoneNumberID]; n != nil {
		return n.registered
	}
	return ""
}

// Template returns the template with the Meta name in the account, as Meta
// holds it, and what was sent to create it.
func (w *WhatsApp) Template(wabaID, name string) (appcampaigns.MetaTemplate, appcampaigns.TemplateInput, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if a := w.accounts[wabaID]; a != nil {
		if t := a.templates[name]; t != nil && !t.gone {
			return t.ref, t.in, true
		}
	}
	return appcampaigns.MetaTemplate{}, appcampaigns.TemplateInput{}, false
}

// begin counts the call and returns its scripted error; the caller holds mu.
func (w *WhatsApp) begin(method string) error {
	w.calls[method]++
	fs := w.fail[method]
	if len(fs) == 0 {
		return nil
	}
	f := fs[0]
	if f.once {
		w.fail[method] = fs[1:]
	}
	return f.err
}

// granted checks the token and returns the accounts it reaches; the caller
// holds mu.
func (w *WhatsApp) granted(access appcampaigns.Secret) ([]string, error) {
	wabas, ok := w.tokens[access.Reveal()]
	if !ok || w.revoked[access.Reveal()] {
		return nil, fmt.Errorf("fake whatsapp: %w", appcampaigns.ErrWhatsAppUnauthorized)
	}
	return wabas, nil
}

// account returns an account the token reaches, or Meta's refusal.
func (w *WhatsApp) account(access appcampaigns.Secret, wabaID string) (*waAccount, error) {
	wabas, err := w.granted(access)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(wabas, wabaID) || w.accounts[wabaID] == nil {
		return nil, &appcampaigns.Refusal{Code: 100, Subcode: 33, Message: "Unsupported request."}
	}
	return w.accounts[wabaID], nil
}

// number returns a number of an account the token reaches.
func (w *WhatsApp) number(access appcampaigns.Secret, id string) (*waNumber, error) {
	n := w.numbers[id]
	if n == nil {
		if _, err := w.granted(access); err != nil {
			return nil, err
		}
		return nil, &appcampaigns.Refusal{Code: 100, Subcode: 33, Message: "Unsupported request."}
	}
	if _, err := w.account(access, n.waba); err != nil {
		return nil, err
	}
	return n, nil
}

// ExchangeCode implements appcampaigns.Connector: a code serves once.
func (w *WhatsApp) ExchangeCode(_ context.Context, code string) (appcampaigns.Secret, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if err := w.begin("ExchangeCode"); err != nil {
		return appcampaigns.Secret{}, err
	}
	waba, ok := w.codes[code]
	if !ok {
		return appcampaigns.Secret{}, &appcampaigns.Refusal{Code: 100, Message: "This authorization code has been used."}
	}
	delete(w.codes, code)
	w.seq++
	token := fmt.Sprintf("EAAWfake%d", w.seq)
	w.tokens[token] = []string{waba}
	return appcampaigns.NewSecret(token), nil
}

// GrantedAccounts implements appcampaigns.Connector.
func (w *WhatsApp) GrantedAccounts(_ context.Context, access appcampaigns.Secret) ([]string, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if err := w.begin("GrantedAccounts"); err != nil {
		return nil, err
	}
	wabas, err := w.granted(access)
	return slices.Clone(wabas), err
}

// Numbers implements appcampaigns.Connector.
func (w *WhatsApp) Numbers(_ context.Context, access appcampaigns.Secret, wabaID string) ([]string, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if err := w.begin("Numbers"); err != nil {
		return nil, err
	}
	a, err := w.account(access, wabaID)
	if err != nil {
		return nil, err
	}
	return slices.Clone(a.numbers), nil
}

// ReadAccount implements appcampaigns.Connector.
func (w *WhatsApp) ReadAccount(_ context.Context, access appcampaigns.Secret, wabaID, phoneNumberID string) (appcampaigns.AccountFacts, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if err := w.begin("ReadAccount"); err != nil {
		return appcampaigns.AccountFacts{}, err
	}
	a, err := w.account(access, wabaID)
	if err != nil {
		return appcampaigns.AccountFacts{}, err
	}
	n, err := w.number(access, phoneNumberID)
	if err != nil || n.waba != wabaID {
		return appcampaigns.AccountFacts{}, &appcampaigns.Refusal{Code: 100, Subcode: 33, Message: "Unsupported request."}
	}
	f := n.facts
	if a.billing != nil {
		b := *a.billing
		f.Info.BillingReady = &b
	}
	return f, nil
}

var pinPattern = regexp.MustCompile(`^[0-9]{6}$`)

// Register implements appcampaigns.Connector.
func (w *WhatsApp) Register(_ context.Context, access appcampaigns.Secret, phoneNumberID, pin string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if err := w.begin("Register"); err != nil {
		return err
	}
	n, err := w.number(access, phoneNumberID)
	if err != nil {
		return err
	}
	if !pinPattern.MatchString(pin) {
		return &appcampaigns.Refusal{Code: 100, Message: "The PIN must be 6 digits."}
	}
	n.registered, n.facts.NeedsRegister = pin, false
	return nil
}

// Subscribe implements appcampaigns.Connector.
func (w *WhatsApp) Subscribe(_ context.Context, access appcampaigns.Secret, wabaID string) error {
	return w.setSubscribed("Subscribe", access, wabaID, true)
}

// Unsubscribe implements appcampaigns.Connector: an account the token no
// longer reaches is no error.
func (w *WhatsApp) Unsubscribe(_ context.Context, access appcampaigns.Secret, wabaID string) error {
	return w.setSubscribed("Unsubscribe", access, wabaID, false)
}

func (w *WhatsApp) setSubscribed(method string, access appcampaigns.Secret, wabaID string, on bool) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if err := w.begin(method); err != nil {
		return err
	}
	a, err := w.account(access, wabaID)
	if !on && isRefusal(err) {
		return nil
	}
	if err != nil {
		return err
	}
	a.subscribed = on
	return nil
}

func isRefusal(err error) bool {
	_, ok := err.(*appcampaigns.Refusal) //nolint:errorlint // the fake's own value, never wrapped
	return ok
}

var templateName = regexp.MustCompile(`^[a-z0-9_]{1,512}$`)

// CreateTemplate implements appcampaigns.Templates: a name used in the
// account is refused, as Meta does.
func (w *WhatsApp) CreateTemplate(_ context.Context, access appcampaigns.Secret, wabaID string, in appcampaigns.TemplateInput) (appcampaigns.MetaTemplate, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if err := w.begin("CreateTemplate"); err != nil {
		return appcampaigns.MetaTemplate{}, err
	}
	a, err := w.account(access, wabaID)
	if err != nil {
		return appcampaigns.MetaTemplate{}, err
	}
	if t := a.templates[in.Name]; t != nil && !t.gone {
		return appcampaigns.MetaTemplate{}, &appcampaigns.Refusal{Code: 100, Subcode: 2388023, Message: "Message template already exists."}
	}
	if !templateName.MatchString(in.Name) || strings.TrimSpace(in.Body) == "" || in.Footer == "" ||
		(strings.Contains(in.Body, "{{1}}") && in.Sample == "") || (in.ButtonLabel == "") != (in.ButtonURL == "") {
		return appcampaigns.MetaTemplate{}, &appcampaigns.Refusal{Code: 100, Message: "Invalid parameter."}
	}
	w.seq++
	t := &waTemplate{ref: appcampaigns.MetaTemplate{MetaID: fmt.Sprintf("1070%05d", w.seq), Status: campaigns.TemplatePending}, in: in}
	a.templates[in.Name] = t
	return t.ref, nil
}

// FindTemplate implements appcampaigns.Templates.
func (w *WhatsApp) FindTemplate(_ context.Context, access appcampaigns.Secret, wabaID, name string) (appcampaigns.MetaTemplate, bool, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if err := w.begin("FindTemplate"); err != nil {
		return appcampaigns.MetaTemplate{}, false, err
	}
	a, err := w.account(access, wabaID)
	if err != nil {
		return appcampaigns.MetaTemplate{}, false, err
	}
	t := a.templates[name]
	if t == nil || t.gone {
		return appcampaigns.MetaTemplate{}, false, nil
	}
	return t.ref, true, nil
}

// DeleteTemplate implements appcampaigns.Templates: a template Meta no
// longer has is no error.
func (w *WhatsApp) DeleteTemplate(_ context.Context, access appcampaigns.Secret, wabaID, name, metaID string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if err := w.begin("DeleteTemplate"); err != nil {
		return err
	}
	a, err := w.account(access, wabaID)
	if err != nil {
		return err
	}
	if t := a.templates[name]; t != nil && (metaID == "" || t.ref.MetaID == metaID) {
		t.gone = true
	}
	return nil
}

// SendMarketing implements appcampaigns.Sender: only an approved template
// of the number's account, with {{1}} filled when the body has it, through
// a number registered or in coexistence, on an account with a payment
// method; PhoneNotOnWhatsApp, PhoneStoppedOffers and PhonePersonLimit are
// refused for the person.
func (w *WhatsApp) SendMarketing(_ context.Context, access appcampaigns.Secret, phoneNumberID string, m appcampaigns.MarketingMessage) (string, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if err := w.begin("SendMarketing"); err != nil {
		return "", err
	}
	n, err := w.number(access, phoneNumberID)
	if err != nil {
		return "", err
	}
	if err := w.sendable(n, m); err != nil {
		return "", err
	}
	w.seq++
	id := fmt.Sprintf("wamid.FAKE%08d", w.seq)
	w.sends = append(w.sends, Sent{PhoneNumberID: phoneNumberID, Message: m, MessageID: id})
	return id, nil
}

// sendable returns Meta's refusal of m through n, if any; the caller holds
// mu.
func (w *WhatsApp) sendable(n *waNumber, m appcampaigns.MarketingMessage) error {
	a := w.accounts[n.waba]
	t := a.templates[m.TemplateName]
	switch {
	case n.facts.NeedsRegister:
		return &appcampaigns.Refusal{Code: 133010, Message: "Phone number not registered."}
	case t == nil || t.gone || t.ref.Status == campaigns.TemplatePending || t.ref.Status == campaigns.TemplateRejected:
		return &appcampaigns.Refusal{Code: 132001, Message: "Template name does not exist in the translation."}
	case t.ref.Status == campaigns.TemplatePaused:
		return &appcampaigns.SendRefusal{Kind: appcampaigns.RefusedTemplatePaused, Code: 132015}
	case t.ref.Status == campaigns.TemplateDisabled:
		return &appcampaigns.SendRefusal{Kind: appcampaigns.RefusedTemplateDisabled, Code: 132016}
	case strings.Contains(t.in.Body, "{{1}}") != (m.FirstName != ""):
		return &appcampaigns.Refusal{Code: 132000, Message: "Number of parameters does not match."}
	case a.billing != nil && !*a.billing:
		return &appcampaigns.SendRefusal{Kind: appcampaigns.RefusedBilling, Code: 131042}
	}
	switch m.To {
	case PhoneNotOnWhatsApp:
		return &appcampaigns.SendRefusal{Kind: appcampaigns.RefusedNotOnWhatsApp, Code: 131026}
	case PhoneStoppedOffers:
		return &appcampaigns.SendRefusal{Kind: appcampaigns.RefusedStoppedOffers, Code: 131050}
	case PhonePersonLimit:
		return &appcampaigns.SendRefusal{Kind: appcampaigns.RefusedPersonLimit, Code: 131049}
	}
	return nil
}
