package schedule

import (
	"slices"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// The week of these tests runs Monday 2026-11-30 to Sunday 2026-12-06. Today
// is the Wednesday in it, so the Mondays of the weeks after are 12-07, 12-14,
// 12-21 and 12-28.
const wednesday = "2026-12-02"

func capacityAt(t testing.TB, limit, started int) Capacity {
	t.Helper()
	return Capacity{Limit: limit, Today: date(t, wednesday), StartedThisWeek: started}
}

func queueOf(units ...int) []Queued {
	q := make([]Queued, len(units))
	for i, u := range units {
		q[i] = Queued{Key: string(rune('a' + i)), Units: u}
	}
	return q
}

func startsAsStrings(starts map[string]shared.CivilDate) map[string]string {
	out := make(map[string]string, len(starts))
	for k, d := range starts {
		out[k] = d.String()
	}
	return out
}

func TestWeek_EveryDay(t *testing.T) {
	t.Parallel()

	tests := []struct{ day, want string }{
		{"2026-11-30", "2026-11-30"}, // Monday
		{"2026-12-01", "2026-11-30"},
		{"2026-12-02", "2026-11-30"},
		{"2026-12-03", "2026-11-30"},
		{"2026-12-04", "2026-11-30"},
		{"2026-12-05", "2026-11-30"},
		{"2026-12-06", "2026-11-30"}, // Sunday
		{"2026-12-07", "2026-12-07"},
		{"2000-01-03", "2000-01-03"}, // the first Monday a CivilDate can reach
		{"2024-02-29", "2024-02-26"}, // leap day
		{"2027-01-01", "2026-12-28"}, // across the year
	}
	for _, tt := range tests {
		t.Run(tt.day, func(t *testing.T) {
			t.Parallel()
			if got := Week(date(t, tt.day)).String(); got != tt.want {
				t.Errorf("Week(%s) = %s, want %s", tt.day, got, tt.want)
			}
		})
	}
	if got := Week(shared.CivilDate{}); !got.IsZero() {
		t.Errorf("Week(zero) = %s, want unset", got)
	}
}

func TestWeek_EveryZone(t *testing.T) {
	t.Parallel()

	// 2026-12-07 03:30 UTC is already Monday in Fernando de Noronha (UTC-2)
	// and Brasília (UTC-3), and still Sunday night in Manaus (UTC-4) and Rio
	// Branco (UTC-5). The caller passes the store's day; Week never reads a
	// zone itself.
	instant := time.Date(2026, time.December, 7, 3, 30, 0, 0, time.UTC)
	zones := []struct {
		name string
		loc  *time.Location
		want string
	}{
		{"Noronha", time.FixedZone("Noronha", -2*3600), "2026-12-07"},
		{"Brasília", time.FixedZone("Brasília", -3*3600), "2026-12-07"},
		{"Manaus", time.FixedZone("Manaus", -4*3600), "2026-11-30"},
		{"Rio Branco", time.FixedZone("Rio Branco", -5*3600), "2026-11-30"},
	}
	for _, z := range zones {
		t.Run(z.name, func(t *testing.T) {
			t.Parallel()
			if got := Week(shared.DateOf(instant, z.loc)).String(); got != z.want {
				t.Errorf("Week in %s = %s, want %s", z.name, got, z.want)
			}
		})
	}
}

func TestPlanStarts_NoLimitStartsToday(t *testing.T) {
	t.Parallel()

	for _, limit := range []int{0, -5} {
		got := PlanStarts(capacityAt(t, limit, 999), queueOf(1, 500, 0, 3))
		if len(got) != 4 {
			t.Fatalf("limit %d: %d starts, want 4", limit, len(got))
		}
		for k, d := range got {
			if d.String() != wednesday {
				t.Errorf("limit %d: %s starts %s, want today", limit, k, d)
			}
		}
	}
	if got := PlanStarts(capacityAt(t, 10, 0), nil); len(got) != 0 {
		t.Errorf("empty queue: %v", got)
	}
}

func TestPlanStarts_FitsToday(t *testing.T) {
	t.Parallel()

	// 2 started + 3 + 5 = 10, exactly the limit.
	got := startsAsStrings(PlanStarts(capacityAt(t, 10, 2), queueOf(3, 5)))
	want := map[string]string{"a": wednesday, "b": wednesday}
	if !equalMaps(got, want) {
		t.Errorf("starts = %v, want %v", got, want)
	}
}

func TestPlanStarts_FullWeekNextMonday(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		started int
		queue   []int
		want    []string
	}{
		{"one past the room", 2, []int{3, 5, 1}, []string{wednesday, wednesday, "2026-12-07"}},
		{"week already full", 10, []int{1}, []string{"2026-12-07"}},
		{"week already over", 14, []int{1}, []string{"2026-12-07"}},
		{"next week fills, then the one after", 0, []int{10, 10, 4, 6, 1}, []string{wednesday, "2026-12-07", "2026-12-14", "2026-12-14", "2026-12-21"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assertStarts(t, PlanStarts(capacityAt(t, 10, tt.started), queueOf(tt.queue...)), tt.want)
		})
	}
}

