package billing

import (
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// The billing calendar (ADR 0049 C6, section 2). Every billing date is a
// calendar day in Brazil's time.
const (
	// TrialDays is the length of the trial of Profissional: one per store.
	TrialDays = 14
	// GraceDays is how long a past due subscription keeps working: past due
	// the day after the due date D, suspended on D + 1 + GraceDays.
	GraceDays = 7
	// RenewalLeadDays is how many days before a period ends its renewal
	// invoice is issued.
	RenewalLeadDays = 7
	// pastDueAfterDays: an invoice still open this many days after its due
	// date makes the subscription past due.
	pastDueAfterDays = 1
)

// zoneOffset is Brasília time, UTC−3.
const zoneOffset = -3 * 60 * 60

// Zone returns the zone billing dates are counted in: Brasília time, the
// zone of America/Sao_Paulo, Asaas's. It is a fixed UTC−3 rather than a
// loaded zone because Brazil has kept no daylight saving time since 2019, a
// fixed zone needs no tzdata and cannot fail, and billing dates start in
// 2026. If Brazil brings daylight saving back, this is the one place to
// change.
func Zone() *time.Location { return time.FixedZone("-03", zoneOffset) }

// Today returns the billing day now falls on.
func Today(now time.Time) shared.CivilDate { return shared.DateOf(now, Zone()) }

// StartOf returns the first instant of day d in Brazil's time: when a step
// dated d becomes due. It returns the zero time for an unset date.
func StartOf(d shared.CivilDate) time.Time {
	if d.IsZero() {
		return time.Time{}
	}
	t, err := time.ParseInLocation(time.DateOnly, d.String(), Zone())
	if err != nil { // a set CivilDate always prints as YYYY-MM-DD
		return time.Time{}
	}
	return t
}

// End returns the end of a period of cycle c that starts on start, which is
// the next period's start: one month or one year later, on the same day of
// the month, or the month's last day when it has no such day (31 January
// → 28 February; 29 February → 28 February a year later). The next period
// counts from that end, so a period started on the 31st stays on the 28th
// after February, as a due date chain does. It returns the unset date for
// an unset start or an unknown cycle.
func (c Cycle) End(start shared.CivilDate) shared.CivilDate {
	switch c {
	case CycleMonthly:
		return addMonths(start, 1)
	case CycleYearly:
		return addMonths(start, 12)
	}
	return shared.CivilDate{}
}

func addMonths(d shared.CivilDate, n int) shared.CivilDate {
	t := StartOf(d)
	if t.IsZero() {
		return shared.CivilDate{}
	}
	y, m, day := t.Date()
	first := time.Date(y, m+time.Month(n), 1, 12, 0, 0, 0, time.UTC)
	last := first.AddDate(0, 1, -1).Day()
	return shared.DateOf(time.Date(first.Year(), first.Month(), min(day, last), 12, 0, 0, 0, time.UTC), time.UTC)
}

// earliest returns the earlier of two dates, ignoring an unset one.
func earliest(a, b shared.CivilDate) shared.CivilDate {
	switch {
	case a.IsZero():
		return b
	case b.IsZero() || a.Before(b):
		return a
	}
	return b
}

// onOrAfter reports whether today is d or later. An unset d is never
// reached.
func onOrAfter(today, d shared.CivilDate) bool { return !d.IsZero() && !today.Before(d) }
