package order_test

import (
	"errors"
	"testing"

	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	"github.com/bergsantana/encomendo/backend/internal/app/order/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/catalog"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/testkit"
)

// wantOnRequestRefusal fails unless err is the catalog's refusal of line 0
// on request, passed through unchanged (ADR 0037).
func wantOnRequestRefusal(t *testing.T, what string, err error) {
	t.Helper()
	var ve *shared.ValidationError
	if !errors.As(err, &ve) || len(ve.Fields) != 1 || ve.Fields[0].Field != "lines[0]" || ve.Fields[0].Message != fake.MsgPriceOnRequest {
		t.Errorf("%s: error = %v, want the line's \"Preço sob consulta\" refusal", what, err)
	}
}

func TestOrders_RefuseLinesOnRequest(t *testing.T) {
	t.Parallel()
	h := storeHarness(t)
	item := shared.ItemID(h.ids.NewID())
	h.catalog.AddItem(fake.CatalogItem{ID: item, Name: "Banco sob medida", Mode: catalog.ModeInHouse, LeadDays: 5, Published: true, PriceOnRequest: true})
	kit := shared.KitID(h.ids.NewID())
	h.catalog.AddKit(fake.CatalogKit{ID: kit, Name: "Kit sob medida", Items: map[shared.ItemID]int{h.banco: 1}, Order: []shared.ItemID{h.banco}, Published: true, PriceOnRequest: true})

	for name, line := range map[string]apporder.LineRequest{"item": {Item: item, Quantity: 1}, "kit": {Kit: kit}} {
		lines := []apporder.LineRequest{line}
		_, err := h.svc.Create(h.staff(t), apporder.CreateInput{Customer: h.joao.ID, Lines: lines, Idempotency: h.key()})
		wantOnRequestRefusal(t, name+": staff order", err)
		_, err = h.svc.Storefront().Quote(h.page(), apporder.StoreQuoteInput{Lines: lines, Handover: order.HandoverPickup})
		wantOnRequestRefusal(t, name+": store quote", err)
		_, err = h.svc.Storefront().Place(h.page(), apporder.StorePlaceInput{
			Lines: lines, Handover: order.HandoverPickup, Contact: apporder.ContactInput{Document: typedCPF, Name: "Ana", Phone: "5592988887777"},
			Expected: apporder.ExpectedQuote{TotalCents: 1, ReadyBy: testkit.Date(t, "2026-12-11")}, Idempotency: h.key(),
		})
		wantOnRequestRefusal(t, name+": store order", err)
	}
	if len(h.events.Names()) != 0 {
		t.Errorf("a refused order published %v", h.events.Names())
	}
}
