package shared

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// Limits of an email address, shared with the contract (Email) and the CHECK
// constraints of the identity tables.
const (
	// MaxEmailLength is the longest address, in characters.
	MaxEmailLength      = 254
	maxEmailLocalLength = 64
)

// ValidEmailForm reports whether s looks like one deliverable address: one
// "@", a local part of at most 64 bytes, a domain with at least two non-empty
// labels, no spaces or invisible characters, and 3 to 254 characters in all.
// It does not require ASCII; ValidEmailSyntax does. Whether the mailbox
// exists is never checked.
func ValidEmailForm(s string) bool {
	if n := utf8.RuneCountInString(s); n < 3 || n > MaxEmailLength || !utf8.ValidString(s) {
		return false
	}
	local, domain, ok := strings.Cut(s, "@")
	if !ok || local == "" || len(local) > maxEmailLocalLength || strings.Contains(domain, "@") {
		return false
	}
	for _, r := range s {
		if unicode.IsSpace(r) || !unicode.IsPrint(r) || strings.ContainsRune(`<>()[]\,;:"`, r) {
			return false
		}
	}
	labels := strings.Split(domain, ".")
	if len(labels) < 2 {
		return false
	}
	for _, label := range labels {
		if label == "" {
			return false
		}
	}
	return true
}

// IsASCII reports whether every byte of s is ASCII. An address that is not
// is refused because lower-casing it with Unicode rules can fold a look-alike
// letter into an ASCII one (the Kelvin sign K into "k"), so two addresses
// would share a key (ADR 0010).
func IsASCII(s string) bool {
	for i := range len(s) {
		if s[i] >= utf8.RuneSelf {
			return false
		}
	}
	return true
}

// ValidEmailSyntax reports whether s is an ASCII address of ValidEmailForm:
// the rule identity.ParseEmail and domain/shipping apply.
func ValidEmailSyntax(s string) bool {
	return IsASCII(s) && ValidEmailForm(s)
}
