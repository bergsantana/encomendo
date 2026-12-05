package campaignsports

import (
	"context"
	"errors"
	"slices"
	"testing"

	appcampaigns "github.com/bergsantana/encomendo/backend/internal/app/campaigns"
	"github.com/bergsantana/encomendo/backend/internal/domain/campaigns"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// SignupIDs is an account a harness onboarded, as Meta's popup gives it.
type SignupIDs struct {
	Code, WABAID, PhoneNumberID, Phone string
}

// The kinds of account a harness onboards.
const (
	KindCloud       = "cloud"
	KindCoexistence = "coexistence"
	KindNoBilling   = "no_billing"
)

// SentMessage is a marketing message Meta took.
type SentMessage struct {
	MessageID, To, Template, FirstName string
}

// WhatsAppHarness is an appcampaigns.WhatsApp under test, with the levers
// the suite pulls to play what only Meta does.
type WhatsAppHarness struct {
	WhatsApp appcampaigns.WhatsApp
	// Signup onboards a new account of a kind (KindCloud, KindCoexistence,
	// KindNoBilling) with one number.
	Signup func(t *testing.T, kind string) SignupIDs
	// Review fires Meta's review of a template: APPROVED, REJECTED, PAUSED
	// or DISABLED, with reason.
	Review func(t *testing.T, metaID, event, reason string)
	// Revoke makes every token Meta issued fail.
	Revoke func(t *testing.T)
	// Sent returns the marketing messages Meta took, in order.
	Sent func(t *testing.T) []SentMessage
	// The people Meta refuses a message to, each for its reason.
	NotOnWhatsApp, StoppedOffers, PersonLimit string
}

type whatsAppCase struct {
	name string
	run  func(*testing.T, WhatsAppHarness)
}

// WhatsAppCases are the contract of appcampaigns.WhatsApp.
var WhatsAppCases = []whatsAppCase{
	{"a signup code serves once and grants its own account", whatsAppSignup},
	{"the account reads as Meta holds it", whatsAppAccount},
	{"templates are made once by name, found and deleted", whatsAppTemplates},
	{"a message goes only through an approved template", whatsAppSend},
	{"the person's refusals have their kinds", whatsAppPersonRefusals},
	{"the account's and template's refusals have their kinds", whatsAppAccountRefusals},
	{"a revoked token is refused", whatsAppRevoked},
}

// RunWhatsApp runs every case on a fresh harness.
func RunWhatsApp(t *testing.T, fresh func(t *testing.T) WhatsAppHarness) {
	t.Helper()
	for _, c := range WhatsAppCases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			c.run(t, fresh(t))
		})
	}
}

// connect onboards an account of kind and returns its token.
func connect(t *testing.T, h WhatsAppHarness, kind string) (SignupIDs, appcampaigns.Secret) {
	t.Helper()
	ids := h.Signup(t, kind)
	token, err := h.WhatsApp.ExchangeCode(context.Background(), ids.Code)
	if err != nil || token.IsZero() {
		t.Fatalf("ExchangeCode = %v", err)
	}
	return ids, token
}

func isRefusal(err error) bool {
	var r *appcampaigns.Refusal
	return errors.As(err, &r) && errors.Is(err, shared.ErrInvalid)
}

func whatsAppSignup(t *testing.T, h WhatsAppHarness) {
	ctx := context.Background()
	ids, token := connect(t, h, KindCloud)
	if _, err := h.WhatsApp.ExchangeCode(ctx, ids.Code); !isRefusal(err) {
		t.Errorf("a second exchange of the code: %v, want a *Refusal", err)
	}
	other, _ := connect(t, h, KindCloud)
	granted, err := h.WhatsApp.GrantedAccounts(ctx, token)
	if err != nil || !slices.Contains(granted, ids.WABAID) || slices.Contains(granted, other.WABAID) {
		t.Fatalf("GrantedAccounts = %v, %v; want %s and not %s", granted, err, ids.WABAID, other.WABAID)
	}
	numbers, err := h.WhatsApp.Numbers(ctx, token, ids.WABAID)
	if err != nil || !slices.Contains(numbers, ids.PhoneNumberID) {
		t.Fatalf("Numbers = %v, %v", numbers, err)
	}
	if _, err := h.WhatsApp.Numbers(ctx, token, other.WABAID); !isRefusal(err) {
		t.Errorf("another store's account read: %v", err)
	}
	if _, err := h.WhatsApp.ReadAccount(ctx, token, other.WABAID, other.PhoneNumberID); !isRefusal(err) {
		t.Errorf("another store's number read: %v", err)
	}
}

