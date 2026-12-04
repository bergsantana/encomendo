package ads

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

func TestNew(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		mod     func(*Spec)
		wantErr error
		field   string
	}{
		{"valid", func(*Spec) {}, nil, ""},
		{"no tenant", func(s *Spec) { s.TenantID = shared.TenantID{} }, shared.ErrInvalid, "id"},
		{"no id", func(s *Spec) { s.ID = shared.ID{} }, shared.ErrInvalid, "id"},
		{"unknown kind", func(s *Spec) { s.Kind = "sales" }, ErrInvalidKind, ""},
		{"item target without id", func(s *Spec) { s.Target = Target{Kind: TargetItem} }, shared.ErrInvalid, "target"},
		{"no author", func(s *Spec) { s.CreatedBy = shared.UserID{} }, shared.ErrInvalid, "id"},
		{"empty name", func(s *Spec) { s.Name = "  " }, shared.ErrInvalid, "name"},
		{"long text", func(s *Spec) { s.Text = strings.Repeat("a", 501) }, shared.ErrInvalid, "text"},
		{"control character in text", func(s *Spec) { s.Text = "oi\x00" }, shared.ErrInvalid, "text"},
		{"no budget", func(s *Spec) { s.Budget = Budget{} }, shared.ErrInvalid, "spec"},
		{"no area", func(s *Spec) { s.Area = Area{} }, shared.ErrInvalid, "spec"},
		{"no schedule", func(s *Spec) { s.Schedule = Schedule{} }, shared.ErrInvalid, "spec"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			spec := validSpec(t)
			tt.mod(&spec)
			a, err := New(spec, testNow)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("error = %v, want %v", err, tt.wantErr)
			}
			if tt.field != "" {
				var ve *shared.ValidationError
				if !errors.As(err, &ve) || ve.Fields[0].Field != tt.field {
					t.Errorf("error = %v, want a ValidationError on %q", err, tt.field)
				}
			}
			if tt.wantErr != nil {
				return
			}
			if a.Status() != StatusDraft || a.CreatedAt() != testNow || a.UpdatedAt() != testNow || a.Kind() != KindTraffic {
				t.Errorf("new ad = %s created %v", a.Status(), a.CreatedAt())
			}
		})
	}
}

// TestAd_Moves covers every move from every status: the ones allowed land on
// the right status, and every other one is refused and changes nothing.
func TestAd_Moves(t *testing.T) {
	t.Parallel()
	later := testNow.Add(time.Minute)
	moves := []struct {
		name string
		do   func(*Ad) error
		to   Status
		from []Status
	}{
		{"Submit", func(a *Ad) error { return a.Submit(testProgress, later) }, StatusInReview, []Status{StatusDraft}},
		{"Approve", func(a *Ad) error { return a.Approve(later) }, StatusActive, []Status{StatusInReview}},
		{"Reject", func(a *Ad) error { return a.Reject("Texto proibido.", later) }, StatusRejected, []Status{StatusInReview, StatusActive, StatusPaused}},
		{"Pause", func(a *Ad) error { return a.Pause(later) }, StatusPaused, []Status{StatusActive}},
		{"Resume", func(a *Ad) error { return a.Resume(date(t, "2026-12-11"), later) }, StatusActive, []Status{StatusPaused}},
		{"End", func(a *Ad) error { return a.End(later) }, StatusEnded, []Status{StatusInReview, StatusActive, StatusPaused}},
	}
	all := []Status{StatusDraft, StatusInReview, StatusActive, StatusPaused, StatusEnded, StatusRejected}
	for _, m := range moves {
		for _, from := range all {
			allowed := contains(m.from, from)
			t.Run(m.name+" from "+from.String(), func(t *testing.T) {
				t.Parallel()
				a := adIn(t, from)
				err := m.do(a)
				if allowed {
					if err != nil || a.Status() != m.to || a.UpdatedAt() != later {
						t.Fatalf("status = %s, updated %v, error = %v; want %s", a.Status(), a.UpdatedAt(), err, m.to)
					}
					return
				}
				if !errors.Is(err, ErrInvalidTransition) || !errors.Is(err, shared.ErrConflict) {
					t.Fatalf("error = %v, want ErrInvalidTransition", err)
				}
				if a.Status() != from {
					t.Errorf("status changed to %s after a refused move", a.Status())
				}
			})
		}
	}
}

func contains(list []Status, s Status) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func TestStatus_CanMoveTo_MatchesMethods(t *testing.T) {
	t.Parallel()
	// Final statuses allow nothing, and nothing moves back to draft.
	all := []Status{StatusDraft, StatusInReview, StatusActive, StatusPaused, StatusEnded, StatusRejected}
	for _, from := range all {
		for _, to := range all {
			if (from.Final() || to == StatusDraft) && from.CanMoveTo(to) {
				t.Errorf("%s -> %s is allowed", from, to)
			}
		}
	}
}

func TestAd_Submit_KeepsMetaRefs(t *testing.T) {
	t.Parallel()
	for _, bad := range []MetaRefs{{}, {CampaignID: "c"}, {CampaignID: "c", AdSetID: "s", CreativeID: "cr"}} {
		a := newAd(t)
		if err := a.Submit(Progress{Refs: bad}, testNow); !errors.Is(err, ErrInvalidMetaRefs) {
			t.Errorf("Submit(%+v) error = %v, want ErrInvalidMetaRefs", bad, err)
		}
		if a.Status() != StatusDraft {
			t.Errorf("status = %s after refused Submit", a.Status())
		}
	}
	a := adIn(t, StatusInReview)
	if a.Meta() != testRefs {
		t.Errorf("Meta() = %+v", a.Meta())
	}
}