func TestPlanStarts_LargerThanLimit(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		started int
		queue   []int
		want    []string
	}{
		// 25 units: 10 this week, 10 the next, 5 in the third.
		{"empty week, starts today", 0, []int{25}, []string{wednesday}},
		{"started units push it to the next week", 4, []int{25}, []string{"2026-12-07"}},
		{"after small items, the next empty week", 0, []int{3, 25}, []string{wednesday, "2026-12-07"}},
		{"the last week of its run has room left", 0, []int{25, 3, 4}, []string{wednesday, "2026-12-14", "2026-12-21"}},
		{"exactly the limit is not larger", 0, []int{10, 10}, []string{wednesday, "2026-12-07"}},
		{"two large ones back to back", 0, []int{15, 15}, []string{wednesday, "2026-12-14"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assertStarts(t, PlanStarts(capacityAt(t, 10, tt.started), queueOf(tt.queue...)), tt.want)
		})
	}
}

func TestPlanStarts_StrictOrder(t *testing.T) {
	t.Parallel()

	// c would fit this week's room of 2, but b, ahead of it, did not: strictly
	// first released, first made, so c waits in b's week.
	assertStarts(t, PlanStarts(capacityAt(t, 10, 0), queueOf(8, 6, 2)),
		[]string{wednesday, "2026-12-07", "2026-12-07"})

	// A small item behind a large one waits for the large one's run.
	assertStarts(t, PlanStarts(capacityAt(t, 10, 0), queueOf(25, 1)),
		[]string{wednesday, "2026-12-14"})
}

func TestPlanStarts_QueueOrderDecides(t *testing.T) {
	t.Parallel()

	// The caller sorts by release day, then order number: the plan trusts it.
	first := PlanStarts(capacityAt(t, 10, 0), []Queued{{Key: "P-0001", Units: 8}, {Key: "P-0002", Units: 8}})
	swapped := PlanStarts(capacityAt(t, 10, 0), []Queued{{Key: "P-0002", Units: 8}, {Key: "P-0001", Units: 8}})
	if first["P-0001"].String() != wednesday || first["P-0002"].String() != "2026-12-07" {
		t.Errorf("first = %v", startsAsStrings(first))
	}
	if swapped["P-0002"].String() != wednesday || swapped["P-0001"].String() != "2026-12-07" {
		t.Errorf("swapped = %v", startsAsStrings(swapped))
	}
}

func TestPlanStarts_CancelMovesLaterForward(t *testing.T) {
	t.Parallel()

	c := capacityAt(t, 10, 0)
	with := PlanStarts(c, []Queued{{"a", 6}, {"b", 6}, {"c", 6}})
	without := PlanStarts(c, []Queued{{"a", 6}, {"c", 6}})

	if got := with["c"].String(); got != "2026-12-14" {
		t.Errorf("c with b = %s, want 2026-12-14", got)
	}
	if got := without["c"].String(); got != "2026-12-07" {
		t.Errorf("c without b = %s, want 2026-12-07", got)
	}
	if with["a"] != without["a"] {
		t.Errorf("an earlier item moved: %s vs %s", with["a"], without["a"])
	}
}

