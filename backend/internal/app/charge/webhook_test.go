package charge_test

import (
	"strings"
	"testing"

	appcharge "github.com/bergsantana/encomendo/backend/internal/app/charge"
)

// A reference has the shape the SecretGenerator writes, within the bounds
// the webhook functions accept; any other names no store.
func TestValidWebhookRef(t *testing.T) {
	t.Parallel()
	for ref, want := range map[string]bool{
		"c3RvcmUtYS1yZWZlcmVuY2UtMDAwMDAwMDAwMDAwMDA": true,
		"abc_DEF-123abc_DEF-123a":                     true,
		strings.Repeat("a", 64):                       true,
		strings.Repeat("a", 21):                       false,
		strings.Repeat("a", 65):                       false,
		"c3RvcmUtYS1yZWZlcmVuY2Ut/DAwMDAwMDAwMDAwMDA": false,
		"c3RvcmUtYS1yZWZlcmVuY2UtMDAwMDAwMDAwMDAwMD=": false,
		"": false,
	} {
		if got := appcharge.ValidWebhookRef(ref); got != want {
			t.Errorf("ValidWebhookRef(%q) = %v, want %v", ref, got, want)
		}
	}
}
