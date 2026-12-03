package charge

import (
	"fmt"
	"testing"
)

var chargeStates = []State{StateOpen, StatePaid, StateExpired, StateCancelled, StateRefunded, StateContested, StateToRefund}

var attemptStates = []AttemptState{
	AttemptPending, AttemptConfirmed, AttemptReceived, AttemptCancelled,
	AttemptRefunded, AttemptPartiallyRefunded, AttemptContested, AttemptToRefund,
}

func TestCanMoveCharge_EveryPair(t *testing.T) {
	t.Parallel()

	// Written out by hand, apart from the table in states.go, so a change
	// to either shows here (ADR 0039 sections 2, 6 and 7).
	want := map[string]bool{
		"open>paid": true, "open>expired": true, "open>cancelled": true, "open>to_refund": true,
		"expired>paid": true, "expired>to_refund": true,
		"cancelled>paid": true, "cancelled>to_refund": true,
		"paid>refunded": true, "paid>contested": true, "paid>to_refund": true,
		"refunded>to_refund": true,
		"to_refund>paid":     true, "to_refund>refunded": true, "to_refund>contested": true,
		"contested>paid": true, "contested>to_refund": true, "contested>refunded": true,
	}
	for _, from := range chargeStates {
		for _, to := range chargeStates {
			key := fmt.Sprintf("%s>%s", from, to)
			if got := CanMoveCharge(from, to); got != want[key] {
				t.Errorf("CanMoveCharge(%s) = %v, want %v", key, got, want[key])
			}
		}
		if !from.Valid() {
			t.Errorf("%s is not valid", from)
		}
	}
	if State("paga").Valid() || CanMoveCharge("paga", StatePaid) {
		t.Error("an unknown state is valid")
	}
}

func TestCanMoveAttempt_EveryPair(t *testing.T) {
	t.Parallel()

	want := map[string]bool{
		"pending>confirmed": true, "pending>received": true, "pending>cancelled": true, "pending>to_refund": true,
		"cancelled>confirmed": true, "cancelled>received": true, "cancelled>to_refund": true,
		"confirmed>received": true, "confirmed>partially_refunded": true, "confirmed>refunded": true, "confirmed>contested": true,
		"received>partially_refunded": true, "received>refunded": true, "received>contested": true,
		"partially_refunded>partially_refunded": true, "partially_refunded>refunded": true, "partially_refunded>contested": true,
		"contested>received": true, "contested>to_refund": true, "contested>refunded": true,
		"to_refund>confirmed": true, "to_refund>received": true, "to_refund>refunded": true, "to_refund>contested": true,
	}
	for _, from := range attemptStates {
		for _, to := range attemptStates {
			key := fmt.Sprintf("%s>%s", from, to)
			if got := CanMoveAttempt(from, to); got != want[key] {
				t.Errorf("CanMoveAttempt(%s) = %v, want %v", key, got, want[key])
			}
		}
		if !from.Valid() {
			t.Errorf("%s is not valid", from)
		}
	}
	if AttemptState("paid").Valid() {
		t.Error("an unknown state is valid")
	}
}
