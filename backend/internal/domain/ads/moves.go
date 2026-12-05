package ads

import (
	"strings"
	"time"
	"unicode/utf8"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// BeginSubmit takes the draft for one send to Meta at now. It returns
// ErrInvalidTransition unless the ad is a draft, and ErrSubmitInProgress
// while another send holds it (less than SubmitLease ago). The send ends
// with Submit or KeepProgress.
func (a *Ad) BeginSubmit(now time.Time) error {
	if err := a.discardable(now); err != nil {
		return err
	}
	a.submitting, a.updatedAt = now, now
	return nil
}

// Submitting reports whether a send holds the draft at now.
func (a *Ad) Submitting(now time.Time) bool {
	return !a.submitting.IsZero() && now.Sub(a.submitting) < SubmitLease
}

// KeepProgress ends a send that stopped before the whole chain existed: the
// draft keeps what Meta made, so the next send makes only the rest, and is
// free for it. It returns ErrInvalidTransition unless the ad is a draft.
func (a *Ad) KeepProgress(p Progress, now time.Time) error {
	if a.status != StatusDraft {
		return ErrInvalidTransition
	}
	a.progress, a.submitting, a.updatedAt = p, time.Time{}, now
	return nil
}

// NoteProgress keeps what a running send made so far, the draft still held
// by it, so a failure to save the send's end never loses an object Meta
// made. It returns ErrInvalidTransition unless the ad is a draft.
func (a *Ad) NoteProgress(p Progress, now time.Time) error {
	if a.status != StatusDraft {
		return ErrInvalidTransition
	}
	a.progress, a.updatedAt = p, now
	return nil
}

// Submit records what Meta made and moves a draft to in review. It returns
// ErrInvalidMetaRefs when an id of the chain is empty and
// ErrInvalidTransition unless the ad is a draft.
func (a *Ad) Submit(p Progress, now time.Time) error {
	if !p.Refs.complete() {
		return ErrInvalidMetaRefs
	}
	if err := a.step(StatusInReview, now); err != nil {
		return err
	}
	a.progress, a.submitting = p, time.Time{}
	return nil
}

// CheckDiscard reports whether the draft may be deleted ("Excluir
// rascunho") at now: ErrInvalidTransition unless it is a draft, and
// ErrSubmitInProgress while a send holds it.
func (a *Ad) CheckDiscard(now time.Time) error { return a.discardable(now) }

func (a *Ad) discardable(now time.Time) error {
	switch {
	case a.status != StatusDraft:
		return ErrInvalidTransition
	case a.Submitting(now):
		return ErrSubmitInProgress
	}
	return nil
}

// Approve moves an ad in review to active, once Meta approved it. It returns
// ErrInvalidTransition from any other status.
func (a *Ad) Approve(now time.Time) error { return a.stepFrom(StatusInReview, StatusActive, now) }

// Reject moves an ad in review, active or paused to rejected and keeps Meta's reason,
// which the screen shows as Meta wrote it: trimmed, its control characters
// made spaces, cut to 1000 characters. It returns a ValidationError on
// "reason" when the reason is empty, and ErrInvalidTransition from any other
// status.
func (a *Ad) Reject(reason string, now time.Time) error {
	r := cleanReason(reason)
	if r == "" {
		return fieldError("reason", "Informe o motivo da recusa.")
	}
	if err := a.step(StatusRejected, now); err != nil {
		return err
	}
	a.reason, a.issue, a.pausedFor = r, IssueNone, PauseNone
	return nil
}

func cleanReason(s string) string {
	s = strings.ToValidUTF8(s, "")
	s = strings.Map(func(r rune) rune {
		if isBadRune(r) || r == '\n' {
			return ' '
		}
		return r
	}, s)
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) > maxReasonLength {
		s = strings.TrimSpace(string([]rune(s)[:maxReasonLength]))
	}
	return s
}

// Pause moves an active ad to paused, by the store or in Meta's Ads
// Manager. It returns ErrInvalidTransition from any other status.
func (a *Ad) Pause(now time.Time) error { return a.step(StatusPaused, now) }

// Resume moves a paused ad back to active, and drops the cause the system
// paused it for: resuming is the store's own choice. It returns ErrInvalidTransition
// from any other status, and for an ad whose last day is before today: the
// worker ends it.
func (a *Ad) Resume(today shared.CivilDate, now time.Time) error {
	if a.schedule.Over(today) {
		return ErrInvalidTransition
	}
	if err := a.stepFrom(StatusPaused, StatusActive, now); err != nil {
		return err
	}
	a.pausedFor = PauseNone
	return nil
}

