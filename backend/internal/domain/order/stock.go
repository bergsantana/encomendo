package order

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/bergsantana/encomendo/backend/internal/domain/catalog"
	"github.com/bergsantana/encomendo/backend/internal/domain/schedule"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// StockState is what the stock gave a stock item when its order was
// released (ADR 0032). The values are part of the API contract.
type StockState string

// The stock states. The zero value means not decided yet: the order was
// not released, or the item was added after.
const (
	// StockReserved: the stock held the whole quantity; the item is
	// reserved, then installed ("Reservado do estoque").
	StockReserved StockState = "reserved"
	// StockOutOfStock: the stock could not hold it; the item is bought
	// whole, as a to_order item ("Sem estoque").
	StockOutOfStock StockState = "out_of_stock"
	// StockNotUsed: Estoque was off when the order was released; the item
	// is bought, as before milestone 6.
	StockNotUsed StockState = "not_used"
)

// Valid reports whether s is a known state; "" (not decided) is valid too.
func (s StockState) Valid() bool {
	return s == "" || s == StockReserved || s == StockOutOfStock || s == StockNotUsed
}

// maxNoteRunes bounds a defect's note ("O que houve?").
const maxNoteRunes = 500

// StockCandidates returns the items whose stock must be decided now: stock
// items not decided yet, still to buy, of an order that is Purchasable with
// the store's "Liberar compras antes do sinal" (ADR 0032: stock is reserved
// when Compras starts). A closed order has none.
func (o *Order) StockCandidates(beforeDeposit bool) []Item {
	if !o.Purchasable(beforeDeposit) {
		return nil
	}
	var out []Item
	for _, it := range o.Items() {
		if it.snapshot.SourcingMode == catalog.ModeStock && it.stock == "" && it.status == ItemToBuy {
			out = append(out, it)
		}
	}
	return out
}

// SettleStock records what the stock gave an item, on behalf of the store:
// its history entry has no user ("O sistema reservou …"; ADR 0032).
//   - An undecided item that was held is reserved, expected on the release
//     day plus its options' days.
//   - An undecided item that was not held stays to buy, Sem estoque, with
//     its supplier's lead time from the release day.
//   - A reserved item no longer held (a change asked more than is
//     available) goes back to buy, Sem estoque, expected again from today.
//
// A reserved item still held needs nothing. The caller settles only the
// StockCandidates and the items it holds, so the order is Purchasable. It
// returns errMissingToday,
// ErrOrderClosed, ErrItemNotFound, and ErrInvalidItemMove for an item that
// is not stock or in none of those states.
func (o *Order) SettleStock(item shared.OrderItemID, held bool, today shared.CivilDate, now time.Time) error {
	it, err := o.movable(item, today)
	if err != nil {
		return err
	}
	if it.snapshot.SourcingMode != catalog.ModeStock {
		return ErrInvalidItemMove
	}
	switch {
	case it.stock == "" && it.status == ItemToBuy && held:
		it.status, it.stock = ItemReserved, StockReserved
		it.expected = schedule.ExpectedDate(timing(*it), o.base(today))
		o.addHistory(HistoryEntry{Kind: HistoryStockReserved, At: now, Item: item, ItemFrom: ItemToBuy, ItemTo: ItemReserved})
	case it.stock == "" && it.status == ItemToBuy:
		// Bought whole: from the base day with the supplier's lead time,
		// whatever a quote had read off the shelf (ApplyStockAvailability).
		it.stock, it.onShelf = StockOutOfStock, false
		it.expected = schedule.ExpectedDate(timing(*it), o.base(today))
		o.addHistory(HistoryEntry{Kind: HistoryOutOfStock, At: now, Item: item})
	case it.stock == StockReserved && it.status == ItemReserved && held:
		return nil
	case it.stock == StockReserved && it.status == ItemReserved:
		o.loseReservation(it, today)
		o.addHistory(HistoryEntry{Kind: HistoryOutOfStock, At: now, Item: item, ItemFrom: ItemReserved, ItemTo: ItemToBuy})
	default:
		return ErrInvalidItemMove
	}
	return nil
}