func TestPlanStarts_NewOrderNeverMovesEarlierOnes(t *testing.T) {
	t.Parallel()

	c := capacityAt(t, 10, 3)
	before := PlanStarts(c, queueOf(4, 9, 2))
	after := PlanStarts(c, queueOf(4, 9, 2, 7))
	for k, d := range before {
		if after[k] != d {
			t.Errorf("%s moved from %s to %s", k, d, after[k])
		}
	}
}

func TestPlanStarts_Units(t *testing.T) {
	t.Parallel()

	// An item of zero units, or fewer, takes no room and starts where the
	// queue is; a week over its limit does not push it on.
	assertStarts(t, PlanStarts(capacityAt(t, 10, 12), queueOf(0, -4)), []string{wednesday, wednesday})
	assertStarts(t, PlanStarts(capacityAt(t, 10, 0), queueOf(10, 0, 1)), []string{wednesday, wednesday, "2026-12-07"})
}

func TestPlanStarts_TodayIsSunday(t *testing.T) {
	t.Parallel()

	// A full Sunday: the next week starts tomorrow.
	c := Capacity{Limit: 5, Today: date(t, "2026-12-06"), StartedThisWeek: 5}
	if got := PlanStarts(c, queueOf(1))["a"].String(); got != "2026-12-07" {
		t.Errorf("start = %s, want 2026-12-07", got)
	}
}

