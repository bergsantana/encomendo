package melhorenvio

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"

	appshipping "github.com/bergsantana/encomendo/backend/internal/app/shipping"
)

var (
	// ErrIgnoredEvent means a webhook event is one Encomendo does not act on
	// (an order created, paid or released, for example). The handler answers
	// 200 and stores nothing.
	ErrIgnoredEvent = errors.New("melhorenvio: webhook event not handled")
	// ErrBadWebhook means a webhook body is not a Melhor Envio event: not
	// JSON, without an order id, or an event of ours without a time.
	ErrBadWebhook = errors.New("melhorenvio: not a webhook event")
)

// maxReasons and maxReasonLen keep a refusal short enough to show.
const (
	maxReasons   = 5
	maxReasonLen = 300
)

// apiError is the body of a Melhor Envio failure. It has had three shapes:
// {message}, {error} (a text, or an OAuth code with error_description) and
// {errors: {field: [text]}}.
type apiError struct {
	Message          string                     `json:"message"`
	Error            json.RawMessage            `json:"error"`
	ErrorDescription string                     `json:"error_description"`
	Errors           map[string]json.RawMessage `json:"errors"`
}

// statusError maps a non-2xx answer to a sentinel of app/shipping. The text of
// the error carries the method, the path and the status, never the body.
func statusError(c call, status int, raw []byte) error {
	where := fmt.Sprintf("melhorenvio %s %s: HTTP %d", c.method, c.path, status)
	switch {
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return fmt.Errorf("%s: %w", where, appshipping.ErrProviderUnauthorized)
	case status == http.StatusNotFound:
		return fmt.Errorf("%s: %w", where, appshipping.ErrProviderNotFound)
	case status == http.StatusTooManyRequests || status == http.StatusRequestTimeout || status >= 500:
		return fmt.Errorf("%s: %w", where, appshipping.ErrProviderUnavailable)
	}
	reasons, codes := reasonsOf(raw)
	if c.op == opCheckout && isBalanceMessage(strings.Join(reasons, " ")) {
		return fmt.Errorf("%s: %w", where, appshipping.ErrInsufficientBalance)
	}
	return fmt.Errorf("%s: %w", where, appshipping.NewRefusedError(reasons, codes))
}

// reasonsOf lists the texts of a failure body, shortened, and the provider's
// own codes. A body with no reason says so; app/shipping masks any document
// in them.
func reasonsOf(raw []byte) (reasons, codes []string) {
	var body apiError
	if json.Unmarshal(raw, &body) != nil {
		return []string{"o Melhor Envio não disse o motivo"}, nil
	}
	add := func(text string) {
		text = strings.TrimSpace(text)
		if text == "" || len(reasons) >= maxReasons {
			return
		}
		if r := []rune(text); len(r) > maxReasonLen {
			text = string(r[:maxReasonLen]) + "…"
		}
		reasons = append(reasons, strings.TrimRight(text, ". "))
	}
	add(body.Message)
	var errText string
	if json.Unmarshal(body.Error, &errText) == nil && errText != "" {
		if body.ErrorDescription != "" {
			codes = append(codes, errText)
			errText = body.ErrorDescription
		}
		add(errText)
	}
	fields := make([]string, 0, len(body.Errors))
	for f := range body.Errors {
		fields = append(fields, f)
	}
	sort.Strings(fields)
	for _, f := range fields {
		for _, t := range textsOf(body.Errors[f]) {
			add(t)
		}
	}
	if len(reasons) == 0 {
		reasons = []string{"o Melhor Envio não disse o motivo"}
	}
	return reasons, codes
}

// textsOf reads a field's errors, written as a text or as a list of texts.
func textsOf(raw json.RawMessage) []string {
	var one string
	if json.Unmarshal(raw, &one) == nil {
		return []string{one}
	}
	var many []string
	if json.Unmarshal(raw, &many) == nil {
		return many
	}
	return nil
}

// transportCause drops the *url.Error wrapper, whose text carries the full
// URL, and keeps the cause: a timeout, a refused connection.
func transportCause(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		return ue.Err
	}
	return err
}
