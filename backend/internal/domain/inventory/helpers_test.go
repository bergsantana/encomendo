package inventory_test

import (
	"errors"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/inventory"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/testkit"
)

var at = time.Date(2026, 12, 1, 15, 0, 0, 0, time.UTC)

func zeroTime() time.Time { return time.Time{} }

func choiceID() shared.ChoiceID { return shared.ChoiceID(testkit.NextID()) }

func choices(n int) []shared.ChoiceID {
	out := make([]shared.ChoiceID, n)
	for i := range out {
		out[i] = choiceID()
	}
	return out
}

func intp(v int) *int { return &v }

// stockItemID is a fresh stock item id.
func stockItemID() shared.StockItemID { return shared.StockItemID(testkit.NextID()) }

// mspec is a movement spec of a fresh stock item.
func mspec() inventory.MovementSpec {
	return inventory.MovementSpec{
		Tenant: shared.TenantID(testkit.NextID()), ID: shared.MovementID(testkit.NextID()),
		StockItem: stockItemID(), By: shared.UserID(testkit.NextID()), At: at,
	}
}

// ospec is a movement spec that refers to an order item, as a consumption needs.
func ospec() inventory.MovementSpec {
	s := mspec()
	s.Order = shared.OrderID(testkit.NextID())
	s.OrderItem = shared.OrderItemID(testkit.NextID())
	return s
}

// reserve returns an active reservation of quantity units.
func reserve(t *testing.T, quantity int) *inventory.Reservation {
	t.Helper()
	r, err := inventory.NewReservation(inventory.ReservationSpec{
		Tenant: shared.TenantID(testkit.NextID()), ID: shared.ReservationID(testkit.NextID()),
		StockItem: stockItemID(), Order: shared.OrderID(testkit.NextID()), OrderItem: shared.OrderItemID(testkit.NextID()),
		Quantity: quantity, Level: inventory.Level{OnHand: 100}, Now: at,
	})
	if err != nil {
		t.Fatalf("NewReservation: %v", err)
	}
	return r
}

// fieldOf returns the message of the field error on field, or "" when err
// is not a validation error with that field.
func fieldOf(err error, field string) string {
	var ve *shared.ValidationError
	if !errors.As(err, &ve) {
		return ""
	}
	for _, f := range ve.Fields {
		if f.Field == field {
			return f.Message
		}
	}
	return ""
}