func TestLoads_SixWeeks(t *testing.T) {
	t.Parallel()

	// 4 started; a:5 fits (9); b:8 does not, week 1; c:25 needs an empty
	// week, 2, and runs 10, 10, 5 to week 4; d:3 fits the rest of week 4.
	c := capacityAt(t, 10, 4)
	got := Loads(c, queueOf(5, 8, 25, 3), 6)
	want := []WeekLoad{
		{Start: date(t, "2026-11-30"), Used: 9, Keys: []string{"a"}},
		{Start: date(t, "2026-12-07"), Used: 8, Keys: []string{"b"}},
		{Start: date(t, "2026-12-14"), Used: 10, Keys: []string{"c"}},
		{Start: date(t, "2026-12-21"), Used: 10, Keys: []string{"c"}},
		{Start: date(t, "2026-12-28"), Used: 8, Keys: []string{"c", "d"}},
		{Start: date(t, "2027-01-04"), Used: 0, Keys: nil},
	}
	if len(got) != len(want) {
		t.Fatalf("%d weeks, want %d: %+v", len(got), len(want), got)
	}
	for i := range want {
		if got[i].Start != want[i].Start || got[i].Used != want[i].Used || !slices.Equal(got[i].Keys, want[i].Keys) {
			t.Errorf("week %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestLoads_Edges(t *testing.T) {
	t.Parallel()

	t.Run("no weeks asked", func(t *testing.T) {
		t.Parallel()
		if got := Loads(capacityAt(t, 10, 0), queueOf(1), 0); got != nil {
			t.Errorf("Loads n=0 = %v, want nil", got)
		}
		if got := Loads(capacityAt(t, 10, 0), queueOf(1), -1); got != nil {
			t.Errorf("Loads n=-1 = %v, want nil", got)
		}
	})

	t.Run("no limit puts everything in this week", func(t *testing.T) {
		t.Parallel()
		got := Loads(capacityAt(t, 0, 2), queueOf(5, 500), 3)
		if got[0].Used != 507 || !slices.Equal(got[0].Keys, []string{"a", "b"}) || got[1].Used != 0 || got[2].Used != 0 {
			t.Errorf("loads = %+v", got)
		}
	})

	t.Run("a run longer than the view is cut at the view", func(t *testing.T) {
		t.Parallel()
		got := Loads(capacityAt(t, 10, 0), queueOf(100), 2)
		if len(got) != 2 || got[0].Used != 10 || got[1].Used != 10 {
			t.Errorf("loads = %+v", got)
		}
	})

	t.Run("an item beyond the view is left out", func(t *testing.T) {
		t.Parallel()
		got := Loads(capacityAt(t, 10, 0), queueOf(10, 10, 10), 2)
		if got[0].Used != 10 || got[1].Used != 10 || len(got[1].Keys) != 1 {
			t.Errorf("loads = %+v", got)
		}
	})

	t.Run("a zero-unit item is listed where it starts", func(t *testing.T) {
		t.Parallel()
		got := Loads(capacityAt(t, 10, 0), queueOf(0), 1)
		if got[0].Used != 0 || !slices.Equal(got[0].Keys, []string{"a"}) {
			t.Errorf("loads = %+v", got)
		}
	})
}

func FuzzPlanStarts(f *testing.F) {
	f.Add(uint8(10), uint8(2), uint16(2), []byte{3, 5, 1})
	f.Add(uint8(0), uint8(0), uint16(0), []byte{9, 9})
	f.Add(uint8(4), uint8(4), uint16(5), []byte{25, 1, 0, 4, 3})
	f.Add(uint8(1), uint8(1), uint16(400), []byte{39, 39, 39})

	f.Fuzz(func(t *testing.T, limitB, startedB uint8, dayB uint16, raw []byte) {
		const horizon = 1400
		limit := int(limitB % 20) // 0 is no limit
		started := 0
		if limit > 0 {
			started = int(startedB) % (limit + 1)
		}
		today := date(t, "2026-11-30").AddDays(int(dayB % 1000))
		if len(raw) > 32 {
			raw = raw[:32]
		}
		queue := make([]Queued, len(raw))
		total := 0
		for i, b := range raw {
			queue[i] = Queued{Key: string(rune('A' + i)), Units: int(b % 40)}
			total += queue[i].Units
		}
		c := Capacity{Limit: limit, Today: today, StartedThisWeek: started}

		starts := PlanStarts(c, queue)
		smallByWeek := checkStarts(t, c, queue, starts)

		for week, units := range smallByWeek {
			room := limit
			if week == Week(today) {
				room -= started
			}
			if limit > 0 && units > room {
				t.Fatalf("week %s starts %d units of items within the limit, room %d (limit %d, started %d)", week, units, room, limit, started)
			}
		}

		loads := Loads(c, queue, horizon)
		sum := 0
		for _, l := range loads {
			if limit > 0 && l.Used > limit {
				t.Fatalf("week %s uses %d, over the limit %d", l.Start, l.Used, limit)
			}
			sum += l.Used
		}
		if sum != started+total {
			t.Fatalf("loads add up to %d, want %d started + %d queued", sum, started, total)
		}
	})
}

// checkStarts asserts the order and day rules of a plan and returns, by
// week, the units of the items that start in it and are no larger than the
// limit.
func checkStarts(t *testing.T, c Capacity, queue []Queued, starts map[string]shared.CivilDate) map[shared.CivilDate]int {
	t.Helper()
	smallByWeek := map[shared.CivilDate]int{}
	var prev shared.CivilDate
	for _, q := range queue {
		d, ok := starts[q.Key]
		if !ok {
			t.Fatalf("no start for %s", q.Key)
		}
		if d.Before(c.Today) {
			t.Fatalf("%s starts %s, before today %s", q.Key, d, c.Today)
		}
		if d != c.Today && d != Week(d) {
			t.Fatalf("%s starts %s: neither today nor a Monday", q.Key, d)
		}
		if d.Before(prev) {
			t.Fatalf("%s starts %s, before the item ahead of it (%s)", q.Key, d, prev)
		}
		prev = d
		if c.Limit <= 0 && d != c.Today {
			t.Fatalf("no limit, yet %s starts %s", q.Key, d)
		}
		if c.Limit > 0 && q.Units <= c.Limit {
			smallByWeek[Week(d)] += q.Units
		}
	}
	return smallByWeek
}

func assertStarts(t *testing.T, got map[string]shared.CivilDate, want []string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%d starts, want %d: %v", len(got), len(want), startsAsStrings(got))
	}
	for i, w := range want {
		key := string(rune('a' + i))
		if got[key].String() != w {
			t.Errorf("%s starts %s, want %s", key, got[key], w)
		}
	}
}

func equalMaps(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}
