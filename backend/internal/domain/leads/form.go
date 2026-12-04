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
	maxEmailLength  = 254
	maxNoteLength   = 1000
	maxAnswers      = 20
	maxKeyLength    = 64
	maxAnswerLength = 500
)

// Form is one Meta form as the worker read it back from Meta: the ids, when
// the person sent it, and what they typed. Name, Phone and Email are the
// answers to the fixed questions; Answers are every answer in the form's
// order, the fixed ones included.
type Form struct {
	LeadgenID string
	FormID    string
	MetaAdID  string
	// AdID is Encomendo's ad with MetaAdID, zero for an ad made elsewhere.
	AdID    shared.ID
	At      time.Time
	Name    string
	Phone   string
	Email   string
	Answers []Answer
	OptIn   *bool
}

// formName is what the person typed as their name, cleaned and cut to the
// longest name a lead holds: a form is never lost over its name's length.
// It returns ErrNoName when nothing is left.
func formName(s string) (string, error) {
	v := strings.TrimSpace(strings.Map(dropControl, strings.ToValidUTF8(s, "")))
	if v == "" {
		return "", ErrNoName
	}
	return strings.TrimSpace(cut(v, maxNameLength)), nil
}

// formEmail is the form's e-mail in lower case, or "" for none or for one
// that is no address: the answer still keeps what the person typed.
func formEmail(s string) string {
	v := strings.ToLower(strings.TrimSpace(s))
	if len(v) > maxEmailLength || !shared.ValidEmailSyntax(v) {
		return ""
	}
	return v
}

// formAnswers cleans Meta's answers: at most maxAnswers, keys and values
// cut to their limits, control characters but line breaks removed, empty
// keys dropped. A form is never refused for its answers.
func formAnswers(in []Answer) []Answer {
	out := make([]Answer, 0, min(len(in), maxAnswers))
	for _, a := range in {
		key := strings.TrimSpace(cut(strings.Map(dropControl, strings.ToValidUTF8(a.Key, "")), maxKeyLength))
		if key == "" {
			continue
		}
		val := strings.TrimSpace(cut(strings.Map(keepLineBreaks, strings.ToValidUTF8(a.Value, "")), maxAnswerLength))
		out = append(out, Answer{Key: key, Value: val})
		if len(out) == maxAnswers {
			break
		}
	}
	return out
}

func dropControl(r rune) rune {
	if unicode.IsControl(r) {
		return -1
	}
	return r
}

func keepLineBreaks(r rune) rune {
	if r != '\n' && unicode.IsControl(r) {
		return -1
	}
	return r
}

// cut returns s with at most n runes.
func cut(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}

// checkName returns the staff-typed name trimmed, or a ValidationError on
// "name".
func checkName(s string) (string, error) {
	v := strings.TrimSpace(s)
	if v == "" || !utf8.ValidString(v) || strings.ContainsFunc(v, unicode.IsControl) {
		return "", fieldError("name", MsgNameRequired)
	}
	if utf8.RuneCountInString(v) > maxNameLength {
		return "", fieldError("name", MsgNameTooLong)
	}
	return v, nil
}

// checkEmail returns the staff-typed address trimmed and in lower case, ""
// for none, or a ValidationError on "email".
func checkEmail(s string) (string, error) {
	v := strings.ToLower(strings.TrimSpace(s))
	if v == "" {
		return "", nil
	}
	if len(v) > maxEmailLength || !shared.ValidEmailSyntax(v) {
		return "", fieldError("email", MsgEmailInvalid)
	}
	return v, nil
}

// checkPhone returns the staff-typed WhatsApp as 55 + DDD + number, or a
// ValidationError on "phone".
func checkPhone(s string) (string, error) {
	if strings.TrimSpace(s) == "" {
		return "", fieldError("phone", MsgPhoneRequired)
	}
	p, err := NormalizePhone(s)
	if err != nil {
		return "", fieldError("phone", MsgPhoneInvalid)
	}
	return p, nil
}

// checkNote returns a note trimmed, or a ValidationError on field: required
// says whether an empty note is refused ("Adicionar observação") or means
// none ("Novo interessado").
func checkNote(field, s string, required bool) (string, error) {
	v := strings.TrimSpace(s)
	switch {
	case v == "" && required:
		return "", fieldError(field, MsgNoteRequired)
	case !utf8.ValidString(v) || strings.ContainsFunc(v, isBadNoteRune):
		return "", fieldError(field, MsgNoteRequired)
	case utf8.RuneCountInString(v) > maxNoteLength:
		return "", fieldError(field, MsgNoteTooLong)
	}
	return v, nil
}

func isBadNoteRune(r rune) bool { return unicode.IsControl(r) && r != '\n' && r != '\t' }
