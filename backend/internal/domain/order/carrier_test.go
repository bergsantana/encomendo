package order_test

import (
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
	"github.com/bergsantana/encomendo/backend/internal/domain/workflow"
	"github.com/bergsantana/encomendo/backend/internal/testkit"
)

// phaseKey returns the key of the first status of phase p in wf.
func phaseKey(t *testing.T, wf workflow.Workflow, p workflow.Phase) workflow.StatusKey {
	t.Helper()
	for _, st := range wf.Statuses() {
		if st.Phase == p {
			return st.Key
		}
	}
	t.Fatalf("%s v%d has no status of phase %s", wf.Key(), wf.Version(), p)
	return ""
}

// The kinds of delivery an order can have (ADR 0041 answer 1).
const (
	byCarrier = "carrier" // a Melhor Envio frete: the carrier order
	byTable   = "table"   // a frete from the store's Tabela
	byHand    = "typed"   // a frete typed by staff
)

// deliveryAt returns a delivery order (R$ 1.000,00 of items, R$ 10,00 of
// frete) of wf, its frete of kind, restored at key with the items arrived
// and the payments that paid is given: "all" pays everything, "deposit"
// only the sinal, "none" nothing.
func deliveryAt(t *testing.T, wf workflow.Workflow, kind string, key workflow.StatusKey, paid string) *order.Order {
	t.Helper()
	b := testkit.NewOrder().WithWorkflow(wf)
	switch kind {
	case byCarrier:
		b = b.WithCarrier(1_000)
	case byTable:
		b = b.WithShipping(1_000)
	default:
		b = b.WithFreight(1_000)
	}
	return restoreAt(t, b.Build(t), key, func(r *order.Record) {
		setItems(r, order.ItemReceived)
		switch paid {
		case "all":
			r.Payments = []order.PaymentRecord{payment(t, order.PaymentDeposit, 50_000), payment(t, order.PaymentBalance, 51_000)}
			r.ReleaseDate = date(t, "2026-12-01")
		case "deposit":
			r.Payments = []order.PaymentRecord{payment(t, order.PaymentDeposit, 50_000)}
			r.ReleaseDate = date(t, "2026-12-01")
		}
	})
}

func entriesOf(o *order.Order, kind order.HistoryKind) []order.HistoryEntry {
	var out []order.HistoryEntry
	for _, e := range o.PendingHistory() {
		if e.Kind == kind {
			out = append(out, e)
		}
	}
	return out
}

func lastStatusEntry(t *testing.T, o *order.Order) order.HistoryEntry {
	t.Helper()
	e := entriesOf(o, order.HistoryStatus)
	if len(e) == 0 {
		t.Fatal("no status entry")
	}
	return e[len(e)-1]
}

func name(wf workflow.Workflow) string { return fmt.Sprintf("%s v%d", wf.Key(), wf.Version()) }

func TestShipsByCarrier(t *testing.T) {
	t.Parallel()

	wf := testkit.Preset(t, testkit.PresetEncomendaMontagem)
	for kind, want := range map[string]bool{byCarrier: true, byTable: false, byHand: false} {
		if got := deliveryAt(t, wf, kind, "ready", "all").ShipsByCarrier(); got != want {
			t.Errorf("%s: ShipsByCarrier = %v, want %v", kind, got, want)
		}
	}
	if testkit.NewOrder().Build(t).ShipsByCarrier() {
		t.Error("a pickup ships by a carrier")
	}
}

// carrierMove is one row of TestAdvance_CarrierGuards.
type carrierMove struct {
	name   string
	kind   string
	to     workflow.Phase
	facts  order.CarrierFacts
	byHand bool
	paid   string
	guard  order.Guard // "" when allowed
	notApp bool        // ErrShippedNotApplicable
	noTrk  bool        // the entry is withoutTracking
}

var (
	withCode  = order.CarrierFacts{HasCode: true}
	delivered = order.CarrierFacts{HasCode: true, Delivered: true}
)

