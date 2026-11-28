package purchasing

import (
	"fmt"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// RestockSpec is what NewRestockLine needs. It has no cost: the repository
// copies the unit cost from the supplier's item in SQL, so a restock line
// added by an admin, who never sees costs, keeps the owner's.
type RestockSpec struct {
	ID       shared.PurchaseLineID
	Supplier shared.SupplierID
	// Item holds a StockItem and no Order. Its Quantity is 1 to 9999.
	Item Item
}

// NewRestockLine returns a pending line that buys Item for the stock from
// Supplier ("Repor estoque", ADR 0032). It sits in "A comprar" on no
// supplier order until Send picks it, or it is received at the counter.
// It returns a ValidationError on "item.name" or "item.quantity" for a bad
// value, and a missing-argument error for an item that is not a restock
// item.
func NewRestockLine(s RestockSpec) (Line, error) {
	if s.ID.IsZero() || s.Supplier.IsZero() || !s.Item.Restock() {
		return Line{}, fmt.Errorf("restock line %v: %w", s.ID, errMissing)
	}
	if err := s.Item.validate("item", false); err != nil {
		return Line{}, err
	}
	return Line{id: s.ID, supplier: s.Supplier, item: s.Item.clone(), status: LinePending}, nil
}

// RemovePending cancels a pending restock line with the reason "removed",
// and returns it. It returns ErrLineClosed for a line in any other status:
// a line that was sent is the supplier's now. A line is never deleted.
func RemovePending(l Line) (Line, error) {
	if l.status != LinePending {
		return Line{}, fmt.Errorf("remove line %v: %w", l.id, ErrLineClosed)
	}
	l.cancel(CancelRemoved)
	return l, nil
}

// AddToPending returns the pending line with n more units: the defect of a
// restock line is bought again on the pending line of its stock item. It is
// the only way a line's quantity ever changes. It returns ErrLineClosed for
// a line that is not pending and a ValidationError on "quantity" when n is
// below 1 or the total passes 9999.
func AddToPending(l Line, n int) (Line, error) {
	if l.status != LinePending {
		return Line{}, fmt.Errorf("add to line %v: %w", l.id, ErrLineClosed)
	}
	total := l.item.Quantity + n
	if n < 1 || total > maxRestockQuantity {
		return Line{}, fieldError("quantity", msgRestockQuantity)
	}
	l.item = l.item.clone()
	l.item.Quantity = total
	return l, nil
}

// ReceiveAtCounter checks a pending restock line that arrived before it was
// sent in a pedido de compra (bought at the counter), "Tudo certo" or "Com
// defeito", on day today. It returns ErrLineClosed for a line that is not
// pending, and a ValidationError on "check" or "note" as SupplierOrder.Receive
// does. The line stays on no supplier order. It returns the line as it is
// now, for the caller to turn into stock or a replacement.
func ReceiveAtCounter(l Line, check Check, note string, today shared.CivilDate) (Line, error) {
	if l.status != LinePending {
		return Line{}, fmt.Errorf("receive line %v: %w", l.id, ErrLineClosed)
	}
	if today.IsZero() {
		return Line{}, fmt.Errorf("receive line %v: today: %w", l.id, errMissing)
	}
	kept, err := checkResult(check, note, "")
	if err != nil {
		return Line{}, err
	}
	l.item = l.item.clone()
	l.receive(check, kept, today)
	return l, nil
}
