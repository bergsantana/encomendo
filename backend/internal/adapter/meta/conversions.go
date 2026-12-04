package meta

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	appads "github.com/bergsantana/encomendo/backend/internal/app/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// HashEmail returns the SHA-256 hex of an email as Meta normalises it: with
// spaces trimmed and in lower case. It returns "" for an empty address, so a
// missing value is left out of the event and never hashed as the empty text.
func HashEmail(email string) string {
	return hashOf(strings.ToLower(strings.TrimSpace(email)))
}

// HashPhone returns the SHA-256 hex of a Brazilian phone as Meta normalises
// it: digits only, with the country code 55 (added when the number has 10 or
// 11 digits). It returns "" when there are no digits.
func HashPhone(phone string) string {
	d := shared.Digits(phone)
	if n := len(d); n == 10 || n == 11 {
		d = "55" + d
	}
	return hashOf(d)
}

func hashOf(normalised string) string {
	if normalised == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(normalised))
	return hex.EncodeToString(sum[:])
}

// FBC returns the _fbc value Meta expects, fb.1.{creation time in
// milliseconds}.{fbclid}, from the fbclid of the arrival and the time it was
// seen. It returns "" for an empty fbclid. The value is sent as is, never
// hashed, and the fbclid keeps its case.
func FBC(seenAt time.Time, fbclid string) string {
	if fbclid == "" {
		return ""
	}
	return "fb.1." + strconv.FormatInt(seenAt.UnixMilli(), 10) + "." + fbclid
}

// FormatReais writes cents as the decimal number Meta reads for a value in
// BRL, "123.45", by integer arithmetic. A negative amount keeps its sign.
func FormatReais(cents int64) json.Number {
	sign := ""
	abs := uint64(cents) //nolint:gosec // two's complement: negated below, so MinInt64 keeps its magnitude
	if cents < 0 {
		sign = "-"
		abs = -abs
	}
	return json.Number(fmt.Sprintf("%s%d.%02d", sign, abs/100, abs%100))
}

// UserData is the visitor as Meta matches them. Email and phone are hashed;
// the address, the user agent and fbc go as they are.
type UserData struct {
	Email     []string `json:"em,omitempty"`
	Phone     []string `json:"ph,omitempty"`
	ClientIP  string   `json:"client_ip_address,omitempty"`
	UserAgent string   `json:"client_user_agent,omitempty"`
	FBC       string   `json:"fbc,omitempty"`
}

// CustomData is the order's value.
type CustomData struct {
	Value    json.Number `json:"value"`
	Currency string      `json:"currency"`
}

// Event is one entry of a Conversions API batch.
type Event struct {
	Name      string      `json:"event_name"`
	Time      int64       `json:"event_time"`
	Source    string      `json:"action_source"`
	ID        string      `json:"event_id"`
	SourceURL string      `json:"event_source_url,omitempty"`
	User      UserData    `json:"user_data"`
	Custom    *CustomData `json:"custom_data,omitempty"`
}

// EventsRequest is the body of POST /{dataset}/events.
type EventsRequest struct {
	Data          []Event `json:"data"`
	TestEventCode string  `json:"test_event_code,omitempty"`
}

// NewEventsRequest builds the batch for events, hashing what Meta wants
// hashed. It returns ErrBatchSize unless there are 1 to 1000 events,
// ErrStaleEvent when an event is more than 7 days before now, and
// ErrBadEvent when an event has no name, no event id, an unknown action
// source, or no user agent on a website event (Meta requires it there), or
// its value is negative or not BRL. A system_generated event never carries
// the user agent, the IP or the page's address.
func NewEventsRequest(now time.Time, events []appads.ConversionEvent, testEventCode string) (EventsRequest, error) {
	if len(events) == 0 || len(events) > maxBatchEvents {
		return EventsRequest{}, ErrBatchSize
	}
	out := make([]Event, 0, len(events))
	for i, e := range events {
		ev, err := newEvent(now, e)
		if err != nil {
			return EventsRequest{}, fmt.Errorf("event %d: %w", i, err)
		}
		out = append(out, ev)
	}
	return EventsRequest{Data: out, TestEventCode: testEventCode}, nil
}