// carrierMoves are the rows for wf: ADR 0041's table of guards, and the
// moves of the orders that skip shipped.
func carrierMoves(wf workflow.Workflow) []carrierMove {
	moves := []carrierMove{
		{name: "carrier to handed over, the tracking said delivered", kind: byCarrier, to: workflow.PhaseHandedOver, facts: delivered, paid: "all"},
		{name: "carrier to handed over by a funcionário, not delivered", kind: byCarrier, to: workflow.PhaseHandedOver, facts: withCode, paid: "all", guard: order.GuardNotDelivered},
		{name: "carrier to handed over by hand, not delivered", kind: byCarrier, to: workflow.PhaseHandedOver, facts: withCode, byHand: true, paid: "all", noTrk: true},
		{name: "carrier delivered with the balance open", kind: byCarrier, to: workflow.PhaseHandedOver, facts: delivered, byHand: true, paid: "deposit", guard: order.GuardBalanceUnpaid},
		{name: "table frete to handed over with no tracking", kind: byTable, to: workflow.PhaseHandedOver, paid: "all"},
		{name: "typed frete to handed over with no tracking", kind: byHand, to: workflow.PhaseHandedOver, paid: "all"},
	}
	if !wf.HasPhase(workflow.PhaseShipped) {
		return append(moves, carrierMove{name: "old version: carrier by hand with no code", kind: byCarrier, to: workflow.PhaseHandedOver, byHand: true, paid: "all", noTrk: true})
	}
	return append(moves,
		carrierMove{name: "carrier to shipped with a code", kind: byCarrier, to: workflow.PhaseShipped, facts: withCode, paid: "deposit"},
		carrierMove{name: "carrier to shipped with no code", kind: byCarrier, to: workflow.PhaseShipped, byHand: true, paid: "all", guard: order.GuardTrackingCodeMissing},
		carrierMove{name: "carrier past shipped by hand with no code", kind: byCarrier, to: workflow.PhaseHandedOver, byHand: true, paid: "all", guard: order.GuardTrackingCodeMissing},
		carrierMove{name: "table frete to shipped", kind: byTable, to: workflow.PhaseShipped, facts: delivered, paid: "all", notApp: true},
		carrierMove{name: "typed frete to shipped", kind: byHand, to: workflow.PhaseShipped, facts: delivered, paid: "all", notApp: true},
	)
}

// TestAdvance_CarrierGuards walks the moves from ready into shipped and
// handed_over of every preset, at its current version and at version 1, for
// each kind of delivery (ADR 0041's table of guards).
func TestAdvance_CarrierGuards(t *testing.T) {
	t.Parallel()

	for _, wf := range testkit.AllPresets(t) {
		for _, tc := range carrierMoves(wf) {
			t.Run(name(wf)+": "+tc.name, func(t *testing.T) {
				t.Parallel()
				o := deliveryAt(t, wf, tc.kind, phaseKey(t, wf, workflow.PhaseReady), tc.paid)
				to := phaseKey(t, wf, tc.to)
				delivery := order.HandoverDelivery
				_, err := o.Advance(to, order.Move{Handover: &delivery, Carrier: tc.facts, ByHand: tc.byHand}, owner(t, o), date(t, "2026-12-05"), day1)
				var na *order.ShippedNotApplicableError
				switch {
				case tc.notApp:
					if !errors.As(err, &na) || !errors.Is(err, order.ErrShippedNotApplicable) || na.Status.Key != to {
						t.Fatalf("error = %v, want ErrShippedNotApplicable naming %s", err, to)
					}
					return
				case tc.guard != "":
					if guardOf(err) != tc.guard {
						t.Fatalf("error = %v, want guard %s", err, tc.guard)
					}
					return
				case err != nil:
					t.Fatalf("Advance: %v", err)
				}
				e := lastStatusEntry(t, o)
				if o.Status().Key != to || e.To.Key != to || e.WithoutTracking != tc.noTrk || e.Carrier != "" {
					t.Errorf("status %s, entry %+v; want %s, withoutTracking %v and no carrier", o.Status().Key, e, to, tc.noTrk)
				}
			})
		}
	}
}

