package respond

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	appcatalog "github.com/bergsantana/encomendo/backend/internal/app/catalog"
	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	"github.com/bergsantana/encomendo/backend/internal/app/storefront"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/portal"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// The store page's refusals each have a status and a code of their own,
// through the wrapping the use cases add (ADR 0033).
func TestError_StorePageCodes(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		err    error
		status int
		code   string
	}{
		"unpublished":          {fmt.Errorf("catalog: %w", storefront.ErrNotPublished), 404, CodeStoreNotPublished},
		"no such tracking":     {fmt.Errorf("track: %w", apporder.ErrTrackingNotFound), 404, CodeTrackingNotFound},
		"not on the store":     {fmt.Errorf("place: %w", &appcatalog.NotOnStoreError{Line: 2}), 404, CodeNotOnStore},
		"claimed by another":   {fmt.Errorf("claim: %w", order.ErrClaimedByOther), 409, CodeClaimedByOther},
		"not linked":           {order.ErrNotLinked, 409, CodeNotLinked},
		"nothing published":    {portal.ErrNothingPublished, 409, CodeNothingPublished},
		"a quote that changed": {fmt.Errorf("place: %w", &apporder.QuoteChangedError{}), 409, CodeStoreQuoteChanged},
		"any other not found":  {shared.ErrNotFound, 404, CodeNotFound},
		"the portal's key":     {portal.ErrInvalidPhotoKey, 400, CodePhotoNotUploaded},
	} {
		p := problemFor(c.err)
		if p.Status != c.status || p.Code != c.code {
			t.Errorf("%s: %d %s, want %d %s", name, p.Status, p.Code, c.status, c.code)
		}
	}
}

// A problem on a tracking route never repeats the order's secret token.
func TestProblems_TrackingTokenNeverInTheInstance(t *testing.T) {
	t.Parallel()

	const token = "AQIDBAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
	for path, want := range map[string]string{
		"/api/v1/store/track/" + token:            "/api/v1/store/track/{token}",
		"/api/v1/store/track/" + token + "/claim": "/api/v1/store/track/{token}/claim",
		"/api/v1/store/page":                      "/api/v1/store/page",
	} {
		r := httptest.NewRequest("GET", path, nil)
		for name, write := range map[string]func(*httptest.ResponseRecorder){
			"error":       func(w *httptest.ResponseRecorder) { StoreError(w, r, discardLogger(), apporder.ErrTrackingNotFound) },
			"not found":   func(w *httptest.ResponseRecorder) { StoreNotFound(w, r) },
			"rate limits": func(w *httptest.ResponseRecorder) { RateLimited(w, r, 1) },
		} {
			rec := httptest.NewRecorder()
			write(rec)
			var p map[string]any
			if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil || p["instance"] != want || strings.Contains(rec.Body.String(), token) {
				t.Errorf("%s on %s: %s, want instance %s", name, path, rec.Body.String(), want)
			}
		}
	}
}

// A problem on the Asaas webhook never repeats the store's account
// reference (ADR 0039).
func TestProblems_WebhookRefNeverInTheInstance(t *testing.T) {
	t.Parallel()

	const ref = "c3RvcmUtYS1yZWZlcmVuY2UtMDAwMDAwMDAwMDAwMDA"
	r := httptest.NewRequest("POST", "/api/v1/webhooks/asaas/"+ref, nil)
	rec := httptest.NewRecorder()
	RateLimited(rec, r, 1)
	var p map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil || p["instance"] != "/api/v1/webhooks/asaas/{accountRef}" ||
		strings.Contains(rec.Body.String(), ref) {
		t.Errorf("429 on the webhook: %s", rec.Body.String())
	}
}

// not_on_store names the line, and store_quote_changed carries only the new
// quote; neither reaches a client with a field it was not meant to have.
func TestStoreError_QuoteAndLineAreTheOnlyExtras(t *testing.T) {
	t.Parallel()

	r := httptest.NewRequest("POST", "/api/v1/store/orders", nil)
	rec := httptest.NewRecorder()
	StoreError(rec, r, discardLogger(), fmt.Errorf("place: %w", &appcatalog.NotOnStoreError{Line: 2}))
	var p map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
		t.Fatal(err)
	}
	errs, _ := p["errors"].([]any)
	if rec.Code != http.StatusNotFound || len(errs) != 1 || errs[0].(map[string]any)["field"] != "lines[2]" {
		t.Errorf("%d %v", rec.Code, p)
	}

	rec = httptest.NewRecorder()
	StoreError(rec, r, discardLogger(), &apporder.QuoteChangedError{Quote: apporder.StoreQuoteView{FreightToAgree: true, DepositPercent: 50}})
	p = nil
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
		t.Fatal(err)
	}
	q, _ := p["quote"].(map[string]any)
	if rec.Code != http.StatusConflict || q == nil || q["freightToAgree"] != true || q["depositPercent"] != float64(50) {
		t.Errorf("%d %v", rec.Code, p)
	}
	for _, internal := range []string{"references", "guard"} {
		if _, ok := p[internal]; ok {
			t.Errorf("a store problem carries %q", internal)
		}
	}
}

// ADR 0048: a payment by hand on a store page order, and an order on the
// page of a store that can't take online payments, each have a code and
// the design document's words, through the use cases' wrapping.
func TestError_AsaasOnlyCodes(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		err         error
		code, title string
	}{
		"a payment by hand on a store page order": {
			fmt.Errorf("record payment: %w", order.ErrOnlineOnly), CodeOnlinePaymentOnly,
			"Pedidos da página da loja são pagos só pelo Asaas. Use Cobrar pelo Asaas.",
		},
		"a store that does not take orders": {
			fmt.Errorf("place: %w", apporder.ErrStoreNotTakingOrders), CodeStoreNotTakingOrders,
			"Esta loja ainda não recebe pedidos pelo site.",
		},
	} {
		if p := problemFor(c.err); p.Status != 409 || p.Code != c.code || p.Title != c.title {
			t.Errorf("%s: %d %s %q, want 409 %s %q", name, p.Status, p.Code, p.Title, c.code, c.title)
		}
	}
}
