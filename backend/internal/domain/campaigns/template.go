package campaigns

import (
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/bergsantana/encomendo/backend/internal/domain/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// The limits and fixed parts of a template (ADR 0043, phase 5). Meta's own
// limits are checked against the real Meta in phase 6
// (adapter/meta/assumptions.go, check 4).
const (
	// MaxTemplateNameLength is the longest "Nome do modelo", the store's own
	// label.
	MaxTemplateNameLength = 60
	// MaxTemplateBodyLength is the longest message.
	MaxTemplateBodyLength = 1024
	// MaxButtonLabelLength is the longest "Texto do botão".
	MaxButtonLabelLength = 25
	// TemplateLanguage is the only language a template is made in.
	TemplateLanguage = "pt_BR"
	// Footer is on every template, so every message lets the person stop.
	Footer = "Para não receber mais, responda Parar."
	// SampleName fills {{1}} in Meta's review and in "Como a pessoa vê".
	SampleName = "Maria"

	namePlaceholder = "{{1}}"
	maxReasonLength = 1000
	maxMetaNameStem = 40
)

// metaIDPattern is the shape of Meta's ids: digits only.
var metaIDPattern = regexp.MustCompile(`^[0-9]{1,30}$`)

// Button is a template's optional URL button: its label, where it leads on
// the store page, and the fixed address Meta reviewed.
type Button struct {
	Label  string
	Target ads.Target
	URL    string
}

// TemplateSpec is a new template. Button is nil for none; WABAID is the
// WhatsApp account it is made in.
type TemplateSpec struct {
	TenantID  shared.TenantID
	ID        shared.ID
	Name      string
	Body      string
	Button    *Button
	WABAID    string
	CreatedBy shared.UserID
}

// Template is a modelo de mensagem: a MARKETING template in pt_BR the store
// wrote, with {{1}} for the person's first name, the fixed Footer and an
// optional button to the store page, and Meta's review of it (ADR 0043).
type Template struct {
	tenantID  shared.TenantID
	id        shared.ID
	name      string
	body      string
	button    *Button
	wabaID    string
	createdBy shared.UserID
	status    TemplateStatus
	metaID    string
	reason    string
	createdAt time.Time
	updatedAt time.Time
	deletedAt time.Time
}

// NewTemplate checks a new template, pending Meta's review. It returns a
// ValidationError on name, body, button.label or button.target with the
// contract's message (docs/api/openapi.yaml, createMessageTemplate), or on
// id for a missing store, id, author or WhatsApp account.
func NewTemplate(spec TemplateSpec, now time.Time) (*Template, error) {
	if spec.CreatedBy.IsZero() {
		return nil, fieldError("id", "Modelo sem o membro que o criou.")
	}
	return newTemplate(spec, now)
}

// newTemplate is NewTemplate without the author, which a stored template
// may have lost.
func newTemplate(spec TemplateSpec, now time.Time) (*Template, error) {
	if spec.TenantID.IsZero() || spec.ID.IsZero() || !metaIDPattern.MatchString(spec.WABAID) {
		return nil, fieldError("id", "Modelo sem loja, identificador ou conta do WhatsApp.")
	}
	name := strings.TrimSpace(spec.Name)
	body := strings.TrimSpace(spec.Body)
	var button *Button
	if spec.Button != nil {
		b := *spec.Button
		b.Label = strings.TrimSpace(b.Label)
		button = &b
	}
	if err := shared.MergeValidation(checkTemplateName(name), checkBody(body), checkButton(button)); err != nil {
		return nil, err
	}
	return &Template{
		tenantID: spec.TenantID, id: spec.ID, name: name, body: body, button: button, wabaID: spec.WABAID,
		createdBy: spec.CreatedBy, status: TemplatePending, createdAt: now, updatedAt: now,
	}, nil
}

func checkTemplateName(name string) error {
	switch {
	case name == "" || strings.ContainsFunc(name, unicode.IsControl):
		return fieldError("name", "Dê um nome ao modelo.")
	case utf8.RuneCountInString(name) > MaxTemplateNameLength:
		return fieldError("name", "O nome é longo demais.")
	}
	return nil
}

func checkBody(body string) error {
	switch {
	case body == "" || !utf8.ValidString(body) || strings.ContainsFunc(body, isBadRune):
		return fieldError("body", "Escreva a mensagem.")
	case utf8.RuneCountInString(body) > MaxTemplateBodyLength:
		return fieldError("body", "A mensagem é longa demais.")
	case strings.Count(body, namePlaceholder) > 1:
		return fieldError("body", "Use {{1}}, o primeiro nome, uma vez só.")
	}
	rest := strings.ReplaceAll(body, namePlaceholder, "")
	if strings.Contains(rest, "{{") || strings.Contains(rest, "}}") {
		return fieldError("body", "Só {{1}}, o primeiro nome, pode ficar entre chaves duplas.")
	}
	// Meta refuses a variable at the start or the end of the body
	// (adapter/meta/assumptions.go, check 4).
	if strings.HasPrefix(body, namePlaceholder) || strings.HasSuffix(body, namePlaceholder) {
		return fieldError("body", "A mensagem não pode começar nem terminar com {{1}}.")
	}
	return nil
}

func checkButton(b *Button) error {
	if b == nil {
		return nil
	}
	var errs []error
	switch {
	case b.Label == "" || strings.ContainsFunc(b.Label, unicode.IsControl):
		errs = append(errs, fieldError("button.label", "Escreva o texto do botão."))
	case utf8.RuneCountInString(b.Label) > MaxButtonLabelLength:
		errs = append(errs, fieldError("button.label", "O texto do botão tem até 25 letras."))
	}
	if b.Target.Validate() != nil || b.URL == "" {
		errs = append(errs, fieldError("button.target", "Escolha para onde o botão leva."))
	}
	return shared.MergeValidation(errs...)
}

func isBadRune(r rune) bool { return unicode.IsControl(r) && r != '\n' }

// MetaName returns the name Encomendo gives the template at Meta, made from
// the store's name so nobody types Meta's rules: lower case, no accents,
// every other run of characters an "_", at most 40 of them, and "_" plus the
// last 8 hex digits of the template's id, which is unique per store and
// keeps a retry from making a second template (ADR 0043, phase 5).
func (t *Template) MetaName() string { return MetaNameOf(t.name, t.id) }

// MetaNameOf is MetaName for a name and an id.
func MetaNameOf(name string, id shared.ID) string {
	var b strings.Builder
	gap := false
	for _, r := range foldAccents(strings.ToLower(name)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			if gap && b.Len() > 0 {
				b.WriteByte('_')
			}
			b.WriteRune(r)
			gap = false
			continue
		}
		gap = true
	}
	stem := b.String()
	if len(stem) > maxMetaNameStem {
		stem = strings.TrimRight(stem[:maxMetaNameStem], "_")
	}
	if stem == "" {
		stem = "modelo"
	}
	hex := strings.ReplaceAll(id.String(), "-", "")
	return stem + "_" + hex[len(hex)-8:]
}