// TestAdvance_ShippedStatusesOfACarrierOrder: from shipped a carrier order
// never goes back to ready, and may still be cancelled (a package
// returned).
func TestAdvance_ShippedStatusesOfACarrierOrder(t *testing.T) {
	t.Parallel()

	for _, wf := range testkit.Presets(t) {
		o := deliveryAt(t, wf, byCarrier, phaseKey(t, wf, workflow.PhaseShipped), "all")
		if _, err := o.Advance(phaseKey(t, wf, workflow.PhaseReady), order.Move{}, owner(t, o), date(t, "2026-12-05"), day1); !errors.Is(err, order.ErrInvalidTransition) {
			t.Errorf("%s: shipped back to ready = %v, want ErrInvalidTransition", wf.Key(), err)
		}
		if o.Editable() != order.EditClosed {
			t.Errorf("%s: a shipped order is %s, want closed to changes", wf.Key(), o.Editable())
		}
		if err := o.Cancel("Pacote devolvido", owner(t, o), day1); err != nil {
			t.Errorf("%s: cancelling a shipped order: %v", wf.Key(), err)
		}
	}
}

func TestOrder_Moves(t *testing.T) {
	t.Parallel()

	keys := func(list []workflow.Status) []workflow.StatusKey {
		var out []workflow.StatusKey
		for _, s := range list {
			out = append(out, s.Key)
		}
		return out
	}
	for _, wf := range testkit.AllPresets(t) {
		handed := phaseKey(t, wf, workflow.PhaseHandedOver)
		has := wf.HasPhase(workflow.PhaseShipped)
		for _, tc := range []struct {
			kind                    string
			m                       order.Move
			wantShipped, wantHanded bool
		}{
			{byCarrier, order.Move{}, has, false},
			{byCarrier, order.Move{Carrier: withCode}, has, false},
			{byCarrier, order.Move{Carrier: delivered}, has, true},
			{byCarrier, order.Move{ByHand: true}, has, true},
			{byTable, order.Move{}, false, true},
			{byHand, order.Move{}, false, true},
		} {
			got := keys(deliveryAt(t, wf, tc.kind, phaseKey(t, wf, workflow.PhaseReady), "all").Moves(tc.m))
			if slices.Contains(got, "shipped") != tc.wantShipped || slices.Contains(got, handed) != tc.wantHanded || got[len(got)-1] != "cancelled" {
				t.Errorf("%s %s %+v: moves %v, want shipped %v, %s %v, cancelled last", name(wf), tc.kind, tc.m, got, tc.wantShipped, handed, tc.wantHanded)
			}
		}
	}
}

