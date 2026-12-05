package leads

import (
	"context"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/leads"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// ListFilter narrows "Interessados". The zero value is every lead whose data
// were not erased.
type ListFilter struct {
	Status leads.Status
	// Name matches the start of a word of the name, ignoring case and
	// accents; Digits matches digits anywhere in the WhatsApp number. The
	// use case sets Digits only for 4 digits or more.
	Name   string
	Digits string
	// Ad keeps the leads with a form of this ad.
	Ad shared.ID
}

// Repository keeps the store's leads and their histories (leads,
// lead_entries, 0037). It serves a staff or system scope of a store, inside
// a transaction; the store is always the scope's.
type Repository interface {
	// ByID returns the lead, or ErrLeadNotFound.
	ByID(ctx context.Context, id shared.ID) (*leads.Lead, error)
	// ByPhone returns the lead with this WhatsApp among those not erased.
	ByPhone(ctx context.Context, phone string) (*leads.Lead, bool, error)
	// Insert stores a new lead (version 0) as version 1 with its new
	// entries. A phone another lead not erased has is ErrPhoneTaken, and a
	// leadgen id already stored is ErrLeadgenTaken.
	Insert(ctx context.Context, l *leads.Lead) error
	// Update saves the lead at the version it was read at, raises it by one
	// and appends its new entries; with ErasesEntries it also erases the
	// stored entries' answers, opt-in and text. A row that changed is
	// shared.ErrVersionConflict; a leadgen id already stored is
	// ErrLeadgenTaken.
	Update(ctx context.Context, l *leads.Lead) error
	// AppendEntries appends the lead's new entries without touching the
	// lead's version: a note takes no version (addLeadNote). The lead's
	// last activity is raised to its value.
	AppendEntries(ctx context.Context, l *leads.Lead) error
	// List returns one page of leads not erased, latest activity first.
	List(ctx context.Context, f ListFilter, page shared.PageRequest) (shared.Page[*leads.Lead], error)
	// Entries returns the lead's newest entries, newest first, at most
	// limit.
	Entries(ctx context.Context, id shared.ID, limit int) ([]leads.Entry, error)
	// CountNew counts the leads in "Novo" not erased.
	CountNew(ctx context.Context) (int, error)
	// HasLeadgen reports whether a form with this leadgen id is stored.
	HasLeadgen(ctx context.Context, leadgenID string) (bool, error)
	// DueForErasure returns at most limit leads not erased and not
	// converted whose last activity is at or before before, oldest first.
	DueForErasure(ctx context.Context, before time.Time, limit int) ([]*leads.Lead, error)
}

// Change is one leadgen change of Meta's webhook: only ids, never the
// person's data.
type Change struct {
	PageID    string
	LeadgenID string
	FormID    string
	MetaAdID  string
	CreatedAt time.Time
}

// WebhookOutcome is what became of a change offered to the inbox.
type WebhookOutcome string

// The outcomes.
const (
	WebhookStored    WebhookOutcome = "stored"
	WebhookDuplicate WebhookOutcome = "duplicate"
	// WebhookUnknown is a Page no store connected: the change is dropped.
	WebhookUnknown WebhookOutcome = "unknown"
)

// WebhookInbox stores Meta's leadgen changes for the store whose connected
// Page they name, once per store and leadgen id (meta_webhook_event, 0037).
// It runs only in an empty scope, before any store is known.
type WebhookInbox interface {
	Store(ctx context.Context, c Change) (WebhookOutcome, error)
}

// Event is a stored leadgen change waiting for the worker.
type Event struct {
	ID         shared.ID
	LeadgenID  string
	FormID     string
	MetaAdID   string
	ReceivedAt time.Time
}

// EventOutcome is how the worker leaves an event.
type EventOutcome string

// The outcomes the worker records.
const (
	EventApplied EventOutcome = "applied"
	EventFailed  EventOutcome = "failed"
)

// Events is the worker's side of the inbox (meta_events), in the store's
// system scope, inside a transaction.
type Events interface {
	// Pending returns at most limit events not applied yet, oldest first.
	Pending(ctx context.Context, limit int) ([]Event, error)
	// Done records the event's outcome at now.
	Done(ctx context.Context, id shared.ID, outcome EventOutcome, now time.Time) error
}

// Field is one answer of a lead form as Meta returns it (field_data).
type Field struct {
	Name   string
	Values []string
}

// FormLead is a lead as Meta holds it.
type FormLead struct {
	LeadgenID string
	FormID    string
	MetaAdID  string
	CreatedAt time.Time
	Fields    []Field
	// OptIn is the answer to the opt-in checkbox, nil when the form had
	// none.
	OptIn *bool
}

// Forms reads a lead back from Meta with the store's own token
// (adapter/inproc over app/ads, which keeps the token), in the store's
// system scope. It returns ErrNotConnected when the store's connection
// cannot be used now (keep the event), ErrFormsUnavailable when Meta did not
// answer or asked to wait (try again), and ErrFormGone when Meta no longer
// has the lead or refuses it (give up).
type Forms interface {
	Fetch(ctx context.Context, leadgenID string) (FormLead, error)
}

// Refs reads what a lead's views name from other tables of the store: ads
// (adapter/postgres, under the caller's RLS scope).
type Refs interface {
	// AdByMetaID returns Encomendo's ad with this Meta ad id.
	AdByMetaID(ctx context.Context, metaAdID string) (shared.ID, bool, error)
	// AdNames returns the names of the ads, by id; an ad gone is left out.
	AdNames(ctx context.Context, ids []shared.ID) (map[shared.ID]string, error)
}

// Ref is a row another context owns, with its name.
type Ref struct {
	ID   shared.ID
	Name string
}

// Customers finds the store's customer with a WhatsApp number
// (adapter/inproc over app/customer, order:read).
type Customers interface {
	ByPhone(ctx context.Context, phone string) (Ref, bool, error)
}

// Names reads staff members' names by user id (adapter/inproc.AuditNames).
// An id with no account is left out.
type Names interface {
	Members(ctx context.Context, ids []shared.UserID) (map[shared.UserID]string, error)
}

// WhatsApp builds wa.me links with a prefilled text (adapter/notify); the
// server sends nothing (rule 8).
type WhatsApp interface {
	Link(phone, text string) (string, error)
}

// StoreFacts is what a lead's views need of the store.
type StoreFacts struct {
	Name     string
	Location *time.Location
}

// Store reads the store's name and time zone (adapter/inproc over
// app/tenancy), in any scope of the store.
type Store interface {
	Facts(ctx context.Context) (StoreFacts, error)
}

// PrivacyFacts is the store's data its privacy notice shows.
type PrivacyFacts struct {
	StoreName string
	// CNPJ is the "Endereço de envio" document only when it is a CNPJ;
	// never a CPF.
	CNPJ     string
	WhatsApp string
	Email    string
}

// PrivacySource reads PrivacyFacts in a store page scope (store_privacy,
// 0036).
type PrivacySource interface {
	Privacy(ctx context.Context) (PrivacyFacts, error)
}

// Audience is who gets the new Interessado e-mail, in one store.
type Audience struct {
	StoreName  string
	Recipients []identity.Email
}

// StaffRecipients lists the members whose "Avisar quando chegar um novo
// interessado" is on (adapter/inproc over app/tenancy), in the system scope.
type StaffRecipients interface {
	NewLeadAudience(ctx context.Context) (Audience, error)
}

// LeadNotice is the e-mail about a new Interessado. It carries none of the
// person's data.
type LeadNotice struct {
	To            identity.Email
	Subject, Body string
}

// StaffMailer sends the e-mail before it returns (adapter/notify). The error
// never carries the address.
type StaffMailer interface {
	SendLeadNotice(ctx context.Context, n LeadNotice) error
}

// News is the campaigns context's side of Interessados (ADR 0043, phase 5),
// in the caller's transaction and scope: a form whose opt-in was yes opens a
// lead_form aceite for the WhatsApp, and an erasure closes the number's open
// aceite as erased.
type News interface {
	OpenFromLeadForm(ctx context.Context, phone string, lead shared.ID, at time.Time) error
	CloseErased(ctx context.Context, phone string, by shared.UserID, at time.Time) error
}
