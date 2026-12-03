package melhorenvio

import (
	"encoding/json"
	"strings"
	"time"
)

// stamp is a JSON time Melhor Envio writes in several layouts and leaves
// null until the step happens. A time without an offset is read in Brasília
// time (assumptions.go, check 2).
type stamp struct{ t time.Time }

var stampLayouts = []string{
	time.RFC3339Nano,
	"2006-01-02 15:04:05.999999999Z07:00",
	"2006-01-02 15:04:05",
	"2006-01-02T15:04:05",
	"2006-01-02",
}

// UnmarshalJSON implements json.Unmarshaler. An empty text or null is the
// zero time; text in no known layout is an error.
func (s *stamp) UnmarshalJSON(b []byte) error {
	var text string
	if strings.TrimSpace(string(b)) == "null" {
		return nil
	}
	if err := json.Unmarshal(b, &text); err != nil {
		return err
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}
	for _, layout := range stampLayouts {
		if t, err := time.ParseInLocation(layout, text, zone); err == nil {
			s.t = t.UTC()
			return nil
		}
	}
	return ErrBadTime
}

// ErrBadTime means a time is in no layout Melhor Envio is known to use.
var ErrBadTime = errBadTime{}

type errBadTime struct{}

func (errBadTime) Error() string { return "melhorenvio: unreadable time" }

// Time returns the instant, in UTC; the zero time when the step has not
// happened.
func (s stamp) Time() time.Time { return s.t }