func whatsAppAccount(t *testing.T, h WhatsAppHarness) {
	ctx := context.Background()
	ids, token := connect(t, h, KindCloud)
	f, err := h.WhatsApp.ReadAccount(ctx, token, ids.WABAID, ids.PhoneNumberID)
	if err != nil {
		t.Fatal(err)
	}
	if f.Info.Phone != ids.Phone || !shared.ValidWhatsAppPhone(f.Info.Phone) || f.Info.NameStatus != campaigns.NameApproved ||
		f.Info.MessagingLimit != 250 || f.Info.BillingReady == nil || !*f.Info.BillingReady || f.Coexistence || !f.NeedsRegister {
		t.Fatalf("a Cloud API number = %+v", f)
	}
	if err := h.WhatsApp.Register(ctx, token, ids.PhoneNumberID, "482913"); err != nil {
		t.Fatal(err)
	}
	if err := h.WhatsApp.Register(ctx, token, ids.PhoneNumberID, "482913"); err != nil {
		t.Errorf("registering twice: %v", err)
	}
	if f, err = h.WhatsApp.ReadAccount(ctx, token, ids.WABAID, ids.PhoneNumberID); err != nil || f.NeedsRegister {
		t.Errorf("after Register: %+v, %v", f, err)
	}
	for range 2 {
		if err := h.WhatsApp.Subscribe(ctx, token, ids.WABAID); err != nil {
			t.Errorf("Subscribe: %v", err)
		}
	}
	for range 2 {
		if err := h.WhatsApp.Unsubscribe(ctx, token, ids.WABAID); err != nil {
			t.Errorf("Unsubscribe: %v", err)
		}
	}
	coexist, ctoken := connect(t, h, KindCoexistence)
	if f, err := h.WhatsApp.ReadAccount(ctx, ctoken, coexist.WABAID, coexist.PhoneNumberID); err != nil || !f.Coexistence || f.NeedsRegister {
		t.Errorf("a coexistence number = %+v, %v", f, err)
	}
	unpaid, utoken := connect(t, h, KindNoBilling)
	if f, err := h.WhatsApp.ReadAccount(ctx, utoken, unpaid.WABAID, unpaid.PhoneNumberID); err != nil ||
		f.Info.BillingReady == nil || *f.Info.BillingReady {
		t.Errorf("an account with no payment method = %+v, %v", f, err)
	}
}

func templateInput(name string) appcampaigns.TemplateInput {
	return appcampaigns.TemplateInput{
		Name: name, Body: "Oi, {{1}}! Chegaram os kits de Natal.", Footer: campaigns.Footer, Sample: campaigns.SampleName,
		ButtonLabel: "Ver na loja", ButtonURL: "https://altarpm.encomendo.com.br/kits/1",
	}
}

func whatsAppTemplates(t *testing.T, h WhatsAppHarness) {
	ctx := context.Background()
	ids, token := connect(t, h, KindCloud)
	made, err := h.WhatsApp.CreateTemplate(ctx, token, ids.WABAID, templateInput("natal_ab12cd34"))
	if err != nil || made.MetaID == "" || made.Status != campaigns.TemplatePending {
		t.Fatalf("CreateTemplate = %+v, %v", made, err)
	}
	if _, err := h.WhatsApp.CreateTemplate(ctx, token, ids.WABAID, templateInput("natal_ab12cd34")); !isRefusal(err) {
		t.Errorf("the same name again: %v, want a *Refusal", err)
	}
	if _, err := h.WhatsApp.CreateTemplate(ctx, token, ids.WABAID, templateInput("natal_ab12cd34_2")); err != nil {
		t.Fatal(err)
	}
	found, ok, err := h.WhatsApp.FindTemplate(ctx, token, ids.WABAID, "natal_ab12cd34")
	if err != nil || !ok || found.MetaID != made.MetaID {
		t.Fatalf("FindTemplate = %+v, %v, %v", found, ok, err)
	}
	if _, ok, err := h.WhatsApp.FindTemplate(ctx, token, ids.WABAID, "natal"); err != nil || ok {
		t.Errorf("a name's start found a template: %v, %v", ok, err)
	}
	h.Review(t, made.MetaID, "REJECTED", "INVALID_FORMAT")
	if found, _, err := h.WhatsApp.FindTemplate(ctx, token, ids.WABAID, "natal_ab12cd34"); err != nil ||
		found.Status != campaigns.TemplateRejected || found.Reason != "INVALID_FORMAT" {
		t.Errorf("after the rejection: %+v, %v", found, err)
	}
	for range 2 {
		if err := h.WhatsApp.DeleteTemplate(ctx, token, ids.WABAID, "natal_ab12cd34", made.MetaID); err != nil {
			t.Errorf("DeleteTemplate: %v", err)
		}
	}
	if _, ok, err := h.WhatsApp.FindTemplate(ctx, token, ids.WABAID, "natal_ab12cd34"); err != nil || ok {
		t.Errorf("a deleted template found: %v, %v", ok, err)
	}
}

// ready onboards a registered Cloud API number with an approved template
// using {{1}}, and returns its token and the template's name.
func ready(t *testing.T, h WhatsAppHarness, kind string) (SignupIDs, appcampaigns.Secret, appcampaigns.MetaTemplate) {
	t.Helper()
	ctx := context.Background()
	ids, token := connect(t, h, kind)
	if err := h.WhatsApp.Register(ctx, token, ids.PhoneNumberID, "482913"); err != nil {
		t.Fatal(err)
	}
	made, err := h.WhatsApp.CreateTemplate(ctx, token, ids.WABAID, templateInput("ofertas_ab12cd34"))
	if err != nil {
		t.Fatal(err)
	}
	h.Review(t, made.MetaID, "APPROVED", "")
	return ids, token, made
}

