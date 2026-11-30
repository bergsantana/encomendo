package order_test

import (
	"slices"
	"testing"

	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
)

// waiting is a staff order sent to the customer, so it waits for its sinal.
func (h *harness) waiting(t *testing.T) apporder.View {
	t.Helper()
	v := h.create(h.staff(t), t, func(in *apporder.CreateInput) { in.SendToCustomer = true }).Order
	if v.Status.Key != "awaiting_deposit" {
		t.Fatalf("sent order at %q, want awaiting_deposit", v.Status.Key)
	}
	return v
}

func TestRecordPayment_TheSinalMovesTheOrderAndPublishesTheMove(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	v := h.waiting(t)
	paid := h.pay(h.staff(t), t, v, order.PaymentDeposit, 50_000)
	if paid.Status.Key != "purchasing" {
		t.Errorf("after the sinal: status %q, want purchasing", paid.Status.Key)
	}
	want := []string{"order.created", "order.advanced", "order.payment_recorded", "order.deposit_confirmed", "order.advanced"}
	if got := h.events.Names(); !slices.Equal(got, want) {
		t.Errorf("events = %v, want %v", got, want)
	}
	last, ok := h.events.Published()[len(want)-1].(order.Advanced)
	if !ok || last.From != "awaiting_deposit" || last.To != "purchasing" || last.Phase != "sourcing" {
		t.Errorf("last event = %#v, want the move from awaiting_deposit to purchasing", h.events.Published()[len(want)-1])
	}
}

func TestRelease_MovesTheOrderAndPublishesTheMove(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	v := h.waiting(t)
	out, err := h.svc.Release(h.owner(t), apporder.VersionInput{Order: v.ID, Version: v.Version})
	if err != nil {
		t.Fatal(err)
	}
	if out.Status.Key != "purchasing" {
		t.Errorf("after the release: status %q, want purchasing", out.Status.Key)
	}
	want := []string{"order.created", "order.advanced", "order.released", "order.advanced"}
	if got := h.events.Names(); !slices.Equal(got, want) {
		t.Errorf("events = %v, want %v", got, want)
	}
}

func TestCreate_TheEventCarriesTheOrigin(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.create(h.staff(t), t, nil)
	created, ok := h.events.Published()[0].(order.Created)
	if !ok || created.Origin != order.OriginAdmin {
		t.Errorf("first event = %#v, want order.created with origin admin", h.events.Published()[0])
	}
}

func TestStorefrontPlace_TheEventCarriesTheStoreOrigin(t *testing.T) {
	t.Parallel()
	h := storeHarness(t)
	h.place(h.page(), t, nil)
	var created []order.Created
	for _, e := range h.events.Published() {
		if c, ok := e.(order.Created); ok {
			created = append(created, c)
		}
	}
	if len(created) != 1 || created[0].Origin != order.OriginStore {
		t.Errorf("created events = %+v, want one with origin store", created)
	}
}
