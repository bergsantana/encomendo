package meta

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"time"
	"unicode/utf8"

	appads "github.com/bergsantana/encomendo/backend/internal/app/ads"
)

// maxMessage keeps Meta's text of a refusal short enough to keep.
const maxMessage = 300

// graphError is the body of a Graph failure: {"error": {...}}.
type graphError struct {
	Error struct {
		Message   string `json:"message"`
		Type      string `json:"type"`
		Code      int    `json:"code"`
		Subcode   int    `json:"error_subcode"`
		Transient bool   `json:"is_transient"`
	} `json:"error"`
}

// statusError maps a non-2xx answer to a sentinel of app/ads. The text
// carries the method, the path, the status and Meta's code, never the body.
// Which code means what is in assumptions.go (checks 13 and 22); a busy
// answer carries Meta's wait from its header (check 23).
func statusError(c call, status int, header http.Header, raw []byte) error {
	where := fmt.Sprintf("meta %s %s: HTTP %d", c.method, c.path, status)
	var body graphError
	parsed := json.Unmarshal(raw, &body) == nil && body.Error.Code != 0
	code := body.Error.Code
	switch {
	case parsed && body.Error.Subcode == budgetLimitSubcode:
		return fmt.Errorf("%s: code %d, subcode %d: %w", where, code, body.Error.Subcode, appads.ErrBudgetLimitAtMeta)
	case parsed && slices.Contains(busyCodes, code):
		return fmt.Errorf("%s: code %d: %w", where, code, &appads.BusyError{RetryAfter: regainAccess(header)})
	case parsed && (code == codeInvalidToken || code == codeSession || code == codePermission ||
		(code >= codePermissionFirst && code <= codePermissionLast)):
		return fmt.Errorf("%s: code %d: %w", where, code, appads.ErrMetaUnauthorized)
	case parsed && (slices.Contains(transientCodes, code) || body.Error.Transient):
		return fmt.Errorf("%s: code %d: %w", where, code, appads.ErrMetaUnavailable)
	case status >= 500 || status == http.StatusRequestTimeout || status == http.StatusTooManyRequests:
		return fmt.Errorf("%s: %w", where, appads.ErrMetaUnavailable)
	case !parsed && (status == http.StatusUnauthorized || status == http.StatusForbidden):
		return fmt.Errorf("%s: %w", where, appads.ErrMetaUnauthorized)
	case !parsed:
		return fmt.Errorf("%s: %w", where, &appads.RefusedError{Message: "a Meta não disse o motivo"})
	}
	return fmt.Errorf("%s: %w", where, &appads.RefusedError{
		Code: code, Subcode: body.Error.Subcode, Message: shorten(body.Error.Message),
	})
}

// shorten cuts s to maxMessage characters.
func shorten(s string) string {
	if utf8.RuneCountInString(s) <= maxMessage {
		return s
	}
	return string([]rune(s)[:maxMessage])
}

// transportCause returns the cause of a client error without the
// *url.Error around it, whose text quotes the whole address.
func transportCause(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		return ue.Err
	}
	return err
}

// usageEntry is one limit of X-Business-Use-Case-Usage.
type usageEntry struct {
	Regain int64 `json:"estimated_time_to_regain_access"`
}

// regainAccess reads the longest estimated_time_to_regain_access, in
// minutes, of the X-Business-Use-Case-Usage header: a JSON object of ad
// account ids, each with a list of limits. A missing or unreadable header,
// or a negative or absurd wait, is zero.
func regainAccess(h http.Header) time.Duration {
	var usage map[string][]usageEntry
	if err := json.Unmarshal([]byte(h.Get(headerBusinessUsage)), &usage); err != nil {
		return 0
	}
	var most int64
	for _, entries := range usage {
		for _, e := range entries {
			most = max(most, e.Regain)
		}
	}
	if most <= 0 || most > maxRegainMinutes {
		return 0
	}
	return time.Duration(most) * time.Minute
}