// End moves an ad in review, active or paused to ended, for good, and keeps
// when. It returns ErrInvalidTransition from a draft (nothing runs at Meta;
// it is discarded instead) and from the final statuses.
func (a *Ad) End(now time.Time) error {
	if err := a.step(StatusEnded, now); err != nil {
		return err
	}
	a.endedAt, a.issue, a.pausedFor = now, IssueNone, PauseNone
	return nil
}

// stepFrom is step for a move that two statuses can make to the same target
// (active is reached by approval and by resuming), so the method names the
// one status it accepts.
func (a *Ad) stepFrom(from, to Status, now time.Time) error {
	if a.status != from {
		return ErrInvalidTransition
	}
	return a.step(to, now)
}

func (a *Ad) step(to Status, now time.Time) error {
	if !a.status.CanMoveTo(to) {
		return ErrInvalidTransition
	}
	a.status, a.updatedAt = to, now
	return nil
}

// SetIssue records why Meta does not deliver the ad, or IssueNone once it
// does again, and reports whether it changed. A final ad keeps none. It
// returns ErrInvalidIssue for an unknown issue.
func (a *Ad) SetIssue(i Issue, now time.Time) (bool, error) {
	if !i.Valid() {
		return false, ErrInvalidIssue
	}
	if a.status.Final() || a.status == StatusDraft || a.issue == i {
		return false, nil
	}
	a.issue, a.updatedAt = i, now
	return true, nil
}

// RecordResults keeps the whole-life totals the worker read at fetchedAt. It
// returns ErrInvalidResults for totals NewTotals refuses, and
// ErrInvalidTransition for a draft, which has no results.
func (a *Ad) RecordResults(t Totals, fetchedAt time.Time) error {
	if a.status == StatusDraft {
		return ErrInvalidTransition
	}
	t, err := NewTotals(t)
	if err != nil {
		return err
	}
	a.totals, a.fetchedAt = t, fetchedAt
	return nil
}

// ChangeBudget sets a new daily budget at now. A draft whose ad set Meta has
// not made yet changes freely. Once the ad set exists at Meta (BudgetAtMeta),
// a change counts against
// Meta's limit of MaxBudgetChangesPerHour in a rolling hour, and the next one
// returns ErrBudgetChangeLimit (NextBudgetChangeAt says when it is allowed).
// The same budget is a no-op that uses no change. An ended or rejected ad
// returns ErrInvalidTransition.
func (a *Ad) ChangeBudget(b Budget, now time.Time) error {
	if a.status.Final() {
		return ErrInvalidTransition
	}
	if b.IsZero() {
		return fieldError("dailyBudget", "Informe o orçamento por dia.")
	}
	if b == a.budget {
		return nil
	}
	if a.BudgetAtMeta() {
		recent := a.changesWithinHour(now)
		if len(recent) >= MaxBudgetChangesPerHour {
			return ErrBudgetChangeLimit
		}
		recent = append(recent, now)
		a.budgetChanges = recent
	}
	a.budget, a.updatedAt = b, now
	return nil
}

// BudgetAtMeta reports whether Meta holds the ad's budget: its ad set
// exists, past draft always, and in a draft whose send made it.
func (a *Ad) BudgetAtMeta() bool { return a.progress.Refs.AdSetID != "" }

// BudgetChangesLeft returns how many budget changes Meta still allows at now.
func (a *Ad) BudgetChangesLeft(now time.Time) int {
	if !a.BudgetAtMeta() {
		return MaxBudgetChangesPerHour
	}
	return max(0, MaxBudgetChangesPerHour-len(a.changesWithinHour(now)))
}

// NextBudgetChangeAt returns when Meta allows the next budget change, with
// true, once none is left at now: an hour after the oldest change of the
// last hour. With changes left it returns false.
func (a *Ad) NextBudgetChangeAt(now time.Time) (time.Time, bool) {
	if a.BudgetChangesLeft(now) > 0 {
		return time.Time{}, false
	}
	recent := a.changesWithinHour(now)
	oldest := recent[0]
	for _, t := range recent[1:] {
		if t.Before(oldest) {
			oldest = t
		}
	}
	return oldest.Add(budgetChangeWindow), true
}

// changesWithinHour returns a copy of the changes made less than an hour
// before now.
func (a *Ad) changesWithinHour(now time.Time) []time.Time {
	recent := make([]time.Time, 0, len(a.budgetChanges)+1)
	for _, t := range a.budgetChanges {
		if now.Sub(t) < budgetChangeWindow {
			recent = append(recent, t)
		}
	}
	return recent
}
