package production

import (
	"github.com/bergsantana/encomendo/backend/internal/domain/production"
	"github.com/bergsantana/encomendo/backend/internal/domain/schedule"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// StageView is one stage of the board.
type StageView struct {
	ID   shared.StageID
	Name string
}

// StageListView is the store's stages in board order, with the version the
// owner sends back when saving; 0 is the default list nobody saved.
type StageListView struct {
	Stages  []StageView
	Version int
}

// JobView is a job as the board and the order screen show it. Assignee is
// zero when nobody is in charge; AssigneeName is empty for a person who left
// the store. Version is 0 for an item with no job yet, which is the version
// the next write sends.
type JobView struct {
	Order        shared.OrderID
	OrderItem    shared.OrderItemID
	State        production.JobState
	Stage        *StageView // set only in a stage
	Assignee     shared.UserID
	AssigneeName string
	Version      int
}

// OptionView is one option the client chose, as the workshop reads it.
type OptionView struct {
	Name  string
	Label string
}

// CardView is one item on the board with its job.
type CardView struct {
	Order        shared.OrderID
	Number       string // "P-0231"
	OrderItem    shared.OrderItemID
	Name         string
	Quantity     int
	Options      []OptionView
	StartedOn    shared.CivilDate // zero while queued
	Start        shared.CivilDate // the plan's start day while queued
	Expected     shared.CivilDate
	ArrivalLimit shared.CivilDate
	Alerts       []schedule.Alert
	Assignee     shared.UserID
	AssigneeName string
	Version      int // 0 when the item has no job
}

// ColumnView is one stage of the board with the cards in it.
type ColumnView struct {
	Stage StageView
	Cards []CardView
}

// BoardView is the board: "Na fila", one column per stage, "Pronto". Queue
// keeps the plan's order; the cards of a column and Done keep the order
// context's. Truncated is true when the store has more active orders than
// the board reads.
type BoardView struct {
	Today     shared.CivilDate
	Stages    StageListView
	Queue     []CardView
	Columns   []ColumnView
	Done      []CardView
	Truncated bool
}

// WeekItemView is one queued item that starts or runs in a week.
type WeekItemView struct {
	Order     shared.OrderID
	Number    string
	OrderItem shared.OrderItemID
	Name      string
	Quantity  int
	Start     shared.CivilDate // the item's start day, as on the board
}

// WeekView is one week of the plan: its Monday, the units spent in it and
// the items that start or run in it.
type WeekView struct {
	Start shared.CivilDate
	Used  int
	Items []WeekItemView
}

// WeeksView is the plan of the next 6 weeks. Limit is the store's units per
// week, 0 for no limit.
type WeeksView struct {
	Today     shared.CivilDate
	Limit     int
	Weeks     []WeekView
	Truncated bool
}

// TodayView is Hoje's "Produção desta semana": the units started this week
// of the capacity (Limit 0 is no limit). Enabled is false with Produção
// off, and the line stays out of Hoje.
type TodayView struct {
	Enabled bool
	Started int
	Limit   int
}
