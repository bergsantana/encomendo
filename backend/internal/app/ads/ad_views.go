package ads

import (
	"time"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// BudgetQuery is step 3 of "Novo anúncio" as the store types: the daily
// budget and the dates, each optional. With all three the answer carries
// the plan.
type BudgetQuery struct {
	Daily      *int64
	Start, End shared.CivilDate
}

// Plan is "Até R$ {total} em {n} dias": the daily budget times the days.
type Plan struct {
	Days  int
	Total shared.Money
}

// MinimumBudgetView is Meta's minimum daily budget and, when asked, the
// plan.
type MinimumBudgetView struct {
	Minimum shared.Money
	Plan    *Plan
}

// AreaInput is "Região" as the picker sent it.
type AreaInput struct {
	CityKey, CityName, Region string
	RadiusKm                  int
}

// NewAdInput is "Novo anúncio". Key is the request's Idempotency-Key.
type NewAdInput struct {
	Key         appshared.IdempotencyKey
	Kind        ads.Kind
	Name        string
	Text        string
	Target      ads.Target
	Photo       ads.Photo
	Creative    ads.Creative
	DailyBudget shared.Money
	Area        AreaInput
	Start, End  shared.CivilDate
}

// ActionInput is an action on one ad at the version the screen read.
type ActionInput struct {
	ID      shared.ID
	Version int
}

// BudgetInput is "Mudar orçamento".
type BudgetInput struct {
	ID      shared.ID
	Version int
	Daily   shared.Money
}

// Period is the days of results asked for; both zero for the default.
type Period struct{ From, To shared.CivilDate }

// TargetView is what an ad shows: the item's or kit's current name, none
// for "Monte o seu" and the page.
type TargetView struct {
	Target ads.Target
	Name   string
}

// PhotoView is the ad's photo; URL is empty once the photo is gone from the
// catalog or the page.
type PhotoView struct {
	Photo     ads.Photo
	URL       string
	ExpiresAt time.Time
}

// KeyResult is the kind's own result over the ad's whole life.
type KeyResult struct {
	Metric ads.KeyMetric
	Count  int64
}

// AdSummary is one row of "Anúncios". Staff data: never on the store page
// (rule 7).
type AdSummary struct {
	ID     shared.ID
	Name   string
	Kind   ads.Kind
	Target TargetView
	Status ads.Status
	Issue  ads.Issue
	// PausedFor is why the system paused a paused ad (ADR 0049 section 9);
	// PauseNone for an ad the store paused, and for any other status.
	PausedFor   ads.PauseCause
	DailyBudget shared.Money
	Schedule    ads.Schedule
	SpendToday  shared.Money
	SpendTotal  shared.Money
	KeyResult   KeyResult
	// Orders are the ad's orders over its whole life, always current.
	Orders           OrderTotals
	ResultsUpdatedAt time.Time
	CreatedAt        time.Time
	Version          int
}

// ResultsView is the results of a period: the days with delivery, oldest
// first, and their sums with no reach.
type ResultsView struct {
	From, To shared.CivilDate
	Days     []ads.Results
	Totals   ads.Totals
	// Orders are the ad's orders placed on the period's store days.
	Orders OrderTotals
}

// Actor is a staff member by id and name.
type Actor struct {
	ID   shared.UserID
	Name string
}

// AdView is one ad with its results (docs/api/openapi.yaml, Ad). Staff
// data: never on the store page (rule 7).
type AdView struct {
	AdSummary
	RejectionReason    string
	Photo              PhotoView
	Text               string
	Creative           ads.Creative
	Area               ads.Area
	Plan               *Plan
	Totals             ads.Totals
	Results            ResultsView
	BudgetChangesLeft  int
	NextBudgetChangeAt time.Time
	CreatedBy          Actor
	UpdatedAt          time.Time
	// EndedAt is when an ended ad ended; zero for any other.
	EndedAt time.Time
}

// PollResult counts what one store's poll did.
type PollResult struct {
	Read, Moved, Ended int
	// RetryAfter is set when Meta asked the store's ad account to wait: the
	// worker skips the store until then.
	RetryAfter time.Duration
}
