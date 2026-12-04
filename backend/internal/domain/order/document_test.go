package order_test

import (
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/testkit"
)

// The order keeps its own copy of the client's document (ADR 0042), through
// its record and back.
func TestOrder_KeepsItsDocumentThroughTheRecord(t *testing.T) {
	t.Parallel()
	o := testkit.NewOrder().WithItems(1).FromStore().WithDocument(t, "cnpj", "12.ABC.345/01DE-35", true).Build(t)
	if o.Document().Reveal() != "12ABC34501DE35" || !o.DocumentDiffers() {
		t.Fatalf("document = %s, differs = %v", o.Document().Masked(), o.DocumentDiffers())
	}
	back, err := order.Restore(o.Record(), o.Workflow())
	if err != nil {
		t.Fatal(err)
	}
	if !back.Document().Equal(o.Document()) || !back.DocumentDiffers() {
		t.Errorf("restored document = %s, differs = %v", back.Document().Masked(), back.DocumentDiffers())
	}
}

// An order made before ADR 0042, or a quote, has none, and no mark.
func TestOrder_WithoutDocumentHasNoMark(t *testing.T) {
	t.Parallel()
	o := testkit.NewOrder().WithItems(1).Build(t)
	if !o.Document().IsZero() || o.DocumentDiffers() {
		t.Fatal("an order without a document has one")
	}
	r := o.Record()
	r.DocumentDiffers = true // a broken row: a mark without a document
	back, err := order.Restore(r, o.Workflow())
	if err != nil {
		t.Fatal(err)
	}
	if back.DocumentDiffers() {
		t.Error("a mark without a document survived Restore")
	}
}
