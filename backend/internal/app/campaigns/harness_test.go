package campaigns_test

import (
	"bytes"
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	billingfake "github.com/bergsantana/encomendo/backend/internal/app/billing/fake"
	appcampaigns "github.com/bergsantana/encomendo/backend/internal/app/campaigns"
	"github.com/bergsantana/encomendo/backend/internal/app/campaigns/fake"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	sharedfake "github.com/bergsantana/encomendo/backend/internal/app/shared/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/campaigns"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

var (
	storeA = shared.TenantID{0xa}
	storeB = shared.TenantID{0xb}
	ana    = shared.UserID{1}
	bia    = shared.UserID{2}
	// start is 12h in São Paulo: messages may go.
	start  = time.Date(2026, 12, 4, 15, 0, 0, 0, time.UTC)
	custA  = shared.CustomerID{0xc1}
	leadA  = shared.ID{0x1e}
	leadX  = shared.ID{0x1f}
	itemOK = shared.ID{0x11}
	kitOff = shared.ID{0x12}
)

const (
	phoneMaria = "5519999998888"
	phoneJoao  = "5519988887777"
	phoneLead  = "5521977776666"
)

// vault seals by prefixing the bind, so another store's bind never opens.
type vault struct{}

func (vault) Seal(plain, bind []byte) ([]byte, string, error) {
	return append(append(append([]byte{}, bind...), '|'), plain...), "k1", nil
}

func (vault) Open(ct []byte, keyID string, bind []byte) ([]byte, error) {
	prefix := append(append([]byte{}, bind...), '|')
	if keyID != "k1" || !bytes.HasPrefix(ct, prefix) {
		return nil, errors.New("test vault: cannot open")
	}
	return ct[len(prefix):], nil
}

type access struct {
	mu  sync.Mutex
	ok  bool
	err error
}

func (a *access) MayConnect(context.Context, shared.TenantID, shared.UserID) (bool, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.ok, a.err
}

type store struct {
	mu    sync.Mutex
	facts appcampaigns.StoreFacts
	err   error
}

func (s *store) Facts(context.Context) (appcampaigns.StoreFacts, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.facts, s.err
}

type catalog struct {
	targets map[shared.ID]appcampaigns.TargetFacts
	err     error
}

func (c catalog) Targets(_ context.Context, ts []ads.Target) (map[shared.ID]appcampaigns.TargetFacts, error) {
	out := map[shared.ID]appcampaigns.TargetFacts{}
	for _, t := range ts {
		if f, ok := c.targets[t.ID]; ok {
			out[t.ID] = f
		}
	}
	return out, c.err
}

type people struct {
	customers map[shared.CustomerID]string
	leads     map[shared.ID]appcampaigns.LeadContact
}

func (p people) CustomerPhone(_ context.Context, id shared.CustomerID) (string, error) {
	if phone, ok := p.customers[id]; ok {
		return phone, nil
	}
	return "", appcampaigns.ErrPersonNotFound
}

func (p people) Lead(_ context.Context, id shared.ID) (appcampaigns.LeadContact, error) {
	if l, ok := p.leads[id]; ok {
		return l, nil
	}
	return appcampaigns.LeadContact{}, appcampaigns.ErrPersonNotFound
}

type names map[shared.UserID]string

func (n names) Members(_ context.Context, ids []shared.UserID) (map[shared.UserID]string, error) {
	out := map[shared.UserID]string{}
	for _, id := range ids {
		if name, ok := n[id]; ok {
			out[id] = name
		}
	}
	return out, nil
}

type world struct {
	t          *testing.T
	svc        *appcampaigns.Service
	wa         *fake.WhatsApp
	accounts   *fake.Accounts
	states     *fake.SignupStates
	consents   *fake.Consents
	camps      *fake.Campaigns
	templates  *fake.Templates
	recipients *fake.Recipients
	audience   *fake.Audience
	events     *fake.Events
	access     *access
	store      *store
	clock      *sharedfake.Clock
	cache      *sharedfake.Cache
	secrets    *sharedfake.Secrets
	tx         *sharedfake.TxManager
	ids        *sharedfake.IDs
	plan       *billingfake.Plan
	seq        int
}

func rate() shared.Money {
	m, _ := shared.NewMoney(32, "BRL")
	return m
}

func saoPaulo(t *testing.T) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation("America/Sao_Paulo")
	if err != nil {
		t.Skip("no time zone data")
	}
	return loc
}

