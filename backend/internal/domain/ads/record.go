package ads

import (
	"fmt"
	"time"
)

// Record is an Ad as stored: the repository writes it from Ad.Record and
// reads it back with Restore. It is plain data; Restore checks it.
type Record struct {
	Spec          Spec
	Status        Status
	Reason        string
	Issue         Issue
	PausedFor     PauseCause
	Progress      Progress
	Submitting    time.Time
	EndedAt       time.Time
	CreatedAt     time.Time
	UpdatedAt     time.Time
	Version       int
	Totals        Totals
	FetchedAt     time.Time
	BudgetChanges []time.Time
}

// Record returns the ad as stored.
func (a *Ad) Record() Record {
	return Record{
		Spec: Spec{
			TenantID: a.tenantID, ID: a.id, Kind: a.kind, Name: a.name, Text: a.text, Target: a.target, Photo: a.photo,
			Creative: a.Creative(), Budget: a.budget, Area: a.area, Schedule: a.schedule, CreatedBy: a.createdBy,
		},
		Status: a.status, Reason: a.reason, Issue: a.issue, PausedFor: a.pausedFor, Progress: a.progress, Submitting: a.submitting,
		EndedAt: a.endedAt, CreatedAt: a.createdAt, UpdatedAt: a.updatedAt, Version: a.version,
		Totals: a.totals, FetchedAt: a.fetchedAt, BudgetChanges: a.BudgetChanges(),
	}
}

// Restore rebuilds a stored Ad. The spec goes through New's checks again,
// and the status must agree with the rest: past draft the four Meta ids
// exist, a rejected ad has its reason, an ended one its end time, and only a
// draft is ever being sent. It returns an error matching ErrInvalidAd (and
// the check's own error) otherwise.
func Restore(r Record) (*Ad, error) {
	a, err := New(r.Spec, r.CreatedAt)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidAd, err)
	}
	if err := r.check(); err != nil {
		return nil, err
	}
	totals, err := NewTotals(r.Totals)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidAd, err)
	}
	a.status, a.reason, a.issue, a.progress, a.pausedFor = r.Status, r.Reason, r.Issue, r.Progress, r.PausedFor
	a.submitting, a.endedAt, a.updatedAt, a.version = r.Submitting, r.EndedAt, r.UpdatedAt, r.Version
	a.totals, a.fetchedAt = totals, r.FetchedAt
	a.budgetChanges = append([]time.Time(nil), r.BudgetChanges...)
	return a, nil
}

// pausable are the statuses an ad the system paused may be in: paused, in
// review until Meta approves it, and active for the moment between Meta's
// approval and the poll reading its PAUSED campaign.
var pausable = map[Status]bool{StatusInReview: true, StatusActive: true, StatusPaused: true}

func (r Record) check() error {
	known := map[Status]bool{
		StatusDraft: true, StatusInReview: true, StatusActive: true, StatusPaused: true, StatusEnded: true, StatusRejected: true,
	}
	switch {
	case !known[r.Status]:
		return fmt.Errorf("%w: status %q", ErrInvalidAd, r.Status)
	case r.Status != StatusDraft && !r.Progress.Refs.complete():
		return fmt.Errorf("%w: a %s ad without its Meta ids", ErrInvalidAd, r.Status)
	case (r.Status == StatusRejected) != (r.Reason != ""):
		return fmt.Errorf("%w: a rejection reason on a %s ad", ErrInvalidAd, r.Status)
	case (r.Status == StatusEnded) != !r.EndedAt.IsZero():
		return fmt.Errorf("%w: an end time on a %s ad", ErrInvalidAd, r.Status)
	case r.Status != StatusDraft && !r.Submitting.IsZero():
		return fmt.Errorf("%w: a %s ad being sent", ErrInvalidAd, r.Status)
	case !r.Issue.Valid():
		return fmt.Errorf("%w: issue %q", ErrInvalidAd, r.Issue)
	case !r.PausedFor.Valid() || (r.PausedFor != PauseNone && !pausable[r.Status]):
		return fmt.Errorf("%w: paused for %q on a %s ad", ErrInvalidAd, r.PausedFor, r.Status)
	case r.Version < 1:
		return fmt.Errorf("%w: version %d", ErrInvalidAd, r.Version)
	}
	return nil
}
