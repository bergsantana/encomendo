package handler_test

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/handler/dto"
)

// clientRefused are the words no field of a store page, tracking or client
// area answer may be named or tagged with, matched as lower-case substrings
// so costCents, supplierId and safetyMarginDays fail too (docs/product/
// design-document.md, System rules; code design 5.4).
var clientRefused = []string{
	"cost", "margin", "supplier", "alert", "atrisk", "expected", "safety", "assembly", "checkresult", "history", "createdby",
}

// allowedClientNames are the few names that hold a refused word for a
// legitimate reason, by the type that has them. StoreWords.Assembly is the
// niche's own word for the step ("Montagem", "Instalação"), which the store
// page shows; it is a label, not the store's assembly days.
var allowedClientNames = map[string]bool{"StoreWords.assembly": true, "Template.assembly": true}

// clientResponseTypes are the types of every store page, tracking and
// client area answer, plus the account's own.
var clientResponseTypes = []any{
	dto.StorePage{}, dto.StoreCatalog{}, dto.StoreKit{}, dto.StoreQuote{}, dto.StorePlacedOrder{}, dto.StoreTracking{},
	dto.StorePayment{}, dto.StorePix{}, dto.StoreCard{}, dto.StorePaymentCheck{},
	dto.StoreShippingQuote{},
	dto.ClaimResult{}, dto.Page[dto.ClientOrderSummary]{}, dto.ClientOrder{}, dto.ClientProfile{}, dto.ClientSession{},
}

// The reflection walk from every response type finds no field named or
// tagged with a refused word.
func TestStoreDTOs_NoInternalFields(t *testing.T) {
	t.Parallel()

	fields := 0
	for _, root := range clientResponseTypes {
		seen := map[reflect.Type]bool{}
		walkType(reflect.TypeOf(root), seen, func(owner reflect.Type, f reflect.StructField) {
			fields++
			name := strings.Split(f.Tag.Get("json"), ",")[0]
			for _, word := range clientRefused {
				if allowedClientNames[owner.Name()+"."+name] {
					continue
				}
				if strings.Contains(strings.ToLower(f.Name), word) || strings.Contains(strings.ToLower(name), word) {
					t.Errorf("%T reaches %s.%s (json %q), which names %q", root, owner.Name(), f.Name, name, word)
				}
			}
		})
	}
	if fields < 100 {
		t.Errorf("walked %d fields, want every store, tracking and client area type", fields)
	}
}

// The store's manual PIX key is gone (ADR 0048 choice L): no store page,
// placed order, tracking or client area answer has a field for it, at any
// depth. StorePayment.pix is Asaas's own Pix code of an attempt and stays.
func TestStoreDTOs_NoPixKey(t *testing.T) {
	t.Parallel()
	for _, root := range []any{
		dto.StorePage{}, dto.StorePlacedOrder{}, dto.StoreTracking{}, dto.ClientOrder{}, dto.Page[dto.ClientOrderSummary]{},
	} {
		walkType(reflect.TypeOf(root), map[reflect.Type]bool{}, func(owner reflect.Type, f reflect.StructField) {
			name := strings.ToLower(strings.Split(f.Tag.Get("json"), ",")[0])
			if name == "pix" || name == "receiver" || strings.Contains(name, "pixkey") || strings.HasPrefix(strings.ToLower(f.Name), "pix") {
				t.Errorf("%T reaches %s.%s (json %q), a PIX key's field", root, owner.Name(), f.Name, name)
			}
		})
	}
}

// clientRefusedShipping are the words no field of a client's answer may be
// named with since milestone 11 (ADR 0038): a label's cost, Melhor Envio's
// ids and protocol, the store's document and origin, the packages, the
// account, the supplier's code and what only Hoje shows. "tracking" is the
// client's own code, so only a supplier's is refused, by "supplier" above.
var clientRefusedShipping = []string{
	"labelcost", "providerorder", "protocol", "document", "origin", "package", "packed", "weight", "accountemail", "accountname", "carrierposted", "missing",
	"melhorenvio", "serviceref", "lease", "invoicekey",
}

// allowedDocumentNames hold "document" on purpose: StoreTracking's
// orderDocument says only that the order keeps the CPF or CNPJ its client
// typed, so the payment step can offer it, never which (ADR 0042).
var allowedDocumentNames = map[string]bool{"StoreTracking.orderDocument": true}

