package melhorenvio_test

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/melhorenvio"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
)

// signedBy computes the signature the way the assumption says Melhor Envio
// does (base64 of the raw HMAC-SHA256), independently of the package.
func signedBy(secret string, body []byte) (b64, hexed string) {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	sum := mac.Sum(nil)
	return base64.StdEncoding.EncodeToString(sum), hex.EncodeToString(sum)
}

func TestVerifySignature(t *testing.T) {
	t.Parallel()
	body := fixture(t, "webhook_posted.json")
	good, hexed := signedBy(testSecret, body)
	tampered := append([]byte(nil), body...)
	tampered[len(tampered)-3] ^= 1
	wrongSecret, _ := signedBy("another-secret", body)
	secret := melhorenvio.StaticSecret(testSecret)
	for _, tc := range []struct {
		name   string
		secret melhorenvio.SecretValue
		body   []byte
		header string
		want   bool
	}{
		{"valid", secret, body, good, true},
		{"valid with the header's whitespace trimmed", secret, body, " " + good + "\n", true},
		{"tampered body", secret, tampered, good, false},
		{"wrong secret", secret, body, wrongSecret, false},
		{"the secret is the app's, not another", melhorenvio.StaticSecret("another-secret"), body, good, false},
		{"missing header", secret, body, "", false},
		{"hex instead of base64 is refused (assumptions.go: base64)", secret, body, hexed, false},
		{"not base64", secret, body, "%%%not base64%%%", false},
		{"truncated signature", secret, body, good[:len(good)-4], false},
		{"empty secret", melhorenvio.StaticSecret(""), body, good, false},
		{"nil secret", nil, body, good, false},
		{"an empty body has its own signature", secret, nil, good, false},
	} {
		if got := melhorenvio.VerifySignature(tc.secret, tc.body, tc.header); got != tc.want {
			t.Errorf("%s: VerifySignature = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestSign_IsWhatVerifySignatureAccepts(t *testing.T) {
	t.Parallel()
	body := []byte(`{"event":"order.posted"}`)
	want, _ := signedBy(testSecret, body)
	got := melhorenvio.Sign(melhorenvio.StaticSecret(testSecret), body)
	if got != want {
		t.Errorf("Sign = %q, want %q", got, want)
	}
	if !melhorenvio.VerifySignature(melhorenvio.StaticSecret(testSecret), body, got) {
		t.Error("VerifySignature refused what Sign made")
	}
}

func TestSignatureHeaderName(t *testing.T) {
	t.Parallel()
	if melhorenvio.SignatureHeader != "X-ME-Signature" {
		t.Errorf("SignatureHeader = %q", melhorenvio.SignatureHeader)
	}
}

func TestParseWebhook(t *testing.T) {
	t.Parallel()
	const id = "aaaaaaaa-0000-4000-8000-000000000002"
	zone := time.FixedZone("BRT", -3*3600)
	for _, tc := range []struct {
		file string
		kind shipping.EventKind
		at   time.Time
		code string
	}{
		{"webhook_posted.json", shipping.EventPosted, time.Date(2026, 12, 4, 15, 30, 0, 0, zone), "AA123456789BR"},
		{"webhook_delivered.json", shipping.EventDelivered, time.Date(2026, 12, 9, 11, 0, 0, 0, zone), "AA123456789BR"},
		{"webhook_undelivered.json", shipping.EventUndelivered, time.Date(2026, 12, 10, 8, 0, 0, 0, zone), "AA123456789BR"},
		{"webhook_cancelled.json", shipping.EventCancelled, time.Date(2026, 12, 4, 10, 0, 0, 0, zone), ""},
	} {
		ev, err := melhorenvio.ParseWebhook(fixture(t, tc.file))
		if err != nil {
			t.Errorf("%s: %v", tc.file, err)
			continue
		}
		if ev.ProviderOrderID != id || ev.Event.Kind != tc.kind || !ev.Event.At.Equal(tc.at) ||
			ev.Event.Code != tc.code || ev.Event.Source != shipping.SourceWebhook {
			t.Errorf("%s: event = %+v, want %s at %v with %q", tc.file, ev, tc.kind, tc.at, tc.code)
		}
	}
}

func TestParseWebhook_AnEventWeDoNotActOnIsIgnored(t *testing.T) {
	t.Parallel()
	if _, err := melhorenvio.ParseWebhook(fixture(t, "webhook_created.json")); !errors.Is(err, melhorenvio.ErrIgnoredEvent) {
		t.Errorf("order.created error = %v, want ErrIgnoredEvent", err)
	}
	for _, name := range []string{"order.paid", "order.released", "order.generated", "order.received", "order.paused", "x"} {
		body := []byte(`{"event":"` + name + `","data":{"id":"x"}}`)
		if _, err := melhorenvio.ParseWebhook(body); !errors.Is(err, melhorenvio.ErrIgnoredEvent) {
			t.Errorf("%s error = %v, want ErrIgnoredEvent", name, err)
		}
	}
}

func TestParseWebhook_Malformed(t *testing.T) {
	t.Parallel()
	for name, body := range map[string]string{
		"not json":                `<html>`,
		"empty":                   ``,
		"no event":                `{"data":{"id":"x"}}`,
		"no id":                   `{"event":"order.posted","data":{"posted_at":"2026-12-04 15:30:00"}}`,
		"an id that is an object": `{"event":"order.posted","data":{"id":{},"posted_at":"2026-12-04 15:30:00"}}`,
		"a time in no layout":     `{"event":"order.posted","data":{"id":"x","posted_at":"yesterday"}}`,
	} {
		if _, err := melhorenvio.ParseWebhook([]byte(body)); !errors.Is(err, melhorenvio.ErrBadWebhook) {
			t.Errorf("%s: error = %v, want ErrBadWebhook", name, err)
		}
	}
}

// A body with no time at all cannot be told from its retry, so it is never
// stamped with the moment it arrived: it is ignored (answered 200) and the
// poll supplies the event.
func TestParseWebhook_ABodyWithNoTimeIsIgnored(t *testing.T) {
	t.Parallel()
	for name, body := range map[string][]byte{
		"undelivered": fixture(t, "webhook_undelivered_no_time.json"),
		"posted":      []byte(`{"event":"order.posted","data":{"id":"x","tracking":"AA123456789BR"}}`),
		"delivered":   []byte(`{"event":"order.delivered","data":{"id":"x"}}`),
	} {
		if got, err := melhorenvio.ParseWebhook(body); !errors.Is(err, melhorenvio.ErrIgnoredEvent) {
			t.Errorf("%s: = %+v, %v; want ErrIgnoredEvent", name, got, err)
		}
	}
}

// updated_at stands in for a time the event lacks, and is the same on a retry.
func TestParseWebhook_AnUndeliveredEventTakesUpdatedAtAndRepeatsTheSame(t *testing.T) {
	t.Parallel()
	body := fixture(t, "webhook_undelivered.json")
	a, errA := melhorenvio.ParseWebhook(body)
	b, errB := melhorenvio.ParseWebhook(body)
	if errA != nil || errB != nil || !a.Event.At.Equal(b.Event.At) || a.Event.At.IsZero() {
		t.Errorf("a retry is another event: %+v %v / %+v %v", a, errA, b, errB)
	}
}

func TestParseWebhook_ANumericIdAndAnInvalidCodeAreRead(t *testing.T) {
	t.Parallel()
	got, err := melhorenvio.ParseWebhook([]byte(`{"event":"order.posted","data":{"id":12345,"tracking":"not a code!","posted_at":"2026-12-04T15:30:00-03:00"}}`))
	if err != nil || got.ProviderOrderID != "12345" || got.Event.Code != "" {
		t.Errorf("ParseWebhook = %+v, %v; want id 12345 and no code", got, err)
	}
}
