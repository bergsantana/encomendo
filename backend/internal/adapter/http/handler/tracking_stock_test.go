package handler_test

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/handler/dto"
	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/catalog"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/testkit"
)

// stockWords are the words no key of a client's view may contain once the
// store keeps stock or makes things itself: Estoque and Produção are staff
// data (ADR 0032; docs/plans/m6-code-design.md, visibility tests). Matched as
// case-insensitive substrings, so stockState, reservedUnits and stageName
// fail too.
var stockWords = []string{
	"stock", "reserv", "stage", "assign", "responsav", "production", "job", "queue", "split", "onhand", "minimum", "capacity", "week",
}

// stockedOrder is an order with a stock item whose Tamanho splits its
// stock, and an in-house item: everything Estoque and Produção add to an
// order, for a client's view to leave out.
func stockedOrder(t *testing.T) *order.Order {
	t.Helper()
	size := order.ChosenOption{
		Option: shared.OptionID(testkit.NextID()), Choice: shared.ChoiceID(testkit.NextID()),
		Name: "Tamanho", Label: "M", ExtraPrice: testkit.BRL(t, 0), SplitsStock: true,
	}
	return testkit.NewOrder().
		WithItem(testkit.ItemOpts{Name: "Capacete", Mode: catalog.ModeStock, Quantity: 2, Options: []order.ChosenOption{size}}).
		WithItem(testkit.ItemOpts{Name: "Suporte feito na casa", Mode: catalog.ModeInHouse, LeadDays: 4}).
		Build(t)
}

// TestTrackingView_NoStockOrProductionFields: the client's tracking view of
// an order with a stock item and an in-house item has no key that names a
// stock state, a reservation, a stage, an assignee or a job, at any depth,
// and the contract's closed TrackingOrder schema and the DTO types have none
// either.
func TestTrackingView_NoStockOrProductionFields(t *testing.T) {
	t.Parallel()

	view := apporder.NewTrackingView(stockedOrder(t), "Alta RPM")
	raw, err := json.Marshal(dto.NewTrackingOrder(view))
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	if items, _ := decoded["items"].([]any); len(items) != 2 {
		t.Fatalf("the view has %d items, want the stock item and the in-house one: %s", len(items), raw)
	}
	walk(decoded, "tracking", func(path, key string, _ any) {
		for _, word := range stockWords {
			if strings.Contains(strings.ToLower(key), word) {
				t.Errorf("TrackingOrder has %q at %s", key, path)
			}
		}
	})
	// The values too: the splitting option's flag never becomes a word the
	// client reads.
	for _, word := range []string{"reservado", "sem estoque", "splitsStock"} {
		if strings.Contains(strings.ToLower(string(raw)), strings.ToLower(word)) {
			t.Errorf("the client's view says %q: %s", word, raw)
		}
	}

	for _, typ := range []reflect.Type{reflect.TypeFor[dto.TrackingOrder](), reflect.TypeFor[dto.TrackingItem](), reflect.TypeFor[dto.TrackingStep]()} {
		for i := range typ.NumField() {
			name := strings.ToLower(typ.Field(i).Name + " " + typ.Field(i).Tag.Get("json"))
			for _, word := range stockWords {
				if strings.Contains(name, word) {
					t.Errorf("%s has the field %s", typ.Name(), typ.Field(i).Name)
				}
			}
		}
	}

	doc, err := openapi3.NewLoader().LoadFromFile(specPath)
	if err != nil {
		t.Fatal(err)
	}
	schema := doc.Components.Schemas["TrackingOrder"]
	if schema == nil {
		t.Fatal("the contract has no TrackingOrder schema")
	}
	spec, err := json.Marshal(schema)
	if err != nil {
		t.Fatal(err)
	}
	var tree any
	if err := json.Unmarshal(spec, &tree); err != nil {
		t.Fatal(err)
	}
	walk(tree, "TrackingOrder", func(path, key string, val any) {
		props, ok := val.(map[string]any)
		if key != "properties" || !ok {
			return
		}
		for name := range props {
			for _, word := range stockWords {
				if strings.Contains(strings.ToLower(name), word) {
					t.Errorf("the contract's TrackingOrder has the property %q at %s", name, path)
				}
			}
		}
	})
}