func TestShipByCarrier_EveryPreset(t *testing.T) {
	t.Parallel()

	today, now := date(t, "2026-12-05"), day1
	for _, wf := range testkit.Presets(t) {
		t.Run(wf.Key(), func(t *testing.T) {
			t.Parallel()
			ready := phaseKey(t, wf, workflow.PhaseReady)
			shipped := phaseKey(t, wf, workflow.PhaseShipped)

			t.Run("moves from ready with the balance still open", func(t *testing.T) {
				o := deliveryAt(t, wf, byCarrier, ready, "deposit")
				res, err := o.ShipByCarrier(trackingRef(t), today, now)
				if err != nil || !res.Moved || res.Noted || res.Already || res.Result.To.Key != shipped {
					t.Fatalf("result = %+v, %v; want a move to %s", res, err, shipped)
				}
				if o.Phase() != workflow.PhaseShipped || o.AwaitsShipAfterPost() || o.Closed() {
					t.Errorf("phase = %s", o.Phase())
				}
				e := lastStatusEntry(t, o)
				if !e.By.IsZero() || e.To.Key != shipped || e.Handover != "" || e.Carrier != shipping.CarrierCorreios ||
					e.TrackingCode != "AA123456789BR" || e.CarrierName != "Correios" {
					t.Errorf("status entry = %+v, want the system, the carrier and code", e)
				}
				// A second post, or a confirmation, changes nothing.
				if again, err := o.ShipByCarrier(trackingRef(t), today, now); err != nil || again != (order.CarrierMove{Already: true}) {
					t.Errorf("second post = %+v, %v", again, err)
				}
			})

			t.Run("notes it when no sinal was paid or items are missing", func(t *testing.T) {
				first := wf.Statuses()[0].Key
				unpaid := deliveryAt(t, wf, byCarrier, first, "none")
				missing := restoreAt(t, deliveryAt(t, wf, byCarrier, first, "all"), first, func(r *order.Record) { setItems(r, order.ItemToBuy) })
				for _, o := range []*order.Order{unpaid, missing} {
					res, err := o.ShipByCarrier(trackingRef(t), today, now)
					if err != nil || res.Moved || !res.Noted || !o.AwaitsShipAfterPost() {
						t.Errorf("from %s: result = %+v, %v", first, res, err)
					}
					e := entriesOf(o, order.HistoryCarrierPosted)
					if len(e) != 1 || !e[0].By.IsZero() || e[0].To.Key != first || e[0].TrackingCode != "AA123456789BR" {
						t.Errorf("entries = %+v", e)
					}
					if again, _ := o.ShipByCarrier(trackingRef(t), today, now.Add(1)); again.Noted || len(entriesOf(o, order.HistoryCarrierPosted)) != 1 {
						t.Errorf("a second post noted again: %+v", again)
					}
				}
			})

			t.Run("moves a noted order once it can", func(t *testing.T) {
				noted := restoreAt(t, deliveryAt(t, wf, byCarrier, ready, "all"), ready, func(r *order.Record) { r.CarrierPostedAt = now })
				res, err := noted.ShipByCarrier(trackingRef(t), today, now.Add(1))
				if err != nil || !res.Moved || noted.AwaitsShipAfterPost() || len(entriesOf(noted, order.HistoryCarrierPosted)) != 0 {
					t.Errorf("result = %+v, %v", res, err)
				}
			})

			t.Run("only notes an order that does not ship by a carrier", func(t *testing.T) {
				res, err := deliveryAt(t, wf, byTable, ready, "all").ShipByCarrier(trackingRef(t), today, now)
				if err != nil || res.Moved || !res.Noted {
					t.Errorf("result = %+v, %v", res, err)
				}
			})

			t.Run("does nothing for an order handed over or cancelled", func(t *testing.T) {
				handed := phaseKey(t, wf, workflow.PhaseHandedOver)
				done := restoreAt(t, deliveryAt(t, wf, byCarrier, handed, "all"), handed, func(r *order.Record) {
					r.HandedOverAs, r.HandedOverAt = order.HandoverDelivery, now
				})
				cancelled := deliveryAt(t, wf, byCarrier, ready, "deposit")
				if err := cancelled.Cancel("Desistiu", owner(t, cancelled), now); err != nil {
					t.Fatal(err)
				}
				for _, o := range []*order.Order{done, cancelled} {
					before := len(o.PendingHistory())
					res, err := o.ShipByCarrier(trackingRef(t), today, now)
					if err != nil || res != (order.CarrierMove{Already: true}) || len(o.PendingHistory()) != before {
						t.Errorf("%s: result = %+v, %v", o.Phase(), res, err)
					}
				}
			})

			t.Run("refuses a pickup", func(t *testing.T) {
				if _, err := testkit.NewOrder().WithPreset(wf.Key()).Build(t).ShipByCarrier(trackingRef(t), today, now); !errors.Is(err, order.ErrNotDelivery) {
					t.Errorf("error = %v, want ErrNotDelivery", err)
				}
			})
		})
	}
}

