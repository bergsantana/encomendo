package production

import (
	"context"
	"fmt"

	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/production"
	"github.com/bergsantana/encomendo/backend/internal/domain/schedule"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// weeksShown is how many weeks "Semanas" plans ahead (ADR 0032).
const weeksShown = 6

// Board returns the board (order:read). The order context lists the items;
// each is placed by its status: planned in Na fila, ready in Pronto, and in
// production in the stage of its job, or in the first stage when it has no
// job or its stage was removed. With mine, only the cards of jobs the caller
// is in charge of. It returns ErrProductionDisabled with Produção off.
func (s *Service) Board(ctx context.Context, mine bool) (BoardView, error) {
	var out BoardView
	err := s.run(ctx, identity.PermOrderRead, func(ctx context.Context, by shared.Principal) error {
		board, err := s.d.Orders.Production(ctx)
		if err != nil {
			return fmt.Errorf("read the board: %w", err)
		}
		list, err := s.d.Repo.Stages(ctx, by.TenantID())
		if err != nil {
			return fmt.Errorf("read the stages: %w", err)
		}
		recs, err := s.d.Repo.JobsOfItems(ctx, by.TenantID(), itemIDs(board.Items))
		if err != nil {
			return fmt.Errorf("read the jobs: %w", err)
		}
		names, err := s.assigneeNames(ctx, by.TenantID(), assigneesOf(recs))
		if err != nil {
			return err
		}
		out = newBoard(board, list, jobsByItem(recs), names, mineOf(by, mine))
		return nil
	})
	return out, err
}

// mineOf returns the user to filter by, or zero for every card.
func mineOf(by shared.Principal, mine bool) shared.UserID {
	if !mine {
		return shared.UserID{}
	}
	return by.UserID()
}

// boardBuilder places cards on the board's columns.
type boardBuilder struct {
	out    BoardView
	list   production.StageList
	column map[shared.StageID]int
}

func newBoard(board OrderBoard, list production.StageList, jobs map[shared.OrderItemID]production.JobRecord,
	names map[shared.UserID]string, only shared.UserID) BoardView {
	stages := stageListView(list)
	b := &boardBuilder{
		list: list, column: make(map[shared.StageID]int, len(stages.Stages)),
		out: BoardView{Today: board.Today, Stages: stages, Truncated: board.Truncated, Columns: make([]ColumnView, len(stages.Stages))},
	}
	for i, st := range stages.Stages {
		b.column[st.ID] = i
		b.out.Columns[i].Stage = st
	}
	for _, it := range board.Items {
		rec, hasJob := jobs[it.Item]
		if !only.IsZero() && (!hasJob || rec.Assignee != only) {
			continue
		}
		b.place(it, rec, hasJob, names)
	}
	return b.out
}

// place puts the card of it in the column its status says.
func (b *boardBuilder) place(it BoardItem, rec production.JobRecord, hasJob bool, names map[shared.UserID]string) {
	card := cardOf(it, rec, names)
	switch it.Status {
	case order.ItemPlanned:
		b.out.Queue = append(b.out.Queue, card)
	case order.ItemReady:
		b.out.Done = append(b.out.Done, card)
	case order.ItemInProduction:
		st := b.list.First()
		if hasJob && rec.State == production.JobInStage {
			st, _ = b.list.Find(rec.Stage) // a removed stage shows as the first
		}
		col := &b.out.Columns[b.column[st.ID]]
		col.Cards = append(col.Cards, card)
	}
}

func cardOf(it BoardItem, rec production.JobRecord, names map[shared.UserID]string) CardView {
	opts := make([]OptionView, len(it.Options))
	for i, o := range it.Options {
		opts[i] = OptionView{Name: o.Name, Label: o.Label}
	}
	return CardView{
		Order: it.Order, Number: it.Number.String(), OrderItem: it.Item, Name: it.Name, Quantity: it.Quantity,
		Options: opts, StartedOn: it.StartedOn, Start: it.Start, Expected: it.Expected, ArrivalLimit: it.ArrivalLimit,
		Alerts: it.Alerts, Assignee: rec.Assignee, AssigneeName: names[rec.Assignee], Version: rec.Version,
	}
}

func itemIDs(items []BoardItem) []shared.OrderItemID {
	ids := make([]shared.OrderItemID, len(items))
	for i, it := range items {
		ids[i] = it.Item
	}
	return ids
}

func jobsByItem(recs []production.JobRecord) map[shared.OrderItemID]production.JobRecord {
	out := make(map[shared.OrderItemID]production.JobRecord, len(recs))
	for _, r := range recs {
		out[r.OrderItem] = r
	}
	return out
}

// Weeks returns the plan of the next 6 weeks (order:read): this week's
// started units plus the queued items, in the board's order, placed by the
// same capacity plan the order context dates its forecast with, so a week
// here and the start day on the board never disagree (ADR 0032). It returns
// ErrProductionDisabled with Produção off.
func (s *Service) Weeks(ctx context.Context) (WeeksView, error) {
	var out WeeksView
	err := s.run(ctx, identity.PermOrderRead, func(ctx context.Context, _ shared.Principal) error {
		board, err := s.d.Orders.Production(ctx)
		if err != nil {
			return fmt.Errorf("read the board: %w", err)
		}
		out = weeksOf(board)
		return nil
	})
	return out, err
}

func weeksOf(board OrderBoard) WeeksView {
	var queue []schedule.Queued
	byKey := map[string]BoardItem{}
	for _, it := range board.Items {
		if it.Status != order.ItemPlanned {
			continue
		}
		key := it.Item.String()
		queue = append(queue, schedule.Queued{Key: key, Units: it.Quantity})
		byKey[key] = it
	}
	loads := schedule.Loads(planOf(board), queue, weeksShown)
	out := WeeksView{Today: board.Today, Limit: board.Capacity, Truncated: board.Truncated, Weeks: make([]WeekView, len(loads))}
	for i, l := range loads {
		w := WeekView{Start: l.Start, Used: l.Used, Items: startedIn(board, l.Start)}
		for _, key := range l.Keys {
			it := byKey[key]
			w.Items = append(w.Items, WeekItemView{
				Order: it.Order, Number: it.Number.String(), OrderItem: it.Item, Name: it.Name, Quantity: it.Quantity, Start: it.Start,
			})
		}
		out.Weeks[i] = w
	}
	return out
}

// startedIn returns the items of board started in the week from monday,
// in board order: they count in the week's units, so they are listed with
// it ("its jobs", docs/product/design-document.md, Milestone 6 screens).
func startedIn(board OrderBoard, monday shared.CivilDate) []WeekItemView {
	var out []WeekItemView
	for _, it := range board.Items {
		if it.StartedOn.IsZero() || it.StartedOn.Before(monday) || !it.StartedOn.Before(monday.AddDays(7)) {
			continue
		}
		out = append(out, WeekItemView{
			Order: it.Order, Number: it.Number.String(), OrderItem: it.Item, Name: it.Name, Quantity: it.Quantity, Start: it.StartedOn,
		})
	}
	return out
}

// planOf is the capacity the order context plans with.
func planOf(board OrderBoard) schedule.Capacity {
	return schedule.Capacity{Limit: board.Capacity, Today: board.Today, StartedThisWeek: board.StartedThisWeek}
}

// Today returns Hoje's "Produção desta semana": the units started this week
// and the capacity (order:read). With Produção off it answers a view with
// Enabled false, never an error, so Hoje can ask without knowing.
func (s *Service) Today(ctx context.Context) (TodayView, error) {
	if _, err := authz.Require(ctx, identity.PermOrderRead); err != nil {
		return TodayView{}, err
	}
	var out TodayView
	err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		on, err := s.d.Store.ProductionEnabled(ctx)
		if err != nil {
			return fmt.Errorf("read the Produção setting: %w", err)
		}
		if !on {
			return nil
		}
		board, err := s.d.Orders.Production(ctx)
		if err != nil {
			return fmt.Errorf("read the board: %w", err)
		}
		out = TodayView{Enabled: true, Started: board.StartedThisWeek, Limit: board.Capacity}
		return nil
	})
	return out, err
}

