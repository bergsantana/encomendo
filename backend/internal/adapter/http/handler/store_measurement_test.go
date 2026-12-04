package handler_test

import (
	"strings"
	"testing"
	"time"

	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	"github.com/bergsantana/encomendo/backend/internal/app/storefront"
)

// withMeasurement puts m in spOrderBody, as the store page sends it after
// "Aceitar" (ADR 0043, phase 4).
func withMeasurement(m string) string {
	return strings.Replace(spOrderBody, `"expected"`, `"measurement":`+m+`,"expected"`, 1)
}

func TestStorePlace_MeasurementReachesTheUseCaseWithTheClient(t *testing.T) {
	t.Parallel()
	s := newStoreHarness(t)
	body := withMeasurement(`{"consent":true,"fbclid":"IwAR0AbC_-1","utm":{"source":"meta","medium":"paid","campaign":"0192f3a4-b5c6-7d8e-9fab-cdef01234567"},"landedAt":"2026-12-04T15:00:00Z"}`)
	rec := s.call(t, spRequest{method: "POST", path: "/api/v1/store/orders", body: body,
		headers: map[string]string{"Idempotency-Key": "k-1", "User-Agent": "Mozilla/5.0 (Android)"}})
	in, _ := s.uc.got.(apporder.StorePlaceInput)
	m := in.Measurement
	if rec.Code != 201 || m == nil {
		t.Fatalf("%d %s, measurement %+v", rec.Code, rec.Body.String(), m)
	}
	want := time.Date(2026, 12, 4, 15, 0, 0, 0, time.UTC)
	if m.Arrival.FBClid != "IwAR0AbC_-1" || m.Arrival.Campaign != "0192f3a4-b5c6-7d8e-9fab-cdef01234567" || !m.Arrival.LandedAt.Equal(want) ||
		m.UserAgent != "Mozilla/5.0 (Android)" || m.IP != "192.0.2.1" {
		t.Errorf("measurement = %+v", m)
	}
	// Nothing of the measuring comes back to the client (rule 7).
	for _, leak := range []string{"IwAR0AbC", "measurement", "fbc", "fromAd", "Mozilla"} {
		if strings.Contains(rec.Body.String(), leak) {
			t.Errorf("the answer carries %q: %s", leak, rec.Body.String())
		}
	}
}

func TestStorePlace_NoMeasurementWithoutAceitar(t *testing.T) {
	t.Parallel()
	s := newStoreHarness(t)
	s.call(t, spRequest{method: "POST", path: "/api/v1/store/orders", body: spOrderBody, headers: map[string]string{"Idempotency-Key": "k-1"}})
	if in, _ := s.uc.got.(apporder.StorePlaceInput); in.Measurement != nil {
		t.Errorf("measurement = %+v, want none", in.Measurement)
	}
}

func TestStorePlace_MeasurementBreakingTheSchemaIs400(t *testing.T) {
	t.Parallel()
	for name, m := range map[string]string{
		"consent false":     `{"consent":false}`,
		"no consent":        `{"fbclid":"x"}`,
		"fbclid shape":      `{"consent":true,"fbclid":"a b"}`,
		"fbclid too long":   `{"consent":true,"fbclid":"` + strings.Repeat("a", 501) + `"}`,
		"empty utm":         `{"consent":true,"utm":{}}`,
		"unknown utm":       `{"consent":true,"utm":{"id":"x"}}`,
		"utm too long":      `{"consent":true,"utm":{"campaign":"` + strings.Repeat("a", 101) + `"}}`,
		"landedAt not time": `{"consent":true,"landedAt":"ontem"}`,
		"unknown field":     `{"consent":true,"fbc":"fb.1.1.x"}`,
	} {
		s := newStoreHarness(t)
		rec, _ := s.serve(t, spRequest{method: "POST", path: "/api/v1/store/orders", body: withMeasurement(m), headers: map[string]string{"Idempotency-Key": "k-1"}})
		if p := clientProblem(t, rec); rec.Code != 400 || p["code"] != "invalid" || s.uc.calls != 0 {
			t.Errorf("%s: %d %v, %d calls", name, rec.Code, p, s.uc.calls)
		}
	}
}

func TestStorePage_PrivacyNoticeAndMeasuresAds(t *testing.T) {
	t.Parallel()
	s := newStoreHarness(t)
	rec := s.call(t, spRequest{method: "GET", path: "/api/v1/store/page"})
	if body := rec.Body.String(); strings.Contains(body, "privacyNotice") || strings.Contains(body, "measuresAds") {
		t.Errorf("off: %s", body)
	}
	s = newStoreHarness(t)
	s.uc.view = func(v *storefront.PageView) { v.PrivacyNotice, v.MeasuresAds = true, true }
	rec = s.call(t, spRequest{method: "GET", path: "/api/v1/store/page"})
	if body := rec.Body.String(); !strings.Contains(body, `"privacyNotice":true`) || !strings.Contains(body, `"measuresAds":true`) ||
		strings.Contains(body, "dataset") {
		t.Errorf("on: %s", body)
	}
}
