package schedule

import (
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Week returns the Monday that starts the week of d. Weeks run Monday to
// Sunday; d is already a day in the store's time zone, so the caller decides
// which zone's Sunday night it is (ADR 0032). An unset date stays unset.
func Week(d shared.CivilDate) shared.CivilDate {
	if d.IsZero() {
		return d
	}
	// 2000-01-03 was a Monday. For 2000-01-01 and 02, the only days before
	// it CivilDate takes, the distance is negative and Week returns the
	// Monday after; no store has orders then.
	anchor, err := shared.NewCivilDate(2000, time.January, 3)
	if err != nil {
		return d // unreachable: the anchor is a valid date
	}
	return d.AddDays(-(anchor.DaysUntil(d) % 7))
}

// Queued is one in-house item waiting to start, in queue order (release
// date, then order number, then line position; the caller sorts). Key
// identifies the item in the result and is unique in one queue. Units below
// zero count as zero.
type Queued struct {
	Key   string
	Units int
}

// Capacity is what the plan needs: the units the store starts per week
// (Limit of 0 or less means no limit), today in the store's time zone, and
// the units already started in today's week.
type Capacity struct {
	Limit           int
	Today           shared.CivilDate
	StartedThisWeek int
}

// PlanStarts returns each queued item's start day, by Key. Strictly first
// released, first made: an item never starts in a week before the item
// ahead of it. An item that fits the room left in a week starts there:
// today in this week, the Monday in a later one. An item larger than the
// limit starts in the first empty week, takes it whole and spends the rest
// in the next weeks. With no limit every item starts today.
//
// Product rule: capacity counts the units started in a week, and the queue
// has no manual reorder, so a new order never moves the dates of earlier
// ones (ADR 0032, Produção).
func PlanStarts(c Capacity, queue []Queued) map[string]shared.CivilDate {
	starts := make(map[string]shared.CivilDate, len(queue))
	for _, p := range place(c, queue) {
		starts[p.key] = startOfPlanWeek(c, p.week)
	}
	return starts
}

// WeekLoad is one week of the plan, for the "Semanas" view: its Monday, the
// units spent in it and the keys of the items that start or run in it.
type WeekLoad struct {
	Start shared.CivilDate
	Used  int
	Keys  []string
}

// Loads returns the next n weeks from today's: this week's started units
// plus the queued units that start or run in each week. It is the same plan
// as PlanStarts, so the two never disagree. It returns nil for n of 0 or
// less.
func Loads(c Capacity, queue []Queued, n int) []WeekLoad {
	if n <= 0 {
		return nil
	}
	loads := make([]WeekLoad, n)
	for i := range loads {
		loads[i].Start = Week(c.Today).AddDays(7 * i)
	}
	loads[0].Used = max(c.StartedThisWeek, 0)
	for _, p := range place(c, queue) {
		for k := 0; k < p.span && p.week+k < n; k++ {
			l := &loads[p.week+k]
			l.Used += p.spentIn(k)
			l.Keys = append(l.Keys, p.key)
		}
	}
	return loads
}

// placement is where the plan puts one item: it starts in plan week `week`
// (0 is today's) and spends its units over `span` weeks, `size` in each but
// the last.
type placement struct {
	key         string
	week, span  int
	units, size int
}

// spentIn returns the units the item spends in its k-th week.
func (p placement) spentIn(k int) int {
	if k < p.span-1 {
		return p.size
	}
	return p.units - (p.span-1)*p.size
}

// place runs the queue through the weeks once. Both public functions read
// its result.
func place(c Capacity, queue []Queued) []placement {
	out := make([]placement, len(queue))
	week, used := 0, max(c.StartedThisWeek, 0)
	for i, q := range queue {
		units := max(q.Units, 0)
		p := placement{key: q.Key, units: units, size: c.Limit, span: 1}
		if c.Limit <= 0 {
			out[i] = p
			continue
		}
		// An item that fits the room left starts in this week. An item larger
		// than a week needs a whole empty one. Otherwise, including a week
		// already over the limit, the item moves to the next week, where
		// nothing has started yet.
		fits := units == 0 || used+units <= c.Limit || (used == 0 && units > c.Limit)
		if !fits {
			week, used = week+1, 0
		}
		p.week = week
		p.span = max(1, (units+c.Limit-1)/c.Limit)
		week += p.span - 1
		used += p.spentIn(p.span - 1)
		out[i] = p
	}
	return out
}

// startOfPlanWeek returns today for plan week 0 and the Monday of the week
// after that.
func startOfPlanWeek(c Capacity, week int) shared.CivilDate {
	if week == 0 {
		return c.Today
	}
	return Week(c.Today).AddDays(7 * week)
}