// allowedMissingName holds "missing" on purpose: StoreQuote.missingToMinimum
// is what the client's own cart lacks to reach the store page's minimum
// order, an amount (ADR 0046), never an item that did not arrive.
const allowedMissingName = "StoreQuote.missingToMinimum"

// No client type reaches a field named with a refused word of shipping.
func TestStoreDTOs_NoShippingInternals(t *testing.T) {
	t.Parallel()

	for _, root := range clientResponseTypes {
		seen := map[reflect.Type]bool{}
		walkType(reflect.TypeOf(root), seen, func(owner reflect.Type, f reflect.StructField) {
			name := strings.Split(f.Tag.Get("json"), ",")[0]
			if allowedDocumentNames[owner.Name()+"."+name] && f.Type.Kind() == reflect.Bool {
				return
			}
			if owner.Name()+"."+name == allowedMissingName && f.Type.Kind() == reflect.Pointer {
				return
			}
			for _, word := range clientRefusedShipping {
				if strings.Contains(strings.ToLower(f.Name), word) || strings.Contains(strings.ToLower(name), word) {
					t.Errorf("%T reaches %s.%s (json %q), which names %q", root, owner.Name(), f.Name, name, word)
				}
			}
		})
	}
}

// walkType visits every struct field reachable from t once.
func walkType(t reflect.Type, seen map[reflect.Type]bool, visit func(owner reflect.Type, f reflect.StructField)) {
	switch t.Kind() {
	case reflect.Pointer, reflect.Slice, reflect.Array:
		walkType(t.Elem(), seen, visit)
	case reflect.Map:
		walkType(t.Elem(), seen, visit)
	case reflect.Struct:
		if seen[t] || t.PkgPath() == "" || !strings.HasSuffix(t.PkgPath(), "/handler/dto") && !strings.Contains(t.PkgPath(), "/internal/domain/") {
			return
		}
		seen[t] = true
		for i := range t.NumField() {
			f := t.Field(i)
			visit(t, f)
			walkType(f.Type, seen, visit)
		}
	default:
	}
}

// clientTags are the tags of the operations whose answers a client reads.
var clientTags = map[string]bool{"store": true, "me": true, "client-auth": true}

// Every answer the contract documents for a store page, a client area or a
// client sign-in operation is a closed object, with no property that names a
// refused word, at any depth: a client type cannot grow an internal field
// without this and the walk above failing (the answers themselves are
// validated against these schemas by every handler test, with
// additionalProperties: false).
func TestStoreResponses_AgainstOpenAPI(t *testing.T) {
	t.Parallel()

	doc, err := openapi3.NewLoader().LoadFromFile(specPath)
	if err != nil {
		t.Fatal(err)
	}
	operations, schemas := 0, 0
	for path, item := range doc.Paths.Map() {
		for method, op := range item.Operations() {
			if !hasClientTag(op) {
				continue
			}
			operations++
			for status, ref := range op.Responses.Map() {
				for _, media := range ref.Value.Content {
					schemas++
					seen := map[*openapi3.Schema]bool{}
					checkClosed(t, method+" "+path+" "+status, "", media.Schema.Value, seen)
				}
			}
		}
	}
	if operations < 19 || schemas < 40 {
		t.Errorf("checked %d operations and %d schemas, want every store, me and client-auth one", operations, schemas)
	}
}

func hasClientTag(op *openapi3.Operation) bool {
	for _, tag := range op.Tags {
		if clientTags[tag] {
			return true
		}
	}
	return false
}

func checkClosed(t *testing.T, where, path string, s *openapi3.Schema, seen map[*openapi3.Schema]bool) {
	t.Helper()
	if s == nil || seen[s] {
		return
	}
	seen[s] = true
	if len(s.Properties) > 0 {
		if s.AdditionalProperties.Has == nil || *s.AdditionalProperties.Has {
			t.Errorf("%s: %s is an open object", where, path)
		}
	}
	for name, prop := range s.Properties {
		for _, word := range clientRefused {
			if strings.Contains(strings.ToLower(name), word) && !allowedClientNames["StoreWords."+name] {
				t.Errorf("%s: %s.%s names %q", where, path, name, word)
			}
		}
		checkClosed(t, where, path+"."+name, prop.Value, seen)
	}
	if s.Items != nil {
		checkClosed(t, where, path+"[]", s.Items.Value, seen)
	}
	for _, group := range [][]*openapi3.SchemaRef{s.AllOf, s.OneOf, s.AnyOf} {
		for _, sub := range group {
			checkClosed(t, where, path, sub.Value, seen)
		}
	}
}

