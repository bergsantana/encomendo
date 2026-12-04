package campaigns_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/app/campaigns"
)

func TestSecret_NeverPrints(t *testing.T) {
	t.Parallel()
	const token = "EAAB-very-secret-token"
	s := campaigns.NewSecret(token)
	raw, _ := json.Marshal(struct{ Token campaigns.Secret }{s})
	for _, out := range []string{s.String(), fmt.Sprintf("%v", s), fmt.Sprintf("%#v", s), string(raw), s.LogValue().String()} {
		if strings.Contains(out, token) {
			t.Errorf("output %q holds the token", out)
		}
	}
	if s.Reveal() != token {
		t.Error("Reveal() lost the token")
	}
}
