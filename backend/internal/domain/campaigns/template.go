package campaigns

import (
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Limits of a Template. The name and body limits are Meta's documented
// ones, but docs/plans/meta-ads-research.md does not record them: they are
// unconfirmed until phase 6 checks them on the live API
// (adapter/meta/assumptions.go, check 4).
const (
	// MaxTemplateNameLength is the longest template name.
	MaxTemplateNameLength = 512
	// MaxTemplateBodyLength is the longest body, in characters.
	MaxTemplateBodyLength = 1024
	// MaxButtonLabelLength is the longest label of the button to the store
	// page.
	MaxButtonLabelLength = 25

	// TemplateLanguage is the only language a template is written in.
	TemplateLanguage = "pt_BR"

	namePlaceholder = "{{1}}"
	maxReasonLength = 1000
)

// TemplateSpec is what NewTemplate needs.
type TemplateSpec struct {
	TenantID shared.TenantID
	ID       shared.ID
	// Name is Meta's identifier of the template: lower-case letters, digits
	// and underscores.
	Name string
	// Body is the message. {{1}} stands for the person's first name; no
	// other variable is allowed.
	Body string
	// ButtonLabel is the text of an optional button to the store page, or
	// empty for none.
	ButtonLabel string
}

// Template is a message the store wrote for its campaigns. Fields are
// unexported; the status follows Meta's review and changes only through
// ApplyStatus.
type Template struct {
	tenantID    shared.TenantID
	id          shared.ID
	name        string
	body        string
	buttonLabel string
	status      TemplateStatus
	metaID      string
	reason      string
	createdAt   time.Time
	updatedAt   time.Time
}

// NewTemplate returns a pending template created at now. It returns a
// ValidationError on "name", "body" or "buttonLabel" when they break the
// rules, and an error that matches shared.ErrInvalid when the tenant or the id
// is missing.
func NewTemplate(spec TemplateSpec, now time.Time) (*Template, error) {
	if spec.TenantID.IsZero() || spec.ID.IsZero() {
		return nil, fieldError("id", "Modelo sem loja ou identificador.")
	}
	name := strings.TrimSpace(spec.Name)
	body := strings.TrimSpace(spec.Body)
	label := strings.TrimSpace(spec.ButtonLabel)
	if err := shared.MergeValidation(checkTemplateName(name), checkBody(body), checkLabel(label)); err != nil {
		return nil, err
	}
	return &Template{
		tenantID: spec.TenantID, id: spec.ID, name: name, body: body, buttonLabel: label,
		status: TemplatePending, createdAt: now, updatedAt: now,
	}, nil
}

// checkTemplateName allows what Meta accepts: lower-case ASCII letters,
// digits and underscores.
func checkTemplateName(name string) error {
	if name == "" || len(name) > MaxTemplateNameLength {
		return fieldError("name", "Dê um nome ao modelo, com até 512 letras minúsculas, números ou _.")
	}
	for i := range len(name) {
		c := name[i]
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '_' {
			return fieldError("name", "Use só letras minúsculas sem acento, números e _ no nome do modelo.")
		}
	}
	return nil
}

// checkBody allows {{1}} once, for the first name, and nothing else in
// double braces.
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
	return nil
}

func checkLabel(label string) error {
	if utf8.RuneCountInString(label) > MaxButtonLabelLength || strings.ContainsFunc(label, unicode.IsControl) {
		return fieldError("buttonLabel", "O texto do botão tem até 25 letras.")
	}
	return nil
}

func isBadRune(r rune) bool { return unicode.IsControl(r) && r != '\n' }

// UsesName reports whether the body greets the person by first name.
func (t *Template) UsesName() bool { return strings.Contains(t.body, namePlaceholder) }

// Preview returns the body as one person sees it, with {{1}} replaced by
// firstName. Meta renders the real message; this is for the editor.
func (t *Template) Preview(firstName string) string {
	return strings.ReplaceAll(t.body, namePlaceholder, firstName)
}

// LinkMeta records Meta's id of the template once Meta accepted it for
// review. It returns a ValidationError on "metaId" when id is empty.
func (t *Template) LinkMeta(id string) error {
	if id == "" {
		return fieldError("metaId", "A Meta não respondeu o identificador do modelo.")
	}
	t.metaID = id
	return nil
}

// ApplyStatus moves the template to to, as the template-status webhook
// reports it, at now. It returns ErrInvalidTemplateStatus for an unknown
// status, ErrInvalidTransition unless TemplateStatus.CanMoveTo allows it
// (a repeated webhook for the status already held counts as refused: the
// caller treats it as applied), and a ValidationError on "reason" when a
// rejection comes without Meta's reason.
func (t *Template) ApplyStatus(to TemplateStatus, reason string, now time.Time) error {
	if _, err := ParseTemplateStatus(string(to)); err != nil {
		return err
	}
	if !t.status.CanMoveTo(to) {
		return ErrInvalidTransition
	}
	r := strings.TrimSpace(reason)
	if to == TemplateRejected && (r == "" || utf8.RuneCountInString(r) > maxReasonLength) {
		return fieldError("reason", "Informe o motivo da recusa.")
	}
	t.status, t.updatedAt = to, now
	if to == TemplateRejected {
		t.reason = r
	}
	return nil
}

// TenantID returns the store.
func (t *Template) TenantID() shared.TenantID { return t.tenantID }

// ID returns the template's id.
func (t *Template) ID() shared.ID { return t.id }

// Name returns Meta's identifier of the template.
func (t *Template) Name() string { return t.name }

// Body returns the message text.
func (t *Template) Body() string { return t.body }

// ButtonLabel returns the button's text, or "" for no button.
func (t *Template) ButtonLabel() string { return t.buttonLabel }

// Status returns Meta's review state.
func (t *Template) Status() TemplateStatus { return t.status }

// MetaID returns Meta's id of the template, or "" until it is linked.
func (t *Template) MetaID() string { return t.metaID }

// RejectionReason returns Meta's reason for a rejected template, else "".
func (t *Template) RejectionReason() string { return t.reason }

// CreatedAt returns when the template was written.
func (t *Template) CreatedAt() time.Time { return t.createdAt }

// UpdatedAt returns when the template last changed.
func (t *Template) UpdatedAt() time.Time { return t.updatedAt }