func message(to string) appcampaigns.MarketingMessage {
	return appcampaigns.MarketingMessage{To: to, TemplateName: "ofertas_ab12cd34", FirstName: "Maria"}
}

func whatsAppSend(t *testing.T, h WhatsAppHarness) {
	ctx := context.Background()
	ids, token, _ := ready(t, h, KindCloud)
	id, err := h.WhatsApp.SendMarketing(ctx, token, ids.PhoneNumberID, message("5519999998888"))
	if err != nil || id == "" {
		t.Fatalf("SendMarketing = %q, %v", id, err)
	}
	sent := h.Sent(t)
	if len(sent) != 1 || sent[0] != (SentMessage{MessageID: id, To: "5519999998888", Template: "ofertas_ab12cd34", FirstName: "Maria"}) {
		t.Errorf("Meta took %+v", sent)
	}
	noName := message("5519999998888")
	noName.FirstName = ""
	if _, err := h.WhatsApp.SendMarketing(ctx, token, ids.PhoneNumberID, noName); !isRefusal(err) {
		t.Errorf("a message without the body's name: %v", err)
	}
	pending, err := h.WhatsApp.CreateTemplate(ctx, token, ids.WABAID, templateInput("pendente_ab12cd34"))
	if err != nil {
		t.Fatal(err)
	}
	m := message("5519999998888")
	m.TemplateName = "pendente_ab12cd34"
	if _, err := h.WhatsApp.SendMarketing(ctx, token, ids.PhoneNumberID, m); !isRefusal(err) || pending.MetaID == "" {
		t.Errorf("a template in review: %v", err)
	}
	unregistered, utoken := connect(t, h, KindCloud)
	if _, err := h.WhatsApp.SendMarketing(ctx, utoken, unregistered.PhoneNumberID, message("5519999998888")); !isRefusal(err) {
		t.Errorf("a number not registered: %v", err)
	}
	if len(h.Sent(t)) != 1 {
		t.Errorf("a refused message was kept as sent: %+v", h.Sent(t))
	}
}

func sendRefusal(t *testing.T, err error, want appcampaigns.SendRefusalKind) {
	t.Helper()
	var r *appcampaigns.SendRefusal
	if !errors.As(err, &r) || r.Kind != want || !errors.Is(err, shared.ErrInvalid) {
		t.Errorf("error = %v, want a *SendRefusal %s", err, want)
	}
}

func whatsAppPersonRefusals(t *testing.T, h WhatsAppHarness) {
	ctx := context.Background()
	ids, token, _ := ready(t, h, KindCloud)
	for to, want := range map[string]appcampaigns.SendRefusalKind{
		h.NotOnWhatsApp: appcampaigns.RefusedNotOnWhatsApp, h.StoppedOffers: appcampaigns.RefusedStoppedOffers,
		h.PersonLimit: appcampaigns.RefusedPersonLimit,
	} {
		_, err := h.WhatsApp.SendMarketing(ctx, token, ids.PhoneNumberID, message(to))
		sendRefusal(t, err, want)
	}
}

func whatsAppAccountRefusals(t *testing.T, h WhatsAppHarness) {
	ctx := context.Background()
	unpaid, utoken, _ := ready(t, h, KindNoBilling)
	_, err := h.WhatsApp.SendMarketing(ctx, utoken, unpaid.PhoneNumberID, message("5519999998888"))
	sendRefusal(t, err, appcampaigns.RefusedBilling)
	ids, token, made := ready(t, h, KindCloud)
	h.Review(t, made.MetaID, "PAUSED", "")
	_, err = h.WhatsApp.SendMarketing(ctx, token, ids.PhoneNumberID, message("5519999998888"))
	sendRefusal(t, err, appcampaigns.RefusedTemplatePaused)
	h.Review(t, made.MetaID, "DISABLED", "")
	_, err = h.WhatsApp.SendMarketing(ctx, token, ids.PhoneNumberID, message("5519999998888"))
	sendRefusal(t, err, appcampaigns.RefusedTemplateDisabled)
}

func whatsAppRevoked(t *testing.T, h WhatsAppHarness) {
	ctx := context.Background()
	ids, token := connect(t, h, KindCloud)
	h.Revoke(t)
	if _, err := h.WhatsApp.GrantedAccounts(ctx, token); !errors.Is(err, appcampaigns.ErrWhatsAppUnauthorized) {
		t.Errorf("GrantedAccounts with a revoked token: %v", err)
	}
	if _, err := h.WhatsApp.Numbers(ctx, token, ids.WABAID); !errors.Is(err, appcampaigns.ErrWhatsAppUnauthorized) ||
		errors.Is(err, shared.ErrUnauthenticated) {
		t.Errorf("Numbers with a revoked token: %v", err)
	}
}
