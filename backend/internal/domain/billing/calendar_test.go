package billing_test

import (
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/billing"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

func TestCalendar_TheTimings(t *testing.T) {
	t.Parallel()

	if billing.TrialDays != 14 || billing.GraceDays != 7 || billing.RenewalLeadDays != 7 {
		t.Errorf("timings %d / %d / %d, want 14 / 7 / 7 (ADR 0049 C6)", billing.TrialDays, billing.GraceDays, billing.RenewalLeadDays)
	}
}

func TestToday_CountsInBrazil(t *testing.T) {
	t.Parallel()

	// 02:59 UTC on the 2nd is still 23:59 on the 1st in Brasília.
	if got := billing.Today(time.Date(2026, 12, 2, 2, 59, 0, 0, time.UTC)); got.String() != "2026-12-01" {
		t.Errorf("Today(02:59Z) = %s", got)
	}
	if got := billing.Today(time.Date(2026, 12, 2, 3, 0, 0, 0, time.UTC)); got.String() != "2026-12-02" {
		t.Errorf("Today(03:00Z) = %s", got)
	}
	start := billing.StartOf(day(t, "2026-12-02"))
	if !start.Equal(time.Date(2026, 12, 2, 3, 0, 0, 0, time.UTC)) {
		t.Errorf("StartOf = %v", start)
	}
	if !billing.StartOf(shared.CivilDate{}).IsZero() {
		t.Error("StartOf(unset) is not zero")
	}
}

func TestCycle_End(t *testing.T) {
	t.Parallel()

	cases := []struct {
		cycle      billing.Cycle
		start, end string
	}{
		{billing.CycleMonthly, "2026-12-15", "2027-01-15"},
		{billing.CycleMonthly, "2027-01-31", "2027-02-28"},
		{billing.CycleMonthly, "2028-01-31", "2028-02-29"},
		{billing.CycleMonthly, "2027-03-31", "2027-04-30"},
		{billing.CycleYearly, "2026-12-15", "2027-12-15"},
		{billing.CycleYearly, "2028-02-29", "2029-02-28"},
	}
	for _, c := range cases {
		if got := c.cycle.End(day(t, c.start)); got.String() != c.end {
			t.Errorf("%s.End(%s) = %s, want %s", c.cycle, c.start, got, c.end)
		}
	}
	if !billing.Cycle("weekly").End(day(t, "2026-12-15")).IsZero() || !billing.CycleMonthly.End(shared.CivilDate{}).IsZero() {
		t.Error("End of an unknown cycle or an unset start is set")
	}
}
