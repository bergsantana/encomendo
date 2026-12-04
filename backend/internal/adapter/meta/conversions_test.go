package meta_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/meta"
	appads "github.com/bergsantana/encomendo/backend/internal/app/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

func TestHashEmail(t *testing.T) {
	t.Parallel()
	a := meta.HashEmail("  Maria@Example.COM ")
	b := meta.HashEmail("maria@example.com")
	if a != b || len(a) != 64 || a != strings.ToLower(a) {
		t.Errorf("HashEmail did not normalise: %q vs %q", a, b)
	}
	if meta.HashEmail("") != "" || meta.HashEmail("   ") != "" {
		t.Error("an empty email must hash to nothing")
	}
	if meta.HashEmail("a@example.com") == meta.HashEmail("b@example.com") {
		t.Error("different emails hash the same")
	}
}

func TestHashEmail_KnownVector(t *testing.T) {
	t.Parallel()
	// sha256("test@example.com") = 973dfe46...; the normalised form of the input.
	const want = "973dfe463ec85785f5f95af5ba3906eedb2d931c24e69824a89ea65dba4e813b"
	if got := meta.HashEmail(" Test@Example.com\t"); got != want {
		t.Errorf("HashEmail() = %q, want %q", got, want)
	}
}

func TestHashPhone(t *testing.T) {
	t.Parallel()
	same := []string{"5519999998888", "+55 (19) 99999-8888", "19999998888", "(19) 99999-8888"}
	want := meta.HashPhone(same[0])
	if len(want) != 64 {
		t.Fatalf("hash = %q", want)
	}
	for _, in := range same {
		if got := meta.HashPhone(in); got != want {
			t.Errorf("HashPhone(%q) = %q, want the hash of 5519999998888", in, got)
		}
	}
	if meta.HashPhone("1933334444") != meta.HashPhone("551933334444") {
		t.Error("a 10-digit number must get 55 too")
	}
	if meta.HashPhone("") != "" || meta.HashPhone("abc") != "" {
		t.Error("a phone with no digits must hash to nothing")
	}
}

func TestFBC(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 4, 15, 0, 0, 123_000_000, time.UTC)
	if got, want := meta.FBC(at, "IwAR0AbC"), "fb.1.1796396400123.IwAR0AbC"; got != want {
		t.Errorf("FBC() = %q, want %q", got, want)
	}
	if meta.FBC(at, "") != "" {
		t.Error("no fbclid must give no fbc")
	}
}

func TestFormatReais(t *testing.T) {
	t.Parallel()
	tests := map[int64]string{0: "0.00", 5: "0.05", 100: "1.00", 12345: "123.45", 1000000: "10000.00", -250: "-2.50"}
	for cents, want := range tests {
		if got := meta.FormatReais(cents); string(got) != want {
			t.Errorf("FormatReais(%d) = %q, want %q", cents, got, want)
		}
	}
	raw, _ := json.Marshal(meta.FormatReais(12345))
	if string(raw) != "123.45" {
		t.Errorf("JSON = %s, want a number", raw)
	}
}

func goodEvent(t *testing.T) appads.ConversionEvent {
	t.Helper()
	return appads.ConversionEvent{
		Name: "Purchase", At: testNow.Add(-time.Hour), EventID: "order-1:placed",
		SourceURL: "https://moto.encomendo.com.br/", UserAgent: "Mozilla/5.0", IP: "203.0.113.7",
		Email: " Maria@Example.com", Phone: "(19) 99999-8888", FBC: "fb.1.1796396400123.IwAR0AbC",
		Value: mustMoney(t, 34990),
	}
}

func TestNewEventsRequest_Golden(t *testing.T) {
	t.Parallel()
	req, err := meta.NewEventsRequest(testNow, []appads.ConversionEvent{goodEvent(t)}, "TEST123")
	if err != nil {
		t.Fatal(err)
	}
	golden(t, "events_purchase.json", req)
	raw, _ := json.Marshal(req)
	for _, secret := range []string{"Maria", "maria@example.com", "99999-8888", "19999998888"} {
		if strings.Contains(string(raw), secret) {
			t.Errorf("the body holds %q unhashed: %s", secret, raw)
		}
	}
	if !strings.Contains(string(raw), "fb.1.1796396400123.IwAR0AbC") || !strings.Contains(string(raw), "203.0.113.7") {
		t.Error("fbc and the IP must go as they are")
	}
}

