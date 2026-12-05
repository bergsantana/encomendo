package campaigns

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// MaxFirstNameLength is the longest first name a message carries; a longer
// first word is no name Encomendo trusts, and the person is left out of a
// template that uses {{1}}.
const MaxFirstNameLength = 40

// FirstName returns the first word of name, the {{1}} of a message (ADR
// 0043, phase 5): trimmed of the punctuation around it, with its first
// letter in upper case. It returns "" when name has no word made of letters,
// or the word is longer than MaxFirstNameLength: then the person is left
// out of a template that uses the name (skippedNoName).
func FirstName(name string) string {
	fields := strings.Fields(name)
	if len(fields) == 0 {
		return ""
	}
	word := strings.TrimFunc(fields[0], func(r rune) bool { return !unicode.IsLetter(r) })
	if word == "" || utf8.RuneCountInString(word) > MaxFirstNameLength {
		return ""
	}
	for _, r := range word {
		if !unicode.IsLetter(r) && r != '\'' && r != '-' {
			return ""
		}
	}
	r, size := utf8.DecodeRuneInString(word)
	return string(unicode.ToUpper(r)) + word[size:]
}

// stopWords are the replies that end an aceite (ADR 0043, phase 5): the whole
// reply, without case or accents.
var stopWords = map[string]bool{
	"parar": true, "pare": true, "sair": true, "stop": true, "cancelar": true, "descadastrar": true,
}

// maxStopReply is the longest reply looked at: a stop word is short, and a
// long text is never read further.
const maxStopReply = 64

// IsStopWord reports whether text, a WhatsApp reply or button, is a stop:
// the whole reply, trimmed of spaces and of the punctuation around it,
// without case or accents, is "parar", "pare", "sair", "stop", "cancelar" or
// "descadastrar". "Parar." and "PARE!" are stops; "não quero parar" is not.
func IsStopWord(text string) bool {
	if len(text) > maxStopReply {
		return false
	}
	t := strings.TrimFunc(text, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsPunct(r) })
	return stopWords[foldAccents(strings.ToLower(t))]
}

// accentFolds maps the accented letters of Portuguese to their plain ones.
var accentFolds = strings.NewReplacer(
	"á", "a", "à", "a", "â", "a", "ã", "a", "ä", "a",
	"é", "e", "è", "e", "ê", "e", "ë", "e",
	"í", "i", "ì", "i", "î", "i", "ï", "i",
	"ó", "o", "ò", "o", "ô", "o", "õ", "o", "ö", "o",
	"ú", "u", "ù", "u", "û", "u", "ü", "u",
	"ç", "c", "ñ", "n",
)

func foldAccents(s string) string { return accentFolds.Replace(s) }

// PhoneVariants returns the stored numbers a WhatsApp id may stand for:
// itself, and, for a Brazilian mobile, the same number with or without the
// ninth digit. WhatsApp may report a mobile as 55 + DDD + 8 digits, while the
// store keeps 55 + DDD + 9 + 8 digits (ADR 0043, phase 5). A waID that is no
// Brazilian WhatsApp number gives none.
func PhoneVariants(waID string) []string {
	if !validPhone(waID) {
		return nil
	}
	ddd, number := waID[:4], waID[4:]
	switch {
	case len(number) == 8 && number[0] >= '6':
		// A mobile reported without its ninth digit.
		return []string{waID, ddd + "9" + number}
	case len(number) == 9 && number[0] == '9' && number[1] >= '6':
		return []string{waID, ddd + number[1:]}
	}
	return []string{waID}
}

// CanonicalPhone returns the one form of a Brazilian mobile a person is
// counted by: with the ninth digit. A store may keep a number typed either
// way, so two aceites of one person must count once. Any other number is
// returned as it is.
func CanonicalPhone(p string) string {
	if validPhone(p) && len(p) == 12 && p[4] >= '6' {
		return p[:4] + "9" + p[4:]
	}
	return p
}

// PhoneMatches reports whether stored, a number the store keeps, is the
// person WhatsApp names waID, the ninth digit aside.
func PhoneMatches(stored, waID string) bool {
	for _, v := range PhoneVariants(waID) {
		if v == stored {
			return true
		}
	}
	return false
}