// TestShipByCarrier_OldVersionsOnlyNote: an order made before the shipped
// phase has no status to ship to, so a post is only noted, even when
// everything is settled (ADR 0041).
func TestShipByCarrier_OldVersionsOnlyNote(t *testing.T) {
	t.Parallel()

	for _, wf := range testkit.LegacyPresets(t) {
		o := deliveryAt(t, wf, byCarrier, phaseKey(t, wf, workflow.PhaseReady), "all")
		res, err := o.ShipByCarrier(trackingRef(t), date(t, "2026-12-05"), day1)
		if err != nil || res.Moved || !res.Noted || o.Phase() != workflow.PhaseReady || !o.AwaitsShipAfterPost() {
			t.Errorf("%s: result = %+v, %v, phase %s", name(wf), res, err, o.Phase())
		}
	}
}

func TestDeliverByCarrier_EveryPreset(t *testing.T) {
	t.Parallel()

	today, now := date(t, "2026-12-08"), day1
	for _, wf := range testkit.AllPresets(t) {
		// From shipped on the current version, from ready on version 1.
		from := workflow.PhaseReady
		if wf.HasPhase(workflow.PhaseShipped) {
			from = workflow.PhaseShipped
		}
		at := phaseKey(t, wf, from)
		handed := phaseKey(t, wf, workflow.PhaseHandedOver)

		o := deliveryAt(t, wf, byCarrier, at, "all")
		res, err := o.DeliverByCarrier(trackingRef(t), today, now)
		if err != nil || !res.Moved || res.Result.To.Key != handed {
			t.Fatalf("%s: result = %+v, %v; want a move to %s", name(wf), res, err, handed)
		}
		as, _, ok := o.HandedOver()
		e := lastStatusEntry(t, o)
		if !ok || as != order.HandoverDelivery || !e.By.IsZero() || e.Handover != order.HandoverDelivery ||
			e.WithoutTracking || e.Carrier != shipping.CarrierCorreios || e.TrackingCode != "AA123456789BR" {
			t.Errorf("%s: handed over as %q, entry %+v", name(wf), as, e)
		}
		if again, err := o.DeliverByCarrier(trackingRef(t), today, now); err != nil || again != (order.CarrierMove{Already: true}) {
			t.Errorf("%s: a redelivery = %+v, %v", name(wf), again, err)
		}

		// The balance is open: the order stays, noted once (answer 7).
		open := deliveryAt(t, wf, byCarrier, at, "deposit")
		res, err = open.DeliverByCarrier(trackingRef(t), today, now)
		if err != nil || res.Moved || !res.Noted || open.Status().Key != at || !open.AwaitsHandoverAfterDelivery() {
			t.Errorf("%s balance open: result = %+v, %v, status %s", name(wf), res, err, open.Status().Key)
		}
		if when, ok := open.CarrierDeliveredAt(); !ok || !when.Equal(now) {
			t.Errorf("%s: CarrierDeliveredAt = %v, %v", name(wf), when, ok)
		}
		res, _ = open.DeliverByCarrier(trackingRef(t), today, now.Add(1))
		notes := entriesOf(open, order.HistoryCarrierDelivered)
		if res.Noted || len(notes) != 1 || !notes[0].By.IsZero() || notes[0].To.Key != at || notes[0].TrackingCode != "AA123456789BR" {
			t.Errorf("%s: second delivery %+v, notes %+v", name(wf), res, notes)
		}
		if when, _ := open.CarrierDeliveredAt(); !when.Equal(now) {
			t.Errorf("%s: a second delivery moved the delivered time", name(wf))
		}
	}
}

