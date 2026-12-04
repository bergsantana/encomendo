package leads

import (
	"fmt"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// RetentionMonths is how long a lead that never became an order is kept
// after its last activity before the daily job erases it (ADR 0043, the
// user's answer). The privacy notice shows the same number.
const RetentionMonths = 12

// SourceKind is where a lead first came from.
type SourceKind string

// The sources. The strings are stored and sent in the API.
const (
	// SourceMetaForm is a Meta form: "Formulário do anúncio {nome}", or
	// "Formulário da Meta" for an ad made outside Encomendo.
	SourceMetaForm SourceKind = "meta_form"
	// SourceStaff is "Cadastrado pela equipe".
	SourceStaff SourceKind = "staff"
)

// Lead is one Interessado. Fields are unexported; every change goes through
// a method that also adds the history's entry, and time comes in as an
// argument. The new entries since the lead was built or restored are
// NewEntries, which the repository appends.
type Lead struct {
	tenantID     shared.TenantID
	id           shared.ID
	name         string
	phone        string
	email        string
	status       Status
	source       SourceKind
	sourceAd     shared.ID
	order        shared.OrderID
	orderNumber  int
	lastActivity time.Time
	createdAt    time.Time
	anonymizedAt time.Time
	createdBy    shared.UserID
	version      int
	added        []Entry
	erased       bool
}

// FromForm returns a new lead from a Meta form, status new, created at now.
// It returns ErrInvalidPhone for a phone that is not a Brazilian number,
// ErrNoName for a form with no name, and an error matching
// shared.ErrInvalid without a store, an id or a leadgen id.
func FromForm(tenant shared.TenantID, id shared.ID, f Form, now time.Time) (*Lead, error) {
	if tenant.IsZero() || id.IsZero() || f.LeadgenID == "" {
		return nil, fmt.Errorf("leads: a form lead needs a store, an id and a leadgen id: %w", shared.ErrInvalid)
	}
	phone, err := NormalizePhone(f.Phone)
	if err != nil {
		return nil, err
	}
	name, err := formName(f.Name)
	if err != nil {
		return nil, err
	}
	l := &Lead{
		tenantID: tenant, id: id, name: name, phone: phone, email: formEmail(f.Email), status: StatusNew,
		source: SourceMetaForm, sourceAd: f.AdID, lastActivity: now, createdAt: now,
	}
	l.add(formEntry(f, now))
	return l, nil
}

// formEntry is the history's line of a form.
func formEntry(f Form, now time.Time) Entry {
	at := f.At
	if at.IsZero() || at.After(now) {
		at = now
	}
	return Entry{
		Kind: EntryForm, At: at, LeadgenID: f.LeadgenID, FormID: f.FormID, MetaAdID: f.MetaAdID, AdID: f.AdID,
		Answers: formAnswers(f.Answers), OptIn: f.OptIn,
	}
}

// StaffSpec is "Novo interessado".
type StaffSpec struct {
	Name, Phone, Email, Note string
}

// NewByStaff returns a lead staff added by hand ("Cadastrado pela equipe"),
// status new, with the "created" entry and the note when there is one. It
// returns one ValidationError with every field's problem ("name", "phone",
// "email", "note"), and an error matching shared.ErrInvalid without a store,
// an id or an author.
func NewByStaff(tenant shared.TenantID, id shared.ID, by shared.UserID, s StaffSpec, now time.Time) (*Lead, error) {
	if tenant.IsZero() || id.IsZero() || by.IsZero() {
		return nil, fmt.Errorf("leads: a staff lead needs a store, an id and its author: %w", shared.ErrInvalid)
	}
	name, nameErr := checkName(s.Name)
	phone, phoneErr := checkPhone(s.Phone)
	email, emailErr := checkEmail(s.Email)
	note, noteErr := checkNote("note", s.Note, false)
	if err := shared.MergeValidation(nameErr, phoneErr, emailErr, noteErr); err != nil {
		return nil, err
	}
	l := &Lead{
		tenantID: tenant, id: id, name: name, phone: phone, email: email, status: StatusNew,
		source: SourceStaff, lastActivity: now, createdAt: now, createdBy: by,
	}
	l.add(Entry{Kind: EntryCreated, At: now, Actor: by})
	if note != "" {
		l.add(Entry{Kind: EntryNote, At: now, Actor: by, Text: note})
	}
	return l, nil
}

// JoinForm adds a new form from the same WhatsApp to the lead's history: the
// name, and the e-mail when the form has one, become what the person typed,
// and a lost lead goes back to new (the user's answer, ADR 0043). It
// reports whether the lead came back to new. A form with no usable name
// keeps the stored one. It returns ErrAnonymized for an erased lead.
func (l *Lead) JoinForm(f Form, now time.Time) (bool, error) {
	if l.Anonymized() {
		return false, ErrAnonymized
	}
	if name, err := formName(f.Name); err == nil {
		l.name = name
	}
	if email := formEmail(f.Email); email != "" {
		l.email = email
	}
	l.add(formEntry(f, now))
	l.lastActivity = now
	if l.status != StatusLost {
		return false, nil
	}
	l.add(Entry{Kind: EntryStatus, At: now, From: StatusLost, To: StatusNew})
	l.status = StatusNew
	return true, nil
}

// Move is a staff move to to, on behalf of by. Moving to the status the lead
// has already changes nothing and reports false. It returns a
// ValidationError on "status" for new or an unknown status, ErrAnonymized,
// and a *TransitionError for a move the status does not allow.
func (l *Lead) Move(to Status, by shared.UserID, now time.Time) (bool, error) {
	if l.Anonymized() {
		return false, ErrAnonymized
	}
	if _, err := ParseStatus(string(to)); err != nil || to == StatusNew {
		return false, fieldError("status", MsgStatusInvalid)
	}
	if to == l.status {
		return false, nil
	}
	switch {
	case l.status == StatusConverted:
		return false, &TransitionError{Title: MsgConverted}
	case !l.status.CanMoveTo(to):
		return false, &TransitionError{Title: MsgLostToTalking}
	}
	l.add(Entry{Kind: EntryStatus, At: now, Actor: by, From: l.status, To: to})
	l.status, l.lastActivity = to, now
	return true, nil
}

// Convert is "Criar pedido": the lead becomes "Virou pedido" with the order
// that number names, from any status, on behalf of by. A lead already
// converted keeps its first order and reports false. It returns
// ErrAnonymized for an erased lead.
func (l *Lead) Convert(order shared.OrderID, number int, by shared.UserID, now time.Time) (bool, error) {
	if l.Anonymized() {
		return false, ErrAnonymized
	}
	if order.IsZero() || number < 1 {
		return false, fmt.Errorf("leads: convert without an order: %w", shared.ErrInvalid)
	}
	if l.status == StatusConverted {
		return false, nil
	}
	l.add(Entry{Kind: EntryStatus, At: now, Actor: by, From: l.status, To: StatusConverted, Order: order, OrderNumber: number})
	l.status, l.order, l.orderNumber, l.lastActivity = StatusConverted, order, number, now
	return true, nil
}

// Correct is "Corrigir dados": the name and the e-mail ("" removes it), on
// behalf of by. The WhatsApp never changes. It returns a ValidationError on
// "name" or "email", and ErrAnonymized.
func (l *Lead) Correct(name, email string, by shared.UserID, now time.Time) error {
	if l.Anonymized() {
		return ErrAnonymized
	}
	n, nameErr := checkName(name)
	e, emailErr := checkEmail(email)
	if err := shared.MergeValidation(nameErr, emailErr); err != nil {
		return err
	}
	l.name, l.email, l.lastActivity = n, e, now
	l.add(Entry{Kind: EntryEdited, At: now, Actor: by})
	return nil
}

// AddNote is "Adicionar observação", on behalf of by. A note is never
// changed or removed, and counts as activity. It returns a ValidationError
// on "text" and ErrAnonymized.
func (l *Lead) AddNote(text string, by shared.UserID, now time.Time) error {
	if l.Anonymized() {
		return ErrAnonymized
	}
	t, err := checkNote("text", text, true)
	if err != nil {
		return err
	}
	l.lastActivity = now
	l.add(Entry{Kind: EntryNote, At: now, Actor: by, Text: t})
	return nil
}

// Anonymize erases the person's data at now: by staff ("Apagar dados", by
// set) or by the daily job (by zero). The status, the dates, the source ad
// and the order link stay; the repository also erases the entries' answers,
// opt-in and text (ErasesEntries). An erased lead reports false.
func (l *Lead) Anonymize(by shared.UserID, now time.Time) bool {
	if l.Anonymized() {
		return false
	}
	l.name, l.phone, l.email = "", "", ""
	l.anonymizedAt, l.erased = now, true
	for i := range l.added {
		l.added[i].Answers, l.added[i].OptIn, l.added[i].Text = nil, nil, ""
	}
	l.add(Entry{Kind: EntryAnonymized, At: now, Actor: by})
	return true
}

// DueForErasure reports whether the daily job erases the lead at now: not
// erased yet, not "Virou pedido", and RetentionMonths since its last
// activity.
func (l *Lead) DueForErasure(now time.Time) bool {
	return !l.Anonymized() && l.status != StatusConverted && !now.Before(l.ErasesAt())
}

// ErasesAt is when the daily job may erase the lead: RetentionMonths after
// its last activity. It means nothing for a converted or erased lead.
func (l *Lead) ErasesAt() time.Time { return l.lastActivity.AddDate(0, RetentionMonths, 0) }

func (l *Lead) add(e Entry) { l.added = append(l.added, e) }
