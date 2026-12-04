package order_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
	"github.com/bergsantana/encomendo/backend/internal/domain/workflow"
)

// The "Enviado" phase (ADR 0041) through the use cases: the system's moves
// on a post and a delivery, the staff guards with the tracking read through
// the port, the typed code that ships, the moves of the view and Hoje.

// carrierHarness is a harness with a Melhor Envio option on offer.
func carrierHarness(t *testing.T) (*harness, shipping.Option, shipping.TrackingRef) {
	t.Helper()
	h := newHarness(t)
	sedex := h.meOption(t, "3", shipping.CarrierCorreios, "SEDEX", 2_500, 2)
	h.offer(t, shipping.ProviderOK, sedex)
	ref, err := shipping.NewTrackingRef("correios", "", "AA123456789BR")
	if err != nil {
		t.Fatal(err)
	}
	return h, sedex, ref
}

// paidReady is a carrier order in Pronto with its balance paid.
func (h *harness) paidReady(t *testing.T, opt shipping.Option) apporder.View {
	t.Helper()
	v := h.readyForDelivery(t, opt)
	return h.payBy(h.staff(t), t, v, order.PaymentBalance, v.BalanceDue.Cents(), order.MethodPix)
}

func (h *harness) get(ctx context.Context, t *testing.T, id shared.OrderID) apporder.View {
	t.Helper()
	v, err := h.svc.Get(ctx, id)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	return v
}

func historyKinds(t *testing.T, h *harness, id shared.OrderID, kind order.HistoryKind) []apporder.HistoryView {
	t.Helper()
	page, err := h.svc.History(h.staff(t), id, shared.PageRequest{})
	if err != nil {
		t.Fatal(err)
	}
	var out []apporder.HistoryView
	for _, e := range page.Items {
		if e.Kind == kind {
			out = append(out, e)
		}
	}
	return out
}

func moveKeys(v apporder.View) []string {
	var out []string
	for _, m := range v.Moves {
		out = append(out, m.Key)
	}
	return out
}

func TestSystem_ShipByCarrierThenDeliverByCarrier(t *testing.T) {
	t.Parallel()
	h, sedex, ref := carrierHarness(t)
	sys, ctx := h.orderSystem(t), asSystem(t, h.store)

	// The post ships the order with its balance still open, as "O sistema".
	v := h.readyForDelivery(t, sedex)
	before := len(h.events.Names())
	if err := sys.ShipByCarrier(ctx, h.store, v.ID, ref, true); err != nil {
		t.Fatal(err)
	}
	shipped := h.get(h.staff(t), t, v.ID)
	if shipped.Status.Phase != workflow.PhaseShipped || shipped.CarrierPostedAt != nil {
		t.Fatalf("after the post: status %+v, posted %v", shipped.Status, shipped.CarrierPostedAt)
	}
	if ev := h.newEvents(before); !slices.Contains(ev, "order.advanced") {
		t.Errorf("events = %v, want order.advanced", ev)
	}
	if e := historyKinds(t, h, v.ID, order.HistoryStatus); e[0].By != nil || e[0].TrackingCode != "AA123456789BR" || e[0].To.Phase != workflow.PhaseShipped {
		t.Errorf("history = %+v, want the system's move to shipped with the code", e[0])
	}
	// A redelivered post changes nothing.
	again := len(h.events.Names())
	if err := sys.ShipByCarrier(ctx, h.store, v.ID, ref, true); err != nil || len(h.newEvents(again)) != 0 {
		t.Errorf("redelivered post: %v, events %v", err, h.newEvents(again))
	}

	// Delivered with the balance open: the order stays, noted for Hoje.
	if err := sys.DeliverByCarrier(ctx, h.store, v.ID, ref); err != nil {
		t.Fatal(err)
	}
	if got := h.get(h.staff(t), t, v.ID); got.Status.Phase != workflow.PhaseShipped || len(historyKinds(t, h, v.ID, order.HistoryCarrierDelivered)) != 1 {
		t.Fatalf("delivered with the balance open: status %+v", got.Status)
	}
	if n := needOf(h.needs(t), apporder.NeedCarrierDelivered, v.ID); n == nil || n.Days != 0 {
		t.Errorf("needs = %+v, want carrier_delivered for the order", h.needs(t).NeedsYou)
	}
	if err := sys.DeliverByCarrier(ctx, h.store, v.ID, ref); err != nil || len(historyKinds(t, h, v.ID, order.HistoryCarrierDelivered)) != 1 {
		t.Errorf("a second delivery: %v, wrote a second note", err)
	}

	// Paid, a second delivery event hands it over as the system.
	shipped = h.get(h.staff(t), t, v.ID)
	h.payBy(h.staff(t), t, shipped, order.PaymentBalance, shipped.BalanceDue.Cents(), order.MethodPix)
	if err := sys.DeliverByCarrier(ctx, h.store, v.ID, ref); err != nil {
		t.Fatal(err)
	}
	done := h.get(h.staff(t), t, v.ID)
	if done.Status.Phase != workflow.PhaseHandedOver {
		t.Fatalf("after the delivery: %+v", done.Status)
	}
	last := historyKinds(t, h, v.ID, order.HistoryStatus)[0]
	if last.By != nil || last.Handover != order.HandoverDelivery || last.WithoutTracking || last.TrackingCode != "AA123456789BR" {
		t.Errorf("hand-over entry = %+v", last)
	}
	if needOf(h.needs(t), apporder.NeedCarrierDelivered, v.ID) != nil {
		t.Error("a handed-over order is still in Hoje")
	}
}

