package ads

import (
	"time"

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

	// SubmitLease is how long one sending of a draft to Meta holds it: a
	// second send or a discard meanwhile is ErrSubmitInProgress. It is longer
	// than the whole chain can take (the photo's read and ten calls of at
	// most two tries of 10 s each), so a lease only outlives its send when
	// the process died.
	SubmitLease = 5 * time.Minute
)

// MetaRefs holds the ids Meta gave the four objects an ad is made of. They
// are Meta's strings, never parsed. A draft may hold some of them: the
// objects a failed send already made, PAUSED.
type MetaRefs struct {
	CampaignID string
	AdSetID    string
	CreativeID string
	AdID       string
}

func (r MetaRefs) complete() bool {
	return r.CampaignID != "" && r.AdSetID != "" && r.CreativeID != "" && r.AdID != ""
}

// Progress is what a send of a draft made at Meta before it stopped: the
// photo's hash, the lead form, and the objects of the chain. The next send
// skips what is here and makes the rest with the same keys.
type Progress struct {
	ImageHash  string
	LeadFormID string
	Refs       MetaRefs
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
	Photo    Photo
	Creative Creative
	Budget   Budget
	Area     Area
	Schedule Schedule
	// CreatedBy is the staff member who made the ad.
	CreatedBy shared.UserID
}

// Ad is one Encomendo ad, backed by Meta's campaign, ad set, creative and ad.
// Fields are unexported; the status changes only through its methods, and
// time comes in as an argument.
type Ad struct {
	tenantID  shared.TenantID
	id        shared.ID
	kind      Kind
	name      string
	text      string
	target    Target
	photo     Photo
	creative  Creative
	budget    Budget
	area      Area
	schedule  Schedule
	createdBy shared.UserID

	status   Status
	reason   string
	issue    Issue
	progress Progress
	// pausedFor is why the system paused the ad (ADR 0049 section 9);
	// kept until the store resumes or ends it.
	pausedFor PauseCause
	// submitting is when the send that holds the draft began; zero when
	// none does.
	submitting time.Time
	endedAt    time.Time
	createdAt  time.Time
	updatedAt  time.Time
	version    int

	totals    Totals
	fetchedAt time.Time

	// budgetChanges are the times of the changes made after the ad reached
	// Meta, pruned to the last hour whenever one is added.
	budgetChanges []time.Time
}

// New returns a draft Ad created at now, at version 0 (not stored yet). It
// returns a ValidationError naming each field that breaks a rule: the
// name, the text, the target ("Escolha o que anunciar."), the photo, the
// kind's own texts (Creative), the author and the value types, which must be
// set. An unknown kind is ErrInvalidKind.
func New(spec Spec, now time.Time) (*Ad, error) {
	if spec.TenantID.IsZero() || spec.ID.IsZero() || spec.CreatedBy.IsZero() {
		return nil, fieldError("id", "Anúncio sem loja, identificador ou quem o criou.")
	}
	if !spec.Kind.Valid() {
		return nil, ErrInvalidKind
	}
	name, nameErr := checkText(textRule{"name", spec.Name, maxNameLength,
		"Dê um nome ao anúncio.", "O nome é longo demais."})
	text, textErr := checkText(textRule{"text", spec.Text, maxTextLength,
		"Escreva o texto do anúncio.", "O texto do anúncio é longo demais."})
	var targetErr, photoErr, partsErr error
	if spec.Target.Validate() != nil {
		targetErr = fieldError("target", "Escolha o que anunciar.")
	} else {
		photoErr = spec.Photo.check(spec.Target)
	}
	creative, creativeErr := spec.Creative.check(spec.Kind)
	if spec.Budget.IsZero() || spec.Area.IsZero() || spec.Schedule.IsZero() {
		partsErr = fieldError("spec", "Faltam orçamento, região ou duração.")
	}
	if err := shared.MergeValidation(nameErr, textErr, targetErr, photoErr, creativeErr, partsErr); err != nil {
		return nil, err
	}
	return &Ad{
		tenantID: spec.TenantID, id: spec.ID, kind: spec.Kind, name: name, text: text, target: spec.Target,
		photo: spec.Photo, creative: creative, budget: spec.Budget, area: spec.Area, schedule: spec.Schedule,
		createdBy: spec.CreatedBy, status: StatusDraft, createdAt: now, updatedAt: now, totals: ZeroTotals(),
	}, nil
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

// Photo returns the photo the ad shows.
func (a *Ad) Photo() Photo { return a.photo }

// Creative returns the kind's own texts and form, trimmed. LeadForm is a
// copy, set for a lead form ad only.
func (a *Ad) Creative() Creative {
	c := a.creative
	if c.LeadForm != nil {
		form := *c.LeadForm
		c.LeadForm = &form
	}
	return c
}

// Budget returns the daily budget.
func (a *Ad) Budget() Budget { return a.budget }

// Area returns the region.
func (a *Ad) Area() Area { return a.area }

// Schedule returns the dates.
func (a *Ad) Schedule() Schedule { return a.schedule }

// CreatedBy returns the staff member who made the ad.
func (a *Ad) CreatedBy() shared.UserID { return a.createdBy }

// Status returns where the ad is in its life.
func (a *Ad) Status() Status { return a.status }

// RejectionReason returns Meta's reason for a rejected ad, else "".
func (a *Ad) RejectionReason() string { return a.reason }

// Issue returns why Meta does not deliver the ad, or IssueNone.
func (a *Ad) Issue() Issue { return a.issue }

// Meta returns the ids at Meta: all four once the ad is past draft, those a
// failed send made while it is one.
func (a *Ad) Meta() MetaRefs { return a.progress.Refs }

// Progress returns what the sends of a draft made at Meta so far, or, past
// draft, everything the chain made.
func (a *Ad) Progress() Progress { return a.progress }

// EndedAt returns when the ad ended, or the zero time.
func (a *Ad) EndedAt() time.Time { return a.endedAt }

// CreatedAt returns when the draft was made.
func (a *Ad) CreatedAt() time.Time { return a.createdAt }

// UpdatedAt returns when the ad last changed.
func (a *Ad) UpdatedAt() time.Time { return a.updatedAt }

// Version returns the version the ad was read at; 0 before it is stored.
func (a *Ad) Version() int { return a.version }

// Totals returns the whole-life results the worker last read, with Meta's
// own reach once it read any.
func (a *Ad) Totals() Totals { return a.totals }

// ResultsFetchedAt returns when the worker last read the results, or the
// zero time before its first read.
func (a *Ad) ResultsFetchedAt() time.Time { return a.fetchedAt }

// BudgetChanges returns a copy of the times of the budget changes still
// inside the last hour of the latest change, for persistence.
func (a *Ad) BudgetChanges() []time.Time { return append([]time.Time(nil), a.budgetChanges...) }
