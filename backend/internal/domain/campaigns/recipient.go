package campaigns

import (
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// RecipientState is where one person of a started campaign is.
type RecipientState string

// The states of a recipient (ADR 0043, phase 5).
const (
	// RecipientQueued waits for its turn.
	RecipientQueued RecipientState = "queued"
	// RecipientClaimed is being sent now. A claim is never claimed again: a
	// send whose answer was lost becomes failed, never queued.
	RecipientClaimed RecipientState = "claimed"
	// RecipientSent is a message Meta accepted.
	RecipientSent RecipientState = "sent"
	// RecipientDelivered and RecipientRead follow Meta's status webhook.
	RecipientDelivered RecipientState = "delivered"
	RecipientRead      RecipientState = "read"
	// RecipientFailed is a message Meta refused or reported failed, or a
	// send whose answer was lost.
	RecipientFailed RecipientState = "failed"
	// RecipientNotSent is a person the campaign never reached: cancelled
	// before their turn, or their aceite closed meanwhile.
	RecipientNotSent RecipientState = "not_sent"
)

// FailureKind is why a message failed (docs/api/openapi.yaml,
// CampaignFailures).
type FailureKind string

// The failure kinds; Meta's error codes map to them in adapter/meta.
const (
	FailureNotOnWhatsApp FailureKind = "not_on_whatsapp"
	FailureStoppedOffers FailureKind = "stopped_offers"
	FailureMetaLimit     FailureKind = "meta_limit"
	FailureOther         FailureKind = "other"
)

// Valid reports whether k is a known kind.
func (k FailureKind) Valid() bool {
	switch k {
	case FailureNotOnWhatsApp, FailureStoppedOffers, FailureMetaLimit, FailureOther:
		return true
	}
	return false
}

// recipientMoves are the moves a recipient may make. Meta's statuses may
// arrive out of order, so a read that arrives before its delivered skips it,
// and a late delivered after a read is refused.
var recipientMoves = map[RecipientState][]RecipientState{
	RecipientQueued: {RecipientClaimed, RecipientNotSent},
	// Back to queued only when Meta refused the send before taking it (a
	// token, a payment method, a paused template, a limit): nothing went.
	RecipientClaimed:   {RecipientSent, RecipientFailed, RecipientNotSent, RecipientQueued},
	RecipientSent:      {RecipientDelivered, RecipientRead, RecipientFailed},
	RecipientDelivered: {RecipientRead},
}

// CanMoveTo reports whether a recipient may move from s to to.
func (s RecipientState) CanMoveTo(to RecipientState) bool {
	for _, next := range recipientMoves[s] {
		if next == to {
			return true
		}
	}
	return false
}

// MovesInto returns the states a recipient may move to to from, for a
// repository's conditional update.
func MovesInto(to RecipientState) []RecipientState {
	var from []RecipientState
	for _, s := range []RecipientState{RecipientQueued, RecipientClaimed, RecipientSent, RecipientDelivered} {
		if s.CanMoveTo(to) {
			from = append(from, s)
		}
	}
	return from
}

// The times of a campaign's people (ADR 0043, phase 5).
const (
	// RestWindow is the 7-day rest: a number Meta accepted a message of any
	// campaign of the store in this time is left out of the next one.
	RestWindow = 7 * 24 * time.Hour
	// StopWindow is how long after a message a "Parar" counts in that
	// campaign's "Pediram para parar".
	StopWindow = 7 * 24 * time.Hour
	// RecipientsKeptFor is how long after a campaign ends its people's
	// numbers and first names are kept; the counts stay.
	RecipientsKeptFor = 30 * 24 * time.Hour
	// ClaimTimeout is how long a claim waits for its send's answer before
	// the send counts as lost and failed.
	ClaimTimeout = 5 * time.Minute
	// LimitWindow is the window of Meta's messaging limit.
	LimitWindow = 24 * time.Hour
)

// Person is one number of an audience as the audience query reads it: an
// open aceite, the names Encomendo knows for the number (a customer's and an
// Interessado's), and whether Meta accepted a message of a campaign of the
// store to it within RestWindow.
type Person struct {
	Phone        string
	CustomerName string
	LeadName     string
	Recent       bool
}

// FirstName returns {{1}} for the person: the first word of the customer's
// name, else of the Interessado's.
func (p Person) FirstName() string {
	if n := FirstName(p.CustomerName); n != "" {
		return n
	}
	return FirstName(p.LeadName)
}

// Count is how an audience splits now (docs/api/openapi.yaml,
// AudiencePreview).
type Count struct {
	InAudience    int
	SkippedRecent int
	SkippedNoName int
}

// Recipients returns who receives: the audience less those skipped.
func (c Count) Recipients() int { return c.InAudience - c.SkippedRecent - c.SkippedNoName }

// Pick is one person a campaign is sent to, with their {{1}}.
type Pick struct {
	Phone     string
	FirstName string
}

// Select splits people into those a campaign reaches and those it skips:
// one per person, a number and its ninth-digit twin counting once
// (CanonicalPhone; the first row wins), less those within the 7-day rest
// (by either form), and, when the template uses {{1}}, less those whose
// first name is unknown. A person counts in one skip only, the rest first.
// Numbers that are no WhatsApp are dropped uncounted.
func Select(people []Person, usesName bool) (Count, []Pick) {
	recent := make(map[string]bool, len(people))
	for _, p := range people {
		if p.Recent {
			recent[CanonicalPhone(p.Phone)] = true
		}
	}
	var (
		c     Count
		picks []Pick
		seen  = make(map[string]bool, len(people))
	)
	for _, p := range people {
		key := CanonicalPhone(p.Phone)
		if seen[key] || !validPhone(p.Phone) {
			continue
		}
		seen[key] = true
		c.InAudience++
		first := p.FirstName()
		switch {
		case recent[key]:
			c.SkippedRecent++
		case usesName && first == "":
			c.SkippedNoName++
		default:
			if !usesName {
				first = ""
			}
			picks = append(picks, Pick{Phone: p.Phone, FirstName: first})
		}
	}
	return c, picks
}

// EstimatedCost returns n messages at rate each.
func EstimatedCost(n int, rate shared.Money) shared.Money {
	m, err := shared.NewMoney(rate.Cents()*int64(n), rate.Currency())
	if err != nil {
		return rate
	}
	return m
}

// SendingDays returns how many days Meta's limit of people per 24 hours
// spreads n people over: 0 for nobody, 1 when the limit holds everyone or
// there is none (limit 0).
func SendingDays(n, limit int) int {
	switch {
	case n <= 0:
		return 0
	case limit <= 0:
		return 1
	}
	return (n + limit - 1) / limit
}

// The hours messages go out, in the store's time zone.
const (
	SendFromHour  = 9
	SendUntilHour = 20
)

// SendingWindow reports whether now is within 9h to 20h in loc, and when it
// is not, the next 9h.
func SendingWindow(now time.Time, loc *time.Location) (bool, time.Time) {
	if loc == nil {
		loc = time.UTC
	}
	local := now.In(loc)
	if h := local.Hour(); h >= SendFromHour && h < SendUntilHour {
		return true, time.Time{}
	}
	next := time.Date(local.Year(), local.Month(), local.Day(), SendFromHour, 0, 0, 0, loc)
	if !next.After(local) {
		next = next.AddDate(0, 0, 1)
	}
	return false, next
}
