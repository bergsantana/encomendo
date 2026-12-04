package ads_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	appads "github.com/bergsantana/encomendo/backend/internal/app/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

func TestSecret_NeverPrints(t *testing.T) {
	t.Parallel()
	const token = "EAAB-very-secret-token"
	s := appads.NewSecret(token)
	raw, _ := json.Marshal(struct{ Token appads.Secret }{s})
	outputs := []string{
		s.String(), fmt.Sprintf("%v", s), fmt.Sprintf("%+v", s), fmt.Sprintf("%#v", s),
		string(raw), slog.AnyValue(s).String(), s.LogValue().String(),
	}
	for _, out := range outputs {
		if strings.Contains(out, token) {
			t.Errorf("output %q holds the token", out)
		}
	}
	if s.Reveal() != token || s.IsZero() || !appads.NewSecret("").IsZero() {
		t.Error("Reveal or IsZero is wrong")
	}
}

func TestNewKey_IsStablePerAdAndStep(t *testing.T) {
	t.Parallel()
	a, b := shared.ID{1}, shared.ID{2}
	first := appads.NewKey(a, appads.StepCampaign)
	if again := appads.NewKey(a, appads.StepCampaign); first != again {
		t.Error("the key changes between calls")
	}
	steps := []appads.Step{appads.StepCampaign, appads.StepAdSet, appads.StepCreative, appads.StepAd, appads.StepLeadForm}
	seen := map[appads.IdempotencyKey]bool{}
	for _, id := range []shared.ID{a, b} {
		for _, st := range steps {
			k := appads.NewKey(id, st)
			if seen[k] {
				t.Errorf("key %q repeats", k)
			}
			seen[k] = true
		}
	}
}

func TestErrors_MatchSharedSentinels(t *testing.T) {
	t.Parallel()
	tests := []struct {
		err  error
		want error
	}{
		{appads.ErrMetaUnavailable, shared.ErrUnavailable},
		{appads.ErrMetaBusy, shared.ErrUnavailable},
		{&appads.RefusedError{Code: 100, Subcode: 33, Message: "bad field"}, shared.ErrInvalid},
	}
	for _, tt := range tests {
		if !errors.Is(tt.err, tt.want) {
			t.Errorf("%v does not match %v", tt.err, tt.want)
		}
	}
	if errors.Is(appads.ErrMetaUnauthorized, shared.ErrUnauthenticated) {
		t.Error("a refused Meta token matches the user's own unauthenticated session")
	}
	wrapped := fmt.Errorf("create campaign: %w", &appads.RefusedError{Code: 100, Message: "bad"})
	if r, ok := appads.IsRefused(wrapped); !ok || r.Code != 100 || !strings.Contains(r.Error(), "bad") {
		t.Errorf("IsRefused() = %v, %v", r, ok)
	}
	if _, ok := appads.IsRefused(appads.ErrMetaBusy); ok {
		t.Error("IsRefused() = true for a busy error")
	}
}
