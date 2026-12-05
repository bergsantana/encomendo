package order

import (
	"slices"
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

// CarrierFacts is what the shipping context knows of an order's packages
// (ADR 0041). The order holds no shipment: the app reads them through its
// port and passes them in a Move, as it passes today and now.
type CarrierFacts struct {
	// HasCode: a shipment of the order carries a tracking code, a label the
	// carrier posted or a code staff typed. A carrier order enters shipped
	// on it; one posted label of several is enough for staff, while the
	// system's own move waits for every live label (ShipByCarrier).
	HasCode bool
	// Delivered: the order has a live label, and the carrier delivered every
	// one as Melhor Envio confirmed. A carrier order enters handed_over on
	// it, or by hand.
	Delivered bool
}

// ShipsByCarrier reports a carrier order: a delivery whose frete is a
// Melhor Envio option (ADR 0041 answer 1). Only a carrier order passes
// through phase shipped, and it is handed over only once the tracking says
// delivered or the owner or an admin confirms it. A pickup, a frete from
// the store's Tabela and a frete typed by staff are handed over by staff,
// with no code.
func (o *Order) ShipsByCarrier() bool {
	t := o.terms
	return t.Handover == HandoverDelivery && t.Shipping != nil && t.Shipping.Option.Source == shipping.SourceMelhorEnvio
}

// Moves returns the statuses a move made with m may go to now, in list
// order, cancelled last unless the order cannot be cancelled: the
// workflow's moves (guards are not checked) less those this order is never
// let make (ADR 0041): a status of phase shipped for an order that does not
// ship by a carrier, and, for a carrier order, a status of phase
// handed_over until the tracking says delivered, unless m.ByHand.
func (o *Order) Moves(m Move) []workflow.Status {
	if o.AwaitsCheckout() {
		return nil // only cancel and the owner's release (ADR 0046 choice J)
	}
	carrier := o.ShipsByCarrier()
	return slices.DeleteFunc(o.workflow.Moves(o.status.Key), func(s workflow.Status) bool {
		switch s.Phase {
		case workflow.PhaseShipped:
			return !carrier
		case workflow.PhaseHandedOver:
			return carrier && !m.Carrier.Delivered && !m.ByHand
		}
		return false
	})
}

// CarrierMove is what ShipByCarrier or DeliverByCarrier did.
type CarrierMove struct {
	Moved  bool          // the order moved; Result says where
	Result AdvanceResult // when Moved
	// Noted: not moved, and the post or the delivery was recorded for Hoje
	// for the first time. A second note writes nothing.
	Noted bool
	// Already: closed, or (for a post) already shipped: nothing changed.
	Already bool
}

// ShipByCarrier is the system's move when Melhor Envio confirms an order's
// labels posted (ADR 0041, amending ADR 0038 answer 13): to the first
// status of phase shipped, as Advance with no user and the code of ref,
// when a staff member could make that move now (the workflow allows it and
// every guard of the phases it enters holds; the post is the code).
// Otherwise it sets carrierPostedAt and writes a carrier_posted entry once
// (To is the status the order is still in), and Hoje shows "Postado, mas
// ainda em {status}": an order not yet ready, and every order on a workflow
// version with no shipped status, are only noted. An order already shipped,
// handed over or cancelled changes nothing (Already).
//
// It finds the target by phase, never by key (rule 9). It returns
// ErrNotDelivery for a pickup and an error for no today.
func (o *Order) ShipByCarrier(ref shipping.TrackingRef, today shared.CivilDate, now time.Time) (CarrierMove, error) {
	if today.IsZero() {
		return CarrierMove{}, errMissingToday
	}
	if o.Closed() || o.Phase() == workflow.PhaseShipped {
		return CarrierMove{Already: true}, nil
	}
	if o.terms.Handover != HandoverDelivery {
		return CarrierMove{}, refuse(ErrNotDelivery, "handover", msgTrackingDelivery)
	}
	m := Move{Carrier: CarrierFacts{HasCode: true}}
	if target, ok := o.carrierTarget(workflow.PhaseShipped, m); ok {
		return o.carrierAdvance(target, m, carrierNote{ref: ref, event: CarrierEventPosted}, moveBy{today: today, now: now})
	}
	return CarrierMove{Noted: o.recordCarrierPost(ref, now)}, nil
}

// DeliverByCarrier is the system's move when Melhor Envio confirms every
// live label of the order delivered (ADR 0041): to the first status of
// phase handed_over, as Advance with HandoverDelivery, no user and the code
// of ref, when the guards hold. Otherwise, usually for the balance (answer
// 7), it sets carrierDeliveredAt and writes a carrier_delivered entry once,
// and Hoje shows "Entregue pela transportadora, mas ainda em {status}"
// until someone hands it over. A redelivery, and a call on an order handed
// over or cancelled, change nothing.
//
// It returns ErrNotDelivery for a pickup and an error for no today.
func (o *Order) DeliverByCarrier(ref shipping.TrackingRef, today shared.CivilDate, now time.Time) (CarrierMove, error) {
	if today.IsZero() {
		return CarrierMove{}, errMissingToday
	}
	if o.Closed() {
		return CarrierMove{Already: true}, nil
	}
	if o.terms.Handover != HandoverDelivery {
		return CarrierMove{}, refuse(ErrNotDelivery, "handover", msgTrackingDelivery)
	}
	delivery := HandoverDelivery
	m := Move{Handover: &delivery, Carrier: CarrierFacts{HasCode: true, Delivered: true}}
	if target, ok := o.carrierTarget(workflow.PhaseHandedOver, m); ok {
		return o.carrierAdvance(target, m, carrierNote{ref: ref, event: CarrierEventDelivered}, moveBy{today: today, now: now})
	}
	return CarrierMove{Noted: o.recordCarrierDelivery(ref, now)}, nil
}

// carrierAdvance moves the order to target as the system (w has no user),
// writing note.
func (o *Order) carrierAdvance(target workflow.Status, m Move, note carrierNote, w moveBy) (CarrierMove, error) {
	res, err := o.advance(target.Key, m, w, note)
	if err != nil {
		return CarrierMove{}, err
	}
	return CarrierMove{Moved: true, Result: res}, nil
}

// NoteCarrierPost records that the carrier posted the order's label without
// moving the order: it sets carrierPostedAt and writes one carrier_posted
// entry, so Hoje shows "Postado, mas ainda em {status}". It is the system's
// answer to a post Melhor Envio has not confirmed when asked
// (docs/plans/m11-code-design.md section 11, M4): the word of a webhook
// alone never moves an order.
//
// It is idempotent: a second call, and a call on an order already shipped,
// handed over or cancelled, change nothing, and the result says whether
// anything was recorded. It returns ErrNotDelivery for a pickup, as
// ShipByCarrier does.
func (o *Order) NoteCarrierPost(ref shipping.TrackingRef, now time.Time) (bool, error) {
	if o.Closed() || o.Phase() == workflow.PhaseShipped {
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

// recordCarrierDelivery sets carrierDeliveredAt and writes the
// carrier_delivered entry the first time, and reports whether it did.
func (o *Order) recordCarrierDelivery(ref shipping.TrackingRef, now time.Time) bool {
	if !o.carrierDeliveredAt.IsZero() {
		return false
	}
	o.carrierDeliveredAt = now
	o.addHistory(HistoryEntry{
		Kind: HistoryCarrierDelivered, At: now, To: o.status,
		Carrier: ref.Carrier(), CarrierName: refName(ref), TrackingCode: ref.Code(),
	})
	return true
}

// carrierTarget returns the first status of phase p when a move there with
// m is one a staff member could make now: the workflow allows it and every
// guard of the phases it enters holds. It reports false when the workflow
// has no status of p, as a version made before the shipped phase.
func (o *Order) carrierTarget(p workflow.Phase, m Move) (workflow.Status, bool) {
	for _, st := range o.workflow.Statuses() {
		if st.Phase != p {
			continue
		}
		if _, _, err := o.checkMove(st.Key, m); err != nil {
			return workflow.Status{}, false
		}
		return st, true
	}
	return workflow.Status{}, false
}

// CarrierPostedAt returns when the carrier posted an order the system could
// not move then, and false when it did not.
func (o *Order) CarrierPostedAt() (time.Time, bool) {
	return o.carrierPostedAt, !o.carrierPostedAt.IsZero()
}

// AwaitsShipAfterPost reports an open order, not in phase shipped, whose
// label the carrier posted: Hoje lists it ("Postado, mas ainda em
// {status}") until it is shipped or handed over.
func (o *Order) AwaitsShipAfterPost() bool {
	return !o.Closed() && o.Phase() != workflow.PhaseShipped && !o.carrierPostedAt.IsZero()
}

// CarrierDeliveredAt returns when the tracking said delivered while the
// order could not be handed over, and false when it did not.
func (o *Order) CarrierDeliveredAt() (time.Time, bool) {
	return o.carrierDeliveredAt, !o.carrierDeliveredAt.IsZero()
}

// AwaitsHandoverAfterDelivery reports an open order the tracking said
// delivered: Hoje lists it ("Entregue pela transportadora, mas ainda em
// {status}") until someone hands it over (ADR 0041 answer 7).
func (o *Order) AwaitsHandoverAfterDelivery() bool {
	return !o.Closed() && !o.carrierDeliveredAt.IsZero()
}
