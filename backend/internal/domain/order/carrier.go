package order

import (
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
	"github.com/bergsantana/encomendo/backend/internal/domain/workflow"
)

// refName returns the carrier name a history entry carries, "" for no ref.
func refName(ref shipping.TrackingRef) string {
	if ref.IsZero() {
		return ""
	}
	return ref.CarrierName()
}

// NoteTrackingCode records a code staff typed for a delivery order
// ("Informar código de rastreio", or the fields of "Marcar como entregue"):
// a tracking_code history entry on behalf of by. The shipment itself is the
// shipping context's. It also works after the hand-over, which is when most
// codes are typed. It returns ErrNotDelivery for a pickup ("O código de
// rastreio é só para pedidos com entrega.") and ErrOrderClosed once
// cancelled; shared.ErrInvalid for no carrier.
func (o *Order) NoteTrackingCode(ref shipping.TrackingRef, by shared.Principal, now time.Time) error {
	if ref.IsZero() || ref.Code() == "" {
		return fieldError("trackingCode", "Informe o código de rastreio.")
	}
	if o.Phase() == workflow.PhaseCancelled {
		return ErrOrderClosed
	}
	if !o.isDelivery() {
		return refuse(ErrNotDelivery, "handover", msgTrackingDelivery)
	}
	o.addHistory(HistoryEntry{
		Kind: HistoryTrackingCode, By: by.UserID(), At: now,
		Carrier: ref.Carrier(), CarrierName: ref.CarrierName(), TrackingCode: ref.Code(),
	})
	return nil
}

// isDelivery reports whether the order goes (or went) to the client by
// delivery: how it was handed over once it was, its terms before.
func (o *Order) isDelivery() bool {
	if o.handedOverAs != "" {
		return o.handedOverAs == HandoverDelivery
	}
	return o.terms.Handover == HandoverDelivery
}

// CarrierHandover is what HandOverByCarrier did.
type CarrierHandover struct {
	Moved   bool          // the order went to its handed-over status
	Result  AdvanceResult // when Moved
	Noted   bool          // not moved: carrier_posted_at is set, for Hoje
	Already bool          // handed over or cancelled before: nothing changed
}

// HandOverByCarrier is the system's move when Melhor Envio reports a label
// posted (ADR 0038 answer 13): to the first status of phase handed_over, as
// Advance with HandoverDelivery and no user, when a staff member could make
// that move now (the workflow allows it from the current status and every
// guard holds: deposit, items, balance). Otherwise it sets carrierPostedAt
// and writes a carrier_posted entry (To is the status the order is still
// in), and Hoje shows "Pedido P-0231 postado, mas ainda em {status}" until
// staff move it. A call on an order already handed over or cancelled changes
// nothing (Already); one on an order already noted writes no second entry,
// but still moves it if staff could now.
//
// It finds the target by phase, never by key (rule 9). It returns
// ErrNotDelivery for a pickup and an error for no today.
func (o *Order) HandOverByCarrier(ref shipping.TrackingRef, today shared.CivilDate, now time.Time) (CarrierHandover, error) {
	if today.IsZero() {
		return CarrierHandover{}, errMissingToday
	}
	if o.Closed() {
		return CarrierHandover{Already: true}, nil
	}
	if o.terms.Handover != HandoverDelivery {
		return CarrierHandover{}, refuse(ErrNotDelivery, "handover", msgTrackingDelivery)
	}
	if target, ok := o.carrierTarget(); ok {
		delivery := HandoverDelivery
		res, err := o.advance(target.Key, &delivery, shared.Principal{}, today, now, ref)
		if err != nil {
			return CarrierHandover{}, err
		}
		return CarrierHandover{Moved: true, Result: res}, nil
	}
	o.recordCarrierPost(ref, now)
	return CarrierHandover{Noted: true}, nil
}

// NoteCarrierPost records that the carrier posted the order's label without
// moving the order: it sets carrierPostedAt and writes one carrier_posted
// entry, so Hoje shows "Pedido P-0231 postado, mas ainda em {status}". It is
// the system's answer to a post Melhor Envio has not confirmed when asked
// (docs/plans/m11-code-design.md section 11, M4): the word of a webhook
// alone never moves an order.
//
// It is idempotent: a second call, and a call on an order already handed over
// or cancelled, change nothing, and the result says whether anything was
// recorded. It returns ErrNotDelivery for a pickup, as HandOverByCarrier does.
func (o *Order) NoteCarrierPost(ref shipping.TrackingRef, now time.Time) (bool, error) {
	if o.Closed() {
		return false, nil
	}
	if o.terms.Handover != HandoverDelivery {
		return false, refuse(ErrNotDelivery, "handover", msgTrackingDelivery)
	}
	return o.recordCarrierPost(ref, now), nil
}

// recordCarrierPost sets carrierPostedAt and writes the carrier_posted entry
// the first time, and reports whether it did.
func (o *Order) recordCarrierPost(ref shipping.TrackingRef, now time.Time) bool {
	if !o.carrierPostedAt.IsZero() {
		return false
	}
	o.carrierPostedAt = now
	o.addHistory(HistoryEntry{
		Kind: HistoryCarrierPosted, At: now, To: o.status,
		Carrier: ref.Carrier(), CarrierName: refName(ref), TrackingCode: ref.Code(),
	})
	return true
}

// carrierTarget returns the first status of phase handed_over when a staff
// member could move the order there now as a delivery: the workflow allows
// the move and every guard of the phases it enters holds.
func (o *Order) carrierTarget() (workflow.Status, bool) {
	for _, st := range o.workflow.Statuses() {
		if st.Phase != workflow.PhaseHandedOver {
			continue
		}
		delivery := HandoverDelivery
		entered := o.workflow.PhasesEntered(o.status.Key, st.Key)
		if o.workflow.CanMove(o.status.Key, st.Key) != nil || o.checkGuards(o.status.Phase, entered, &delivery) != nil {
			return workflow.Status{}, false
		}
		return st, true
	}
	return workflow.Status{}, false
}

// CarrierPostedAt returns when the carrier posted an order that staff had
// not yet handed over, and false when it did not.
func (o *Order) CarrierPostedAt() (time.Time, bool) {
	return o.carrierPostedAt, !o.carrierPostedAt.IsZero()
}

// AwaitsHandoverAfterPost reports an open order, not handed over, whose label
// the carrier posted: Hoje lists it until staff hand it over.
func (o *Order) AwaitsHandoverAfterPost() bool {
	return !o.Closed() && !o.carrierPostedAt.IsZero()
}
