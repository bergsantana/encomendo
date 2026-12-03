package charge

// State is where a Cobrança stands. The values are part of the API
// contract: "Aberta", "Paga", "Expirada", "Cancelada", "Devolvida",
// "Contestada", "A devolver" (docs/product/design-document.md, Milestone 10
// screens).
type State string

// The charge states.
const (
	StateOpen      State = "open"
	StatePaid      State = "paid"
	StateExpired   State = "expired"
	StateCancelled State = "cancelled"
	StateRefunded  State = "refunded"
	StateContested State = "contested"
	// StateToRefund is "A devolver": paid after the amount stopped fitting
	// what the order owes, so the order never recorded it (ADR 0039 section
	// 6). Hoje lists it until the owner refunds it.
	StateToRefund State = "to_refund"
)

// Valid reports whether s is a known state.
func (s State) Valid() bool { _, ok := chargeMoves[s]; return ok }

// chargeMoves is every move a charge makes. A payment may still arrive on
// an expired or cancelled charge (a Pix paid as it was cancelled): it is
// recorded when it fits, else "A devolver", never lost (ADR 0039 section
// 6). The client may also pay a cancelled code of a charge already paid,
// refunded, or lost in a chargeback: that money is "A devolver" too, so a
// refunded charge moves back to it, and a paid one whose recorded payment
// went back while another waits for its refund does as well. "A devolver"
// may still be recorded later, when the order owes it again. A chargeback
// the store wins goes back to paid, or to "A devolver" when the order never
// recorded it; one it loses is refunded (section 7).
var chargeMoves = map[State][]State{
	StateOpen:      {StatePaid, StateExpired, StateCancelled, StateToRefund},
	StateExpired:   {StatePaid, StateToRefund},
	StateCancelled: {StatePaid, StateToRefund},
	StatePaid:      {StateRefunded, StateContested, StateToRefund},
	StateToRefund:  {StatePaid, StateRefunded, StateContested},
	StateContested: {StatePaid, StateToRefund, StateRefunded},
	StateRefunded:  {StateToRefund},
}

// CanMoveCharge reports whether a charge may go from from to to.
func CanMoveCharge(from, to State) bool { return allowed(chargeMoves[from], to) }

// AttemptState is where one provider payment of a Cobrança stands. The
// values follow the provider's payment life: pending until paid; a card is
// confirmed at once and received when the money lands, a Pix is received at
// once (ADR 0039 section 8).
type AttemptState string

// The attempt states.
const (
	AttemptPending           AttemptState = "pending"
	AttemptConfirmed         AttemptState = "confirmed"
	AttemptReceived          AttemptState = "received"
	AttemptCancelled         AttemptState = "cancelled"
	AttemptRefunded          AttemptState = "refunded"
	AttemptPartiallyRefunded AttemptState = "partially_refunded"
	AttemptContested         AttemptState = "contested"
	AttemptToRefund          AttemptState = "to_refund"
)

// Valid reports whether s is a known state.
func (s AttemptState) Valid() bool { _, ok := attemptMoves[s]; return ok }

// paid reports whether the money of an attempt in s arrived and is still
// with the store, all or part of it.
func (s AttemptState) paid() bool {
	return s == AttemptConfirmed || s == AttemptReceived || s == AttemptPartiallyRefunded
}

// attemptMoves is every move an attempt makes. A cancelled attempt may
// still be paid (the provider raced the cancel). "A devolver" goes back
// whole: it never counted on the order, so a partial refund of it means
// nothing; it may still be recorded later, as received. Partial refunds
// may follow each other.
var attemptMoves = map[AttemptState][]AttemptState{
	AttemptPending:           {AttemptConfirmed, AttemptReceived, AttemptCancelled, AttemptToRefund},
	AttemptCancelled:         {AttemptConfirmed, AttemptReceived, AttemptToRefund},
	AttemptConfirmed:         {AttemptReceived, AttemptPartiallyRefunded, AttemptRefunded, AttemptContested},
	AttemptReceived:          {AttemptPartiallyRefunded, AttemptRefunded, AttemptContested},
	AttemptPartiallyRefunded: {AttemptPartiallyRefunded, AttemptRefunded, AttemptContested},
	AttemptContested:         {AttemptReceived, AttemptToRefund, AttemptRefunded},
	AttemptToRefund:          {AttemptConfirmed, AttemptReceived, AttemptRefunded, AttemptContested},
	AttemptRefunded:          nil,
}

// CanMoveAttempt reports whether an attempt may go from from to to.
func CanMoveAttempt(from, to AttemptState) bool { return allowed(attemptMoves[from], to) }

func allowed[S comparable](moves []S, to S) bool {
	for _, m := range moves {
		if m == to {
			return true
		}
	}
	return false
}
