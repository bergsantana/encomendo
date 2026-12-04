package order_test

import (
	"encoding/json"
	"strings"
	"testing"

	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
)

// The "Remuneração por postagem" (ADR 0040) comes priced in by the shipping
// context: the client sees only the final frete, and the order keeps the fee
// inside its choice for the owner.

// sedexWithFee is a SEDEX of R$ 24,90 at Melhor Envio with 10% + R$ 2,00 on
// top: R$ 29,39, of which R$ 4,49 is the fee.
func sedexWithFee(t *testing.T) shipping.Option {
	t.Helper()
	o := (&harness{}).meOption(t, "3", shipping.CarrierCorreios, "SEDEX", 2_939, 2)
	o.Fee = brl(t, 449)
	return o
}

func TestStoreShippingQuote_NeverShowsThePostingFee(t *testing.T) {
	t.Parallel()
	sedex := sedexWithFee(t)
	h := storeShipHarness(t, sedex)
	v, err := h.svc.Storefront().ShippingQuote(h.page(), apporder.StoreShippingInput{Lines: h.cart(1), PostalCode: "69057-000"})
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Options) != 1 || v.Options[0].Price.Cents() != 2_939 {
		t.Fatalf("view = %+v, want the one option at its final price", v)
	}
	b, _ := json.Marshal(v)
	for _, leak := range []string{"Fee", "449", "fee"} {
		if strings.Contains(string(b), leak) {
			t.Errorf("the client's answer holds %q: %s", leak, b)
		}
	}
}

func TestPlace_KeepsThePostingFeeInTheChoice(t *testing.T) {
	t.Parallel()
	sedex := sedexWithFee(t)
	h := storeShipHarness(t, sedex)
	placed, err := h.svc.Storefront().Place(h.page(), h.deliveryIn(t, sedex.ID))
	if err != nil {
		t.Fatal(err)
	}
	if placed.Freight.Cents() != 2_939 {
		t.Fatalf("frete = %v, want R$ 29,39 with the fee", placed.Freight)
	}
	b, _ := json.Marshal(placed)
	if strings.Contains(string(b), "Fee") || strings.Contains(string(b), "449") {
		t.Errorf("the placed answer holds the fee: %s", b)
	}
	rec, ok := h.repo.Stored(h.store, h.orderNumbered(t, placed.Number))
	if !ok || rec.Terms.Shipping == nil || rec.Terms.Shipping.Option.Fee.Cents() != 449 || rec.Terms.Freight.Cents() != 2_939 {
		t.Errorf("stored terms = %+v", rec.Terms)
	}
	if rec.Terms.Handover != order.HandoverDelivery {
		t.Errorf("handover = %s", rec.Terms.Handover)
	}
}
