package catalog

import (
	"errors"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// onRequestItemInput is toOrderInput marked "Preço sob consulta", with the
// zero price the app layer sends for it.
func onRequestItemInput(t testing.TB) ItemInput {
	in := toOrderInput(t)
	in.Price = moneyOf(t, 0)
	in.PriceOnRequest = true
	return in
}

func TestNewItem_PriceOnRequest(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		cents      int64
		onRequest  bool
		wantFields map[string]string
	}{
		{"on request with no price", 0, true, nil},
		{"on request with a price", 100, true, map[string]string{"priceCents": msgPriceOnRequest}},
		{"on request with a negative price", -1, true, map[string]string{"priceCents": msgPriceOnRequest}},
		{"off with no price", 0, false, map[string]string{"priceCents": msgItemPrice}},
		{"off with a price", 100, false, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			in := toOrderInput(t)
			in.Price, in.PriceOnRequest = moneyOf(t, tt.cents), tt.onRequest
			it, err := NewItem(tenantID, itemID(1), in)
			if tt.wantFields != nil {
				wantFields(t, err, tt.wantFields)
				return
			}
			if err != nil {
				t.Fatalf("NewItem: %v", err)
			}
			if it.PriceOnRequest() != tt.onRequest || it.Price().Cents() != tt.cents {
				t.Errorf("item = (onRequest %v, price %v), want (%v, %d)", it.PriceOnRequest(), it.Price(), tt.onRequest, tt.cents)
			}
			if f := it.Facts(); f.PriceOnRequest != tt.onRequest {
				t.Errorf("Facts().PriceOnRequest = %v, want %v", f.PriceOnRequest, tt.onRequest)
			}
		})
	}
}

func TestItem_PriceOnRequest_HasNoMargin(t *testing.T) {
	t.Parallel()

	it := newItem(t, 1, onRequestItemInput(t))
	if it.Cost() == nil {
		t.Fatal("the item keeps its supplier's cost")
	}
	if m, ok := it.Margin(); ok {
		t.Errorf("Margin() = %v, true; want no margin for an item on request", m)
	}
	if it.Price().Currency() != "BRL" {
		t.Errorf("Price().Currency() = %q, want the store's", it.Price().Currency())
	}
}

func TestItem_PriceOnRequest_TurnsOnAndOff(t *testing.T) {
	t.Parallel()

	it := newItem(t, 1, toOrderInput(t))
	if err := it.Replace(onRequestItemInput(t)); err != nil {
		t.Fatalf("Replace on request: %v", err)
	}
	if !it.PriceOnRequest() || it.Price().Cents() != 0 {
		t.Fatalf("after Replace: onRequest %v, price %v", it.PriceOnRequest(), it.Price())
	}
	off := onRequestItemInput(t)
	off.PriceOnRequest = false
	wantFields(t, it.Edit(off.ItemDetails), map[string]string{"priceCents": msgItemPrice})
	if !it.PriceOnRequest() {
		t.Error("a refused edit changed the item")
	}
	if err := it.Edit(toOrderInput(t).ItemDetails); err != nil {
		t.Fatalf("Edit with a price: %v", err)
	}
	if it.PriceOnRequest() || it.Price().Cents() != 40000 {
		t.Errorf("after Edit: onRequest %v, price %v", it.PriceOnRequest(), it.Price())
	}
}

func TestRestoreItem_PriceOnRequest(t *testing.T) {
	t.Parallel()

	rec := ItemRecord{
		Tenant: tenantID, ID: itemID(1), Name: "Banco sob medida", Price: moneyOf(t, 0), PriceOnRequest: true,
		Sourcing: SourcingRecord{Mode: ModeInHouse, ProductionDays: 3}, Version: 2,
	}
	it, err := RestoreItem(rec)
	if err != nil {
		t.Fatalf("RestoreItem: %v", err)
	}
	if !it.PriceOnRequest() {
		t.Error("PriceOnRequest() = false, want true")
	}
	rec.Price = moneyOf(t, 500)
	if _, err := RestoreItem(rec); !errors.Is(err, ErrInvalidItem) {
		t.Errorf("a stored price with the flag: error = %v, want ErrInvalidItem", err)
	}
}

