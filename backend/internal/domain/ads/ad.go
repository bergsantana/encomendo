package ads

import (
	"strings"
	"time"
	"unicode/utf8"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Limits of an ad's own text. They are Encomendo's, kept short so the text
// reads well on a phone; Meta's hard limits are higher (assumptions in
// adapter/meta, to confirm in phase 6).
const (
	maxNameLength   = 100
	maxTextLength   = 500
	maxReasonLength = 1000

	// MaxBudgetChangesPerHour is Meta's limit on changes to an ad set's
	// budget in a rolling hour (docs/plans/meta-ads-research.md).
	MaxBudgetChangesPerHour = 4
	budgetChangeWindow      = time.Hour
)

// MetaRefs holds the ids Meta gave the four objects an ad is made of. They
// are Meta's strings, never parsed.
type MetaRefs struct {
	CampaignID string
	AdSetID    string
	CreativeID string
	AdID       string
}

func (r MetaRefs) complete() bool {
	return r.CampaignID != "" && r.AdSetID != "" && r.CreativeID != "" && r.AdID != ""
}

// Spec is what New needs. Budget, Area and Schedule are already validated
// value types; New refuses their zero values.
type Spec struct {
	TenantID shared.TenantID
	ID       shared.ID
	Kind     Kind
	// Name is the store's own label for the ad, shown only in Encomendo.
	Name string
	// Text is the message people see above the photo.
	Text     string
	Target   Target
	Budget   Budget
	Area     Area
	Schedule Schedule
}

// Ad is one Encomendo ad, backed by Meta's campaign, ad set, creative and ad.
// Fields are unexported; the status changes only through its methods, and
// time comes in as an argument.
type Ad struct {
	tenantID shared.TenantID
	id       shared.ID
	kind     Kind
	name     string
	text     string
	target   Target
	budget   Budget
	area     Area
	schedule Schedule

	status    Status
	reason    string
	meta      MetaRefs
	createdAt time.Time
	updatedAt time.Time

	// budgetChanges are the times of the changes made after the ad reached
	// Meta, pruned to the last hour whenever one is added.
	budgetChanges []time.Time
}

// New returns a draft Ad created at now. It returns a ValidationError when
// the name or the text is empty, too long or has control characters, and
// an error that matches shared.ErrInvalid (ErrInvalidKind, ErrInvalidTarget) when the tenant, the id,
// the kind, the target or one of the value types is missing.
func New(spec Spec, now time.Time) (*Ad, error) {
	if spec.TenantID.IsZero() || spec.ID.IsZero() {
		return nil, fieldError("id", "Anúncio sem loja ou identificador.")
	}
	if !spec.Kind.Valid() {
		return nil, ErrInvalidKind
	}
	if err := spec.Target.Validate(); err != nil {
		return nil, err
	}
	name, nameErr := checkText(textRule{"name", spec.Name, maxNameLength,
		"Dê um nome ao anúncio.", "O nome é longo demais."})
	text, textErr := checkText(textRule{"text", spec.Text, maxTextLength,
		"Escreva o texto do anúncio.", "O texto do anúncio é longo demais."})
	var partsErr error
	if spec.Budget.IsZero() || spec.Area.IsZero() || spec.Schedule.IsZero() {
		partsErr = fieldError("spec", "Faltam orçamento, região ou duração.")
	}
	if err := shared.MergeValidation(nameErr, textErr, partsErr); err != nil {
		return nil, err
	}
	return &Ad{
		tenantID: spec.TenantID, id: spec.ID, kind: spec.Kind, name: name, text: text,
		target: spec.Target, budget: spec.Budget, area: spec.Area, schedule: spec.Schedule,
		status: StatusDraft, createdAt: now, updatedAt: now,
	}, nil
}

// Submit records the ids Meta gave the created objects and moves a draft to
// in review. It returns ErrInvalidMetaRefs when an id is empty and
// ErrInvalidTransition unless the ad is a draft.
func (a *Ad) Submit(refs MetaRefs, now time.Time) error {
	if !refs.complete() {
		return ErrInvalidMetaRefs
	}
	if err := a.step(StatusInReview, now); err != nil {
		return err
	}
	a.meta = refs
	return nil
}

// Approve moves an ad in review to active, once Meta approved it. It returns
// ErrInvalidTransition from any other status.
func (a *Ad) Approve(now time.Time) error { return a.stepFrom(StatusInReview, StatusActive, now) }

// Reject moves an ad in review or active to rejected and keeps Meta's reason,
// which the screen shows. It returns a ValidationError on "reason" when the
// reason is empty or too long, and ErrInvalidTransition from any other
// status.
func (a *Ad) Reject(reason string, now time.Time) error {
	r := strings.TrimSpace(reason)
	if r == "" || utf8.RuneCountInString(r) > maxReasonLength {
		return fieldError("reason", "Informe o motivo da recusa.")
	}
	if err := a.step(StatusRejected, now); err != nil {
		return err
	}
	a.reason = r
	return nil
}

// Pause moves an active ad to paused. It returns ErrInvalidTransition from
// any other status.
func (a *Ad) Pause(now time.Time) error { return a.step(StatusPaused, now) }

// Resume moves a paused ad back to active. It returns ErrInvalidTransition
// from any other status.
func (a *Ad) Resume(now time.Time) error { return a.stepFrom(StatusPaused, StatusActive, now) }

// End moves an ad in review, active or paused to ended, for good. It returns
// ErrInvalidTransition from a draft (nothing exists at Meta to end) and from
// the final statuses.
func (a *Ad) End(now time.Time) error { return a.step(StatusEnded, now) }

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

// ChangeBudget sets a new daily budget at now. A draft has not reached Meta,
// so it changes freely. Once the ad is at Meta, a change counts against
// Meta's limit of MaxBudgetChangesPerHour in a rolling hour, and the next one
// returns ErrBudgetChangeLimit. The same budget is a no-op that uses no
// change. An ended or rejected ad returns ErrInvalidTransition.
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
	if a.status != StatusDraft {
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

// BudgetChangesLeft returns how many budget changes Meta still allows at now.
func (a *Ad) BudgetChangesLeft(now time.Time) int {
	if a.status == StatusDraft {
		return MaxBudgetChangesPerHour
	}
	return max(0, MaxBudgetChangesPerHour-len(a.changesWithinHour(now)))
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

// TenantID returns the store.
func (a *Ad) TenantID() shared.TenantID { return a.tenantID }

// ID returns the ad's id.
func (a *Ad) ID() shared.ID { return a.id }

// Kind returns the ad kind.
func (a *Ad) Kind() Kind { return a.kind }

// Name returns the store's label for the ad.
func (a *Ad) Name() string { return a.name }

// Text returns the message people see.
func (a *Ad) Text() string { return a.text }

// Target returns what the ad advertises.
func (a *Ad) Target() Target { return a.target }

// Budget returns the daily budget.
func (a *Ad) Budget() Budget { return a.budget }

// Area returns the region.
func (a *Ad) Area() Area { return a.area }

// Schedule returns the dates.
func (a *Ad) Schedule() Schedule { return a.schedule }

// Status returns where the ad is in its life.
func (a *Ad) Status() Status { return a.status }

// RejectionReason returns Meta's reason for a rejected ad, else "".
func (a *Ad) RejectionReason() string { return a.reason }

// Meta returns the ids at Meta; empty until the ad is submitted.
func (a *Ad) Meta() MetaRefs { return a.meta }

// CreatedAt returns when the draft was made.
func (a *Ad) CreatedAt() time.Time { return a.createdAt }

// UpdatedAt returns when the ad last changed.
func (a *Ad) UpdatedAt() time.Time { return a.updatedAt }

// BudgetChanges returns a copy of the times of the budget changes still
// inside the last hour of the latest change, for persistence.
func (a *Ad) BudgetChanges() []time.Time { return append([]time.Time(nil), a.budgetChanges...) }
