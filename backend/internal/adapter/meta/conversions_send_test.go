package meta_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	appads "github.com/bergsantana/encomendo/backend/internal/app/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// recentEvents are a website and a system event of an hour ago, by the real
// clock SendEvents reads.
func recentEvents(t *testing.T) []appads.ConversionEvent {
	t.Helper()
	at := time.Now().Add(-time.Hour)
	web, sys := goodEvent(t), systemEvent(t)
	web.At, sys.At = at, at
	return []appads.ConversionEvent{web, sys}
}

func TestSendEvents_PostsTheBatch(t *testing.T) {
	t.Parallel()
	c, rec, logs := scripted(t, func(int, *http.Request) (int, string) {
		return http.StatusOK, `{"events_received":2,"messages":[],"fbtrace_id":"x"}`
	})
	if err := c.SendEvents(t.Context(), appads.NewSecret(secretToken), "900100001", recentEvents(t), "TEST42"); err != nil {
		t.Fatal(err)
	}
	reqs := rec.all()
	if len(reqs) != 1 {
		t.Fatalf("requests = %d", len(reqs))
	}
	r := reqs[0]
	if r.method != http.MethodPost || r.path != "/v27.0/900100001/events" || r.auth != "Bearer "+secretToken {
		t.Errorf("request = %s %s %q", r.method, r.path, r.auth)
	}
	if strings.Contains(r.rawQuery, secretToken) || !strings.Contains(r.rawQuery, "appsecret_proof=") {
		t.Errorf("query = %s", r.rawQuery)
	}
	var body struct {
		Data []struct {
			Source string `json:"action_source"`
		} `json:"data"`
		Test string `json:"test_event_code"`
	}
	if err := json.Unmarshal([]byte(r.body), &body); err != nil || len(body.Data) != 2 || body.Test != "TEST42" {
		t.Fatalf("body = %s (%v)", r.body, err)
	}
	if body.Data[0].Source != "website" || body.Data[1].Source != "system_generated" {
		t.Errorf("sources = %+v", body.Data)
	}
	for _, leak := range []string{secretToken, "203.0.113.7", "IwAR0AbC", "maria"} {
		if strings.Contains(logs.String(), leak) {
			t.Errorf("the log holds %q: %s", leak, logs.String())
		}
	}
}

func TestSendEvents_RefusesBeforeCalling(t *testing.T) {
	t.Parallel()
	c, rec, _ := scripted(t, func(int, *http.Request) (int, string) { return http.StatusOK, `{"events_received":1}` })
	stale := goodEvent(t)
	stale.At = time.Now().Add(-8 * 24 * time.Hour)
	for name, tc := range map[string]struct {
		dataset string
		events  []appads.ConversionEvent
	}{
		"a dataset that is not an id": {"../me", recentEvents(t)},
		"no events":                   {"900100001", nil},
		"a stale event":               {"900100001", []appads.ConversionEvent{stale}},
	} {
		if err := c.SendEvents(t.Context(), appads.NewSecret(secretToken), tc.dataset, tc.events, ""); !errors.Is(err, shared.ErrInvalid) {
			t.Errorf("%s: error = %v, want ErrInvalid", name, err)
		}
	}
	if n := len(rec.all()); n != 0 {
		t.Errorf("%d requests made", n)
	}
}

func TestSendEvents_Errors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		status   int
		body     string
		want     error
		requests int
	}{
		{"token refused", http.StatusUnauthorized, `{"error":{"code":190,"message":"expired"}}`, appads.ErrMetaUnauthorized, 1},
		{"busy", http.StatusBadRequest, `{"error":{"code":80004,"message":"too many"}}`, appads.ErrMetaBusy, 1},
		{"down, retried once", http.StatusServiceUnavailable, `oops`, appads.ErrMetaUnavailable, 2},
		{"refused", http.StatusBadRequest, `{"error":{"code":100,"message":"Invalid parameter"}}`, nil, 1},
		{"counted fewer", http.StatusOK, `{"events_received":1}`, nil, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			c, rec, _ := scripted(t, func(int, *http.Request) (int, string) { return tt.status, tt.body })
			err := c.SendEvents(t.Context(), appads.NewSecret(secretToken), "900100001", recentEvents(t), "")
			if tt.want != nil && !errors.Is(err, tt.want) {
				t.Errorf("error = %v, want %v", err, tt.want)
			}
			var refused *appads.RefusedError
			if tt.want == nil && !errors.As(err, &refused) {
				t.Errorf("error = %v, want a *RefusedError", err)
			}
			if n := len(rec.all()); n != tt.requests {
				t.Errorf("requests = %d, want %d", n, tt.requests)
			}
		})
	}
}
