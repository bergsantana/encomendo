package shippingports

import (
	"context"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
)

// ShipmentCases are the contract of Shipments and of ClientReads.
var ShipmentCases = []reposCase{
	{"a typed shipment round-trips", shipmentTyped},
	{"a label round-trips through its steps, and each save raises the version", shipmentLabelSteps},
	{"a stale shipment is a version conflict", shipmentStale},
	{"ByOrder lists an order's shipments, LiveLabels the live labels by volume", shipmentLists},
	{"an order has one live label per volume", shipmentOneLivePerVolume},
	{"Open lists the generated and posted labels only", shipmentOpen},
	{"only a typed shipment is deleted", shipmentDelete},
	{"a lease is kept", shipmentLease},
	{"an unconfirmed post is kept until it is confirmed", shipmentPostUnconfirmed},
	{"a store sees its own shipments only", shipmentIsolation},
	{"the store page and a call outside a transaction are refused", shipmentScopes},
	{"the client view hides unposted and cancelled labels and every internal field", shipmentClientView},
	{"a client sees only the shipments of an order of their account", shipmentClientScope},
}

func (h Harness) newTyped(t *testing.T, s Store, order shared.OrderID, code string) *shipping.Shipment {
	t.Helper()
	ref, err := shipping.NewTrackingRef("correios", "", code)
	if err != nil {
		t.Fatal(err)
	}
	sh, err := shipping.NewTyped(s.Tenant, shared.ShipmentID(h.NewID()), order, ref, s.User, h.Now())
	if err != nil {
		t.Fatal(err)
	}
	h.must(t, s.Staff(), func(ctx context.Context) error { return h.Shipments.Insert(ctx, sh) })
	return sh
}

func shipmentTyped(t *testing.T, h Harness) {
	s := h.NewStore(t)
	order := h.NewOrder(t, s.Tenant)
	want := h.newTyped(t, s, order, "AA123456789BR")
	got := h.byID(t, s, want.ID())
	if got.Kind() != shipping.ShipmentTyped || got.State() != shipping.StatePosted || got.Ref() != want.Ref() ||
		got.Order() != order || got.Version() != 1 || got.CreatedBy() != s.User || !got.PostedAt().Equal(want.PostedAt()) {
		t.Errorf("typed shipment = %+v, want %+v", got.Record(), want.Record())
	}
}

func shipmentLabelSteps(t *testing.T, h Harness) {
	s := h.NewStore(t)
	order := h.NewOrder(t, s.Tenant)
	sh := h.newLabel(t, s, order, 1)
	providerID := h.advance(t, s, sh.ID(), shipping.StateGenerated)
	got := h.byID(t, s, sh.ID())
	cost, ok := got.LabelCost()
	if got.State() != shipping.StateGenerated || got.ProviderOrderID() != providerID || got.Protocol() != "ORD-1" || !ok || cost.Cents() != 1500 {
		t.Errorf("label = %+v", got.Record())
	}
	if got.Version() != 4 { // inserted at 1, then cart, paid and generated
		t.Errorf("version = %d, want 4", got.Version())
	}
	if got.Service() != "1" || got.ServiceName() != "PAC" || got.Ref().Carrier() != shipping.CarrierCorreios || got.Volume() != 1 || got.Volumes() != 1 {
		t.Errorf("label identity = %+v", got.Record())
	}
}

func shipmentStale(t *testing.T, h Harness) {
	s := h.NewStore(t)
	sh := h.newLabel(t, s, h.NewOrder(t, s.Tenant), 1)
	stale := h.byID(t, s, sh.ID())
	h.advance(t, s, sh.ID(), shipping.StateCart)
	if err := stale.InCart("ME-x", "p", brl(t, 100)); err != nil {
		t.Fatal(err)
	}
	if err := h.in(s.Staff(), func(ctx context.Context) error { return h.Shipments.Update(ctx, stale) }); !isConflict(err) {
		t.Errorf("a stale update = %v, want a version conflict", err)
	}
	ghost := h.byID(t, s, sh.ID())
	h.must(t, s.Staff(), func(ctx context.Context) error {
		return h.Shipments.Delete(ctx, h.newTyped(t, s, h.NewOrder(t, s.Tenant), "AA123456789BR").ID())
	})
	_ = ghost
}

