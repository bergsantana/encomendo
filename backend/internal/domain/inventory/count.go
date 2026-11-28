package inventory

import (
	"fmt"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// CountLine is one counted row of a Contagem.
type CountLine struct {
	StockItem shared.StockItemID
	// Label is the item's name with its choices ("Capacete · Tamanho: M"),
	// used in the message when the row is refused.
	Label string
	// Level is the stock item as it is now, read under its lock.
	Level Level
	// Counted is "Contado": what is on the shelf, 0..1_000_000.
	Counted int
}

// Count returns the adjustments a Contagem makes, one for each row whose
// Counted differs from what is on hand, in the rows' order, with the reason
// "Contagem". A row with no difference gives none. The caller completes each
// with its ids, time, author and the count's id before NewAdjustment.
//
// Count refuses the whole save, with one *shared.ValidationError listing
// every bad row as "lines[i].counted", when a row is outside 0..1_000_000,
// is below what orders have reserved ("{item} tem {n} reservado para
// pedidos. Confira a contagem.") or repeats a stock item as "lines[i].stockItemId".
func Count(lines []CountLine) ([]AdjustmentSpec, error) {
	var (
		out    []AdjustmentSpec
		fields []shared.FieldError
		seen   = make(map[shared.StockItemID]bool, len(lines))
	)
	for i, l := range lines {
		if l.StockItem.IsZero() {
			return nil, fmt.Errorf("count line %d: %w", i, errArgument)
		}
		if seen[l.StockItem] {
			fields = append(fields, shared.FieldError{Field: fmt.Sprintf("lines[%d].stockItemId", i), Message: msgCountTwice})
			continue
		}
		seen[l.StockItem] = true
		if msg := refusal(l); msg != "" {
			fields = append(fields, shared.FieldError{Field: fmt.Sprintf("lines[%d].counted", i), Message: msg})
			continue
		}
		if l.Counted == l.Level.OnHand {
			continue
		}
		out = append(out, AdjustmentSpec{
			MovementSpec: MovementSpec{StockItem: l.StockItem},
			Level:        l.Level, NewOnHand: l.Counted, Reason: ReasonCount,
		})
	}
	if len(fields) > 0 {
		return nil, shared.NewValidationError(fields...)
	}
	return out, nil
}

// refusal returns the pt-BR message that refuses a row, or "" when it is fine.
func refusal(l CountLine) string {
	switch {
	case l.Counted < 0 || l.Counted > maxOnHand:
		return msgOnHandRange
	case l.Counted < l.Level.Reserved:
		return msgCountBelowReserved(l.Label, l.Level.Reserved)
	default:
		return ""
	}
}