func TestDeliverByCarrier_RefusesAPickupAndNeedsToday(t *testing.T) {
	t.Parallel()

	if _, err := testkit.NewOrder().Build(t).DeliverByCarrier(trackingRef(t), date(t, "2026-12-05"), day1); !errors.Is(err, order.ErrNotDelivery) {
		t.Errorf("pickup: error = %v, want ErrNotDelivery", err)
	}
	o := testkit.NewOrder().WithCarrier(100).Build(t)
	if _, err := o.DeliverByCarrier(trackingRef(t), shared.CivilDate{}, day1); err == nil {
		t.Error("DeliverByCarrier: no today, no error")
	}
	if _, err := o.ShipByCarrier(trackingRef(t), shared.CivilDate{}, day1); err == nil {
		t.Error("ShipByCarrier: no today, no error")
	}
}

func TestNoteTrackingCode_AfterTheHandover(t *testing.T) {
	t.Parallel()

	wf := testkit.Preset(t, testkit.PresetEncomendaMontagem)
	o := deliveryAt(t, wf, byHand, "ready", "all")
	delivery := order.HandoverDelivery
	if _, err := o.Advance("delivered", order.Move{Handover: &delivery}, owner(t, o), date(t, "2026-12-05"), day1); err != nil {
		t.Fatal(err)
	}
	if err := o.NoteTrackingCode(trackingRef(t), owner(t, o), day1); err != nil {
		t.Errorf("a code after the hand-over: %v", err)
	}
	// An order handed over as a pickup takes none, whatever its terms said.
	p := deliveryAt(t, wf, byHand, "ready", "all")
	pickup := order.HandoverPickup
	if _, err := p.Advance("delivered", order.Move{Handover: &pickup}, owner(t, p), date(t, "2026-12-05"), day1); err != nil {
		t.Fatal(err)
	}
	if err := p.NoteTrackingCode(trackingRef(t), owner(t, p), day1); !errors.Is(err, order.ErrNotDelivery) {
		t.Errorf("a code on an order handed over as pickup: error = %v", err)
	}
}

func TestAdvance_HandoverStaysWithoutACarrier(t *testing.T) {
	t.Parallel()

	// Advance (staff's "Marcar como entregue") writes no carrier by itself:
	// the code, when typed, is its own tracking_code entry.
	o := deliveryAt(t, testkit.Preset(t, testkit.PresetEncomendaMontagem), byHand, "ready", "all")
	delivery := order.HandoverDelivery
	if _, err := o.Advance("delivered", order.Move{Handover: &delivery}, owner(t, o), date(t, "2026-12-05"), day1); err != nil {
		t.Fatal(err)
	}
	for _, e := range entriesOf(o, order.HistoryStatus) {
		if e.Carrier != "" || e.TrackingCode != "" || e.WithoutTracking {
			t.Errorf("entry %+v carries a carrier", e)
		}
	}
}

func TestNoteCarrierPost_EveryPreset(t *testing.T) {
	t.Parallel()

	for _, wf := range testkit.AllPresets(t) {
		ready := phaseKey(t, wf, workflow.PhaseReady)
		now := day1

		// Everything is settled: ShipByCarrier would move it, the
		// unconfirmed note never does.
		o := deliveryAt(t, wf, byCarrier, ready, "all")
		noted, err := o.NoteCarrierPost(trackingRef(t), now)
		if err != nil || !noted || o.Status().Key != ready || !o.AwaitsShipAfterPost() {
			t.Fatalf("%s: NoteCarrierPost = %v, %v, status %s", name(wf), noted, err, o.Status().Key)
		}
		if at, ok := o.CarrierPostedAt(); !ok || !at.Equal(now) || len(entriesOf(o, order.HistoryStatus)) != 0 {
			t.Errorf("%s: CarrierPostedAt = %v, %v", name(wf), at, ok)
		}
		if again, err := o.NoteCarrierPost(trackingRef(t), now.Add(1)); err != nil || again || len(entriesOf(o, order.HistoryCarrierPosted)) != 1 {
			t.Errorf("%s: second call = %v, %v", name(wf), again, err)
		}
		if wf.HasPhase(workflow.PhaseShipped) {
			// A note does not stop a later confirmed post.
			if res, err := o.ShipByCarrier(trackingRef(t), date(t, "2026-12-05"), now.Add(1)); err != nil || !res.Moved {
				t.Errorf("%s: confirmed post after a note = %+v, %v", name(wf), res, err)
			}
			if noted, _ := o.NoteCarrierPost(trackingRef(t), now); noted {
				t.Errorf("%s: a shipped order was noted", name(wf))
			}
		}

		cancelled := deliveryAt(t, wf, byCarrier, ready, "deposit")
		if err := cancelled.Cancel("Desistiu", owner(t, cancelled), now); err != nil {
			t.Fatal(err)
		}
		if noted, err := cancelled.NoteCarrierPost(trackingRef(t), now); err != nil || noted {
			t.Errorf("%s: cancelled: %v, %v", name(wf), noted, err)
		}
		if _, err := testkit.NewOrder().WithWorkflow(wf).Build(t).NoteCarrierPost(trackingRef(t), now); !errors.Is(err, order.ErrNotDelivery) {
			t.Errorf("%s: pickup: error = %v, want ErrNotDelivery", name(wf), err)
		}
	}
}