// loseReservation sends a reserved item to be bought whole: to buy, Sem
// estoque, expected again from today with its supplier's lead time.
func (o *Order) loseReservation(it *Item, today shared.CivilDate) {
	it.status, it.stock, it.arrivedOn = ItemToBuy, StockOutOfStock, shared.CivilDate{}
	it.expected = schedule.ExpectedDate(timing(*it), today)
}

// SkipStock marks an undecided stock item as not using stock, because
// Estoque was off when its order was released (ADR 0032). It records no
// history: nothing happened to the item. It returns ErrOrderClosed,
// ErrItemNotFound, and ErrInvalidItemMove for an item that is not an
// undecided stock item.
func (o *Order) SkipStock(item shared.OrderItemID) error {
	if o.Closed() {
		return ErrOrderClosed
	}
	it := o.item(item)
	if it == nil {
		return ErrItemNotFound
	}
	if it.snapshot.SourcingMode != catalog.ModeStock || it.stock != "" {
		return ErrInvalidItemMove
	}
	it.stock = StockNotUsed
	return nil
}

// WriteOffStock records a defective unit of a reserved item ("Com defeito",
// "O que houve?"), on behalf of by. stillHeld is what the stock said once
// the unit left: another unit took its place, so the item stays reserved;
// otherwise its reservation was released and it goes to be bought whole,
// Sem estoque, from today (ADR 0032). It returns errMissingToday,
// ErrOrderClosed, ErrItemNotFound, ErrInvalidItemMove for an item that is
// not reserved, and a ValidationError on "note" for a note that is empty or
// over 500 characters.
func (o *Order) WriteOffStock(item shared.OrderItemID, note string, stillHeld bool, today shared.CivilDate, now time.Time, by shared.Principal) error {
	it, err := o.movable(item, today)
	if err != nil {
		return err
	}
	if it.status != ItemReserved {
		return ErrInvalidItemMove
	}
	note, err = defectNote(note, it.snapshot.Name)
	if err != nil {
		return err
	}
	entry := HistoryEntry{Kind: HistoryStockDefect, By: by.UserID(), At: now, Item: item, Reason: note}
	if !stillHeld {
		o.loseReservation(it, today)
		entry.ItemFrom, entry.ItemTo = ItemReserved, ItemToBuy
	}
	o.addHistory(entry)
	return nil
}

// defectNote returns a defect's note trimmed, or a ValidationError on
// "note" when it is empty or over 500 characters, in the wording of
// Receber itens ("Conte o que houve com {item}.").
func defectNote(note, item string) (string, error) {
	note = strings.TrimSpace(note)
	if n := utf8.RuneCountInString(note); n < 1 || n > maxNoteRunes {
		return "", fieldError("note", fmt.Sprintf(msgDefectNote, item))
	}
	return note, nil
}

// ApplyStockAvailability tells the order which of its undecided stock items
// the stock could hold now (the reserver's Available; no hold), and dates
// those ready on the base day plus their options' days. It is read-time
// data, like the capacity plan: a quote, a creation and a release date and
// promise with it, and SettleStock decides for good when the order's
// purchases may start (ADR 0032). Before the release the promise follows.
func (o *Order) ApplyStockAvailability(available map[shared.OrderItemID]bool, today shared.CivilDate) {
	base := o.base(today)
	for li := range o.lines {
		for ii := range o.lines[li].items {
			it := &o.lines[li].items[ii]
			on, asked := available[it.id]
			if !asked || it.snapshot.SourcingMode != catalog.ModeStock || it.stock != "" || it.status != ItemToBuy {
				continue
			}
			it.onShelf = on
			it.expected = schedule.ExpectedDate(timing(*it), base)
		}
	}
	o.followForecast(today)
}

// StockUndecided returns the stock items whose stock is not decided yet,
// still to buy: what a quote or a release asks the stock about.
func (o *Order) StockUndecided() []Item {
	var out []Item
	for _, it := range o.Items() {
		if it.snapshot.SourcingMode == catalog.ModeStock && it.stock == "" && it.status == ItemToBuy {
			out = append(out, it)
		}
	}
	return out
}
