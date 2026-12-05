package campaigns

import (
	"slices"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

func TestRecipientState_Moves(t *testing.T) {
	t.Parallel()
	all := []RecipientState{RecipientQueued, RecipientClaimed, RecipientSent, RecipientDelivered, RecipientRead, RecipientFailed, RecipientNotSent}
	allowed := map[RecipientState][]RecipientState{
		RecipientQueued:    {RecipientClaimed, RecipientNotSent},
		RecipientClaimed:   {RecipientSent, RecipientFailed, RecipientNotSent, RecipientQueued},
		RecipientSent:      {RecipientDelivered, RecipientRead, RecipientFailed},
		RecipientDelivered: {RecipientRead},
	}
	for _, from := range all {
		for _, to := range all {
			if got := from.CanMoveTo(to); got != slices.Contains(allowed[from], to) {
				t.Errorf("%s -> %s = %v", from, to, got)
			}
		}
	}
	for _, to := range all {
		var want []RecipientState
		for _, from := range all {
			if from.CanMoveTo(to) {
				want = append(want, from)
			}
		}
		if got := MovesInto(to); !slices.Equal(got, want) {
			t.Errorf("MovesInto(%s) = %v, want %v", to, got, want)
		}
	}
	for _, k := range []FailureKind{FailureNotOnWhatsApp, FailureStoppedOffers, FailureMetaLimit, FailureOther} {
		if !k.Valid() {
			t.Errorf("%s invalid", k)
		}
	}
	if FailureKind("x").Valid() {
		t.Error("an unknown kind is valid")
	}
}

func TestSelect(t *testing.T) {
	t.Parallel()
	people := []Person{
		{Phone: "5511999990001", CustomerName: "maria silva"},
		{Phone: "5511999990001", CustomerName: "Duplicada"},
		{Phone: "5511999990002", LeadName: "João"},
		{Phone: "5511999990003", CustomerName: "Ana", Recent: true},
		{Phone: "5511999990004"},
		{Phone: "5511999990005", CustomerName: "123", LeadName: "Bia"},
		{Phone: "not a phone", CustomerName: "X"},
		{Phone: "5511999990006", Recent: true},
	}
	count, picks := Select(people, true)
	if count != (Count{InAudience: 6, SkippedRecent: 2, SkippedNoName: 1}) || count.Recipients() != 3 {
		t.Errorf("count = %+v", count)
	}
	want := []Pick{{"5511999990001", "Maria"}, {"5511999990002", "João"}, {"5511999990005", "Bia"}}
	if !slices.Equal(picks, want) {
		t.Errorf("picks = %+v", picks)
	}
	count, picks = Select(people, false)
	if count != (Count{InAudience: 6, SkippedRecent: 2}) || len(picks) != 4 || picks[0].FirstName != "" {
		t.Errorf("without the name: %+v %+v", count, picks)
	}
}

func TestCostAndDays(t *testing.T) {
	t.Parallel()
	if got := EstimatedCost(120, testRate()); got.Cents() != 3840 || got.Currency() != "BRL" {
		t.Errorf("EstimatedCost = %v", got)
	}
	if got := EstimatedCost(0, testRate()); got.Cents() != 0 {
		t.Errorf("EstimatedCost(0) = %v", got)
	}
	if got := EstimatedCost(3, shared.Money{}); got != (shared.Money{}) {
		t.Errorf("a rate with no currency = %v", got)
	}
	tests := []struct{ n, limit, want int }{
		{0, 250, 0}, {-1, 250, 0}, {1, 0, 1}, {1000, 0, 1}, {250, 250, 1}, {251, 250, 2}, {2000, 250, 8},
	}
	for _, tt := range tests {
		if got := SendingDays(tt.n, tt.limit); got != tt.want {
			t.Errorf("SendingDays(%d, %d) = %d, want %d", tt.n, tt.limit, got, tt.want)
		}
	}
}

func TestSendingWindow(t *testing.T) {
	t.Parallel()
	sp, err := time.LoadLocation("America/Sao_Paulo")
	if err != nil {
		t.Skip("no time zone data")
	}
	at := func(d, h, m int) time.Time { return time.Date(2026, 12, d, h, m, 0, 0, sp) }
	tests := []struct {
		name string
		now  time.Time
		open bool
		next time.Time
	}{
		{"8h59 waits for 9h", at(4, 8, 59), false, at(4, 9, 0)},
		{"9h opens", at(4, 9, 0), true, time.Time{}},
		{"19h59 is open", at(4, 19, 59), true, time.Time{}},
		{"20h waits for tomorrow", at(4, 20, 0), false, at(5, 9, 0)},
		{"23h waits for tomorrow", at(4, 23, 30), false, at(5, 9, 0)},
		{"the last day of the year", at(31, 21, 0), false, time.Date(2027, 1, 1, 9, 0, 0, 0, sp)},
		{"UTC noon is 9h in São Paulo", time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC), true, time.Time{}},
	}
	for _, tt := range tests {
		open, next := SendingWindow(tt.now, sp)
		if open != tt.open || !next.Equal(tt.next) {
			t.Errorf("%s: %v %v, want %v %v", tt.name, open, next, tt.open, tt.next)
		}
	}
	if open, _ := SendingWindow(time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC), nil); !open {
		t.Error("a nil zone reads as UTC")
	}
}
