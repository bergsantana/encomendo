package ads

import (
	"errors"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// The system pauses what runs at Meta when the plan loses Anúncios (ADR 0049
// section 9): an active ad becomes paused, an ad in review keeps its status
// with the cause, and anything else is left alone. A replay changes nothing.
func TestAd_PauseFor(t *testing.T) {
	t.Parallel()
	later := testNow.Add(time.Hour)
	for _, tt := range []struct {
		from    Status
		changed bool
		want    Status
		cause   PauseCause
	}{
		{StatusActive, true, StatusPaused, PausePlan},
		{StatusInReview, true, StatusInReview, PausePlan},
		{StatusPaused, false, StatusPaused, PauseNone},
		{StatusDraft, false, StatusDraft, PauseNone},
		{StatusEnded, false, StatusEnded, PauseNone},
		{StatusRejected, false, StatusRejected, PauseNone},
	} {
		t.Run(string(tt.from), func(t *testing.T) {
			t.Parallel()
			a := adIn(t, tt.from)
			changed, err := a.PauseFor(PausePlan, later)
			if err != nil || changed != tt.changed || a.Status() != tt.want || a.PausedFor() != tt.cause {
				t.Fatalf("PauseFor = %v, %v; status %s cause %q", changed, err, a.Status(), a.PausedFor())
			}
			if again, err := a.PauseFor(PauseStoreSuspended, later); err != nil || again || a.PausedFor() != tt.cause {
				t.Errorf("a replay = %v, %v; cause %q", again, err, a.PausedFor())
			}
		})
	}
	if _, err := adIn(t, StatusActive).PauseFor(PauseNone, later); !errors.Is(err, ErrInvalidTransition) {
		t.Errorf("PauseFor without a cause: %v", err)
	}
	if _, err := adIn(t, StatusActive).PauseFor("x", later); !errors.Is(err, ErrInvalidTransition) {
		t.Errorf("PauseFor an unknown cause: %v", err)
	}
}

// The cause follows the ad until the store resumes or ends it, or Meta
// rejects it; Meta's approval of an ad in review keeps it, so the poll's
// pause that follows still says why, and it round-trips through Restore.
func TestAd_PausedFor_Lifecycle(t *testing.T) {
	t.Parallel()
	review := adIn(t, StatusInReview)
	mustPause(t, review, PauseStoreSuspended)
	if err := review.Approve(testNow); err != nil || review.PausedFor() != PauseStoreSuspended {
		t.Fatalf("Approve: %v, cause %q", err, review.PausedFor())
	}
	if err := review.Pause(testNow); err != nil || review.PausedFor() != PauseStoreSuspended {
		t.Fatalf("the poll's Pause: %v, cause %q", err, review.PausedFor())
	}
	rec := review.Record()
	rec.Version = 2
	back, err := Restore(rec)
	if err != nil || back.PausedFor() != PauseStoreSuspended {
		t.Fatalf("Restore: %v, cause %q", err, back.PausedFor())
	}
	if err := back.Resume(shared.DateOf(testNow, time.UTC), testNow); err != nil || back.PausedFor() != PauseNone {
		t.Errorf("Resume: %v, cause %q", err, back.PausedFor())
	}
	for name, clear := range map[string]func(*Ad) error{
		"End":    func(a *Ad) error { return a.End(testNow) },
		"Reject": func(a *Ad) error { return a.Reject("texto", testNow) },
	} {
		a := adIn(t, StatusActive)
		mustPause(t, a, PausePlan)
		if err := clear(a); err != nil || a.PausedFor() != PauseNone {
			t.Errorf("%s: %v, cause %q", name, err, a.PausedFor())
		}
	}
}

func mustPause(t *testing.T, a *Ad, cause PauseCause) {
	t.Helper()
	if changed, err := a.PauseFor(cause, testNow); err != nil || !changed {
		t.Fatalf("PauseFor = %v, %v", changed, err)
	}
}
