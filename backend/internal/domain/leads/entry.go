package leads

import (
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// EntryKind is what an event of a lead's history is.
type EntryKind string

// The kinds of entry. The strings are stored and sent in the API.
const (
	// EntryForm is a Meta form the person filled in.
	EntryForm EntryKind = "form"
	// EntryCreated is a lead staff added by hand.
	EntryCreated EntryKind = "created"
	// EntryStatus is a status change: by staff, by "Criar pedido" (with
	// Order) or by a new form that brought a lost lead back (no Actor).
	EntryStatus EntryKind = "status"
	// EntryNote is a staff note.
	EntryNote EntryKind = "note"
	// EntryEdited is "Corrigir dados".
	EntryEdited EntryKind = "edited"
	// EntryAnonymized is the erasure: by staff (Actor) or by the daily job.
	EntryAnonymized EntryKind = "anonymized"
)

// Answer is one question of the form and what the person wrote. Key is
// Meta's field key ("full_name", "city"), kept as sent.
type Answer struct{ Key, Value string }

// Entry is one event of a lead's history. Only the fields of its kind are
// set; Actor is the zero id for the system or the person filling a form.
type Entry struct {
	Kind  EntryKind
	At    time.Time
	Actor shared.UserID
	// A form's ids at Meta, and Encomendo's ad when the ad was made here.
	LeadgenID string
	FormID    string
	MetaAdID  string
	AdID      shared.ID
	Answers   []Answer
	// OptIn is the answer to "Quero receber novidades da loja pelo
	// WhatsApp", nil when the form did not ask it.
	OptIn *bool
	From  Status
	To    Status
	// Order is the order "Criar pedido" made, with its number.
	Order       shared.OrderID
	OrderNumber int
	Text        string
}
