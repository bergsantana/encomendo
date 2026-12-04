package leads

import (
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Limits of a lead's text.
const (
	maxNameLength   = 120
	maxAnswers      = 20
	maxKeyLength    = 64
	maxAnswerLength = 500
)

// Answer is one question of the form and what the person wrote. Key is
// Meta's field key ("full_name", "city"), kept as sent.
type Answer struct{ Key, Value string }

// Source says where a lead came from. LeadgenID is Meta's id of the lead and
// makes a retried webhook a no-op.
type Source struct {
	LeadgenID string
	FormID    string
	// MetaAdID is Meta's id of the ad; AdID is Encomendo's, zero when the ad
	// is not one this store made here.
	MetaAdID string
	AdID     shared.ID
}

// Spec is what New needs. Phone may be typed any way NormalizePhone reads.
type Spec struct {
	TenantID shared.TenantID
	ID       shared.ID
	Name     string
	Phone    string
	Email    string
	Answers  []Answer
	Source   Source
}

// Lead is one Interessado. Fields are unexported; the status changes only
// through Move, and time comes in as an argument.
type Lead struct {
	tenantID  shared.TenantID
	id        shared.ID
	name      string
	phone     string
	email     string
	answers   []Answer
	source    Source
	status    Status
	createdAt time.Time
	updatedAt time.Time
}

// New returns a lead with status new, created at now. It returns a
// ValidationError on "name", "email" or "answers" when they break the rules,
// ErrInvalidPhone for a phone that is not a Brazilian number, and an error
// that matches shared.ErrInvalid when the tenant, the id or the Meta leadgen
// id is missing.
func New(spec Spec, now time.Time) (*Lead, error) {
	if spec.TenantID.IsZero() || spec.ID.IsZero() || spec.Source.LeadgenID == "" {
		return nil, fieldError("source", "O interessado não tem origem.")
	}
	name, nameErr := checkName(spec.Name)
	email, emailErr := checkEmail(spec.Email)
	answers, answersErr := checkAnswers(spec.Answers)
	if err := shared.MergeValidation(nameErr, emailErr, answersErr); err != nil {
		return nil, err
	}
	phone, err := NormalizePhone(spec.Phone)
	if err != nil {
		return nil, err
	}
	return &Lead{
		tenantID: spec.TenantID, id: spec.ID, name: name, phone: phone, email: email,
		answers: answers, source: spec.Source, status: StatusNew, createdAt: now, updatedAt: now,
	}, nil
}

func checkName(s string) (string, error) {
	v := strings.TrimSpace(s)
	if v == "" || !utf8.ValidString(v) || strings.ContainsFunc(v, unicode.IsControl) {
		return "", fieldError("name", "Informe o nome.")
	}
	if utf8.RuneCountInString(v) > maxNameLength {
		return "", fieldError("name", "O nome é longo demais.")
	}
	return v, nil
}

// checkEmail returns the address trimmed and in lower case, or "" for none.
// Meta's forms can deliver addresses the store page would refuse, so a bad
// one is an error, not silently dropped.
func checkEmail(s string) (string, error) {
	v := strings.ToLower(strings.TrimSpace(s))
	if v == "" {
		return "", nil
	}
	if !shared.ValidEmailSyntax(v) {
		return "", fieldError("email", "O e-mail é inválido.")
	}
	return v, nil
}

func checkAnswers(in []Answer) ([]Answer, error) {
	if len(in) > maxAnswers {
		return nil, fieldError("answers", "São respostas demais.")
	}
	out := make([]Answer, 0, len(in))
	for _, a := range in {
		key, val := strings.TrimSpace(a.Key), strings.TrimSpace(a.Value)
		bad := key == "" || utf8.RuneCountInString(key) > maxKeyLength ||
			utf8.RuneCountInString(val) > maxAnswerLength || !utf8.ValidString(key+val) ||
			strings.ContainsFunc(key+val, isBadRune)
		if bad {
			return nil, fieldError("answers", "Uma resposta do formulário é inválida.")
		}
		out = append(out, Answer{Key: key, Value: val})
	}
	return out, nil
}

func isBadRune(r rune) bool { return unicode.IsControl(r) && r != '\n' }

// Move sets the status to to at now. It returns ErrInvalidTransition unless
// Status.CanMoveTo allows it, including a move to the status the lead has
// already (the caller treats that as done).
func (l *Lead) Move(to Status, now time.Time) error {
	if !l.status.CanMoveTo(to) {
		return ErrInvalidTransition
	}
	l.status, l.updatedAt = to, now
	return nil
}

// TenantID returns the store.
func (l *Lead) TenantID() shared.TenantID { return l.tenantID }

// ID returns the lead's id.
func (l *Lead) ID() shared.ID { return l.id }

// Name returns the person's name.
func (l *Lead) Name() string { return l.name }

// Phone returns the WhatsApp number as digits with the country code.
func (l *Lead) Phone() string { return l.phone }

// Email returns the address, or "" when none was given.
func (l *Lead) Email() string { return l.email }

// Answers returns a copy of the form's answers, in the form's order.
func (l *Lead) Answers() []Answer { return append([]Answer(nil), l.answers...) }

// Source returns where the lead came from.
func (l *Lead) Source() Source { return l.source }

// Status returns where the lead is in the follow-up.
func (l *Lead) Status() Status { return l.status }

// CreatedAt returns when the lead arrived.
func (l *Lead) CreatedAt() time.Time { return l.createdAt }

// UpdatedAt returns when the lead last changed.
func (l *Lead) UpdatedAt() time.Time { return l.updatedAt }
