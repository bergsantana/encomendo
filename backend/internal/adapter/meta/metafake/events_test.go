package metafake_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/meta/metafake"
)

var eventsNow = time.Date(2026, 12, 4, 15, 0, 0, 0, time.UTC)

// dataset reads the store's dataset of its BRL ad account.
func (g *graphStore) dataset() string {
	var out struct{ Data []struct{ ID string } }
	g.call(http.MethodGet, "/"+g.account+"/adspixels", "", "", &out)
	return out.Data[0].ID
}

func eventJSON(name, source string, at time.Time, ua string) string {
	return fmt.Sprintf(`{"event_name":%q,"event_time":%d,"action_source":%q,"event_id":"o-1:%s",`+
		`"user_data":{"em":["%s"],"client_user_agent":%q},"custom_data":{"value":12.50,"currency":"BRL"}}`,
		name, at.Unix(), source, name, strings.Repeat("a", 64), ua)
}

func TestEvents_KeepsAGoodBatch(t *testing.T) {
	t.Parallel()
	g := newGraphStore(t, metafake.Options{Now: func() time.Time { return eventsNow }})
	ds := g.dataset()
	body := `{"data":[` + eventJSON("Purchase", "website", eventsNow.Add(-time.Hour), "Mozilla/5.0") + "," +
		eventJSON("Pagamento", "system_generated", eventsNow, "") + `],"test_event_code":"T1"}`
	var out struct {
		Received int `json:"events_received"`
	}
	if status := g.call(http.MethodPost, "/"+ds+"/events", body, "", &out); status != http.StatusOK || out.Received != 2 {
		t.Fatalf("events = %d %+v", status, out)
	}
	got := g.f.ReceivedEvents(ds)
	if len(got) != 2 || got[0].TestEventCode != "T1" || !strings.Contains(string(got[1].Event), "Pagamento") {
		t.Fatalf("received = %+v", got)
	}
	if len(g.f.ReceivedEvents("1")) != 0 {
		t.Error("another dataset lists the events")
	}
	resp, list := get(t, g.c, strings.TrimSuffix(g.base, "/v27.0")+"/dev/events?dataset="+ds)
	if resp.StatusCode != http.StatusOK || !strings.Contains(list, `"testEventCode":"T1"`) || !strings.Contains(list, "o-1:Purchase") {
		t.Errorf("/dev/events = %d %s", resp.StatusCode, list)
	}
	if _, page := get(t, g.c, strings.TrimSuffix(g.base, "/v27.0")+"/dev"); !strings.Contains(page, "o-1:Pagamento") {
		t.Error("the /dev page does not list the event")
	}
}

func TestEvents_RefusesWhatMetaRefuses(t *testing.T) {
	t.Parallel()
	g := newGraphStore(t, metafake.Options{Now: func() time.Time { return eventsNow }})
	ds := g.dataset()
	for name, body := range map[string]string{
		"an empty batch":         `{"data":[]}`,
		"a stale event":          `{"data":[` + eventJSON("Purchase", "website", eventsNow.Add(-8*24*time.Hour), "UA") + `]}`,
		"a website event, no UA": `{"data":[` + eventJSON("Purchase", "website", eventsNow, "") + `]}`,
		"no event id":            `{"data":[{"event_name":"Purchase","event_time":1,"action_source":"website"}]}`,
		"not JSON":               `nope`,
	} {
		if status := g.call(http.MethodPost, "/"+ds+"/events", body, "", nil); status != http.StatusBadRequest {
			t.Errorf("%s: status %d", name, status)
		}
	}
	if n := len(g.f.ReceivedEvents("")); n != 0 {
		t.Errorf("%d events kept", n)
	}
	if status := g.call(http.MethodPost, "/123/events", `{"data":[`+eventJSON("Purchase", "website", eventsNow, "UA")+`]}`, "", nil); status != http.StatusBadRequest {
		t.Errorf("another business's dataset: %d", status)
	}
	g.token = "not-a-token"
	if status := g.call(http.MethodPost, "/"+ds+"/events", `{"data":[`+eventJSON("Purchase", "website", eventsNow, "UA")+`]}`, "", nil); status != http.StatusUnauthorized {
		t.Errorf("a wrong token: %d", status)
	}
}
