package order_test

import (
	"errors"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
	"github.com/bergsantana/encomendo/backend/internal/domain/workflow"
	"github.com/bergsantana/encomendo/backend/internal/testkit"
)

// phaseKeys returns the key of the first status of phase p in wf.
func phaseKey(t *testing.T, wf workflow.Workflow, p workflow.Phase) workflow.StatusKey {
	t.Helper()
	for _, st := range wf.Statuses() {
		if st.Phase == p {
			return st.Key
		}
	}
	t.Fatalf("%s has no status of phase %s", wf.Key(), p)
	return ""
}

// deliveryAt returns a delivery order (R$ 1.000,00 of items, R$ 10,00 of
// frete) of preset, restored at key with the items arrived and the payments
// that paid is given: "all" pays everything, "deposit" only the sinal,
// "none" nothing.
func deliveryAt(t *testing.T, preset string, key workflow.StatusKey, paid string) *order.Order {
	t.Helper()
	o := testkit.NewOrder().WithPreset(preset).WithFreight(1_000).Build(t)
	return restoreAt(t, o, key, func(r *order.Record) {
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

func TestHandOverByCarrier_EveryPreset(t *testing.T) {
	t.Parallel()

	for _, wf := range testkit.Presets(t) {
		t.Run(wf.Key(), func(t *testing.T) {
			t.Parallel()
			ready := phaseKey(t, wf, workflow.PhaseReady)
			handed := phaseKey(t, wf, workflow.PhaseHandedOver)
			today, now := date(t, "2026-12-05"), day1

			t.Run("moves from ready when everything is settled", func(t *testing.T) {
				o := deliveryAt(t, wf.Key(), ready, "all")
				res, err := o.HandOverByCarrier(trackingRef(t), today, now)
				if err != nil || !res.Moved || res.Noted || res.Already || res.Result.To.Key != handed {
					t.Fatalf("result = %+v, %v; want a move to %s", res, err, handed)
				}
				if o.Phase() != workflow.PhaseHandedOver || o.AwaitsHandoverAfterPost() {
					t.Errorf("phase = %s", o.Phase())
				}
				as, _, ok := o.HandedOver()
				if !ok || as != order.HandoverDelivery {
					t.Errorf("handed over as %q, %v", as, ok)
				}
				e := entriesOf(o, order.HistoryStatus)
				last := e[len(e)-1]
				if !last.By.IsZero() || last.To.Key != handed || last.Handover != order.HandoverDelivery ||
					last.Carrier != shipping.CarrierCorreios || last.TrackingCode != "AA123456789BR" || last.CarrierName != "Correios" {
					t.Errorf("status entry = %+v, want the system, a delivery, the carrier and code", last)
				}
				if _, ok := o.CarrierPostedAt(); ok || len(entriesOf(o, order.HistoryCarrierPosted)) != 0 {
					t.Error("a hand-over that moved the order also noted it")
				}
			})

			t.Run("notes it when the balance is still due", func(t *testing.T) {
				o := deliveryAt(t, wf.Key(), ready, "deposit")
				res, err := o.HandOverByCarrier(trackingRef(t), today, now)
				if err != nil || res.Moved || !res.Noted || res.Already {
					t.Fatalf("result = %+v, %v; want Noted", res, err)
				}
				if o.Status().Key != ready || !o.AwaitsHandoverAfterPost() {
					t.Errorf("status = %s", o.Status().Key)
				}
				if at, ok := o.CarrierPostedAt(); !ok || !at.Equal(now) {
					t.Errorf("CarrierPostedAt = %v, %v", at, ok)
				}
				e := entriesOf(o, order.HistoryCarrierPosted)
				if len(e) != 1 || !e[0].By.IsZero() || e[0].To.Key != ready || e[0].TrackingCode != "AA123456789BR" {
					t.Errorf("entries = %+v", e)
				}
				// A second call writes no second entry.
				res, err = o.HandOverByCarrier(trackingRef(t), today, now.Add(1))
				if err != nil || !res.Noted || len(entriesOf(o, order.HistoryCarrierPosted)) != 1 {
					t.Errorf("second call = %+v, %v, %d entries", res, err, len(entriesOf(o, order.HistoryCarrierPosted)))
				}
				if at, _ := o.CarrierPostedAt(); !at.Equal(now) {
					t.Error("a second call moved the posted time")
				}
			})

			t.Run("notes it when items are missing or no sinal was paid", func(t *testing.T) {
				first := wf.Statuses()[0].Key
				for _, paid := range []string{"none", "deposit"} {
					o := deliveryAt(t, wf.Key(), first, paid)
					res, err := o.HandOverByCarrier(trackingRef(t), today, now)
					if err != nil || res.Moved || !res.Noted {
						t.Errorf("paid %s from %s: result = %+v, %v", paid, first, res, err)
					}
				}
			})

			t.Run("moves a noted order once staff settled it", func(t *testing.T) {
				o := deliveryAt(t, wf.Key(), ready, "all")
				noted := restoreAt(t, o, ready, func(r *order.Record) { r.CarrierPostedAt = now })
				res, err := noted.HandOverByCarrier(trackingRef(t), today, now.Add(1))
				if err != nil || !res.Moved || len(entriesOf(noted, order.HistoryCarrierPosted)) != 0 {
					t.Errorf("result = %+v, %v", res, err)
				}
			})

			t.Run("does nothing for an order handed over or cancelled", func(t *testing.T) {
				done := deliveryAt(t, wf.Key(), ready, "all")
				if _, err := done.HandOverByCarrier(trackingRef(t), today, now); err != nil {
					t.Fatal(err)
				}
				before := len(done.PendingHistory())
				res, err := done.HandOverByCarrier(trackingRef(t), today, now)
				if err != nil || res != (order.CarrierHandover{Already: true}) || len(done.PendingHistory()) != before {
					t.Errorf("handed over: result = %+v, %v", res, err)
				}
				cancelled := deliveryAt(t, wf.Key(), ready, "deposit")
				if err := cancelled.Cancel("Desistiu", owner(t, cancelled), now); err != nil {
					t.Fatal(err)
				}
				res, err = cancelled.HandOverByCarrier(trackingRef(t), today, now)
				if err != nil || res != (order.CarrierHandover{Already: true}) {
					t.Errorf("cancelled: result = %+v, %v", res, err)
				}
				if _, ok := cancelled.CarrierPostedAt(); ok {
					t.Error("a cancelled order was noted")
				}
			})

			t.Run("refuses a pickup", func(t *testing.T) {
				o := testkit.NewOrder().WithPreset(wf.Key()).Build(t)
				_, err := o.HandOverByCarrier(trackingRef(t), today, now)
				if !errors.Is(err, order.ErrNotDelivery) {
					t.Errorf("error = %v, want ErrNotDelivery", err)
				}
			})
		})
	}
}

func TestHandOverByCarrier_NeedsToday(t *testing.T) {
	t.Parallel()

	o := testkit.NewOrder().WithFreight(100).Build(t)
	if _, err := o.HandOverByCarrier(trackingRef(t), shared.CivilDate{}, day1); err == nil {
		t.Error("no today, no error")
	}
}

func TestNoteTrackingCode_AfterTheHandover(t *testing.T) {
	t.Parallel()

	o := deliveryAt(t, testkit.PresetEncomendaMontagem, "ready", "all")
	delivery := order.HandoverDelivery
	if _, err := o.Advance("delivered", &delivery, owner(t, o), date(t, "2026-12-05"), day1); err != nil {
		t.Fatal(err)
	}
	if err := o.NoteTrackingCode(trackingRef(t), owner(t, o), day1); err != nil {
		t.Errorf("a code after the hand-over: %v", err)
	}
	// An order handed over as a pickup takes none, whatever its terms said.
	p := deliveryAt(t, testkit.PresetEncomendaMontagem, "ready", "all")
	pickup := order.HandoverPickup
	if _, err := p.Advance("delivered", &pickup, owner(t, p), date(t, "2026-12-05"), day1); err != nil {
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
	o := deliveryAt(t, testkit.PresetEncomendaMontagem, "ready", "all")
	delivery := order.HandoverDelivery
	if _, err := o.Advance("delivered", &delivery, owner(t, o), date(t, "2026-12-05"), day1); err != nil {
		t.Fatal(err)
	}
	for _, e := range entriesOf(o, order.HistoryStatus) {
		if e.Carrier != "" || e.TrackingCode != "" {
			t.Errorf("entry %+v carries a carrier", e)
		}
	}
}

func TestNoteCarrierPost_EveryPreset(t *testing.T) {
	t.Parallel()

	for _, wf := range testkit.Presets(t) {
		t.Run(wf.Key(), func(t *testing.T) {
			t.Parallel()
			ready := phaseKey(t, wf, workflow.PhaseReady)
			now := day1

			t.Run("notes the post without moving, once", func(t *testing.T) {
				// Everything is settled: HandOverByCarrier would move it, the
				// unconfirmed note never does.
				o := deliveryAt(t, wf.Key(), ready, "all")
				noted, err := o.NoteCarrierPost(trackingRef(t), now)
				if err != nil || !noted {
					t.Fatalf("NoteCarrierPost = %v, %v", noted, err)
				}
				if o.Status().Key != ready || !o.AwaitsHandoverAfterPost() {
					t.Errorf("status = %s, awaits = %v", o.Status().Key, o.AwaitsHandoverAfterPost())
				}
				if at, ok := o.CarrierPostedAt(); !ok || !at.Equal(now) {
					t.Errorf("CarrierPostedAt = %v, %v", at, ok)
				}
				e := entriesOf(o, order.HistoryCarrierPosted)
				if len(e) != 1 || !e[0].By.IsZero() || e[0].To.Key != ready || e[0].TrackingCode != "AA123456789BR" {
					t.Errorf("entries = %+v", e)
				}
				if len(entriesOf(o, order.HistoryStatus)) != 0 {
					t.Error("the note wrote a status entry")
				}
				// Idempotent: nothing changes the second time.
				again, err := o.NoteCarrierPost(trackingRef(t), now.Add(1))
				if err != nil || again || len(entriesOf(o, order.HistoryCarrierPosted)) != 1 {
					t.Errorf("second call = %v, %v, %d entries", again, err, len(entriesOf(o, order.HistoryCarrierPosted)))
				}
				if at, _ := o.CarrierPostedAt(); !at.Equal(now) {
					t.Error("a second call moved the posted time")
				}
			})

			t.Run("a note does not stop a later confirmed hand-over", func(t *testing.T) {
				o := deliveryAt(t, wf.Key(), ready, "all")
				if _, err := o.NoteCarrierPost(trackingRef(t), now); err != nil {
					t.Fatal(err)
				}
				res, err := o.HandOverByCarrier(trackingRef(t), date(t, "2026-12-05"), now.Add(1))
				if err != nil || !res.Moved {
					t.Errorf("result = %+v, %v", res, err)
				}
			})

			t.Run("changes nothing once cancelled", func(t *testing.T) {
				o := deliveryAt(t, wf.Key(), ready, "deposit")
				if err := o.Cancel("Desistiu", owner(t, o), now); err != nil {
					t.Fatal(err)
				}
				noted, err := o.NoteCarrierPost(trackingRef(t), now)
				if err != nil || noted {
					t.Errorf("cancelled: %v, %v", noted, err)
				}
				if _, ok := o.CarrierPostedAt(); ok {
					t.Error("a cancelled order was noted")
				}
			})

			t.Run("refuses a pickup", func(t *testing.T) {
				o := testkit.NewOrder().WithPreset(wf.Key()).Build(t)
				if _, err := o.NoteCarrierPost(trackingRef(t), now); !errors.Is(err, order.ErrNotDelivery) {
					t.Errorf("error = %v, want ErrNotDelivery", err)
				}
			})
		})
	}
}
