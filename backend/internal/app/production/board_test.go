package production_test

import (
	"testing"

	appproduction "github.com/bergsantana/encomendo/backend/internal/app/production"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/production"
	"github.com/bergsantana/encomendo/backend/internal/domain/schedule"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

func cardNames(cs []appproduction.CardView) []string {
	out := make([]string, len(cs))
	for i, c := range cs {
		out[i] = c.Name
	}
	return out
}

func sameNames(t *testing.T, what string, got []appproduction.CardView, want ...string) {
	t.Helper()
	g := cardNames(got)
	if len(g) != len(want) {
		t.Errorf("%s = %v, want %v", what, g, want)
		return
	}
	for i := range want {
		if g[i] != want[i] {
			t.Errorf("%s = %v, want %v", what, g, want)
			return
		}
	}
}

func TestBoard_PlacesEveryItemByStatusAndJob(t *testing.T) {
	w := newWorld(t)
	w.stages("Corte", "Costura")
	w.queued("Na fila sem job")
	assigned := w.queued("Na fila com job")
	noJob := w.item("Em produção sem job", 2, order.ItemInProduction)
	sewing := w.queued("Na costura")
	w.item("Pronto", 1, order.ItemReady)
	ana := w.staff.UserID()
	_, err := w.svc.Assign(w.ctx(w.owner), appproduction.AssignInput{JobInput: in(assigned, 0), Assignee: &ana})
	ok(t, err)
	v, err := w.svc.Start(w.ctx(w.staff), in(sewing, 0))
	ok(t, err)
	_, err = w.svc.Next(w.ctx(w.staff), in(sewing, v.Version))
	ok(t, err)

	b, err := w.svc.Board(w.ctx(w.viewer), false)
	ok(t, err)

	if b.Today != w.today || b.Stages.Version != 1 || len(b.Stages.Stages) != 2 || len(b.Columns) != 2 {
		t.Errorf("board = %+v", b)
	}
	sameNames(t, "Na fila", b.Queue, "Na fila sem job", "Na fila com job")
	sameNames(t, "Corte", b.Columns[0].Cards, "Em produção sem job")
	sameNames(t, "Costura", b.Columns[1].Cards, "Na costura")
	sameNames(t, "Pronto", b.Done, "Pronto")
	if c := b.Queue[1]; c.Assignee != ana || c.AssigneeName != "Ana Souza" || c.Version != 1 {
		t.Errorf("assigned card = %+v, want Ana's at version 1", c)
	}
	if c := b.Queue[0]; !c.Assignee.IsZero() || c.Version != 0 {
		t.Errorf("card with no job = %+v, want nobody and version 0", c)
	}
	c := b.Columns[0].Cards[0]
	if c.Number != noJob.Number.String() || c.Quantity != 2 || len(c.Options) != 1 || c.Options[0].Label != "Vermelha" ||
		c.ArrivalLimit != noJob.ArrivalLimit || c.StartedOn != w.today {
		t.Errorf("card = %+v, want the order's facts", c)
	}
}

func TestBoard_MineFiltersByAssignee(t *testing.T) {
	w := newWorld(t)
	mine := w.queued("Minha")
	theirs := w.queued("Dela")
	w.queued("De ninguém")
	_, err := w.svc.Take(w.ctx(w.staff), in(mine, 0))
	ok(t, err)
	_, err = w.svc.Take(w.ctx(w.staff2), in(theirs, 0))
	ok(t, err)

	b, err := w.svc.Board(w.ctx(w.staff), true)
	ok(t, err)
	sameNames(t, "Minhas", b.Queue, "Minha")

	all, err := w.svc.Board(w.ctx(w.staff), false)
	ok(t, err)
	if len(all.Queue) != 3 {
		t.Errorf("unfiltered queue holds %d cards, want 3", len(all.Queue))
	}
}

func TestBoard_AJobInARemovedStageShowsInTheFirst(t *testing.T) {
	w := newWorld(t)
	w.stages("Corte", "Costura")
	it := w.queued("Banco de couro")
	_, err := w.svc.Start(w.ctx(w.staff), in(it, 0))
	ok(t, err)
	// The order is cancelled, so Corte may go; the order is then reopened
	// and the item is back in production, its job pointing at the old stage.
	w.orders.Cancel(it.Item)
	cur, err := w.svc.Stages(w.ctx(w.owner))
	ok(t, err)
	_, err = w.svc.SetStages(w.ctx(w.owner), appproduction.StagesInput{
		Version: cur.Version, Stages: []appproduction.StageInput{{ID: cur.Stages[1].ID, Name: "Costura"}},
	})
	ok(t, err)
	it.Status, it.StartedOn = order.ItemInProduction, w.today
	w.orders.AddItem(it)

	b, err := w.svc.Board(w.ctx(w.staff), false)
	ok(t, err)

	if len(b.Columns) != 1 || len(b.Columns[0].Cards) != 1 {
		t.Fatalf("columns = %+v, want the card in the only stage", b.Columns)
	}
	jobs, err := w.svc.OrderJobs(w.ctx(w.staff), it.Order)
	ok(t, err)
	if len(jobs) != 1 || jobs[0].Stage == nil || jobs[0].Stage.Name != "Costura" {
		t.Errorf("OrderJobs = %+v, want the lost stage shown as the first", jobs)
	}
}

func TestBoard_TruncatedAndEmpty(t *testing.T) {
	w := newWorld(t)
	w.orders.SetTruncated(true)
	b, err := w.svc.Board(w.ctx(w.viewer), false)
	ok(t, err)
	if !b.Truncated || len(b.Queue) != 0 || len(b.Done) != 0 || len(b.Columns) != 1 {
		t.Errorf("board = %+v", b)
	}
}

func TestWeeks_MatchesOrderForecast(t *testing.T) {
	w := newWorld(t)
	w.orders.SetCapacity(10, 4)
	units := []int{5, 8, 3, 12, 2}
	var queue []appproduction.BoardItem
	for i, u := range units {
		queue = append(queue, w.item("Item "+string(rune('A'+i)), u, order.ItemPlanned))
	}
	running := w.item("Já começou", 6, order.ItemInProduction)

	weeks, err := w.svc.Weeks(w.ctx(w.viewer))
	ok(t, err)
	board, err := w.svc.Board(w.ctx(w.viewer), false)
	ok(t, err)

	if len(weeks.Weeks) != 6 || weeks.Limit != 10 || weeks.Today != w.today {
		t.Fatalf("weeks = %+v", weeks)
	}
	monday := schedule.Week(w.today)
	first := map[shared.OrderItemID]int{}
	var total int
	for i, wk := range weeks.Weeks {
		if wk.Start != monday.AddDays(7*i) {
			t.Errorf("week %d starts %v, want %v", i, wk.Start, monday.AddDays(7*i))
		}
		for _, it := range wk.Items {
			if _, seen := first[it.OrderItem]; !seen {
				first[it.OrderItem] = i
			}
			if it.OrderItem == running.Item && (i != 0 || it.Start != running.StartedOn) {
				t.Errorf("week %d lists the item that started today, from %v; want it in this week only", i, it.Start)
			}
		}
		total += wk.Used
	}
	starts := map[shared.OrderItemID]shared.CivilDate{}
	for _, c := range board.Queue {
		starts[c.OrderItem] = c.Start
	}
	for _, it := range queue {
		week, listed := first[it.Item]
		if !listed {
			t.Errorf("%s is not in any week", it.Name)
			continue
		}
		want := w.today
		if week > 0 {
			want = weeks.Weeks[week].Start
		}
		if starts[it.Item] != want {
			t.Errorf("%s starts %v on the board but first appears in the week of %v (week %d)", it.Name, starts[it.Item], want, week)
		}
	}
	// The item started today is one of this week's jobs (docs/product/
	// design-document.md, Semanas: "{usado} de {capacidade} unidades, and its
	// jobs").
	if _, listed := first[running.Item]; !listed {
		t.Error("this week does not list the item started in it")
	}
	if sum := 4 + 5 + 8 + 3 + 12 + 2; total != sum {
		t.Errorf("weeks spend %d units in all, want %d", total, sum)
	}
	// The 12-unit item is larger than a week: it runs into the next one.
	var spans int
	for _, wk := range weeks.Weeks {
		for _, it := range wk.Items {
			if it.OrderItem == queue[3].Item {
				spans++
			}
		}
	}
	if spans != 2 {
		t.Errorf("the 12-unit item is in %d weeks, want 2", spans)
	}
}

func TestWeeks_NoLimitStartsEverythingToday(t *testing.T) {
	w := newWorld(t)
	w.queued("A")
	w.queued("B")

	weeks, err := w.svc.Weeks(w.ctx(w.staff))
	ok(t, err)

	if weeks.Limit != 0 || len(weeks.Weeks[0].Items) != 2 || weeks.Weeks[0].Used != 2 {
		t.Errorf("first week = %+v, want both items and 2 units", weeks.Weeks[0])
	}
	for _, wk := range weeks.Weeks[1:] {
		if len(wk.Items) != 0 {
			t.Errorf("week of %v has items with no limit", wk.Start)
		}
	}
	if it := weeks.Weeks[0].Items[0]; it.Name != "A" || it.Start != w.today || it.Number != "P-0001" {
		t.Errorf("item = %+v", it)
	}
}

func TestToday(t *testing.T) {
	w := newWorld(t)
	w.orders.SetCapacity(20, 7)

	v, err := w.svc.Today(w.ctx(w.viewer))
	ok(t, err)
	if !v.Enabled || v.Started != 7 || v.Limit != 20 {
		t.Errorf("Today = %+v, want 7 of 20", v)
	}

	w.store.SetEnabled(false)
	v, err = w.svc.Today(w.ctx(w.viewer))
	ok(t, err)
	if v.Enabled || v.Started != 0 || v.Limit != 0 {
		t.Errorf("Today with Produção off = %+v, want an empty view", v)
	}
}

func TestOrderJobs(t *testing.T) {
	w := newWorld(t)
	w.stages("Corte", "Costura")
	a := w.queued("Banco de couro")
	other := w.queued("Capa")
	ana := w.staff.UserID()
	v, err := w.svc.Start(w.ctx(w.staff), in(a, 0))
	ok(t, err)
	_, err = w.svc.Assign(w.ctx(w.owner), appproduction.AssignInput{JobInput: in(a, v.Version), Assignee: &ana})
	ok(t, err)
	_, err = w.svc.Take(w.ctx(w.staff2), in(other, 0))
	ok(t, err)

	jobs, err := w.svc.OrderJobs(w.ctx(w.viewer), a.Order)
	ok(t, err)

	if len(jobs) != 1 {
		t.Fatalf("OrderJobs = %+v, want the one job of the order", jobs)
	}
	j := jobs[0]
	if j.OrderItem != a.Item || j.Stage == nil || j.Stage.Name != "Corte" || j.AssigneeName != "Ana Souza" || j.Version != 2 {
		t.Errorf("job = %+v", j)
	}
	none, err := w.svc.OrderJobs(w.ctx(w.viewer), shared.OrderID(w.ids.NewID()))
	ok(t, err)
	if none == nil || len(none) != 0 {
		t.Errorf("OrderJobs of an unknown order = %#v, want an empty list", none)
	}
}

// TestOrderJobs_AQueuedItemIsNaFila: an item in Na fila has no job row yet,
// and the order screen still says "Na fila" for it, so it is listed as
// queued at version 0, in the order's item order; another order's item is
// not (docs/product/design-document.md, Milestone 6 screens).
func TestOrderJobs_AQueuedItemIsNaFila(t *testing.T) {
	w := newWorld(t)
	started := w.queued("Banco de couro")
	waiting := started
	waiting.Item, waiting.Name = shared.OrderItemID(w.ids.NewID()), "Encosto"
	w.orders.AddItem(waiting)
	w.queued("Capa") // another order
	_, err := w.svc.Start(w.ctx(w.staff), in(started, 0))
	ok(t, err)

	jobs, err := w.svc.OrderJobs(w.ctx(w.viewer), started.Order)
	ok(t, err)

	if len(jobs) != 2 || jobs[0].OrderItem != started.Item || jobs[0].State != production.JobInStage {
		t.Fatalf("OrderJobs = %+v, want the started job, then the queued item", jobs)
	}
	if q := jobs[1]; q.OrderItem != waiting.Item || q.Order != started.Order || q.State != production.JobQueued || q.Version != 0 || q.Stage != nil {
		t.Errorf("queued item = %+v, want queued at version 0 with no stage", q)
	}
}
