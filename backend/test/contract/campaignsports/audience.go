package campaignsports

import (
	"context"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/campaigns"
	"github.com/bergsantana/encomendo/backend/internal/domain/leads"
)

// AudienceCases are the contract of appcampaigns.AudienceReader.
var AudienceCases = []suiteCase{
	{"each audience reads open aceites, one per number, with names and the rest", audienceKinds},
	{"a message to a number's ninth-digit twin rests it too", audienceTwinRest},
}

func audienceTwinRest(t *testing.T, h Harness) {
	s := h.NewStore(t)
	now := h.Now()
	phone := newPhone()           // 55 19 9 8xxxxxxx
	twin := phone[:4] + phone[5:] // the same mobile without its ninth digit
	h.subscribe(t, s, phone)
	sent := h.sending(t, s, []campaigns.Pick{{Phone: twin}})
	cl := h.claim(t, s, sent.ID(), 1, now)
	h.must(t, s.system(), func(ctx context.Context) error {
		return h.Recipients.Sent(ctx, cl[0].ID, "wamid."+h.NewMetaID(), now.Add(-time.Hour))
	})
	if p := h.people(t, s, campaigns.Audience{Kind: campaigns.AudienceAllConsented}, now)[phone]; !p.Recent {
		t.Errorf("person = %+v, want resting", p)
	}
}

func audienceKinds(t *testing.T, h Harness) {
	s, other := h.NewStore(t), h.NewStore(t)
	now := h.Now()
	recent, old, cancelled, lead, closed, erased, bare := newPhone(), newPhone(), newPhone(), newPhone(), newPhone(), newPhone(), newPhone()
	h.Customer(t, s, recent, "Ana Lima", Order{PlacedAt: now.Add(-2 * 24 * time.Hour)})
	h.Customer(t, s, old, "Bruno Reis", Order{PlacedAt: now.Add(-60 * 24 * time.Hour)})
	h.Customer(t, s, cancelled, "Carla Dias", Order{PlacedAt: now.Add(-1 * 24 * time.Hour), Cancelled: true})
	h.Lead(t, s, lead, "Daniela Rocha", leads.StatusTalking, false)
	h.Lead(t, s, recent, "Ana do formulário", leads.StatusNew, false)
	h.Lead(t, s, erased, "", leads.StatusTalking, true)
	for _, p := range []string{recent, old, cancelled, lead, closed, erased, bare} {
		h.subscribe(t, s, p)
	}
	h.subscribe(t, other, newPhone())
	c, _ := h.open(t, s, closed)
	if err := c.Close(campaigns.CloseStaff, s.User, h.Now()); err != nil {
		t.Fatal(err)
	}
	h.must(t, s.staff(), func(ctx context.Context) error { return h.Consents.Close(ctx, c) })
	// Meta accepted a message to recent within the rest.
	sent := h.sending(t, s, []campaigns.Pick{{Phone: recent}})
	cl := h.claim(t, s, sent.ID(), 1, now)
	h.must(t, s.system(), func(ctx context.Context) error {
		return h.Recipients.Sent(ctx, cl[0].ID, "wamid."+h.NewMetaID(), now.Add(-time.Hour))
	})
	people := func(a campaigns.Audience) map[string]campaigns.Person { return h.people(t, s, a, now) }
	all := people(campaigns.Audience{Kind: campaigns.AudienceAllConsented})
	if len(all) != 6 || all[closed].Phone != "" {
		t.Fatalf("all consented = %v", all)
	}
	if p := all[recent]; p.CustomerName != "Ana Lima" || p.LeadName != "Ana do formulário" || !p.Recent {
		t.Errorf("recent = %+v", p)
	}
	if p := all[lead]; p.CustomerName != "" || p.LeadName != "Daniela Rocha" || p.Recent {
		t.Errorf("lead = %+v", p)
	}
	if p := all[erased]; p.LeadName != "" || p.CustomerName != "" {
		t.Errorf("an erased Interessado's name = %+v", p)
	}
	customers := people(campaigns.Audience{Kind: campaigns.AudienceRecentCustomers, Days: 30})
	if len(customers) != 1 || customers[recent].Phone == "" {
		t.Errorf("recent customers = %v", customers)
	}
	if wide := people(campaigns.Audience{Kind: campaigns.AudienceRecentCustomers, Days: 90}); len(wide) != 2 {
		t.Errorf("customers of 90 days = %v", wide)
	}
	talking := people(campaigns.Audience{Kind: campaigns.AudienceLeads, LeadStatus: leads.StatusTalking})
	if len(talking) != 1 || talking[lead].Phone == "" {
		t.Errorf("leads talking = %v", talking)
	}
	if err := h.in(s.page(), func(ctx context.Context) error {
		_, err := h.Audience.People(ctx, campaigns.Audience{Kind: campaigns.AudienceAllConsented}, now, now)
		return err
	}); err == nil {
		t.Error("the store page read an audience")
	}
}

// people reads the audience a of s at now, by number, with the 7-day rest.
func (h Harness) people(t *testing.T, s Store, a campaigns.Audience, now time.Time) map[string]campaigns.Person {
	t.Helper()
	var got []campaigns.Person
	h.must(t, s.staff(), func(ctx context.Context) error {
		var err error
		got, err = h.Audience.People(ctx, a, now, now.Add(-campaigns.RestWindow))
		return err
	})
	out := map[string]campaigns.Person{}
	for _, p := range got {
		if _, dup := out[p.Phone]; dup {
			t.Errorf("%s twice", p.Phone)
		}
		out[p.Phone] = p
	}
	return out
}