func newWorld(t *testing.T) *world {
	t.Helper()
	clock := sharedfake.NewClock(start)
	ids := sharedfake.NewIDs(clock)
	camps := fake.NewCampaigns()
	consents := fake.NewConsents()
	recipients := fake.NewRecipients(ids, camps)
	accounts := fake.NewAccounts()
	w := &world{
		t: t, wa: fake.NewWhatsApp(), accounts: accounts, states: fake.NewSignupStates(), consents: consents,
		camps: camps, templates: fake.NewTemplates(camps), recipients: recipients,
		audience: fake.NewAudience(consents, recipients), events: fake.NewEvents(accounts, ids, clock),
		access: &access{ok: true},
		store:  &store{facts: appcampaigns.StoreFacts{Slug: "alta", Location: saoPaulo(t), Published: true}},
		clock:  clock, cache: sharedfake.NewCache(clock), secrets: sharedfake.NewSecrets(), tx: sharedfake.NewTxManager(),
		ids: ids, plan: billingfake.NewPlan(),
	}
	w.svc = w.build(w.wa)
	return w
}

func (w *world) deps(wa appcampaigns.WhatsApp) appcampaigns.Deps {
	d := appcampaigns.Deps{
		Config: appcampaigns.Config{
			AppID: "1000000001", ConfigID: "3000000001", APIVersion: "v27.0", Coexistence: true, Rate: rate(),
			StoreTemplate: "https://{slug}.encomendo.test",
		},
		Plan: w.plan, StorePlan: w.plan, Vault: vault{}, States: w.states, Access: w.access, Accounts: w.accounts, Consents: w.consents,
		Templates: w.templates, Campaigns: w.camps, Recipients: w.recipients, Audience: w.audience, Events: w.events,
		Asking: w.accounts, Store: w.store,
		Catalog: catalog{targets: map[shared.ID]appcampaigns.TargetFacts{
			itemOK: {Published: true}, kitOff: {Published: false},
		}},
		People: people{
			customers: map[shared.CustomerID]string{custA: phoneMaria},
			leads: map[shared.ID]appcampaigns.LeadContact{
				leadA: {Phone: phoneLead}, leadX: {Erased: true},
			},
		},
		Names: names{ana: "Ana", bia: "Bia"}, Idempotency: sharedfake.NewIdempotency(w.clock), Cache: w.cache,
		Secrets: w.secrets, IDs: w.ids, Tx: w.tx, Clock: w.clock,
	}
	if wa != nil {
		d.WhatsApp = wa
	}
	return d
}

func (w *world) build(wa appcampaigns.WhatsApp) *appcampaigns.Service {
	w.t.Helper()
	svc, err := appcampaigns.NewService(w.deps(wa))
	if err != nil {
		w.t.Fatal(err)
	}
	return svc
}

func (w *world) as(role shared.Role, tenant shared.TenantID, user shared.UserID) context.Context {
	w.t.Helper()
	p, err := shared.NewBackofficePrincipal(user, tenant, role)
	if err != nil {
		w.t.Fatal(err)
	}
	return authz.WithPrincipal(context.Background(), p)
}

func (w *world) owner() context.Context  { return w.as(shared.RoleOwner, storeA, ana) }
func (w *world) admin() context.Context  { return w.as(shared.RoleAdmin, storeA, bia) }
func (w *world) staff() context.Context  { return w.as(shared.RoleStaff, storeA, bia) }
func (w *world) viewer() context.Context { return w.as(shared.RoleViewer, storeA, bia) }

func (w *world) system(tenant shared.TenantID) context.Context {
	w.t.Helper()
	p, err := shared.NewSystemPrincipal(tenant)
	if err != nil {
		w.t.Fatal(err)
	}
	return authz.WithPrincipal(context.Background(), p)
}

func (w *world) page(tenant shared.TenantID) context.Context {
	return appshared.WithScope(context.Background(), appshared.Scope{TenantID: tenant, Store: true})
}

// inTx runs fn in a transaction of ctx's scope.
func (w *world) inTx(ctx context.Context, fn func(ctx context.Context) error) {
	w.t.Helper()
	if err := w.tx.WithinTx(ctx, fn); err != nil {
		w.t.Fatal(err)
	}
}

// connect runs "Conectar o WhatsApp" for storeA with a signup of kind.
func (w *world) connect(kind fake.SignupKind) fake.Signup {
	w.t.Helper()
	ctx := w.owner()
	start, err := w.svc.StartSignup(ctx)
	if err != nil {
		w.t.Fatal(err)
	}
	s := w.wa.IssueSignup(kind)
	if _, err := w.svc.CompleteSignup(ctx, appcampaigns.SignupInput{
		State: start.State, Code: s.Code, WABAID: s.WABAID, PhoneNumberID: s.PhoneNumberID,
	}); err != nil {
		w.t.Fatal(err)
	}
	return s
}

func (w *world) account() *campaigns.Account {
	w.t.Helper()
	var a *campaigns.Account
	w.inTx(w.system(storeA), func(ctx context.Context) error {
		var err error
		a, _, err = w.accounts.Get(ctx)
		return err
	})
	return a
}

