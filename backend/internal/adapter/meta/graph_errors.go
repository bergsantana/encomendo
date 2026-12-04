package meta

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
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
// Which code means what is in assumptions.go (check 13).
func statusError(c call, status int, raw []byte) error {
	where := fmt.Sprintf("meta %s %s: HTTP %d", c.method, c.path, status)
	var body graphError
	parsed := json.Unmarshal(raw, &body) == nil && body.Error.Code != 0
	code := body.Error.Code
	switch {
	case parsed && slices.Contains(busyCodes, code):
		return fmt.Errorf("%s: code %d: %w", where, code, appads.ErrMetaBusy)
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
