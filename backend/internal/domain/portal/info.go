package portal

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Limits of the information block, in characters
// (docs/product/design-document.md, Página da loja, Informações).
const (
	maxDescription   = 160
	maxHours         = 120
	maxPickupAddress = 200
	maxExtra         = 5
	maxExtraTitle    = 30
	maxExtraText     = 300
)

const (
	msgDescriptionTooLong = "Use até 160 caracteres."
	msgHoursTooLong       = "Use até 120 caracteres."
	msgPickupTooLong      = "Use um endereço de até 200 caracteres."
	msgTitleRequired      = "Informe o título."
	msgTitleTooLong       = "Use um título de até 30 caracteres."
	msgTextRequired       = "Informe o texto."
	msgTextTooLong        = "Use um texto de até 300 caracteres."
	msgTooManyExtra       = "Use até 5 informações."
	msgSingleLine         = "Escreva em uma linha só, sem quebras de linha."
	msgTextControl        = "Use só texto, sem caracteres de controle."
)

// InfoField is one extra entry of "Sobre a loja": a title and its text.
type InfoField struct {
	Title string
	Text  string
}

// Info is the "Sobre a loja" block of the store page. Every field is
// optional; empty ones are not shown.
type Info struct {
	Description   string
	Hours         string
	PickupAddress string
	Extra         []InfoField
}

// NormalizeInfo returns i trimmed and checked, or a ValidationError that
// lists every field that breaks a rule, named "info.description",
// "info.hours", "info.pickupAddress", "info.extra" and
// "info.extra[i].title|text". Description, hours, address and titles are one
// line; only an extra field's text may hold line breaks, which are kept as
// "\n". The result shares nothing with i.
func NormalizeInfo(i Info) (Info, error) {
	out := Info{
		Description:   strings.TrimSpace(i.Description),
		Hours:         strings.TrimSpace(i.Hours),
		PickupAddress: strings.TrimSpace(i.PickupAddress),
	}
	errs := []error{
		checkLine("info.description", out.Description, maxDescription, msgDescriptionTooLong),
		checkLine("info.hours", out.Hours, maxHours, msgHoursTooLong),
		checkLine("info.pickupAddress", out.PickupAddress, maxPickupAddress, msgPickupTooLong),
	}
	if len(i.Extra) > maxExtra {
		errs = append(errs, fieldError("info.extra", msgTooManyExtra))
	}
	for n, f := range i.Extra {
		clean, err := normalizeField(at("info.extra", n), f)
		errs = append(errs, err)
		out.Extra = append(out.Extra, clean)
	}
	if err := shared.MergeValidation(errs...); err != nil {
		return Info{}, err
	}
	return out, nil
}

// checkLine reports a ValidationError on field unless s, already trimmed, is
// one valid line of at most limit characters. Empty is fine.
func checkLine(field, s string, limit int, tooLongMsg string) error {
	switch {
	case hasControl(s):
		return fieldError(field, msgSingleLine)
	case tooLong(s, limit):
		return fieldError(field, tooLongMsg)
	}
	return nil
}

func normalizeField(path string, f InfoField) (InfoField, error) {
	title := strings.TrimSpace(f.Title)
	text := strings.TrimSpace(strings.ReplaceAll(f.Text, "\r\n", "\n"))
	return InfoField{Title: title, Text: text}, shared.MergeValidation(
		checkTitle(path+".title", title),
		checkText(path+".text", text),
	)
}

func checkTitle(field, s string) error {
	switch {
	case s == "":
		return fieldError(field, msgTitleRequired)
	case hasControl(s):
		return fieldError(field, msgSingleLine)
	case tooLong(s, maxExtraTitle):
		return fieldError(field, msgTitleTooLong)
	}
	return nil
}

// checkText accepts line breaks but no other control character.
func checkText(field, s string) error {
	switch {
	case s == "":
		return fieldError(field, msgTextRequired)
	case !utf8.ValidString(s) || strings.ContainsFunc(s, isBadTextRune):
		return fieldError(field, msgTextControl)
	case tooLong(s, maxExtraText):
		return fieldError(field, msgTextTooLong)
	}
	return nil
}

func isBadTextRune(r rune) bool { return r != '\n' && unicode.IsControl(r) }
