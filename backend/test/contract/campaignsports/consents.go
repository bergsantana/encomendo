package campaignsports

import (
	"context"
	"errors"
	"testing"
	"time"

	appcampaigns "github.com/bergsantana/encomendo/backend/internal/app/campaigns"
	"github.com/bergsantana/encomendo/backend/internal/domain/campaigns"
	"github.com/bergsantana/encomendo/backend/internal/domain/leads"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// ConsentCases are the contract of appcampaigns.Consents.
var ConsentCases = []suiteCase{
	{"one aceite open per number, closed once, history newest first", consentLifecycle},
	{"the ninth digit's twin finds the aceite", consentNinthDigit},
	{"each source keeps what it names", consentSources},
	{"the store page inserts its own new order's aceite and reads none", consentStorePage},
	{"another store sees no aceite, and a failed transaction keeps none", consentIsolation},
}

func (h Harness) open(t *testing.T, s Store, phones ...string) (*campaigns.Consent, bool) {
	t.Helper()
	var (
		c     *campaigns.Consent
		found bool
	)
	h.must(t, s.staff(), func(ctx context.Context) error {
		var err error
		c, found, err = h.Consents.Open(ctx, phones)
		return err
	})
	return c, found
}

func (h Harness) history(t *testing.T, s Store, limit int, phones ...string) []appcampaigns.ConsentLine {
	t.Helper()
	var out []appcampaigns.ConsentLine
	h.must(t, s.staff(), func(ctx context.Context) error {
		var err error
		out, err = h.Consents.History(ctx, phones, limit)
		return err
	})
	return out
}

func consentLifecycle(t *testing.T, h Harness) {
	s := h.NewStore(t)
	phone, start := newPhone(), h.Now()
	first := h.staffConsent(t, s, phone, start)
	h.must(t, s.staff(), func(ctx context.Context) error { return h.Consents.Insert(ctx, first, 0) })
	second := h.staffConsent(t, s, phone, start.Add(time.Minute))
	if err := h.in(s.staff(), func(ctx context.Context) error { return h.Consents.Insert(ctx, second, 0) }); !errors.Is(err, appcampaigns.ErrConsentOpen) {
		t.Fatalf("a second open aceite: %v", err)
	}
	got, found := h.open(t, s, phone)
	if !found || got.ID() != first.ID() || got.GivenBy() != s.User || !got.GivenAt().Equal(start) {
		t.Fatalf("Open = %+v, %v", got, found)
	}
	if err := got.Close(campaigns.CloseReplyStop, shared.UserID{}, start.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	h.must(t, s.system(), func(ctx context.Context) error { return h.Consents.Close(ctx, got) })
	if _, found := h.open(t, s, phone); found {
		t.Fatal("a closed aceite is open")
	}
	stale := h.staffConsent(t, s, phone, start)
	stale = restoreAs(t, first, stale)
	if err := stale.Close(campaigns.CloseStaff, s.User, start.Add(2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := h.in(s.staff(), func(ctx context.Context) error { return h.Consents.Close(ctx, stale) }); !errors.Is(err, campaigns.ErrConsentClosed) {
		t.Errorf("a second Close: %v", err)
	}
	h.must(t, s.staff(), func(ctx context.Context) error { return h.Consents.Insert(ctx, second, 0) })
	lines := h.history(t, s, 50, phone)
	if len(lines) != 2 || lines[0].ID() != second.ID() || lines[1].ID() != first.ID() ||
		lines[1].CloseSource() != campaigns.CloseReplyStop || !lines[1].ClosedAt().Equal(start.Add(time.Hour)) {
		t.Fatalf("History = %+v", lines)
	}
	if lines := h.history(t, s, 1, phone); len(lines) != 1 || lines[0].ID() != second.ID() {
		t.Errorf("History limited to 1 = %d lines", len(lines))
	}
}

// restoreAs returns a copy of stored with stored's id, open: what a caller
// that read it before another closed it holds.
func restoreAs(t *testing.T, stored, _ *campaigns.Consent) *campaigns.Consent {
	t.Helper()
	r := stored.Record()
	r.ClosedAt, r.CloseSource, r.ClosedBy = time.Time{}, "", shared.UserID{}
	c, err := campaigns.RestoreConsent(r)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func consentNinthDigit(t *testing.T, h Harness) {
	s := h.NewStore(t)
	stored := newPhone() // 55 19 9 8xxxxxxx; WhatsApp may say 55 19 8xxxxxxx
	h.subscribe(t, s, stored)
	waID := stored[:4] + stored[5:]
	got, found := h.open(t, s, campaigns.PhoneVariants(waID)...)
	if !found || got.Phone() != stored {
		t.Errorf("Open by the 12-digit id = %v, %v", got, found)
	}
	if lines := h.history(t, s, 10, campaigns.PhoneVariants(waID)...); len(lines) != 1 {
		t.Errorf("History by the 12-digit id = %d lines", len(lines))
	}
	if _, found := h.open(t, s); found {
		t.Error("Open with no number found one")
	}
}

func consentSources(t *testing.T, h Harness) {
	s := h.NewStore(t)
	phone := newPhone()
	lead := h.Lead(t, s, phone, "Maria Silva", leads.StatusNew, false)
	c, err := campaigns.NewConsent(campaigns.ConsentSpec{
		TenantID: s.Tenant, ID: h.NewID(), Phone: phone, Source: campaigns.ConsentLeadForm, GivenAt: h.Now(), Lead: lead,
	})
	if err != nil {
		t.Fatal(err)
	}
	h.must(t, s.system(), func(ctx context.Context) error { return h.Consents.Insert(ctx, c, 0) })
	got, _ := h.open(t, s, phone)
	if got.Source() != campaigns.ConsentLeadForm || got.Lead() != lead || !got.GivenBy().IsZero() {
		t.Errorf("lead form aceite = %+v", got.Record())
	}
	if err := got.Close(campaigns.CloseErased, shared.UserID{}, h.Now()); err != nil {
		t.Fatal(err)
	}
	h.must(t, s.system(), func(ctx context.Context) error { return h.Consents.Close(ctx, got) })
	lines := h.history(t, s, 5, phone)
	if len(lines) != 1 || lines[0].CloseSource() != campaigns.CloseErased || !lines[0].ClosedBy().IsZero() {
		t.Errorf("erased aceite = %+v", lines)
	}
}

func consentStorePage(t *testing.T, h Harness) {
	s, other := h.NewStore(t), h.NewStore(t)
	phone := newPhone()
	var order shared.OrderID
	var number int
	err := h.Place(t, s, func(ctx context.Context, o shared.OrderID, n int) error {
		order, number = o, n
		c, err := campaigns.NewConsent(campaigns.ConsentSpec{
			TenantID: s.Tenant, ID: h.NewID(), Phone: phone, Source: campaigns.ConsentFinalizar, GivenAt: h.Now(), Order: o,
		})
		if err != nil {
			return err
		}
		if err := h.Consents.Insert(ctx, c, n); err != nil {
			return err
		}
		if _, _, err := h.Consents.Open(ctx, []string{phone}); err == nil {
			return errors.New("the store page read an aceite")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	lines := h.history(t, s, 5, phone)
	if len(lines) != 1 || lines[0].Order() != order || lines[0].OrderNumber != number || number < 1 {
		t.Fatalf("finalizar aceite = %+v", lines)
	}
	if lines := h.history(t, other, 5, phone); len(lines) != 0 {
		t.Error("another store reads the aceite")
	}
}

func consentIsolation(t *testing.T, h Harness) {
	s, other := h.NewStore(t), h.NewStore(t)
	phone := newPhone()
	h.subscribe(t, s, phone)
	if _, found := h.open(t, other, phone); found {
		t.Error("another store reads the aceite")
	}
	h.subscribe(t, other, phone) // the same number is another store's own aceite
	boom := errors.New("boom")
	fresh := newPhone()
	err := h.in(s.staff(), func(ctx context.Context) error {
		if err := h.Consents.Insert(ctx, h.staffConsent(t, s, fresh, h.Now()), 0); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatal(err)
	}
	if _, found := h.open(t, s, fresh); found {
		t.Error("a failed transaction kept its aceite")
	}
	if _, _, err := h.Consents.Open(context.Background(), []string{phone}); err == nil {
		t.Error("Open ran outside a transaction")
	}
}
