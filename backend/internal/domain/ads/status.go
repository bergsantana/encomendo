package ads

// Status is where an Ad is in its life. It follows Meta's review: "Em
// análise" until Meta approves, and "Recusado" with Meta's reason.
type Status string

// The statuses. The strings are stored and sent in the API.
const (
	// StatusDraft is an ad nothing was created for at Meta yet.
	StatusDraft Status = "draft"
	// StatusInReview is an ad created PAUSED at Meta and waiting for review.
	StatusInReview Status = "in_review"
	// StatusActive is an ad Meta approved and that is running or waiting for
	// its start date.
	StatusActive Status = "active"
	// StatusPaused is an ad the store paused.
	StatusPaused Status = "paused"
	// StatusEnded is an ad the store ended. Final.
	StatusEnded Status = "ended"
	// StatusRejected is an ad Meta refused. Final: creatives are immutable
	// at Meta, so the store makes a new ad.
	StatusRejected Status = "rejected"
)

// String returns the stored string.
func (s Status) String() string { return string(s) }

// CanMoveTo reports whether an ad may go from s to to in one step.
func (s Status) CanMoveTo(to Status) bool {
	switch s {
	case StatusDraft:
		return to == StatusInReview
	case StatusInReview:
		return to == StatusActive || to == StatusRejected || to == StatusEnded
	case StatusActive:
		// Meta may disapprove an ad that is already running.
		return to == StatusPaused || to == StatusEnded || to == StatusRejected
	case StatusPaused:
		// Meta may disapprove a paused ad too.
		return to == StatusActive || to == StatusEnded || to == StatusRejected
	}
	return false
}

// Final reports whether no move leaves s.
func (s Status) Final() bool { return s == StatusEnded || s == StatusRejected }
