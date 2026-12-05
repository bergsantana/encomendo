package handler_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"

	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	"github.com/bergsantana/encomendo/backend/internal/app/storefront"
)

// withWhatsappNews puts the Finalizar box in spOrderBody (ADR 0043, phase 5).
func withWhatsappNews(checked string) string {
	return strings.Replace(spOrderBody, `"expected"`, `"whatsappNews":`+checked+`,"expected"`, 1)
}

func TestStorePlace_WhatsappNewsReachesTheUseCase(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		body string
		want bool
	}{{withWhatsappNews("true"), true}, {withWhatsappNews("false"), false}, {spOrderBody, false}} {
		s := newStoreHarness(t)
		rec := s.call(t, spRequest{method: "POST", path: "/api/v1/store/orders", body: tc.body, headers: map[string]string{"Idempotency-Key": "k-1"}})
		in, _ := s.uc.got.(apporder.StorePlaceInput)
		if rec.Code != 201 || in.WhatsappNews != tc.want {
			t.Errorf("%d, whatsappNews = %v, want %v", rec.Code, in.WhatsappNews, tc.want)
		}
		// Nothing of the aceite comes back to the client (rule 7).
		for _, leak := range []string{"whatsappNews", "consent", "aceite", "campaign"} {
			if strings.Contains(rec.Body.String(), leak) {
				t.Errorf("the answer carries %q: %s", leak, rec.Body.String())
			}
		}
	}
}

func TestStorePlace_WhatsappNewsMustBeABoolean(t *testing.T) {
	t.Parallel()
	s := newStoreHarness(t)
	rec, _ := s.serve(t, spRequest{method: "POST", path: "/api/v1/store/orders", body: withWhatsappNews(`"sim"`), headers: map[string]string{"Idempotency-Key": "k-1"}})
	if p := clientProblem(t, rec); rec.Code != 400 || p["code"] != "invalid" || s.uc.calls != 0 {
		t.Errorf("%d %v, %d calls", rec.Code, p, s.uc.calls)
	}
}

func TestStorePage_AsksWhatsappNewsOnlyWhenSet(t *testing.T) {
	t.Parallel()
	s := newStoreHarness(t)
	if body := s.call(t, spRequest{method: "GET", path: "/api/v1/store/page"}).Body.String(); strings.Contains(body, "asksWhatsappNews") {
		t.Errorf("off: %s", body)
	}
	s = newStoreHarness(t)
	s.uc.view = func(v *storefront.PageView) { v.AsksWhatsappNews = true }
	body := s.call(t, spRequest{method: "GET", path: "/api/v1/store/page"}).Body.String()
	if !strings.Contains(body, `"asksWhatsappNews":true`) {
		t.Errorf("on: %s", body)
	}
	for _, leak := range []string{"waba", "phoneNumberId", "whatsappAccount", "template", "campaign"} {
		if strings.Contains(body, leak) {
			t.Errorf("the page carries %q: %s", leak, body)
		}
	}
}

// campaignRefused are the words of Campanhas de WhatsApp no store page,
// tracking or client area answer may carry (rule 7; ADR 0043, phase 5):
// the aceite, the campaigns, the templates and the store's WhatsApp
// account. StorePage.asksWhatsappNews is the one boolean the page needs.
var campaignRefused = []string{"consent", "aceite", "campaign", "template", "whatsappnews", "waba", "recipient"}

// allowedCampaignNames is the one exception: the store page's own box.
var allowedCampaignNames = map[string]bool{"StorePage.asksWhatsappNews": true}

func TestStoreDTOs_NoCampaignFields(t *testing.T) {
	t.Parallel()
	for _, root := range clientResponseTypes {
		walkType(reflect.TypeOf(root), map[reflect.Type]bool{}, func(owner reflect.Type, f reflect.StructField) {
			name := strings.Split(f.Tag.Get("json"), ",")[0]
			if allowedCampaignNames[owner.Name()+"."+name] {
				return
			}
			for _, word := range campaignRefused {
				if strings.Contains(strings.ToLower(f.Name), word) || strings.Contains(strings.ToLower(name), word) {
					t.Errorf("%T reaches %s.%s (json %q), which names %q", root, owner.Name(), f.Name, name, word)
				}
			}
		})
	}
}

// The contract's client shapes have no campaign property either, at any
// depth, but StorePage.asksWhatsappNews.
func TestStoreResponses_NoCampaignPropertiesInTheContract(t *testing.T) {
	t.Parallel()
	doc, err := openapi3.NewLoader().LoadFromFile(specPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"ClientOrder", "ClientOrderSummary", "StoreTracking", "StorePlacedOrder", "StorePage"} {
		walkSchema(doc.Components.Schemas[name].Value, map[*openapi3.Schema]bool{}, func(prop string) {
			if name == "StorePage" && prop == "asksWhatsappNews" {
				return
			}
			for _, word := range campaignRefused {
				if strings.Contains(strings.ToLower(prop), word) {
					t.Errorf("%s has the property %q", name, prop)
				}
			}
		})
	}
}