func newEvent(now time.Time, e appads.ConversionEvent) (Event, error) {
	source, err := actionSource(e)
	if err != nil {
		return Event{}, err
	}
	switch {
	case e.Name == "" || e.EventID == "" || e.At.IsZero():
		return Event{}, ErrBadEvent
	case now.Sub(e.At) > eventMaxAgeDays*24*time.Hour:
		return Event{}, ErrStaleEvent
	}
	ev := Event{Name: e.Name, Time: e.At.Unix(), Source: source, ID: e.EventID, User: UserData{FBC: e.FBC}}
	if source == actionSourceWebsite {
		// Only a website event names the page and the visitor's browser; a
		// system event never carries them, whatever the caller set.
		ev.SourceURL, ev.User.ClientIP, ev.User.UserAgent = e.SourceURL, e.IP, e.UserAgent
	}
	if h := HashEmail(e.Email); h != "" {
		ev.User.Email = []string{h}
	}
	if h := HashPhone(e.Phone); h != "" {
		ev.User.Phone = []string{h}
	}
	if e.Value.Currency() == "" {
		return ev, nil
	}
	if e.Value.Currency() != ads.Currency || e.Value.IsNegative() {
		return Event{}, ErrBadEvent
	}
	ev.Custom = &CustomData{Value: FormatReais(e.Value.Cents()), Currency: ads.Currency}
	return ev, nil
}

// actionSource returns the event's action_source: website (the default)
// needs the visitor's user agent, which Meta requires for it;
// system_generated needs nothing of the browser. Any other is ErrBadEvent.
func actionSource(e appads.ConversionEvent) (string, error) {
	switch e.Source {
	case "", appads.ActionWebsite:
		if e.UserAgent == "" {
			return "", ErrBadEvent
		}
		return actionSourceWebsite, nil
	case appads.ActionSystem:
		return actionSourceSystem, nil
	}
	return "", ErrBadEvent
}

// eventsResponse is Meta's answer to a batch of events.
type eventsResponse struct {
	EventsReceived int `json:"events_received"`
}

// SendEvents implements appads.Conversions: POST /{dataset}/events with the
// store's token, the body NewEventsRequest builds at the adapter's now. A
// dataset id that is not Meta's shape, or a batch NewEventsRequest refuses,
// is an error matching shared.ErrInvalid, and nothing is sent. Meta
// deduplicates by event_id, so a lost answer is sent once more; the errors
// are the other calls' (ErrMetaUnauthorized, ErrMetaBusy,
// ErrMetaUnavailable, *appads.RefusedError). Meta counting fewer events
// than were sent is a *appads.RefusedError. Only the dataset id and the
// count are ever logged.
func (cl *Client) SendEvents(ctx context.Context, access appads.Secret, datasetID string, events []appads.ConversionEvent, testEventCode string) error {
	if !metaIDPattern.MatchString(datasetID) {
		return fmt.Errorf("%w: the dataset id", ErrBadEvent)
	}
	body, err := NewEventsRequest(time.Now(), events, testEventCode)
	if err != nil {
		return err
	}
	var out eventsResponse
	path := "/" + url.PathEscape(datasetID) + "/events"
	if err := cl.do(ctx, call{method: http.MethodPost, path: path, body: body, token: access, out: &out, repeatable: true}); err != nil {
		return err
	}
	if out.EventsReceived != len(body.Data) {
		return fmt.Errorf("meta POST %s: %w", path, &appads.RefusedError{Message: "a Meta não recebeu todos os eventos"})
	}
	cl.log.Info("meta events sent", slog.String("dataset", datasetID), slog.Int("events", len(body.Data)))
	return nil
}
