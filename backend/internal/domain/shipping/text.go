package shipping

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Currency is the only currency a frete is quoted or charged in: Melhor Envio
// and the store page quote in reais (ADR 0038).
const Currency = "BRL"

// brl returns cents of Currency.
func brl(cents int64) shared.Money {
	m, _ := shared.NewMoney(cents, Currency) // Currency is a valid ISO 4217 code, so there is no error to handle
	return m
}

// textRule describes one free-text field of a form.
type textRule struct {
	field      string
	value      string
	max        int
	required   bool
	msgMissing string
	msgTooLong string
}

// checkText returns the trimmed value, and a ValidationError on r.field when
// a required value is missing, holds control characters or is too long.
func checkText(r textRule) (string, error) {
	v := strings.TrimSpace(r.value)
	switch {
	case v == "" && r.required:
		return "", fieldError(r.field, r.msgMissing)
	case !utf8.ValidString(v) || strings.ContainsFunc(v, unicode.IsControl):
		return "", fieldError(r.field, r.msgMissing)
	case utf8.RuneCountInString(v) > r.max:
		return "", fieldError(r.field, r.msgTooLong)
	}
	return v, nil
}
