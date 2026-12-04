package ads

import (
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The refusals of "Link da sua política de privacidade" (docs/api/openapi.yaml,
// saveAdsSettings).
const (
	MsgPrivacyURLHTTPS   = "Use um link que comece com https://."
	MsgPrivacyURLTooLong = "O link é longo demais."
)

// maxPrivacyURL is the longest privacy link a store may keep (ads_settings).
const maxPrivacyURL = 200

// ParsePrivacyURL returns the store's own privacy link trimmed, "" for none
// (the lead forms then use the notice Encomendo serves), or a
// ValidationError on "privacyUrl": the link must have at most 200
// characters, start with "https://", hold no space or control character and
// parse with a host and no user or password (ADR 0043, phase 3).
func ParsePrivacyURL(input string) (string, error) {
	text := strings.TrimSpace(input)
	if text == "" {
		return "", nil
	}
	if utf8.RuneCountInString(text) > maxPrivacyURL {
		return "", fieldError("privacyUrl", MsgPrivacyURLTooLong)
	}
	bad := !strings.HasPrefix(strings.ToLower(text), "https://") ||
		strings.ContainsFunc(text, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) })
	u, err := url.Parse(text)
	if bad || err != nil || u.User != nil || u.Opaque != "" || u.Hostname() == "" {
		return "", fieldError("privacyUrl", MsgPrivacyURLHTTPS)
	}
	// The scheme is stored in lower case, as the table's check reads it.
	return "https://" + text[len("https://"):], nil
}