func TestRestoredCarrierEvent(t *testing.T) {
	t.Parallel()

	by := shared.UserID(testkit.NextID())
	tests := []struct {
		name string
		e    order.HistoryEntry
		want order.CarrierEvent
	}{
		{"a stored delivery", order.HistoryEntry{Kind: order.HistoryStatus, Carrier: shipping.CarrierCorreios, CarrierEvent: order.CarrierEventDelivered}, order.CarrierEventDelivered},
		{"a stored post", order.HistoryEntry{Kind: order.HistoryStatus, Carrier: shipping.CarrierCorreios, CarrierEvent: order.CarrierEventPosted}, order.CarrierEventPosted},
		{"a system move before ADR 0041", order.HistoryEntry{Kind: order.HistoryStatus, Carrier: shipping.CarrierCorreios}, order.CarrierEventPosted},
		{"a staff move", order.HistoryEntry{Kind: order.HistoryStatus, By: by, Carrier: shipping.CarrierCorreios}, ""},
		{"a system move with no carrier", order.HistoryEntry{Kind: order.HistoryStatus}, ""},
		{"a typed code", order.HistoryEntry{Kind: order.HistoryTrackingCode, By: by, Carrier: shipping.CarrierCorreios}, ""},
		{"a noted post", order.HistoryEntry{Kind: order.HistoryCarrierPosted, Carrier: shipping.CarrierCorreios}, ""},
	}
	for _, tt := range tests {
		if got := order.RestoredCarrierEvent(tt.e); got != tt.want {
			t.Errorf("%s: %q, want %q", tt.name, got, tt.want)
		}
	}
}

func TestCarrierMoves_WriteTheirEvent(t *testing.T) {
	t.Parallel()

	wf := testkit.Preset(t, testkit.PresetEncomendaMontagem)
	o := deliveryAt(t, wf, byCarrier, "ready", "all")
	if _, err := o.ShipByCarrier(trackingRef(t), date(t, "2026-12-05"), day1); err != nil {
		t.Fatal(err)
	}
	if e := lastStatusEntry(t, o); e.CarrierEvent != order.CarrierEventPosted {
		t.Errorf("post entry = %+v", e)
	}
	if _, err := o.DeliverByCarrier(trackingRef(t), date(t, "2026-12-08"), day1); err != nil {
		t.Fatal(err)
	}
	if e := lastStatusEntry(t, o); e.CarrierEvent != order.CarrierEventDelivered {
		t.Errorf("delivery entry = %+v", e)
	}
	staff := deliveryAt(t, wf, byCarrier, "ready", "all")
	if _, err := staff.Advance("shipped", order.Move{Carrier: withCode}, owner(t, staff), date(t, "2026-12-05"), day1); err != nil {
		t.Fatal(err)
	}
	if e := lastStatusEntry(t, staff); e.CarrierEvent != "" {
		t.Errorf("a staff move carries an event: %+v", e)
	}
}