func needOf(v apporder.TodayView, kind apporder.NeedKind, id shared.OrderID) *apporder.NeedView {
	for i := range v.NeedsYou {
		if v.NeedsYou[i].Kind == kind && v.NeedsYou[i].Order.ID == id {
			return &v.NeedsYou[i]
		}
	}
	return nil
}

// An unconfirmed post only notes the order, once; a pickup is left alone;
// only the store's own system principal moves anything.
func TestSystem_CarrierMoves_UnconfirmedPickupAndForeignCallers(t *testing.T) {
	t.Parallel()
	h, sedex, ref := carrierHarness(t)
	sys, ctx := h.orderSystem(t), asSystem(t, h.store)

	ready := h.paidReady(t, sedex)
	before := len(h.events.Names())
	if err := sys.ShipByCarrier(ctx, h.store, ready.ID, ref, false); err != nil {
		t.Fatal(err)
	}
	got := h.get(h.staff(t), t, ready.ID)
	if got.Status.Key != ready.Status.Key || got.CarrierPostedAt == nil || slices.Contains(h.newEvents(before), "order.advanced") {
		t.Fatalf("an unconfirmed post: status %+v posted %v events %v", got.Status, got.CarrierPostedAt, h.newEvents(before))
	}
	if n := needOf(h.needs(t), apporder.NeedCarrierPosted, ready.ID); n == nil {
		t.Errorf("needs = %+v, want carrier_posted", h.needs(t).NeedsYou)
	}
	again := len(h.events.Names())
	if err := sys.ShipByCarrier(ctx, h.store, ready.ID, ref, false); err != nil || len(h.newEvents(again)) != 0 ||
		len(historyKinds(t, h, ready.ID, order.HistoryCarrierPosted)) != 1 {
		t.Errorf("a second unconfirmed post: %v, events %v", err, h.newEvents(again))
	}
	// The confirmed post that follows still ships it, and Hoje lets it go.
	if err := sys.ShipByCarrier(ctx, h.store, ready.ID, ref, true); err != nil {
		t.Fatal(err)
	}
	if got := h.get(h.staff(t), t, ready.ID); got.Status.Phase != workflow.PhaseShipped || needOf(h.needs(t), apporder.NeedCarrierPosted, ready.ID) != nil {
		t.Errorf("after the confirmed post: %+v, needs %+v", got.Status, h.needs(t).NeedsYou)
	}

	pickup := h.released(h.staff(t), t, nil)
	for name, call := range map[string]func() error{
		"ship":    func() error { return sys.ShipByCarrier(ctx, h.store, pickup.ID, ref, true) },
		"note":    func() error { return sys.ShipByCarrier(ctx, h.store, pickup.ID, ref, false) },
		"deliver": func() error { return sys.DeliverByCarrier(ctx, h.store, pickup.ID, ref) },
	} {
		if err := call(); err != nil {
			t.Errorf("%s a pickup: %v", name, err)
		}
	}
	other := asSystem(t, shared.TenantID(h.ids.NewID()))
	for name, call := range map[string]func() error{
		"staff ships":         func() error { return sys.ShipByCarrier(h.staff(t), h.store, ready.ID, ref, true) },
		"staff delivers":      func() error { return sys.DeliverByCarrier(h.staff(t), h.store, ready.ID, ref) },
		"another store ships": func() error { return sys.ShipByCarrier(other, h.store, ready.ID, ref, true) },
		"another delivers":    func() error { return sys.DeliverByCarrier(other, h.store, ready.ID, ref) },
	} {
		if err := call(); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

// A Funcionário moves a carrier order to Enviado once it has a code, and
// hands it over only once the tracking says delivered; the owner and the
// admin may confirm it by hand, which the history marks (ADR 0041).
func TestAdvance_CarrierOrderGuardsWithTheTracking(t *testing.T) {
	t.Parallel()
	h, sedex, _ := carrierHarness(t)

	ready := h.paidReady(t, sedex)
	if _, err := h.svc.Advance(h.staff(t), apporder.AdvanceInput{Order: ready.ID, To: "shipped", Version: ready.Version}); appGuard(err) != order.GuardTrackingCodeMissing {
		t.Fatalf("to Enviado with no code: %v, want tracking_code_missing", err)
	}
	if slices.Contains(moveKeys(ready), "delivered") || !slices.Contains(moveKeys(ready), "shipped") {
		t.Errorf("the staff's moves %v: want Enviado and no hand-over", moveKeys(ready))
	}
	if admin := h.get(h.admin(t), t, ready.ID); !slices.Contains(moveKeys(admin), "delivered") {
		t.Errorf("the admin's moves %v: want the hand-over", moveKeys(admin))
	}

	label, err := h.svc.BuyLabel(h.admin(t), apporder.LabelInput{Order: ready.ID, RecipientDocument: validCPF, Idempotency: h.key()})
	if err != nil {
		t.Fatal(err)
	}
	id := label.Shipments[0].Record.ID
	h.shipping.SetShipmentState(id, shipping.StatePosted)
	shipped := h.advance(h.staff(t), t, h.get(h.staff(t), t, ready.ID), "shipped", nil)

	delivery := order.HandoverDelivery
	in := apporder.AdvanceInput{Order: shipped.ID, To: "delivered", Handover: &delivery, Version: shipped.Version}
	if _, err := h.svc.Advance(h.staff(t), in); appGuard(err) != order.GuardNotDelivered {
		t.Fatalf("a Funcionário's hand-over before the delivery: %v, want not_delivered", err)
	}
	h.shipping.SetShipmentState(id, shipping.StateDelivered)
	if v := h.get(h.staff(t), t, shipped.ID); !slices.Contains(moveKeys(v), "delivered") {
		t.Errorf("the staff's moves once delivered: %v", moveKeys(v))
	}
	if done, err := h.svc.Advance(h.staff(t), in); err != nil || done.Status.Phase != workflow.PhaseHandedOver {
		t.Fatalf("a Funcionário's hand-over once delivered: %v", err)
	}
	if e := historyKinds(t, h, shipped.ID, order.HistoryStatus)[0]; e.WithoutTracking {
		t.Errorf("a delivered hand-over is marked without tracking: %+v", e)
	}
}

func TestAdvance_AdminConfirmsACarrierDeliveryByHand(t *testing.T) {
	t.Parallel()
	h, sedex, _ := carrierHarness(t)
	v := h.paidReady(t, sedex)
	got, err := h.svc.AddTrackingCode(h.staff(t), apporder.TrackingCodeInput{
		Order: v.ID, Version: v.Version, Tracking: apporder.TrackingInput{Carrier: "correios", Code: "AA123456789BR"},
	})
	if err != nil {
		t.Fatal(err)
	}
	delivery := order.HandoverDelivery
	done, err := h.svc.Advance(h.admin(t), apporder.AdvanceInput{Order: v.ID, To: "delivered", Handover: &delivery, Version: got.Order.Version})
	if err != nil || done.Status.Phase != workflow.PhaseHandedOver {
		t.Fatalf("the admin's hand-over: %v", err)
	}
	if e := historyKinds(t, h, v.ID, order.HistoryStatus)[0]; !e.WithoutTracking || e.By == nil {
		t.Errorf("hand-over entry = %+v, want the admin's, without tracking", e)
	}
}

// "Informar código de rastreio" on a carrier order in Pronto ships it as the
// caller (answer 6); on any other order, and on an order not yet ready, it
// moves nothing.
func TestAddTrackingCode_ShipsACarrierOrderInReady(t *testing.T) {
	t.Parallel()
	h, sedex, _ := carrierHarness(t)
	code := apporder.TrackingInput{Carrier: "correios", Code: "AA123456789BR"}

	ready := h.readyForDelivery(t, sedex)
	before := len(h.events.Names())
	got, err := h.svc.AddTrackingCode(h.staff(t), apporder.TrackingCodeInput{Order: ready.ID, Version: ready.Version, Tracking: code})
	if err != nil {
		t.Fatal(err)
	}
	if got.Order.Status.Phase != workflow.PhaseShipped || !slices.Contains(h.newEvents(before), "order.advanced") {
		t.Fatalf("after the code: %+v, events %v", got.Order.Status, h.newEvents(before))
	}
	if e := historyKinds(t, h, ready.ID, order.HistoryStatus)[0]; e.By == nil || e.To.Phase != workflow.PhaseShipped {
		t.Errorf("status entry = %+v, want the caller's move to Enviado", e)
	}

	local := h.ruleOption(t, "Entrega local", 1_500, 1)
	h.offer(t, shipping.ProviderOK, local, sedex)
	table := h.readyForDelivery(t, local)
	got, err = h.svc.AddTrackingCode(h.staff(t), apporder.TrackingCodeInput{Order: table.ID, Version: table.Version, Tracking: code})
	if err != nil || got.Order.Status.Key != table.Status.Key {
		t.Errorf("a table frete order moved to %+v, %v", got.Order.Status, err)
	}
	if slices.Contains(moveKeys(got.Order), "shipped") {
		t.Errorf("a table frete order may move to Enviado: %v", moveKeys(got.Order))
	}
}

// A typed code gets no events: an order in Enviado for more than its
// frete's days + 5 asks staff to check (shipped_long); an undelivered label
// is listed until staff act.
func TestToday_ShippedLongAndUndelivered(t *testing.T) {
	t.Parallel()
	h, sedex, _ := carrierHarness(t)

	typed := h.readyForDelivery(t, sedex)
	if _, err := h.svc.AddTrackingCode(h.staff(t), apporder.TrackingCodeInput{
		Order: typed.ID, Version: typed.Version, Tracking: apporder.TrackingInput{Carrier: "correios", Code: "AA123456789BR"},
	}); err != nil {
		t.Fatal(err)
	}
	labelled := h.readyForDelivery(t, sedex)
	label, err := h.svc.BuyLabel(h.admin(t), apporder.LabelInput{Order: labelled.ID, RecipientDocument: validCPF, Idempotency: h.key()})
	if err != nil {
		t.Fatal(err)
	}
	h.shipping.SetShipmentState(label.Shipments[0].Record.ID, shipping.StatePosted)
	h.advance(h.staff(t), t, h.get(h.staff(t), t, labelled.ID), "shipped", nil)

	// SEDEX takes 2 days: 7 days in Enviado are fine, the 8th is not.
	h.clock.Advance(7 * 24 * time.Hour)
	if n := needOf(h.needs(t), apporder.NeedShippedLong, typed.ID); n != nil {
		t.Errorf("after 7 days: %+v", n)
	}
	h.clock.Advance(24 * time.Hour)
	if n := needOf(h.needs(t), apporder.NeedShippedLong, typed.ID); n == nil || n.Days != 8 {
		t.Errorf("after 8 days: needs %+v, want shipped_long of 8 days", h.needs(t).NeedsYou)
	}
	if n := needOf(h.needs(t), apporder.NeedShippedLong, labelled.ID); n != nil {
		t.Error("a label's order is shipped_long: its events will tell")
	}

	h.shipping.SetShipmentState(label.Shipments[0].Record.ID, shipping.StateUndelivered)
	if n := needOf(h.needs(t), apporder.NeedCarrierUndelivered, labelled.ID); n == nil {
		t.Errorf("needs = %+v, want carrier_undelivered", h.needs(t).NeedsYou)
	}
}

// The stock an order holds leaves the shelf with it when it is shipped, and
// a cancel afterwards puts nothing back: a returned package is an "Entrada"
// by hand (ADR 0041).
func TestStock_ConsumedWhenACarrierOrderIsShipped(t *testing.T) {
	t.Parallel()
	h, id := stockHarness(t, 5)
	sedex := h.meOption(t, "3", shipping.CarrierCorreios, "SEDEX", 2_500, 2)
	h.offer(t, shipping.ProviderOK, sedex)
	p := h.pkg(t)
	h.catalog.SetPackage(id, &p)
	v := h.create(h.owner(t), t, func(in *apporder.CreateInput) {
		in.Lines = []apporder.LineRequest{{Item: id, Quantity: 2}}
		in.Terms = h.toTerms(sedex.ID, sedex.Price.Cents())
	}).Order
	v = h.pay(h.staff(t), t, v, order.PaymentDeposit, v.DepositDue.Cents())
	item := itemView(t, v).ID
	if _, held := h.stock.Held(item); !held {
		t.Fatal("the deposit held no stock")
	}
	v = h.walk(h.staff(t), t, v, "assembling", "ready")
	if consumed, _ := h.stock.Consumed(item); consumed != 0 {
		t.Fatalf("consumed %d in Pronto, want none", consumed)
	}
	got, err := h.svc.AddTrackingCode(h.staff(t), apporder.TrackingCodeInput{
		Order: v.ID, Version: v.Version, Tracking: apporder.TrackingInput{Carrier: "correios", Code: "AA123456789BR"},
	})
	if err != nil || got.Order.Status.Phase != workflow.PhaseShipped {
		t.Fatalf("the typed code: %+v, %v", got.Order.Status, err)
	}
	if consumed, _ := h.stock.Consumed(item); consumed != 2 {
		t.Errorf("consumed %d once shipped, want 2", consumed)
	}
	if _, held := h.stock.Held(item); held {
		t.Error("a shipped order still holds stock")
	}
	if _, err := h.svc.Cancel(h.owner(t), apporder.CancelInput{Order: v.ID, Reason: "Pacote devolvido", Version: got.Order.Version}); err != nil {
		t.Fatal(err)
	}
	if consumed, _ := h.stock.Consumed(item); consumed != 2 {
		t.Errorf("consumed %d after the cancel, want the 2 that left", consumed)
	}
}

// appGuard returns the guard of a guard error, "" for any other error.
func appGuard(err error) order.Guard {
	var ge *order.GuardError
	if errors.As(err, &ge) {
		return ge.Guard
	}
	return ""
}

// The client's steps show "Enviado" only for an order that passes through
// it (ADR 0041), and its client label once it is there.
func TestClientView_StepsShowEnviadoOnlyForACarrierOrder(t *testing.T) {
	t.Parallel()
	h, sedex, ref := carrierHarness(t)
	labels := func(v apporder.ClientOrderView) []string {
		var out []string
		for _, s := range v.Steps {
			out = append(out, s.Label)
		}
		return out
	}
	carrier := h.readyForDelivery(t, sedex)
	if got := labels(h.clientView(t, carrier.ID)); !slices.Contains(got, "Enviado") {
		t.Errorf("a carrier order's steps = %v, want Enviado", got)
	}
	if err := h.orderSystem(t).ShipByCarrier(asSystem(t, h.store), h.store, carrier.ID, ref, true); err != nil {
		t.Fatal(err)
	}
	for _, s := range h.clientView(t, carrier.ID).Steps {
		if s.State == apporder.StepCurrent && s.Label != "Enviado" {
			t.Errorf("the current step of a shipped order = %q, want Enviado", s.Label)
		}
	}
	pickup := h.released(h.staff(t), t, nil)
	if got := labels(h.clientView(t, pickup.ID)); slices.Contains(got, "Enviado") {
		t.Errorf("a pickup's steps = %v, want no Enviado", got)
	}
}

// A tracking the shipping context cannot read fails the move and the view:
// a guard never decides on facts it could not read.
func TestAdvance_ATrackingErrorFailsTheMove(t *testing.T) {
	t.Parallel()
	h, sedex, _ := carrierHarness(t)
	v := h.paidReady(t, sedex)
	h.shipping.TrackingErr = errors.New("boom")
	if _, err := h.svc.Advance(h.staff(t), apporder.AdvanceInput{Order: v.ID, To: "shipped", Version: v.Version}); !errors.Is(err, h.shipping.TrackingErr) {
		t.Errorf("Advance = %v, want the tracking error", err)
	}
	if _, err := h.svc.Get(h.staff(t), v.ID); !errors.Is(err, h.shipping.TrackingErr) {
		t.Errorf("a Funcionário's view = %v, want the tracking error", err)
	}
	if _, err := h.svc.Get(h.admin(t), v.ID); err != nil {
		t.Errorf("the admin's view reads no tracking: %v", err)
	}
}