// The store page's style adds a key and the hero's four fields, and nothing
// of the settings behind them: no PIX key, no internal switch, no owner-only
// field (ADR 0036, what the public page carries).
func TestStorePage_PresentationIsClientSafe(t *testing.T) {
	t.Parallel()
	s := newStoreHarness(t)
	rec := s.call(t, spRequest{method: "GET", path: "/api/v1/store/page"})
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	var page map[string]json.RawMessage
	if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	// Today's fields, before styles, and whether the page takes orders: a
	// boolean, never more of the store's Asaas account (ADR 0048).
	known := map[string]bool{
		"published": true, "name": true, "words": true, "colour": true, "logo": true, "cover": true, "sections": true,
		"filter": true, "info": true, "whatsappUrl": true, "takesOrders": true,
	}
	for name := range page {
		if !known[name] && name != "presentationKey" && name != "hero" {
			t.Errorf("the page has a new field %q", name)
		}
	}
	if string(page["presentationKey"]) != `"motos_sport"` {
		t.Errorf("presentationKey = %s", page["presentationKey"])
	}
	var hero map[string]json.RawMessage
	if err := json.Unmarshal(page["hero"], &hero); err != nil {
		t.Fatal(err)
	}
	for name := range hero {
		if !map[string]bool{"title": true, "text": true, "cta": true, "focalPoint": true}[name] {
			t.Errorf("the hero has a field %q", name)
		}
	}
	var focal map[string]int
	if err := json.Unmarshal(hero["focalPoint"], &focal); err != nil || len(focal) != 2 {
		t.Errorf("focalPoint = %s (%v)", hero["focalPoint"], err)
	}
	body := strings.ToLower(rec.Body.String())
	for _, banned := range []string{"pix", "receiver", "version", "weeklycapacity", "whatsappphone", "loja@"} {
		if strings.Contains(body, banned) {
			t.Errorf("the public page holds %q: %s", banned, rec.Body.String())
		}
	}
}

// adRefused are the words of the Meta measuring no store page, tracking or
// client area answer may carry (rule 7; ADR 0043, phase 4): the order's ad,
// its consent record, the click id, the arrival and the client's browser.
// StorePage.measuresAds is the one boolean the page needs.
var adRefused = []string{"fromad", "measurement", "fbc", "fbclid", "utm", "useragent", "clientip", "dataset", "adid"}

func TestStoreDTOs_NoAdFields(t *testing.T) {
	t.Parallel()
	for _, root := range clientResponseTypes {
		walkType(reflect.TypeOf(root), map[reflect.Type]bool{}, func(owner reflect.Type, f reflect.StructField) {
			name := strings.ToLower(strings.Split(f.Tag.Get("json"), ",")[0])
			for _, word := range adRefused {
				if strings.Contains(strings.ToLower(f.Name), word) || strings.Contains(name, word) {
					t.Errorf("%T reaches %s.%s (json %q), which names %q", root, owner.Name(), f.Name, name, word)
				}
			}
		})
	}
}

// The contract's client shapes have no ad property either, at any depth.
func TestStoreResponses_NoAdPropertiesInTheContract(t *testing.T) {
	t.Parallel()
	doc, err := openapi3.NewLoader().LoadFromFile(specPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"ClientOrder", "ClientOrderSummary", "StoreTracking", "StorePlacedOrder", "StorePage"} {
		ref, ok := doc.Components.Schemas[name]
		if !ok {
			t.Fatalf("no schema %s", name)
		}
		walkSchema(ref.Value, map[*openapi3.Schema]bool{}, func(prop string) {
			for _, word := range adRefused {
				if strings.Contains(strings.ToLower(prop), word) {
					t.Errorf("%s has the property %q", name, prop)
				}
			}
		})
	}
}

func walkSchema(s *openapi3.Schema, seen map[*openapi3.Schema]bool, visit func(string)) {
	if s == nil || seen[s] {
		return
	}
	seen[s] = true
	for name, p := range s.Properties {
		visit(name)
		walkSchema(p.Value, seen, visit)
	}
	if s.Items != nil {
		walkSchema(s.Items.Value, seen, visit)
	}
	for _, group := range [][]*openapi3.SchemaRef{s.OneOf, s.AnyOf, s.AllOf} {
		for _, r := range group {
			walkSchema(r.Value, seen, visit)
		}
	}
}
