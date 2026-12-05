package campaignsports

import (
	"context"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	appcampaigns "github.com/bergsantana/encomendo/backend/internal/app/campaigns"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/campaigns"
	"github.com/bergsantana/encomendo/backend/internal/domain/leads"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Store is one store of the suite, with a staff user.
type Store struct {
	Tenant shared.TenantID
	User   shared.UserID
}

func (s Store) staff() appshared.Scope  { return appshared.Scope{TenantID: s.Tenant, UserID: s.User} }
func (s Store) system() appshared.Scope { return appshared.Scope{TenantID: s.Tenant, System: true} }
func (s Store) page() appshared.Scope   { return appshared.Scope{TenantID: s.Tenant, Store: true} }

// Order is one order of a seeded customer: when it was placed and whether
// it was cancelled.
type Order struct {
	PlacedAt  time.Time
	Cancelled bool
}

// Harness is every persistence port of app/campaigns with what the suites
// need around them.
type Harness struct {
	Accounts   appcampaigns.Accounts
	Asking     appcampaigns.Asking
	Consents   appcampaigns.Consents
	Templates  appcampaigns.TemplateStore
	Campaigns  appcampaigns.CampaignStore
	Recipients appcampaigns.Recipients
	Audience   appcampaigns.AudienceReader
	Inbox      appcampaigns.WebhookInbox
	Events     appcampaigns.Events
	Tx         appshared.TxManager
	// NewStore returns a new store with a staff user.
	NewStore func(t *testing.T) Store
	// NewID returns a new id, later than every one before.
	NewID func() shared.ID
	// NewMetaID returns an id at Meta (digits) no other test uses.
	NewMetaID func() string
	// Now is the time the suite stamps rows with, at microseconds.
	Now func() time.Time
	// Customer adds a customer of the store with the WhatsApp phone, the
	// name and the orders.
	Customer func(t *testing.T, s Store, phone, name string, orders ...Order)
	// Lead adds an Interessado of the store and returns its id; erased
	// adds one whose data were erased (phone and name gone).
	Lead func(t *testing.T, s Store, phone, name string, status leads.Status, erased bool) shared.ID
	// Place runs fn in a store page scope's transaction right after it
	// placed a new store page order, whose id and number it passes.
	Place func(t *testing.T, s Store, fn func(ctx context.Context, order shared.OrderID, number int) error) error
}

type suiteCase struct {
	name string
	run  func(*testing.T, Harness)
}

// Run runs every case of every port; fresh makes a new harness for each.
func Run(t *testing.T, fresh func(t *testing.T) Harness) {
	t.Helper()
	all := [][]suiteCase{AccountCases, ConsentCases, TemplateCases, CampaignCases, RecipientCases, AudienceCases, EventCases}
	for _, cases := range all {
		for _, c := range cases {
			t.Run(c.name, func(t *testing.T) {
				t.Parallel()
				c.run(t, fresh(t))
			})
		}
	}
}

func (h Harness) in(scope appshared.Scope, fn func(ctx context.Context) error) error {
	return h.Tx.WithinTx(appshared.WithScope(context.Background(), scope), fn)
}

func (h Harness) must(t *testing.T, scope appshared.Scope, fn func(ctx context.Context) error) {
	t.Helper()
	if err := h.in(scope, fn); err != nil {
		t.Fatal(err)
	}
}

var phones atomic.Int64

// newPhone returns a mobile number, with its ninth digit, no other case of
// this process uses: 55 19 9 8xxxxxxx.
func newPhone() string { return fmt.Sprintf("551998%07d", phones.Add(1)) }

// account builds a new connected account of s on new ids at Meta.
func (h Harness) account(t *testing.T, s Store, phone string) *campaigns.Account {
	t.Helper()
	billing := true
	a, err := campaigns.Connect(campaigns.AccountSpec{
		TenantID: s.Tenant, WABAID: h.NewMetaID(), PhoneNumberID: h.NewMetaID(),
		Token: ads.Sealed{Ciphertext: []byte{1, 2, 3}, KeyID: "k1"},
		Info: campaigns.NumberInfo{
			Phone: phone, DisplayName: "Loja", NameStatus: campaigns.NameApproved, Quality: campaigns.QualityHigh,
			MessagingLimit: 250, BillingReady: &billing,
		},
		Coexistence: true, By: s.User, Now: h.Now(),
	})
	if err != nil {
		t.Fatal(err)
	}
	return a
}

// connect stores a new account of s and returns it as stored.
func (h Harness) connect(t *testing.T, s Store) *campaigns.Account {
	t.Helper()
	a := h.account(t, s, newPhone())
	h.must(t, s.staff(), func(ctx context.Context) error { return h.Accounts.Save(ctx, a) })
	var got *campaigns.Account
	h.must(t, s.staff(), func(ctx context.Context) error {
		var err error
		got, _, err = h.Accounts.Get(ctx)
		return err
	})
	return got
}

// staffConsent returns a new open staff aceite of s for phone.
func (h Harness) staffConsent(t *testing.T, s Store, phone string, at time.Time) *campaigns.Consent {
	t.Helper()
	c, err := campaigns.NewConsent(campaigns.ConsentSpec{
		TenantID: s.Tenant, ID: h.NewID(), Phone: phone, Source: campaigns.ConsentStaff, GivenAt: at, GivenBy: s.User,
	})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// subscribe stores an open staff aceite of s for phone.
func (h Harness) subscribe(t *testing.T, s Store, phone string) *campaigns.Consent {
	t.Helper()
	c := h.staffConsent(t, s, phone, h.Now())
	h.must(t, s.staff(), func(ctx context.Context) error { return h.Consents.Insert(ctx, c, 0) })
	return c
}

// template stores a new template of s, made in wabaID, and returns it.
func (h Harness) template(t *testing.T, s Store, name, wabaID string) *campaigns.Template {
	t.Helper()
	tpl, err := campaigns.NewTemplate(campaigns.TemplateSpec{
		TenantID: s.Tenant, ID: h.NewID(), Name: name, Body: "Oi, {{1}}! Chegou o kit de Natal.", WABAID: wabaID,
		CreatedBy: s.User,
		Button:    &campaigns.Button{Label: "Ver na loja", Target: ads.Target{Kind: ads.TargetPage}, URL: "https://loja.example/"},
	}, h.Now())
	if err != nil {
		t.Fatal(err)
	}
	h.must(t, s.staff(), func(ctx context.Context) error { return h.Templates.Insert(ctx, tpl) })
	return tpl
}

// draft stores a new draft of s with the template and returns it as stored.
func (h Harness) draft(t *testing.T, s Store, template shared.ID, name string) *campaigns.Campaign {
	t.Helper()
	c, err := campaigns.NewCampaign(campaigns.CampaignSpec{
		TenantID: s.Tenant, ID: h.NewID(), Name: name, TemplateID: template,
		Audience: campaigns.Audience{Kind: campaigns.AudienceAllConsented}, CreatedBy: s.User,
	}, h.Now())
	if err != nil {
		t.Fatal(err)
	}
	h.must(t, s.staff(), func(ctx context.Context) error { return h.Campaigns.Insert(ctx, c) })
	return h.campaign(t, s, c.ID())
}

// campaign reads a stored campaign of s.
func (h Harness) campaign(t *testing.T, s Store, id shared.ID) *campaigns.Campaign {
	t.Helper()
	var c *campaigns.Campaign
	h.must(t, s.staff(), func(ctx context.Context) error {
		var err error
		c, err = h.Campaigns.ByID(ctx, id)
		return err
	})
	return c
}

// start moves a stored draft to sending with n recipients and saves it.
func (h Harness) start(t *testing.T, s Store, c *campaigns.Campaign, n int) *campaigns.Campaign {
	t.Helper()
	rate, _ := shared.NewMoney(32, "BRL")
	if err := c.Start(campaigns.StartSpec{Count: campaigns.Count{InAudience: n}, Rate: rate, By: s.User}, h.Now()); err != nil {
		t.Fatal(err)
	}
	h.must(t, s.staff(), func(ctx context.Context) error { return h.Campaigns.Update(ctx, c) })
	return h.campaign(t, s, c.ID())
}

// sending makes a template, a draft and starts it with the picks queued.
func (h Harness) sending(t *testing.T, s Store, picks []campaigns.Pick) *campaigns.Campaign {
	t.Helper()
	tpl := h.template(t, s, "Natal "+h.NewMetaID(), h.NewMetaID())
	c := h.start(t, s, h.draft(t, s, tpl.ID(), "Natal"), max(len(picks), 1))
	h.must(t, s.staff(), func(ctx context.Context) error { return h.Recipients.Add(ctx, c.ID(), picks) })
	return c
}
