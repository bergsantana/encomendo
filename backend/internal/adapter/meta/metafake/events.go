package metafake

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"time"
)

// The Conversions API's limits the fake checks, as Meta does.
const (
	maxEventsPerBatch = 1000
	maxEventAge       = 7 * 24 * time.Hour
	// maxKeptEvents bounds what the fake remembers, the newest kept.
	maxKeptEvents = 500
	maxEventsBody = 8 << 20
)

// sha256Hex is the shape of a value Meta wants hashed.
var sha256Hex = regexp.MustCompile(`^[0-9a-f]{64}$`)

// ReceivedEvent is one event the fake's Conversions API accepted, as it
// came, with the dataset and the batch's test_event_code.
type ReceivedEvent struct {
	Dataset       string          `json:"dataset"`
	TestEventCode string          `json:"testEventCode,omitempty"`
	ReceivedAt    time.Time       `json:"receivedAt"`
	Event         json.RawMessage `json:"event"`
}

// eventIn is the part of an event the fake checks.
type eventIn struct {
	Name     string `json:"event_name"`
	Time     int64  `json:"event_time"`
	Source   string `json:"action_source"`
	ID       string `json:"event_id"`
	UserData struct {
		Email     []string `json:"em"`
		Phone     []string `json:"ph"`
		UserAgent string   `json:"client_user_agent"`
		FBC       string   `json:"fbc"`
	} `json:"user_data"`
	Custom *struct {
		Value    json.Number `json:"value"`
		Currency string      `json:"currency"`
	} `json:"custom_data"`
}

type eventsBody struct {
	Data          []json.RawMessage `json:"data"`
	TestEventCode string            `json:"test_event_code"`
}

// events is POST /{dataset}/events: a batch is accepted whole or refused
// whole, as Meta does, with code 100 for a body it cannot take.
func (s *Server) events(w http.ResponseWriter, r *http.Request, t *token) {
	var body eventsBody
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxEventsBody)).Decode(&body); err != nil {
		graphError(w, http.StatusBadRequest, 100, "OAuthException", "Invalid parameter: the body is not JSON.")
		return
	}
	now := s.now()
	if msg := checkBatch(body, now); msg != "" {
		graphError(w, http.StatusBadRequest, 100, "OAuthException", "Invalid parameter: "+msg)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	b := businessOf(w, t)
	if b == nil {
		return
	}
	dataset := r.PathValue("id")
	if !ownsDataset(b, dataset) {
		graphErrorSub(w, http.StatusBadRequest, 100, 33, "Object with ID '"+dataset+"' does not exist.")
		return
	}
	for _, raw := range body.Data {
		s.received = append(s.received, ReceivedEvent{Dataset: dataset, TestEventCode: body.TestEventCode, ReceivedAt: now, Event: raw})
	}
	if extra := len(s.received) - maxKeptEvents; extra > 0 {
		s.received = slices.Delete(s.received, 0, extra)
	}
	writeJSON(w, http.StatusOK, map[string]any{"events_received": len(body.Data), "messages": []string{}, "fbtrace_id": "FakeTrace"})
}

// checkBatch returns why Meta would refuse the batch, or "".
func checkBatch(body eventsBody, now time.Time) string {
	if len(body.Data) == 0 || len(body.Data) > maxEventsPerBatch {
		return fmt.Sprintf("a batch holds 1 to %d events", maxEventsPerBatch)
	}
	for i, raw := range body.Data {
		var e eventIn
		if err := json.Unmarshal(raw, &e); err != nil {
			return fmt.Sprintf("event %d is not an object", i)
		}
		switch {
		case e.Name == "" || e.Time == 0 || e.Source == "" || e.ID == "":
			return fmt.Sprintf("event %d needs event_name, event_time, action_source and event_id", i)
		case now.Sub(time.Unix(e.Time, 0)) > maxEventAge:
			return fmt.Sprintf("event %d: event_time is more than 7 days old", i)
		case e.Source == "website" && e.UserData.UserAgent == "":
			return fmt.Sprintf("event %d: a website event needs client_user_agent", i)
		}
	}
	return ""
}

// ownsDataset reports whether the business has the dataset; the caller
// holds mu.
func ownsDataset(b *business, id string) bool {
	for _, list := range b.datasets {
		if slices.ContainsFunc(list, func(a asset) bool { return a.ID == id }) {
			return true
		}
	}
	return false
}

// ReceivedEvents returns the events the Conversions API accepted, oldest
// first, of one dataset, or of every dataset for "".
func (s *Server) ReceivedEvents(dataset string) []ReceivedEvent {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []ReceivedEvent{}
	for _, e := range s.received {
		if dataset == "" || e.Dataset == dataset {
			out = append(out, e)
		}
	}
	return out
}

// devEvents is GET /dev/events[?dataset=]: the received events as JSON, for
// the e2e.
func (s *Server) devEvents(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.ReceivedEvents(r.URL.Query().Get("dataset")))
}

// devEventRow is one received event as the /dev page lists it.
type devEventRow struct {
	Dataset, Name, ID, Source, Time, Value, Test string
	EmailHashed, PhoneHashed, FBC                bool
}

// devEventRows reads the received events for the /dev page, newest first.
func (s *Server) devEventRows() []devEventRow {
	got := s.ReceivedEvents("")
	rows := make([]devEventRow, 0, len(got))
	for i := len(got) - 1; i >= 0; i-- {
		var e eventIn
		_ = json.Unmarshal(got[i].Event, &e) // the batch was checked when it came
		row := devEventRow{
			Dataset: got[i].Dataset, Name: e.Name, ID: e.ID, Source: e.Source, Test: got[i].TestEventCode,
			Time:        time.Unix(e.Time, 0).UTC().Format(time.RFC3339),
			EmailHashed: allHashed(e.UserData.Email), PhoneHashed: allHashed(e.UserData.Phone), FBC: e.UserData.FBC != "",
		}
		if e.Custom != nil {
			row.Value = e.Custom.Value.String() + " " + e.Custom.Currency
		}
		rows = append(rows, row)
	}
	return rows
}

// allHashed reports values that are there and all look like SHA-256 hex.
func allHashed(values []string) bool {
	return len(values) > 0 && !slices.ContainsFunc(values, func(v string) bool { return !sha256Hex.MatchString(v) })
}