func TestNewEventsRequest_LeavesOutWhatIsMissing(t *testing.T) {
	t.Parallel()
	e := goodEvent(t)
	e.Email, e.Phone, e.FBC, e.IP, e.Value = "", "", "", "", shared.Money{}
	req, err := meta.NewEventsRequest(testNow, []appads.ConversionEvent{e}, "")
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(req)
	for _, key := range []string{`"em"`, `"ph"`, `"fbc"`, `"client_ip_address"`, `"custom_data"`, `"test_event_code"`} {
		if strings.Contains(string(raw), key) {
			t.Errorf("body holds %s: %s", key, raw)
		}
	}
}

func TestNewEventsRequest_Refuses(t *testing.T) {
	t.Parallel()
	usd, _ := shared.NewMoney(100, "USD")
	tests := []struct {
		name    string
		mod     func(*appads.ConversionEvent)
		wantErr error
	}{
		{"older than 7 days", func(e *appads.ConversionEvent) { e.At = testNow.Add(-7*24*time.Hour - time.Second) }, meta.ErrStaleEvent},
		{"exactly 7 days is fine", func(e *appads.ConversionEvent) { e.At = testNow.Add(-7 * 24 * time.Hour) }, nil},
		{"no name", func(e *appads.ConversionEvent) { e.Name = "" }, meta.ErrBadEvent},
		{"no event id", func(e *appads.ConversionEvent) { e.EventID = "" }, meta.ErrBadEvent},
		{"no user agent", func(e *appads.ConversionEvent) { e.UserAgent = "" }, meta.ErrBadEvent},
		{"no time", func(e *appads.ConversionEvent) { e.At = time.Time{} }, meta.ErrBadEvent},
		{"value in dollars", func(e *appads.ConversionEvent) { e.Value = usd }, meta.ErrBadEvent},
		{"negative value", func(e *appads.ConversionEvent) { e.Value = mustMoney(t, -1) }, meta.ErrBadEvent},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			e := goodEvent(t)
			tt.mod(&e)
			_, err := meta.NewEventsRequest(testNow, []appads.ConversionEvent{e}, "")
			if !errors.Is(err, tt.wantErr) {
				t.Errorf("error = %v, want %v", err, tt.wantErr)
			}
		})
	}
}

func TestNewEventsRequest_BatchSize(t *testing.T) {
	t.Parallel()
	if _, err := meta.NewEventsRequest(testNow, nil, ""); !errors.Is(err, meta.ErrBatchSize) {
		t.Errorf("empty batch error = %v", err)
	}
	batch := make([]appads.ConversionEvent, 1001)
	for i := range batch {
		batch[i] = goodEvent(t)
	}
	if _, err := meta.NewEventsRequest(testNow, batch, ""); !errors.Is(err, meta.ErrBatchSize) {
		t.Errorf("1001 events error = %v", err)
	}
	if _, err := meta.NewEventsRequest(testNow, batch[:1000], ""); err != nil {
		t.Errorf("1000 events error = %v", err)
	}
}

func systemEvent(t *testing.T) appads.ConversionEvent {
	t.Helper()
	e := goodEvent(t)
	e.Name, e.EventID, e.Source = "Pagamento", "order-1:payment", appads.ActionSystem
	return e
}

func TestNewEventsRequest_SystemEventCarriesNoBrowser(t *testing.T) {
	t.Parallel()
	req, err := meta.NewEventsRequest(testNow, []appads.ConversionEvent{systemEvent(t)}, "")
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(req)
	for _, key := range []string{`"client_user_agent"`, `"client_ip_address"`, `"event_source_url"`, "203.0.113.7", "Mozilla"} {
		if strings.Contains(string(raw), key) {
			t.Errorf("a system event holds %s: %s", key, raw)
		}
	}
	for _, want := range []string{`"action_source":"system_generated"`, `"event_name":"Pagamento"`, `"em":["`, `"ph":["`, `"fbc":"fb.1.`} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("a system event lacks %s: %s", want, raw)
		}
	}
	e := systemEvent(t)
	e.UserAgent = ""
	if _, err := meta.NewEventsRequest(testNow, []appads.ConversionEvent{e}, ""); err != nil {
		t.Errorf("a system event needs no user agent: %v", err)
	}
}

func TestNewEventsRequest_UnknownSource(t *testing.T) {
	t.Parallel()
	e := goodEvent(t)
	e.Source = "app"
	if _, err := meta.NewEventsRequest(testNow, []appads.ConversionEvent{e}, ""); !errors.Is(err, meta.ErrBadEvent) {
		t.Errorf("error = %v, want ErrBadEvent", err)
	}
	e.Source = appads.ActionWebsite
	if _, err := meta.NewEventsRequest(testNow, []appads.ConversionEvent{e}, ""); err != nil {
		t.Errorf("an explicit website event: %v", err)
	}
}