// UsesName reports whether the body holds {{1}}: people whose first name is
// unknown are then left out of a campaign.
func (t *Template) UsesName() bool { return strings.Contains(t.body, namePlaceholder) }

// Preview returns the body as a person called firstName reads it.
func (t *Template) Preview(firstName string) string {
	return strings.ReplaceAll(t.body, namePlaceholder, firstName)
}

// LinkMeta keeps Meta's id of the created template.
func (t *Template) LinkMeta(id string) error {
	if !metaIDPattern.MatchString(id) {
		return fieldError("metaId", "A Meta não respondeu o identificador do modelo.")
	}
	t.metaID = id
	return nil
}

// ApplyStatus applies Meta's review at now. reason is Meta's text as Meta
// wrote it, kept with rejected, paused and disabled when given (cut to 1000
// letters) and dropped on approval. It returns ErrInvalidTemplateStatus for
// an unknown status and ErrInvalidTransition for a move the review does not
// allow, such as anything out of rejected or disabled, or the same status
// again.
func (t *Template) ApplyStatus(to TemplateStatus, reason string, now time.Time) error {
	if _, err := ParseTemplateStatus(string(to)); err != nil {
		return err
	}
	if !t.status.CanMoveTo(to) {
		return ErrInvalidTransition
	}
	t.status, t.updatedAt, t.reason = to, now, ""
	if to != TemplateApproved {
		t.reason = cut(strings.TrimSpace(reason), maxReasonLength)
	}
	return nil
}

// Delete takes the template off the list at now; campaigns already sent
// keep its name. Deleting twice keeps the first time.
func (t *Template) Delete(now time.Time) {
	if t.deletedAt.IsZero() {
		t.deletedAt = now
	}
}

