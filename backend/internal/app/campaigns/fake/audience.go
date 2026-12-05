package fake

import (
	"context"
	"sync"
	"time"

	appcampaigns "github.com/bergsantana/encomendo/backend/internal/app/campaigns"
	"github.com/bergsantana/encomendo/backend/internal/domain/campaigns"
	"github.com/bergsantana/encomendo/backend/internal/domain/leads"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Customer is a customer of a store as the audience reads it: the WhatsApp,
// the name, and when each order was placed and whether it was cancelled.
type Customer struct {
	Phone  string
	Name   string
	Orders []Order
}

// Order is one order of a Customer.
type Order struct {
	PlacedAt  time.Time
	Cancelled bool
}

// Lead is an Interessado as the audience reads it.
type Lead struct {
	Phone  string
	Name   string
	Status leads.Status
	Erased bool
}

// Audience is appcampaigns.AudienceReader in memory: the open aceites of
// Consents joined by number to the customers and Interessados added here,
// with the 7-day rest read from Recipients.
type Audience struct {
	mu         sync.Mutex
	customers  map[shared.TenantID][]Customer
	leads      map[shared.TenantID][]Lead
	consents   *Consents
	recipients *Recipients
}

var _ appcampaigns.AudienceReader = (*Audience)(nil)

// NewAudience returns the audience over c and r.
func NewAudience(c *Consents, r *Recipients) *Audience {
	return &Audience{
		customers: map[shared.TenantID][]Customer{}, leads: map[shared.TenantID][]Lead{}, consents: c, recipients: r,
	}
}

// AddCustomer adds a customer of t.
func (a *Audience) AddCustomer(t shared.TenantID, c Customer) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.customers[t] = append(a.customers[t], c)
}

// AddLead adds an Interessado of t.
func (a *Audience) AddLead(t shared.TenantID, l Lead) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.leads[t] = append(a.leads[t], l)
}

// People implements appcampaigns.AudienceReader: one row per open number,
// ordered by number.
func (a *Audience) People(ctx context.Context, aud campaigns.Audience, now, restSince time.Time) ([]campaigns.Person, error) {
	t, err := tenant(ctx)
	if err != nil {
		return nil, err
	}
	if err := aud.Validate(); err != nil {
		return nil, err
	}
	recent := a.recipients.recentPhones(t, restSince)
	a.mu.Lock()
	defer a.mu.Unlock()
	var out []campaigns.Person
	for _, phone := range a.consents.openPhones(t) {
		cust, hasCust := a.customer(t, phone)
		lead, hasLead := a.lead(t, phone)
		switch aud.Kind {
		case campaigns.AudienceRecentCustomers:
			if !hasCust || !orderedSince(cust, now.AddDate(0, 0, -aud.Days)) {
				continue
			}
		case campaigns.AudienceLeads:
			if !hasLead || lead.Status != aud.LeadStatus {
				continue
			}
		}
		out = append(out, campaigns.Person{Phone: phone, CustomerName: cust.Name, LeadName: lead.Name, Recent: restsFor(recent, phone)})
	}
	return out, nil
}

func (a *Audience) customer(t shared.TenantID, phone string) (Customer, bool) {
	for _, c := range a.customers[t] {
		if c.Phone == phone {
			return c, true
		}
	}
	return Customer{}, false
}

func (a *Audience) lead(t shared.TenantID, phone string) (Lead, bool) {
	for _, l := range a.leads[t] {
		if l.Phone == phone && !l.Erased {
			return l, true
		}
	}
	return Lead{}, false
}

func orderedSince(c Customer, since time.Time) bool {
	for _, o := range c.Orders {
		if !o.Cancelled && !o.PlacedAt.Before(since) {
			return true
		}
	}
	return false
}

// restsFor reports whether phone, or its ninth-digit twin, is in recent, as
// the adapter's query does.
func restsFor(recent map[string]bool, phone string) bool {
	for _, v := range campaigns.PhoneVariants(phone) {
		if recent[v] {
			return true
		}
	}
	return recent[phone]
}