// OrderJobs returns the jobs of the items of one order, for the order
// screen (order:read), in the board's item order. An item in Na fila with
// no job row yet is listed as queued, version 0, so the screen says "Na
// fila" (docs/product/design-document.md, Milestone 6 screens). An in-house
// item in production with no job is not listed: the screen shows it in the
// first stage. With Produção off it answers none.
func (s *Service) OrderJobs(ctx context.Context, id shared.OrderID) ([]JobView, error) {
	by, err := authz.Require(ctx, identity.PermOrderRead)
	if err != nil {
		return nil, err
	}
	out := []JobView{}
	err = s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		on, err := s.d.Store.ProductionEnabled(ctx)
		if err != nil {
			return fmt.Errorf("read the Produção setting: %w", err)
		}
		if !on {
			return nil
		}
		list, err := s.d.Repo.Stages(ctx, by.TenantID())
		if err != nil {
			return fmt.Errorf("read the stages: %w", err)
		}
		recs, err := s.d.Repo.JobsOfOrder(ctx, by.TenantID(), id)
		if err != nil {
			return fmt.Errorf("read the jobs of order %s: %w", id, err)
		}
		views, err := s.jobViews(ctx, by.TenantID(), list, recs)
		if err != nil {
			return err
		}
		board, err := s.d.Orders.Production(ctx)
		if err != nil {
			return fmt.Errorf("read the board: %w", err)
		}
		out = withQueued(id, views, board)
		return nil
	})
	return out, err
}

// withQueued returns the jobs of order id in the board's item order, with a
// queued view for each of its items in Na fila that has no job row yet;
// jobs of items not on the board (a closed order) follow.
func withQueued(id shared.OrderID, jobs []JobView, board OrderBoard) []JobView {
	byItem := make(map[shared.OrderItemID]JobView, len(jobs))
	for _, j := range jobs {
		byItem[j.OrderItem] = j
	}
	out := []JobView{}
	for _, it := range board.Items {
		if it.Order != id {
			continue
		}
		j, ok := byItem[it.Item]
		switch {
		case ok:
			out = append(out, j)
			delete(byItem, it.Item)
		case it.Status == order.ItemPlanned:
			out = append(out, JobView{Order: id, OrderItem: it.Item, State: production.JobQueued})
		}
	}
	for _, j := range jobs {
		if _, left := byItem[j.OrderItem]; left {
			out = append(out, j)
		}
	}
	return out
}
