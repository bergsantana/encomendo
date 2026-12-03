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

// Melhor Envio's webhook, like Asaas's, stands outside authn, the store page's
// middleware and the API's per-IP ceiling: only its own limit counts, so a
// junk bearer or a store host changes nothing, and Melhor Envio's addresses
// never collect the 401s of other routes (ADR 0038).
func TestRouter_TheMelhorEnvioWebhookHasOnlyItsOwnLimit(t *testing.T) {
	t.Parallel()
	lim := &countingLimiter{refuseRule: map[string]bool{}}
	for _, rule := range ratelimit.Rules() {
		if rule.Name != "shipping-webhook" {
			lim.refuseRule[rule.Name] = true
		}
	}
	router, _ := everyRouter(t, lim)
	r := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/melhor-envio", strings.NewReader(`{"event":"order.posted","data":{"id":"x"}}`))
	r.Host = storeHost
	r.Header.Set("Authorization", "Bearer junk")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, r)
	if rec.Code != http.StatusUnauthorized || rec.Body.Len() != 0 {
		t.Errorf("answered %d %q, want the handler's bare 401 (no signature)", rec.Code, rec.Body.String())
	}
	for _, k := range lim.keys {
		if !strings.HasPrefix(k, "g:rl:shipping-webhook") {
			t.Errorf("the webhook counted %q, a rule of another route", k)
		}
	}
}

// The OAuth callback is public too, and only its own per-IP limit counts.
func TestRouter_TheCallbackHasOnlyItsOwnLimit(t *testing.T) {
	t.Parallel()
	lim := &countingLimiter{refuseRule: map[string]bool{}}
	for _, rule := range ratelimit.Rules() {
		if rule.Name != "shipping-callback" {
			lim.refuseRule[rule.Name] = true
		}
	}
	router, _ := everyRouter(t, lim)
	r := httptest.NewRequest(http.MethodGet, "/api/v1/shipping/melhor-envio/callback?state=x&code=y", nil)
	r.Header.Set("Authorization", "Bearer junk")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, r)
	if rec.Code != http.StatusSeeOther {
		t.Errorf("answered %d, want 303", rec.Code)
	}
	for _, k := range lim.keys {
		if !strings.HasPrefix(k, "g:rl:shipping-callback") {
			t.Errorf("the callback counted %q, a rule of another route", k)
		}
	}
}
