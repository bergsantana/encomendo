package campaigns_test

import (
	"context"
	"errors"
	"testing"
	"time"

	appcampaigns "github.com/bergsantana/encomendo/backend/internal/app/campaigns"
	"github.com/bergsantana/encomendo/backend/internal/app/campaigns/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/campaigns"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

func TestCustomerNews(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	v, err := w.svc.CustomerNews(w.viewer(), custA)
	if err != nil || v.Subscribed || len(v.History) != 0 || v.History == nil {
		t.Fatalf("none = %+v, %v", v, err)
	}
	if _, err := w.svc.SetCustomerNews(w.viewer(), custA, true); !errors.Is(err, shared.ErrForbidden) {
		t.Errorf("viewer: %v", err)
	}
	v, err = w.svc.SetCustomerNews(w.staff(), custA, true)
	if err != nil || !v.Subscribed || len(v.History) != 1 || v.History[0].Source != campaigns.ConsentStaff ||
		v.History[0].GivenBy == nil || v.History[0].GivenBy.Name != "Bia" || v.History[0].Order != nil {
		t.Fatalf("subscribed = %+v, %v", v, err)
	}
	if v, err = w.svc.SetCustomerNews(w.staff(), custA, true); err != nil || len(v.History) != 1 {
		t.Errorf("idempotent yes: %+v, %v", v, err)
	}
	w.clock.Advance(time.Minute)
	v, err = w.svc.SetCustomerNews(w.owner(), custA, false)
	if err != nil || v.Subscribed || len(v.History) != 1 || v.History[0].CloseSource != campaigns.CloseStaff ||
		v.History[0].ClosedBy == nil || v.History[0].ClosedBy.Name != "Ana" {
		t.Fatalf("stopped = %+v, %v", v, err)
	}
	if v, err = w.svc.SetCustomerNews(w.staff(), custA, false); err != nil || len(v.History) != 1 {
		t.Errorf("idempotent stop: %+v, %v", v, err)
	}
	w.clock.Advance(time.Minute)
	if v, err = w.svc.SetCustomerNews(w.staff(), custA, true); err != nil || !v.Subscribed || len(v.History) != 2 || !v.History[0].ClosedAt.IsZero() {
		t.Errorf("a new yes is a new line: %+v, %v", v, err)
	}
	if _, err := w.svc.CustomerNews(w.viewer(), shared.CustomerID{0x99}); !errors.Is(err, appcampaigns.ErrPersonNotFound) {
		t.Errorf("unknown customer: %v", err)
	}
	if _, err := w.svc.SetCustomerNews(w.staff(), shared.CustomerID{0x99}, true); !errors.Is(err, appcampaigns.ErrPersonNotFound) {
		t.Errorf("unknown customer: %v", err)
	}
}

func TestLeadNews(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	v, err := w.svc.SetLeadNews(w.staff(), leadA, true)
	if err != nil || !v.Subscribed {
		t.Fatalf("lead = %+v, %v", v, err)
	}
	if v, err = w.svc.LeadNews(w.viewer(), leadA); err != nil || !v.Subscribed || len(v.History) != 1 {
		t.Errorf("read = %+v, %v", v, err)
	}
	if v, err = w.svc.LeadNews(w.viewer(), leadX); err != nil || v.Subscribed || v.History == nil || len(v.History) != 0 {
		t.Errorf("erased = %+v, %v", v, err)
	}
	if _, err := w.svc.SetLeadNews(w.staff(), leadX, true); !errors.Is(err, appcampaigns.ErrLeadErased) {
		t.Errorf("erased set: %v", err)
	}
	for _, f := range []func() error{
		func() error { _, err := w.svc.LeadNews(w.viewer(), shared.ID{0x99}); return err },
		func() error { _, err := w.svc.SetLeadNews(w.staff(), shared.ID{0x99}, true); return err },
	} {
		if err := f(); !errors.Is(err, appcampaigns.ErrPersonNotFound) {
			t.Errorf("unknown lead: %v", err)
		}
	}
}

func TestAsks(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	page := w.page(storeA)
	if _, err := w.svc.Asks(w.owner()); err == nil {
		t.Error("a staff scope asked")
	}
	if asks, err := w.svc.Asks(page); err != nil || asks {
		t.Fatalf("no account = %v, %v", asks, err)
	}
	w.connect(fake.SignupCloud)
	// The cached false stays until the page is dropped: connecting drops it.
	if asks, err := w.svc.Asks(page); err != nil || !asks {
		t.Errorf("connected = %v, %v", asks, err)
	}
	w.wa.Revoke()
	if err := w.svc.RefreshAccount(w.system(storeA)); err != nil {
		t.Fatal(err)
	}
	if asks, _ := w.svc.AsksNow(page); !asks {
		t.Error("needs_reconnect still asks")
	}
	w.cache.SetDown(true)
	if asks, err := w.svc.Asks(page); err != nil || !asks {
		t.Errorf("cache down = %v, %v", asks, err)
	}
	w.cache.SetDown(false)
	if err := w.svc.Disconnect(w.owner()); err != nil {
		t.Fatal(err)
	}
	if asks, _ := w.svc.Asks(page); asks {
		t.Error("a disconnected store asks")
	}
	off := w.build(nil)
	if asks, err := off.Asks(page); err != nil || asks {
		t.Errorf("off = %v, %v", asks, err)
	}
	if asks, err := off.AsksNow(page); err != nil || asks {
		t.Errorf("off now = %v, %v", asks, err)
	}
}

func TestOpenFromOrder(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	page := w.page(storeA)
	in := appcampaigns.OrderConsent{Order: shared.OrderID{0x0d}, Number: 231, Phone: phoneMaria, At: start}
	place := func(in appcampaigns.OrderConsent) error {
		return w.tx.WithinTx(page, func(ctx context.Context) error { return w.svc.OpenFromOrder(ctx, in) })
	}
	if err := place(in); err != nil {
		t.Fatal(err)
	}
	if _, found := w.open(phoneMaria); found {
		t.Fatal("a store that does not ask opened an aceite")
	}
	w.connect(fake.SignupCloud)
	if err := place(in); err != nil {
		t.Fatal(err)
	}
	c, found := w.open(phoneMaria)
	if !found || c.Source() != campaigns.ConsentFinalizar || c.Order() != in.Order {
		t.Fatalf("aceite = %+v", c)
	}
	in.Order = shared.OrderID{0x0e}
	if err := place(in); err != nil {
		t.Errorf("an open aceite: %v", err)
	}
	v, _ := w.svc.CustomerNews(w.viewer(), custA)
	if len(v.History) != 1 || v.History[0].Order == nil || v.History[0].Order.Number != 231 {
		t.Errorf("history = %+v", v.History)
	}
	if err := w.svc.OpenFromOrder(w.owner(), in); err == nil {
		t.Error("a staff scope opened a finalizar aceite")
	}
	in.Phone = "bad"
	if err := place(in); !errors.Is(err, campaigns.ErrInvalidPhone) {
		t.Errorf("bad phone: %v", err)
	}
}

func TestLeadFormAndErasure(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	sys := w.system(storeA)
	at := start.Add(-time.Hour)
	w.inTx(sys, func(ctx context.Context) error { return w.svc.OpenFromLeadForm(ctx, phoneLead, leadA, at) })
	c, found := w.open(phoneLead)
	if !found || c.Source() != campaigns.ConsentLeadForm || c.Lead() != leadA || c.GivenAt() != at {
		t.Fatalf("aceite = %+v", c)
	}
	w.inTx(sys, func(ctx context.Context) error { return w.svc.OpenFromLeadForm(ctx, phoneLead, leadA, start) })
	if v, _ := w.svc.LeadNews(w.viewer(), leadA); len(v.History) != 1 {
		t.Errorf("a second form opened another: %+v", v.History)
	}
	if err := w.svc.OpenFromLeadForm(context.Background(), phoneLead, leadA, at); !errors.Is(err, shared.ErrForbidden) {
		t.Errorf("no scope: %v", err)
	}
	if err := w.tx.WithinTx(sys, func(ctx context.Context) error { return w.svc.OpenFromLeadForm(ctx, "x", leadA, at) }); err == nil {
		t.Error("a bad phone opened an aceite")
	}
	// The erasure closes it, even with a time before the yes.
	w.inTx(w.owner(), func(ctx context.Context) error { return w.svc.CloseErased(ctx, phoneLead, ana, at.Add(-time.Hour)) })
	if _, found := w.open(phoneLead); found {
		t.Fatal("the erasure left the aceite open")
	}
	w.inTx(sys, func(ctx context.Context) error { return w.svc.CloseErased(ctx, phoneLead, shared.UserID{}, start) })
	v, _ := w.svc.LeadNews(w.viewer(), leadA)
	if len(v.History) != 1 || v.History[0].CloseSource != campaigns.CloseErased || v.History[0].ClosedBy == nil {
		t.Errorf("history = %+v", v.History)
	}
}

// The 12-month job closes only the aceite the Interessado's form gave; one
// the same person gave since as a customer stays (ADR 0043, phase 5).
func TestCloseErased_JobLeavesOtherSources(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	if _, err := w.svc.SetLeadNews(w.staff(), leadA, true); err != nil {
		t.Fatal(err)
	}
	w.inTx(w.system(storeA), func(ctx context.Context) error {
		return w.svc.CloseErased(ctx, phoneLead, shared.UserID{}, start)
	})
	if c, found := w.open(phoneLead); !found || c.Source() != campaigns.ConsentStaff {
		t.Errorf("the job closed a staff aceite: %+v, %v", c, found)
	}
	w.inTx(w.owner(), func(ctx context.Context) error { return w.svc.CloseErased(ctx, phoneLead, ana, start) })
	if _, found := w.open(phoneLead); found {
		t.Error("\"Apagar dados\" left the aceite open")
	}
}