func shipmentLists(t *testing.T, h Harness) {
	s := h.NewStore(t)
	order, other := h.NewOrder(t, s.Tenant), h.NewOrder(t, s.Tenant)
	v2 := h.newLabel(t, s, order, 2)
	v1 := h.newLabel(t, s, order, 1)
	cancelled := h.newLabel(t, s, other, 1)
	h.newTyped(t, s, order, "BB123456789BR")
	h.must(t, s.Staff(), func(ctx context.Context) error {
		sh, err := h.Shipments.ByID(ctx, cancelled.ID())
		if err != nil {
			return err
		}
		if err := sh.Cancel(h.Now()); err != nil {
			return err
		}
		return h.Shipments.Update(ctx, sh)
	})
	h.must(t, s.Staff(), func(ctx context.Context) error {
		all, err := h.Shipments.ByOrder(ctx, order)
		if err != nil {
			return err
		}
		if len(all) != 3 {
			t.Errorf("ByOrder = %d shipments, want 3", len(all))
		}
		live, err := h.Shipments.LiveLabels(ctx, order)
		if err != nil {
			return err
		}
		if len(live) != 2 || live[0].ID() != v1.ID() || live[1].ID() != v2.ID() {
			t.Errorf("LiveLabels = %v, want volumes 1 then 2 and no typed code", ids(live))
		}
		none, err := h.Shipments.LiveLabels(ctx, other)
		if err != nil || len(none) != 0 {
			t.Errorf("LiveLabels of an order with a cancelled label = %v, %v", ids(none), err)
		}
		return nil
	})
}

func ids(list []*shipping.Shipment) []shared.ShipmentID {
	out := make([]shared.ShipmentID, len(list))
	for i, s := range list {
		out[i] = s.ID()
	}
	return out
}

