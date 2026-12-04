package ads

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// textRule describes one free-text field of a form.
type textRule struct {
	field      string
	value      string
	max        int
	msgMissing string
	msgTooLong string
}

// checkText returns the trimmed value, and a ValidationError on r.field when
// it is empty, holds control characters (a line break is allowed) or is too
// long.
func checkText(r textRule) (string, error) {
	v := strings.TrimSpace(r.value)
	switch {
	case v == "" || !utf8.ValidString(v) || strings.ContainsFunc(v, isBadRune):
		return "", fieldError(r.field, r.msgMissing)
	case utf8.RuneCountInString(v) > r.max:
		return "", fieldError(r.field, r.msgTooLong)
	}
	return v, nil
}

func isBadRune(r rune) bool { return unicode.IsControl(r) && r != '\n' }