// template makes a template through the use case and, with approve, has
// Meta approve it through the webhook.
func (w *world) template(body string, approve bool) appcampaigns.TemplateView {
	w.t.Helper()
	w.seq++
	v, err := w.svc.CreateTemplate(w.admin(), appcampaigns.NewTemplateInput{
		Key: key(string(rune('a' + w.seq))), Name: "Modelo", Body: body,
	})
	if err != nil {
		w.t.Fatal(err)
	}
	if approve {
		w.review(v.ID, "APPROVED", "")
	}
	return v
}

func key(k string) appshared.IdempotencyKey {
	return appshared.IdempotencyKey{Key: "key-" + k, RequestHash: [32]byte{byte(len(k)), k[0]}}
}

// review posts Meta's review of the template through the inbox and applies
// it.
func (w *world) review(id shared.ID, event, reason string) {
	w.t.Helper()
	t := w.storedTemplate(id)
	if status, ok := map[string]campaigns.TemplateStatus{
		"APPROVED": campaigns.TemplateApproved, "REJECTED": campaigns.TemplateRejected,
		"PAUSED": campaigns.TemplatePaused, "DISABLED": campaigns.TemplateDisabled,
	}[event]; ok {
		// Meta's own state moves too; a template it no longer has is no
		// error here.
		_ = w.wa.Review(t.MetaID(), status, reason)
	}
	w.webhook(appcampaigns.Change{
		WABAID: t.WABAID(), Kind: appcampaigns.EventTemplateStatus, RefID: t.MetaID(), Status: event, Reason: reason,
		OccurredAt: w.clock.Now(),
	})
	w.clock.Advance(time.Second)
	if _, err := w.svc.ApplyEvents(w.system(storeA)); err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) webhook(c appcampaigns.Change) {
	w.t.Helper()
	if _, err := w.events.Store(context.Background(), c); err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) storedTemplate(id shared.ID) *campaigns.Template {
	w.t.Helper()
	var t *campaigns.Template
	w.inTx(w.system(storeA), func(ctx context.Context) error {
		var err error
		t, err = w.templates.ByID(ctx, id)
		return err
	})
	return t
}

func (w *world) campaign(id shared.ID) *campaigns.Campaign {
	w.t.Helper()
	var c *campaigns.Campaign
	w.inTx(w.system(storeA), func(ctx context.Context) error {
		var err error
		c, err = w.camps.ByID(ctx, id)
		return err
	})
	return c
}

// subscribe opens a staff aceite for phone in storeA, given at the clock.
func (w *world) subscribe(phone string) *campaigns.Consent {
	w.t.Helper()
	c, err := campaigns.NewConsent(campaigns.ConsentSpec{
		TenantID: storeA, ID: w.ids.NewID(), Phone: phone, Source: campaigns.ConsentStaff, GivenAt: w.clock.Now(), GivenBy: ana,
	})
	if err != nil {
		w.t.Fatal(err)
	}
	w.inTx(w.system(storeA), func(ctx context.Context) error { return w.consents.Insert(ctx, c, 0) })
	return c
}

func (w *world) open(phone string) (*campaigns.Consent, bool) {
	w.t.Helper()
	var (
		c     *campaigns.Consent
		found bool
	)
	w.inTx(w.system(storeA), func(ctx context.Context) error {
		var err error
		c, found, err = w.consents.Open(ctx, campaigns.PhoneVariants(phone))
		return err
	})
	return c, found
}

func (w *world) customer(phone, name string) {
	w.audience.AddCustomer(storeA, fake.Customer{Phone: phone, Name: name, Orders: []fake.Order{{PlacedAt: w.clock.Now()}}})
}

// sending makes a campaign to every consented person with an approved
// template, and sends it; it returns the campaign's view.
func (w *world) sending(body string, people ...string) appcampaigns.CampaignView {
	w.t.Helper()
	tpl := w.template(body, true)
	for i, p := range people {
		w.customer(p, []string{"Maria", "João", "Ana", "Bia"}[i%4])
		w.subscribe(p)
	}
	c, err := w.svc.CreateCampaign(w.admin(), appcampaigns.CampaignInput{
		Name: "Natal", Template: tpl.ID, Audience: campaigns.Audience{Kind: campaigns.AudienceAllConsented},
	})
	if err != nil {
		w.t.Fatal(err)
	}
	w.seq++
	v, err := w.svc.SendCampaign(w.admin(), appcampaigns.SendInput{
		ID: c.ID, Key: key(string(rune('A' + w.seq))), Version: c.Version, Expected: c.Preview.Count.Recipients(),
	})
	if err != nil {
		w.t.Fatal(err)
	}
	return v
}

func firstPage() shared.PageRequest {
	p, _ := shared.NewPageRequest("", 20)
	return p
}
