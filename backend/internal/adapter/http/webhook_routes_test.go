package http

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/ratelimit"
)

// The Asaas webhook stands outside authn, the store page's middleware and
// the API's per-IP ceiling: only its own two limits count, so a junk bearer
// or a store host changes nothing, and Asaas's shared addresses never
// collect the 401s of other routes (security review of step 10.6, L5).
func TestRouter_TheWebhookHasOnlyItsOwnLimits(t *testing.T) {
	t.Parallel()
	lim := &countingLimiter{refuseRule: map[string]bool{}}
	for _, rule := range ratelimit.Rules() {
		if !strings.HasPrefix(rule.Name, "asaas-webhook") {
			lim.refuseRule[rule.Name] = true
		}
	}
	router, _ := everyRouter(t, lim)
	r := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/asaas/"+sampleID, strings.NewReader(`{"id":"evt_1","event":"PAYMENT_RECEIVED"}`))
	r.Host = storeHost
	r.Header.Set("Authorization", "Bearer junk")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, r)
	if rec.Code != http.StatusUnauthorized || rec.Body.Len() != 0 {
		t.Errorf("answered %d %q, want the handler's bare 401 (no store has the reference)", rec.Code, rec.Body.String())
	}
	for _, k := range lim.keys {
		if !strings.HasPrefix(k, "g:rl:asaas-webhook") {
			t.Errorf("the webhook counted %q, a rule of another route", k)
		}
	}
}
