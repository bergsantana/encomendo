package ads

import "github.com/bergsantana/encomendo/backend/internal/domain/shared"

// MaxScheduleDays is the longest an ad with an end date may run, counted from
// the start date to the end date.
const MaxScheduleDays = 90

// Schedule is when an ad runs: from a start date, and until an end date when
// there is one. Dates are civil days in the store's time zone; the adapter
// turns them into the instants Meta asks for.
type Schedule struct{ start, end shared.CivilDate }

// NewSchedule returns a Schedule. start is required. end may be the zero
// date, meaning the ad runs until it is paused or ended; otherwise it must be
// after start and at most 90 days later. It returns a ValidationError on
// "schedule" fields otherwise. Whether start is already past is the use
// case's check, because "today" depends on the store's zone.
func NewSchedule(start, end shared.CivilDate) (Schedule, error) {
	switch {
	case start.IsZero():
		return Schedule{}, fieldError("schedule.start", "Informe quando o anúncio começa.")
	case end.IsZero():
		return Schedule{start: start}, nil
	case !end.After(start):
		return Schedule{}, fieldError("schedule.end", "O fim deve ser depois do início.")
	case start.DaysUntil(end) > MaxScheduleDays:
		return Schedule{}, fieldError("schedule.end", "Um anúncio dura no máximo 90 dias.")
	}
	return Schedule{start: start, end: end}, nil
}

// Start returns the first day.
func (s Schedule) Start() shared.CivilDate { return s.start }

// End returns the last day, or the zero date when the ad has no end.
func (s Schedule) End() shared.CivilDate { return s.end }

// HasEnd reports whether the ad has an end date.
func (s Schedule) HasEnd() bool { return !s.end.IsZero() }

// Days returns how many days the ad runs, counting both the first and the
// last, or 0 when it has no end.
func (s Schedule) Days() int {
	if !s.HasEnd() {
		return 0
	}
	return s.start.DaysUntil(s.end) + 1
}

// IsZero reports whether s is the unset value.
func (s Schedule) IsZero() bool { return s.start.IsZero() }

// Over reports whether the ad's last day is before today: the worker ends
// it, and it can no longer be resumed. An ad with no end is never over.
func (s Schedule) Over(today shared.CivilDate) bool {
	return s.HasEnd() && s.end.Before(today)
}