// OtherAccount reports whether the template was made in a WhatsApp account
// other than wabaID, the store's now ("De outra conta do WhatsApp"). With no
// account connected every template is of another account.
func (t *Template) OtherAccount(wabaID string) bool { return t.wabaID != wabaID }

// Sendable returns nil when a campaign may send the template through the
// account wabaID now, and otherwise a *TemplateRefusal with the contract's
// title (template_not_approved).
func (t *Template) Sendable(wabaID string) error {
	switch {
	case t.OtherAccount(wabaID):
		return &TemplateRefusal{Title: "Este modelo é de outra conta do WhatsApp."}
	case t.status == TemplatePaused:
		return &TemplateRefusal{Title: "Este modelo foi pausado pela Meta."}
	case t.status == TemplateDisabled:
		return &TemplateRefusal{Title: "Este modelo foi desativado pela Meta."}
	case t.status != TemplateApproved:
		return &TemplateRefusal{Title: "Este modelo ainda não foi aprovado pela Meta."}
	}
	return nil
}

// TemplateRefusal is a template a campaign cannot send now (409
// template_not_approved), with the title that says why. It matches
// shared.ErrConflict.
type TemplateRefusal struct{ Title string }

// Error returns the title.
func (e *TemplateRefusal) Error() string { return "campaigns: " + e.Title }

// Unwrap makes errors.Is(err, shared.ErrConflict) true.
func (e *TemplateRefusal) Unwrap() error { return shared.ErrConflict }

func cut(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}

// TenantID returns the store.
func (t *Template) TenantID() shared.TenantID { return t.tenantID }

// ID returns the template's id.
func (t *Template) ID() shared.ID { return t.id }

// Name returns "Nome do modelo".
func (t *Template) Name() string { return t.name }

// Body returns the message, with {{1}}.
func (t *Template) Body() string { return t.body }

// Button returns a copy of the button, or nil.
func (t *Template) Button() *Button {
	if t.button == nil {
		return nil
	}
	b := *t.button
	return &b
}

// WABAID returns the WhatsApp account the template was made in.
func (t *Template) WABAID() string { return t.wabaID }

// CreatedBy returns the member who wrote it.
func (t *Template) CreatedBy() shared.UserID { return t.createdBy }

// Status returns Meta's review.
func (t *Template) Status() TemplateStatus { return t.status }

// MetaID returns Meta's id, "" until it is created there.
func (t *Template) MetaID() string { return t.metaID }

// RejectionReason returns Meta's reason with rejected, paused or disabled.
func (t *Template) RejectionReason() string { return t.reason }

// CreatedAt returns when it was written.
func (t *Template) CreatedAt() time.Time { return t.createdAt }

// UpdatedAt returns when its status last changed.
func (t *Template) UpdatedAt() time.Time { return t.updatedAt }

// DeletedAt returns when it was deleted; zero while listed.
func (t *Template) DeletedAt() time.Time { return t.deletedAt }

// TemplateRecord is the stored form of a Template.
type TemplateRecord struct {
	TemplateSpec
	Status    TemplateStatus
	MetaID    string
	Reason    string
	CreatedAt time.Time
	UpdatedAt time.Time
	DeletedAt time.Time
}

// Record returns the stored form.
func (t *Template) Record() TemplateRecord {
	return TemplateRecord{
		TemplateSpec: TemplateSpec{
			TenantID: t.tenantID, ID: t.id, Name: t.name, Body: t.body, Button: t.Button(), WABAID: t.wabaID,
			CreatedBy: t.createdBy,
		},
		Status: t.status, MetaID: t.metaID, Reason: t.reason, CreatedAt: t.createdAt, UpdatedAt: t.updatedAt,
		DeletedAt: t.deletedAt,
	}
}

// RestoreTemplate rebuilds a stored template; a record NewTemplate would
// refuse, or with an unknown status or a malformed Meta id, is
// ErrInvalidRecord. The author may be gone (zero) once stored.
func RestoreTemplate(r TemplateRecord) (*Template, error) {
	t, err := newTemplate(r.TemplateSpec, r.CreatedAt)
	if err != nil {
		return nil, ErrInvalidRecord
	}
	if _, err := ParseTemplateStatus(string(r.Status)); err != nil || (r.MetaID != "" && !metaIDPattern.MatchString(r.MetaID)) {
		return nil, ErrInvalidRecord
	}
	t.status, t.metaID, t.reason = r.Status, r.MetaID, r.Reason
	t.updatedAt, t.deletedAt = r.UpdatedAt, r.DeletedAt
	return t, nil
}