func TestAd_Reject_NeedsAReason(t *testing.T) {
	t.Parallel()
	for _, reason := range []string{"", "   ", "\x00\n"} {
		a := adIn(t, StatusInReview)
		if err := a.Reject(reason, testNow); !errors.Is(err, shared.ErrInvalid) {
			t.Errorf("Reject(%d chars) error = %v, want ErrInvalid", len(reason), err)
		}
		if a.Status() != StatusInReview {
			t.Errorf("status = %s after refused Reject", a.Status())
		}
	}
	a := adIn(t, StatusInReview)
	if err := a.Reject("  Texto proibido.  ", testNow); err != nil || a.RejectionReason() != "Texto proibido." {
		t.Errorf("reason = %q, error = %v", a.RejectionReason(), err)
	}
}

func TestAd_ChangeBudget(t *testing.T) {
	t.Parallel()
	t.Run("a draft changes freely and records nothing", func(t *testing.T) {
		t.Parallel()
		a := newAd(t)
		for i := range 10 {
			if err := a.ChangeBudget(budget(t, int64(1000+i)), testNow); err != nil {
				t.Fatalf("change %d: %v", i, err)
			}
		}
		if got := a.BudgetChanges(); len(got) != 0 || a.BudgetChangesLeft(testNow) != MaxBudgetChangesPerHour {
			t.Errorf("recorded %v", got)
		}
	})
	t.Run("the fifth change within the hour is refused", func(t *testing.T) {
		t.Parallel()
		a := adIn(t, StatusActive)
		for i := range MaxBudgetChangesPerHour {
			at := testNow.Add(time.Duration(i) * 10 * time.Minute)
			if err := a.ChangeBudget(budget(t, int64(3000+i)), at); err != nil {
				t.Fatalf("change %d: %v", i, err)
			}
		}
		at := testNow.Add(35 * time.Minute)
		before := a.Budget()
		if err := a.ChangeBudget(budget(t, 9999), at); !errors.Is(err, ErrBudgetChangeLimit) || !errors.Is(err, shared.ErrConflict) {
			t.Fatalf("fifth change error = %v, want ErrBudgetChangeLimit", err)
		}
		if a.Budget() != before || a.BudgetChangesLeft(at) != 0 {
			t.Errorf("budget changed or changes left = %d after a refused change", a.BudgetChangesLeft(at))
		}
	})
	t.Run("the window rolls", func(t *testing.T) {
		t.Parallel()
		a := adIn(t, StatusPaused)
		for i := range MaxBudgetChangesPerHour {
			if err := a.ChangeBudget(budget(t, int64(3000+i)), testNow.Add(time.Duration(i)*time.Minute)); err != nil {
				t.Fatal(err)
			}
		}
		// The first change (at testNow) leaves the window exactly one hour later.
		if err := a.ChangeBudget(budget(t, 8000), testNow.Add(time.Hour-time.Second)); !errors.Is(err, ErrBudgetChangeLimit) {
			t.Errorf("just inside the hour: error = %v, want ErrBudgetChangeLimit", err)
		}
		if err := a.ChangeBudget(budget(t, 8000), testNow.Add(time.Hour)); err != nil {
			t.Errorf("after an hour: error = %v", err)
		}
		if got := len(a.BudgetChanges()); got != MaxBudgetChangesPerHour {
			t.Errorf("kept %d change times, want %d (the old one is pruned)", got, MaxBudgetChangesPerHour)
		}
	})
	t.Run("the same budget uses no change", func(t *testing.T) {
		t.Parallel()
		a := adIn(t, StatusActive)
		if err := a.ChangeBudget(a.Budget(), testNow); err != nil || a.BudgetChangesLeft(testNow) != MaxBudgetChangesPerHour {
			t.Errorf("error = %v, left = %d", err, a.BudgetChangesLeft(testNow))
		}
	})
	t.Run("in review counts too", func(t *testing.T) {
		t.Parallel()
		a := adIn(t, StatusInReview)
		if err := a.ChangeBudget(budget(t, 4000), testNow); err != nil || a.BudgetChangesLeft(testNow) != MaxBudgetChangesPerHour-1 {
			t.Errorf("error = %v, left = %d", err, a.BudgetChangesLeft(testNow))
		}
	})
	for _, final := range []Status{StatusEnded, StatusRejected} {
		t.Run("refused when "+final.String(), func(t *testing.T) {
			t.Parallel()
			if err := adIn(t, final).ChangeBudget(budget(t, 4000), testNow); !errors.Is(err, ErrInvalidTransition) {
				t.Errorf("error = %v, want ErrInvalidTransition", err)
			}
		})
	}
	t.Run("an unset budget is refused", func(t *testing.T) {
		t.Parallel()
		if err := newAd(t).ChangeBudget(Budget{}, testNow); !errors.Is(err, shared.ErrInvalid) {
			t.Errorf("error = %v, want ErrInvalid", err)
		}
	})
}
