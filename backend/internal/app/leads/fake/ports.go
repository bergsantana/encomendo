package fake

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	appleads "github.com/bergsantana/encomendo/backend/internal/app/leads"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	sharedfake "github.com/bergsantana/encomendo/backend/internal/app/shared/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

type storedEvent struct {
	tenant  shared.TenantID
	event   appleads.Event
	outcome appleads.EventOutcome
}

// Events is the inbox in memory: the webhook's side (appleads.WebhookInbox,
// empty scope only) and the worker's (appleads.Events, system or staff
// scope). Pages maps a connected Page to its store.
type Events struct {
	mu     sync.Mutex
	pages  map[string]shared.TenantID
	events []*storedEvent
	ids    appshared.IDGenerator
	clock  appshared.Clock
}

var (
	_ appleads.Events       = (*Events)(nil)
	_ appleads.WebhookInbox = (*Events)(nil)
)

// NewEvents returns an empty inbox.
func NewEvents(ids appshared.IDGenerator, clock appshared.Clock) *Events {
	return &Events{pages: map[string]shared.TenantID{}, ids: ids, clock: clock}
}

// ConnectPage makes page the connected Page of tenant.
func (e *Events) ConnectPage(page string, tenant shared.TenantID) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.pages[page] = tenant
}

// Store implements appleads.WebhookInbox, in an empty scope only.
func (e *Events) Store(ctx context.Context, c appleads.Change) (appleads.WebhookOutcome, error) {
	if appshared.ScopeFrom(ctx) != (appshared.Scope{}) {
		return "", errors.New("fake inbox: the webhook runs in an empty scope")
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	t, ok := e.pages[c.PageID]
	if !ok {
		return appleads.WebhookUnknown, nil
	}
	for _, s := range e.events {
		if s.tenant == t && s.event.LeadgenID == c.LeadgenID {
			return appleads.WebhookDuplicate, nil
		}
	}
	e.events = append(e.events, &storedEvent{tenant: t, event: appleads.Event{
		ID: e.ids.NewID(), LeadgenID: c.LeadgenID, FormID: c.FormID, MetaAdID: c.MetaAdID, ReceivedAt: e.clock.Now(),
	}})
	return appleads.WebhookStored, nil
}

// Pending implements appleads.Events.
func (e *Events) Pending(ctx context.Context, limit int) ([]appleads.Event, error) {
	t, err := tenant(ctx)
	if err != nil {
		return nil, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	var out []appleads.Event
	for _, s := range e.events {
		if s.tenant == t && s.outcome == "" && len(out) < limit {
			out = append(out, s.event)
		}
	}
	return out, nil
}

// Done implements appleads.Events.
func (e *Events) Done(ctx context.Context, id shared.ID, outcome appleads.EventOutcome, _ time.Time) error {
	t, err := tenant(ctx)
	if err != nil {
		return err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, s := range e.events {
		if s.tenant == t && s.event.ID == id {
			prev := s.outcome
			sharedfake.OnRollback(ctx, func() { e.mu.Lock(); s.outcome = prev; e.mu.Unlock() })
			s.outcome = outcome
			return nil
		}
	}
	return fmt.Errorf("fake inbox: no event %s", id)
}

// Outcomes returns each stored event's outcome by leadgen id ("" pending).
func (e *Events) Outcomes(tenant shared.TenantID) map[string]appleads.EventOutcome {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := map[string]appleads.EventOutcome{}
	for _, s := range e.events {
		if s.tenant == tenant {
			out[s.event.LeadgenID] = s.outcome
		}
	}
	return out
}

// Requeue makes the event of leadgen pending again.
func (e *Events) Requeue(tenant shared.TenantID, leadgen string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, s := range e.events {
		if s.tenant == tenant && s.event.LeadgenID == leadgen {
			s.outcome = ""
		}
	}
}

// Age makes every stored event d older.
func (e *Events) Age(d time.Duration) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, s := range e.events {
		s.event.ReceivedAt = s.event.ReceivedAt.Add(-d)
	}
}

// Forms is appleads.Forms in memory: the leads Meta holds, by leadgen id,
// and an error to answer instead.
type Forms struct {
	mu    sync.Mutex
	leads map[string]appleads.FormLead
	err   error
	Calls int
}

var _ appleads.Forms = (*Forms)(nil)

// NewForms returns Meta with no lead.
func NewForms() *Forms { return &Forms{leads: map[string]appleads.FormLead{}} }

// Put makes Meta hold fl.
func (f *Forms) Put(fl appleads.FormLead) { f.mu.Lock(); f.leads[fl.LeadgenID] = fl; f.mu.Unlock() }

// FailWith makes every Fetch answer err (nil to stop).
func (f *Forms) FailWith(err error) { f.mu.Lock(); f.err = err; f.mu.Unlock() }

// Fetch implements appleads.Forms: ErrFormGone for a lead Meta does not
// hold.
func (f *Forms) Fetch(ctx context.Context, leadgenID string) (appleads.FormLead, error) {
	if sc := appshared.ScopeFrom(ctx); !sc.System {
		return appleads.FormLead{}, ErrWrongScope
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Calls++
	if f.err != nil {
		return appleads.FormLead{}, f.err
	}
	fl, ok := f.leads[leadgenID]
	if !ok {
		return appleads.FormLead{}, appleads.ErrFormGone
	}
	return fl, nil
}

// Refs is appleads.Refs in memory.
type Refs struct {
	mu  sync.Mutex
	ads map[shared.ID]ad
}

type ad struct {
	tenant       shared.TenantID
	name, metaID string
}

var _ appleads.Refs = (*Refs)(nil)

// NewRefs returns no ads.
func NewRefs() *Refs { return &Refs{ads: map[shared.ID]ad{}} }

// AddAd stores an ad of tenant.
func (r *Refs) AddAd(tenant shared.TenantID, id shared.ID, name, metaID string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.ads[id] = ad{tenant: tenant, name: name, metaID: metaID}
}

// AdByMetaID implements appleads.Refs.
func (r *Refs) AdByMetaID(ctx context.Context, metaAdID string) (shared.ID, bool, error) {
	t, err := tenant(ctx)
	if err != nil {
		return shared.ID{}, false, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for id, a := range r.ads {
		if a.tenant == t && a.metaID == metaAdID {
			return id, true, nil
		}
	}
	return shared.ID{}, false, nil
}

// AdNames implements appleads.Refs.
func (r *Refs) AdNames(ctx context.Context, ids []shared.ID) (map[shared.ID]string, error) {
	t, err := tenant(ctx)
	if err != nil {
		return nil, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	out := map[shared.ID]string{}
	for _, id := range ids {
		if a, ok := r.ads[id]; ok && a.tenant == t {
			out[id] = a.name
		}
	}
	return out, nil
}

// Customers is appleads.Customers: the customers by phone.
type Customers map[string]appleads.Ref

// ByPhone implements appleads.Customers.
func (c Customers) ByPhone(_ context.Context, phone string) (appleads.Ref, bool, error) {
	r, ok := c[phone]
	return r, ok, nil
}

// Names is appleads.Names: members' names by id.
type Names map[shared.UserID]string

// Members implements appleads.Names.
func (n Names) Members(_ context.Context, ids []shared.UserID) (map[shared.UserID]string, error) {
	out := map[shared.UserID]string{}
	for _, id := range ids {
		if name, ok := n[id]; ok {
			out[id] = name
		}
	}
	return out, nil
}

// WhatsApp builds plain wa.me links.
type WhatsApp struct{}

// Link implements appleads.WhatsApp.
func (WhatsApp) Link(phone, text string) (string, error) {
	if !shared.ValidWhatsAppPhone(phone) {
		return "", shared.ErrInvalid
	}
	if text == "" {
		return "https://wa.me/" + phone, nil
	}
	return "https://wa.me/" + phone + "?text=" + text, nil
}

// Store answers fixed store facts.
type Store appleads.StoreFacts

// Facts implements appleads.Store.
func (s Store) Facts(context.Context) (appleads.StoreFacts, error) {
	return appleads.StoreFacts(s), nil
}

// Privacy answers each store's privacy facts in a store page scope.
type Privacy map[shared.TenantID]appleads.PrivacyFacts

// Privacy implements appleads.PrivacySource.
func (p Privacy) Privacy(ctx context.Context) (appleads.PrivacyFacts, error) {
	sc := appshared.ScopeFrom(ctx)
	if !sc.Store {
		return appleads.PrivacyFacts{}, ErrWrongScope
	}
	return p[sc.TenantID], nil
}

// Recipients answers one audience.
type Recipients appleads.Audience

// NewLeadAudience implements appleads.StaffRecipients.
func (r Recipients) NewLeadAudience(context.Context) (appleads.Audience, error) {
	return appleads.Audience(r), nil
}

// Mailer records the e-mails it sends, and fails for the addresses in Fail.
type Mailer struct {
	mu   sync.Mutex
	Sent []appleads.LeadNotice
	Fail map[string]bool
}

// SendLeadNotice implements appleads.StaffMailer.
func (m *Mailer) SendLeadNotice(_ context.Context, n appleads.LeadNotice) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Fail[n.To.String()] {
		return errors.New("fake mailer: refused")
	}
	m.Sent = append(m.Sent, n)
	return nil
}