// onRequest returns lookup with item n marked on request.
func onRequest(t testing.TB, lookup ItemLookup, n byte) ItemLookup {
	f := lookup[itemID(n)]
	f.Price, f.PriceOnRequest = moneyOf(t, 0), true
	lookup[itemID(n)] = f
	return lookup
}

func TestNewKit_RefusesItemsOnRequest(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		item  byte
		field string
	}{
		{"a kit item", exhaust, "items[1].itemId"},
		{"an alternative", richSeat, "items[0].alternativeItemIds[1]"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, err := NewKit(tenantID, kitID(1), validKitInput(t), onRequest(t, validLookup(t), tt.item))
			wantFields(t, err, map[string]string{tt.field: msgKitItemOnRequest})
		})
	}
}

func TestNewKit_PriceOnRequest(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		cents      int64
		wantFields map[string]string
	}{
		{"with no price", 0, nil},
		{"with a price", 70000, map[string]string{"priceCents": msgPriceOnRequest}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			in := validKitInput(t)
			in.Price, in.PriceOnRequest = moneyOf(t, tt.cents), true
			k, err := NewKit(tenantID, kitID(1), in, validLookup(t))
			if tt.wantFields != nil {
				wantFields(t, err, tt.wantFields)
				return
			}
			if err != nil {
				t.Fatalf("NewKit: %v", err)
			}
			if !k.PriceOnRequest() || k.Price().Cents() != 0 {
				t.Errorf("kit = (onRequest %v, price %v)", k.PriceOnRequest(), k.Price())
			}
		})
	}
}

func TestKit_PriceOnRequest_HasNoPriceDiscountOrMargin(t *testing.T) {
	t.Parallel()

	in := validKitInput(t)
	in.Price, in.PriceOnRequest = moneyOf(t, 0), true
	lookup := validLookup(t)
	k := newKit(t, 1, in, lookup)

	if _, err := k.PriceWithSwaps(lookup, nil); !errors.Is(err, ErrPriceOnRequest) || !errors.Is(err, shared.ErrInvalid) {
		t.Errorf("PriceWithSwaps: error = %v, want ErrPriceOnRequest (400)", err)
	}
	if _, err := k.Discount(lookup); !errors.Is(err, ErrPriceOnRequest) {
		t.Errorf("Discount: error = %v, want ErrPriceOnRequest", err)
	}
	if m, ok, err := k.Margin(lookup); err != nil || ok {
		t.Errorf("Margin() = %v, %v, %v; want no margin", m, ok, err)
	}
	cost, err := k.Cost(lookup)
	if err != nil || cost == nil {
		t.Errorf("Cost() = %v, %v; want the items' cost", cost, err)
	}
	total, err := k.SingleItemsTotal(lookup)
	if err != nil || total.Cents() != 90000 {
		t.Errorf("SingleItemsTotal() = %v, %v; want R$ 900,00", total, err)
	}
}

func TestKit_PriceWithSwaps_RefusesAnAlternativeOnRequest(t *testing.T) {
	t.Parallel()

	k := newKit(t, 1, validKitInput(t), validLookup(t))
	// Marked on request after the kit was saved, by a write that raced it.
	lookup := onRequest(t, validLookup(t), cheapSeat)
	if _, err := k.PriceWithSwaps(lookup, []Swap{swapOf(seat, cheapSeat)}); !errors.Is(err, ErrPriceOnRequest) {
		t.Errorf("error = %v, want ErrPriceOnRequest", err)
	}
}

func TestRestoreKit_PriceOnRequest(t *testing.T) {
	t.Parallel()

	in := validKitInput(t)
	rec := KitRecord{
		Tenant: tenantID, ID: kitID(1), Name: in.Name, Price: moneyOf(t, 0), PriceOnRequest: true,
		SwapMode: SwapKeepDiscount, Items: in.Items, Version: 1,
	}
	// A kit item marked on request by a write that raced the kit's stays
	// readable, as an archived one does.
	k, err := RestoreKit(rec, onRequest(t, validLookup(t), exhaust))
	if err != nil {
		t.Fatalf("RestoreKit: %v", err)
	}
	if !k.PriceOnRequest() {
		t.Error("PriceOnRequest() = false, want true")
	}
	rec.PriceOnRequest = false
	if _, err := RestoreKit(rec, validLookup(t)); !errors.Is(err, ErrInvalidKit) {
		t.Errorf("a stored kit with no price and no flag: error = %v, want ErrInvalidKit", err)
	}
}