func shipmentOneLivePerVolume(t *testing.T, h Harness) {
	s := h.NewStore(t)
	order := h.NewOrder(t, s.Tenant)
	first := h.newLabel(t, s, order, 1)
	opt := labelOption(t)
	dup, err := shipping.NewLabel(s.Tenant, shared.ShipmentID(h.NewID()), order, opt, shipping.LabelPlan{Volume: 1, Volumes: opt.Packed}, s.User, h.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := h.in(s.Staff(), func(ctx context.Context) error { return h.Shipments.Insert(ctx, dup) }); err == nil || !isConflict(err) {
		t.Errorf("a second live label for volume 1 = %v, want shipping.ErrShipmentBusy", err)
	}
	h.must(t, s.Staff(), func(ctx context.Context) error {
		sh, err := h.Shipments.ByID(ctx, first.ID())
		if err != nil {
			return err
		}
		if err := sh.Cancel(h.Now()); err != nil {
			return err
		}
		return h.Shipments.Update(ctx, sh)
	})
	h.must(t, s.Staff(), func(ctx context.Context) error { return h.Shipments.Insert(ctx, dup) })
	h.newLabel(t, s, order, 2) // another volume is no clash
	again := h.sameID(t, s, order)
	if err := h.in(s.Staff(), func(ctx context.Context) error { return h.Shipments.Insert(ctx, again) }); err == nil {
		t.Error("inserting a shipment with an existing id succeeded")
	}
}

// sameID returns a typed shipment with the id of an existing shipment.
func (h Harness) sameID(t *testing.T, s Store, order shared.OrderID) *shipping.Shipment {
	t.Helper()
	existing := h.newTyped(t, s, order, "CC123456789BR")
	ref, _ := shipping.NewTrackingRef("correios", "", "DD123456789BR")
	sh, err := shipping.NewTyped(s.Tenant, existing.ID(), order, ref, s.User, h.Now())
	if err != nil {
		t.Fatal(err)
	}
	return sh
}

func shipmentOpen(t *testing.T, h Harness) {
	s := h.NewStore(t)
	order := h.NewOrder(t, s.Tenant)
	draft := h.newLabel(t, s, order, 1)
	paid := h.newLabel(t, s, order, 2)
	h.advance(t, s, paid.ID(), shipping.StatePaid)
	gen := h.newLabel(t, s, order, 3)
	h.advance(t, s, gen.ID(), shipping.StateGenerated)
	posted := h.newLabel(t, s, order, 4)
	h.advance(t, s, posted.ID(), shipping.StateGenerated)
	// Only the worker's system scope stores a tracking event (0030).
	h.must(t, s.System(), func(ctx context.Context) error {
		sh, err := h.Shipments.ByID(ctx, posted.ID())
		if err != nil {
			return err
		}
		e, _ := shipping.NewTrackingEvent(shipping.EventPosted, h.Now(), shipping.SourcePoll, "")
		if _, err := sh.ApplyEvent(e); err != nil {
			return err
		}
		return h.Shipments.Update(ctx, sh)
	})
	h.newTyped(t, s, order, "EE123456789BR")
	h.must(t, s.System(), func(ctx context.Context) error {
		open, err := h.Shipments.Open(ctx)
		if err != nil {
			return err
		}
		got := map[shared.ShipmentID]bool{}
		for _, sh := range open {
			got[sh.ID()] = true
		}
		if len(open) != 2 || !got[gen.ID()] || !got[posted.ID()] || got[draft.ID()] || got[paid.ID()] {
			t.Errorf("Open = %v, want the generated and the posted label only", ids(open))
		}
		return nil
	})
}

func shipmentDelete(t *testing.T, h Harness) {
	s := h.NewStore(t)
	order := h.NewOrder(t, s.Tenant)
	typed := h.newTyped(t, s, order, "AA123456789BR")
	label := h.newLabel(t, s, order, 1)
	h.must(t, s.Staff(), func(ctx context.Context) error { return h.Shipments.Delete(ctx, typed.ID()) })
	err := h.in(s.Staff(), func(ctx context.Context) error { return h.Shipments.Delete(ctx, typed.ID()) })
	if !isNotFound(err) {
		t.Errorf("deleting twice = %v, want not found", err)
	}
	err = h.in(s.Staff(), func(ctx context.Context) error { return h.Shipments.Delete(ctx, label.ID()) })
	if err == nil {
		t.Error("a label was deleted")
	}
	if got := h.byID(t, s, label.ID()); got.State() != shipping.StateDraft {
		t.Errorf("the label changed to %s", got.State())
	}
}

func shipmentLease(t *testing.T, h Harness) {
	s := h.NewStore(t)
	sh := h.newLabel(t, s, h.NewOrder(t, s.Tenant), 1)
	now := h.Now()
	until := now.Add(2 * time.Minute)
	h.must(t, s.Staff(), func(ctx context.Context) error {
		got, err := h.Shipments.ByID(ctx, sh.ID())
		if err != nil {
			return err
		}
		if err := got.Lease(now, 2*time.Minute); err != nil {
			return err
		}
		return h.Shipments.Update(ctx, got)
	})
	got := h.byID(t, s, sh.ID())
	if !got.LeaseUntil().Equal(until) {
		t.Errorf("lease until %v, want %v", got.LeaseUntil(), until)
	}
	if err := got.Lease(now, time.Minute); err == nil {
		t.Error("a leased shipment was leased again")
	}
}

func shipmentPostUnconfirmed(t *testing.T, h Harness) {
	s := h.NewStore(t)
	sh := h.newLabel(t, s, h.NewOrder(t, s.Tenant), 1)
	h.advance(t, s, sh.ID(), shipping.StateGenerated)
	h.must(t, s.System(), func(ctx context.Context) error {
		got, err := h.Shipments.ByID(ctx, sh.ID())
		if err != nil {
			return err
		}
		e, err := shipping.NewTrackingEvent(shipping.EventPosted, h.Now(), shipping.SourceWebhook, "AA123456789BR")
		if err != nil {
			return err
		}
		if _, err := got.ApplyEvent(e); err != nil {
			return err
		}
		if err := got.NoteUnconfirmedPost(); err != nil {
			return err
		}
		return h.Shipments.Update(ctx, got)
	})
	if got := h.byID(t, s, sh.ID()); !got.PostUnconfirmed() || got.State() != shipping.StatePosted || !got.Record().PostUnconfirmed {
		t.Fatalf("after the unconfirmed post: %+v", got.Record())
	}
	h.must(t, s.System(), func(ctx context.Context) error {
		open, err := h.Shipments.Open(ctx)
		if err != nil || len(open) != 1 || !open[0].PostUnconfirmed() {
			t.Errorf("Open = %d shipments, %v; want the posted one, still unconfirmed", len(open), err)
		}
		got, err := h.Shipments.ByID(ctx, sh.ID())
		if err != nil {
			return err
		}
		if !got.ConfirmPost() {
			t.Error("ConfirmPost found nothing to confirm")
		}
		return h.Shipments.Update(ctx, got)
	})
	if got := h.byID(t, s, sh.ID()); got.PostUnconfirmed() {
		t.Errorf("the mark survived its confirmation: %+v", got.Record())
	}
}

func shipmentIsolation(t *testing.T, h Harness) {
	a, b := h.NewStore(t), h.NewStore(t)
	order := h.NewOrder(t, a.Tenant)
	sh := h.newTyped(t, a, order, "AA123456789BR")
	err := h.in(b.Staff(), func(ctx context.Context) error { _, err := h.Shipments.ByID(ctx, sh.ID()); return err })
	if !isNotFound(err) {
		t.Errorf("store B read store A's shipment: %v", err)
	}
	h.must(t, b.Staff(), func(ctx context.Context) error {
		list, err := h.Shipments.ByOrder(ctx, order)
		if len(list) != 0 {
			t.Errorf("store B lists %d shipments of store A's order", len(list))
		}
		return err
	})
	if err := h.in(b.Staff(), func(ctx context.Context) error { return h.Shipments.Delete(ctx, sh.ID()) }); !isNotFound(err) {
		t.Errorf("store B deleting store A's shipment = %v, want not found", err)
	}
	if got := h.byID(t, a, sh.ID()); got.ID() != sh.ID() {
		t.Error("the shipment is gone")
	}
}

func shipmentScopes(t *testing.T, h Harness) {
	s := h.NewStore(t)
	order := h.NewOrder(t, s.Tenant)
	sh := h.newTyped(t, s, order, "AA123456789BR")
	if err := h.in(s.Page(), func(ctx context.Context) error { _, err := h.Shipments.ByID(ctx, sh.ID()); return err }); err == nil {
		t.Error("the store page read a shipment of the table")
	}
	if err := h.in(s.Page(), func(ctx context.Context) error { _, err := h.Shipments.ByOrder(ctx, order); return err }); err == nil {
		t.Error("the store page listed the shipments of the table")
	}
	if _, err := h.Shipments.ByID(context.Background(), sh.ID()); err == nil {
		t.Error("ByID outside a transaction succeeded")
	}
}

// posted stores a posted label of the order with the code, through the
// domain's own steps.
func (h Harness) posted(t *testing.T, s Store, order shared.OrderID, volume int, code string) *shipping.Shipment {
	t.Helper()
	sh := h.newLabel(t, s, order, volume)
	h.advance(t, s, sh.ID(), shipping.StateGenerated)
	// Only the worker's system scope stores a tracking event (0030).
	h.must(t, s.System(), func(ctx context.Context) error {
		got, err := h.Shipments.ByID(ctx, sh.ID())
		if err != nil {
			return err
		}
		e, err := shipping.NewTrackingEvent(shipping.EventPosted, h.Now(), shipping.SourcePoll, code)
		if err != nil {
			return err
		}
		if _, err := got.ApplyEvent(e); err != nil {
			return err
		}
		return h.Shipments.Update(ctx, got)
	})
	return h.byID(t, s, sh.ID())
}

func shipmentClientView(t *testing.T, h Harness) {
	s := h.NewStore(t)
	order := h.NewOrder(t, s.Tenant)
	h.newLabel(t, s, order, 1)                                           // draft: hidden
	h.advance(t, s, h.newLabel(t, s, order, 2).ID(), shipping.StatePaid) // paid: hidden
	cancelled := h.newLabel(t, s, order, 3)
	h.must(t, s.Staff(), func(ctx context.Context) error {
		sh, err := h.Shipments.ByID(ctx, cancelled.ID())
		if err != nil {
			return err
		}
		if err := sh.Cancel(h.Now()); err != nil {
			return err
		}
		return h.Shipments.Update(ctx, sh)
	})
	posted := h.posted(t, s, order, 4, "AA123456789BR")
	h.must(t, s.Page(), func(ctx context.Context) error {
		got, err := h.ClientReads.ByOrder(ctx, order)
		if err != nil {
			return err
		}
		if len(got) != 1 {
			t.Fatalf("the store page sees %d shipments, want only the posted one", len(got))
		}
		c := got[0]
		if c.Code != "AA123456789BR" || c.CarrierName != "Correios" || c.Carrier != shipping.CarrierCorreios || c.ServiceName != "PAC" ||
			c.State != shipping.StatePosted || c.PostedAt.IsZero() || len(c.Events) != 1 || c.Events[0].Kind != shipping.EventPosted {
			t.Errorf("client shipment = %+v for %+v", c, posted.Record())
		}
		return nil
	})
	other := h.NewStore(t)
	h.must(t, other.Page(), func(ctx context.Context) error {
		got, err := h.ClientReads.ByOrder(ctx, order)
		if len(got) != 0 {
			t.Errorf("another store's page sees %d shipments", len(got))
		}
		return err
	})
}

func shipmentClientScope(t *testing.T, h Harness) {
	s := h.NewStore(t)
	order := h.NewOrder(t, s.Tenant)
	h.posted(t, s, order, 1, "AA123456789BR")
	account := h.LinkClient(t, s.Tenant, order)
	read := func(account shared.ClientAccountID) int {
		var n int
		h.must(t, scopeOfClient(account), func(ctx context.Context) error {
			got, err := h.ClientReads.ByOrder(ctx, order)
			n = len(got)
			return err
		})
		return n
	}
	if got := read(account); got != 1 {
		t.Errorf("the client sees %d shipments of their order, want 1", got)
	}
	if got := read(shared.ClientAccountID(h.NewID())); got != 0 {
		t.Errorf("another client sees %d shipments", got)
	}
	if err := h.in(s.Staff(), func(ctx context.Context) error { _, err := h.ClientReads.ByOrder(ctx, order); return err }); err == nil {
		t.Error("a staff scope read the client view")
	}
}
