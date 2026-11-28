package order

import (
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/catalog"
	"github.com/bergsantana/encomendo/backend/internal/domain/schedule"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// MadeMove is a move the production board makes on an in-house item (ADR
// 0032):
//   - planned → in_production: the job starts, and the item counts from today;
//   - in_production → in_production: a move between stages, only a history
//     entry;
//   - in_production → planned: back to Na fila;
//   - in_production → ready with a check: "Tudo certo", or "Com defeito",
//     which needs Note and lands back on in_production in the first stage.
type MadeMove struct {
	Item  shared.OrderItemID
	To    ItemStatus
	Check *Check
	Note  string
	// Stage is the name of the stage the item is in after the move, for
	// the history ("Ana moveu {item} para {etapa}"); empty back in Na fila
	// and at Pronto.
	Stage string
}

// MoveMade applies a board move m on behalf of by. The caller makes sure
// the order's purchases may start (Purchasable), as the board lists only
// those orders. It returns
// errMissingToday, ErrOrderClosed, ErrItemNotFound, ErrInvalidItemMove for
// an item that is not in-house or a move the board does not make, and a
// ValidationError on "note" for a defect without a note.
func (o *Order) MoveMade(m MadeMove, today shared.CivilDate, now time.Time, by shared.Principal) error {
	it, err := o.movable(m.Item, today)
	if err != nil {
		return err
	}
	// ready → installed stays on the order (MovedByProduction): the board
	// never installs.
	if it.snapshot.SourcingMode != catalog.ModeInHouse || m.To == ItemInstalled {
		return ErrInvalidItemMove
	}
	entry := HistoryEntry{By: by.UserID(), At: now, Stage: m.Stage}
	if it.status == ItemInProduction && m.To == ItemInProduction && m.Check == nil {
		entry.Kind, entry.Item = HistoryProductionStage, m.Item
		o.addHistory(entry)
		return nil
	}
	if err := CanMoveItem(catalog.ModeInHouse, it.status, m.To, m.Check); err != nil {
		return err
	}
	if m.Check != nil && *m.Check == CheckDefective {
		if entry.Reason, err = defectNote(m.Note, it.snapshot.Name); err != nil {
			return err
		}
	}
	o.applyMove(it, m.To, m.Check, today, entry)
	o.restart(it, today)
	return nil
}

// restart keeps an in-house item's start day in step with its status after
// a board move: a start or a defect starts it today, back in Na fila it has
// none, and its forecast counts from there.
func (o *Order) restart(it *Item, today shared.CivilDate) {
	switch it.status {
	case ItemInProduction:
		it.startedOn = today
	case ItemPlanned:
		it.startedOn = shared.CivilDate{}
	default:
		return
	}
	it.expected = schedule.ExpectedDate(timing(*it), it.countFrom(o.base(today)))
}

// MovedByProduction reports whether the production board drives a move of
// the item to to: every move of an in-house item but ready → installed,
// while the store has Produção on (ADR 0032). The app layer refuses such a
// move on the order with ErrItemMovedByProduction.
func (i Item) MovedByProduction(boardOn bool, to ItemStatus) bool {
	if !boardOn || i.snapshot.SourcingMode != catalog.ModeInHouse {
		return false
	}
	return i.status != ItemReady || to != ItemInstalled
}

// ApplyProductionStarts gives the queued in-house items (planned, not
// started) that starts names the capacity plan's start day, and dates them
// from it: start plus production days plus options' days, never before the
// order's base day. The start is read-time data (ADR 0032): the plan
// depends on the whole store's queue, so it is never stored, and the app
// layer applies it before a write too, so a release dates and promises
// with the wait. today is the store's day.
func (o *Order) ApplyProductionStarts(starts map[shared.OrderItemID]shared.CivilDate, today shared.CivilDate) {
	base := o.base(today)
	for li := range o.lines {
		for ii := range o.lines[li].items {
			it := &o.lines[li].items[ii]
			start, ok := starts[it.id]
			if !ok || it.snapshot.SourcingMode != catalog.ModeInHouse || it.status != ItemPlanned {
				continue
			}
			it.plannedStart = start
			it.expected = schedule.ExpectedDate(timing(*it), it.countFrom(base))
		}
	}
	o.followForecast(today)
}
