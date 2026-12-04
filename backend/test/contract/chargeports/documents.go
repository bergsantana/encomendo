package chargeports

import (
	"context"
	"testing"

	appcharge "github.com/bergsantana/encomendo/backend/internal/app/charge"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	domcustomer "github.com/bergsantana/encomendo/backend/internal/domain/customer"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// DocumentsHarness is an appcharge.OrderDocuments with what its suite needs.
type DocumentsHarness struct {
	Documents appcharge.OrderDocuments
	Tx        appshared.TxManager
	// NewStore returns a store and a staff user of it.
	NewStore func(t *testing.T) Store
	// NewStoreOrder places a store page order of tenant keeping doc (the
	// zero Document for one made before ADR 0042) and returns its token.
	NewStoreOrder func(t *testing.T, tenant shared.TenantID, doc domcustomer.Document) shared.Secret
}

// RunOrderDocumentsContract checks OrderDocuments (ADR 0042): the order's
// own document by its token, nothing for an order without one, an unknown
// token or another store's, and a refusal outside the store page.
func RunOrderDocumentsContract(t *testing.T, newHarness func(t *testing.T) DocumentsHarness) {
	t.Run("an order gives its document back", func(t *testing.T) { documentsBack(t, newHarness(t)) })
	t.Run("no document, no order, another store: nothing", func(t *testing.T) { documentsNone(t, newHarness(t)) })
	t.Run("a scope other than the store page is refused", func(t *testing.T) { documentsScope(t, newHarness(t)) })
}

func (h DocumentsHarness) read(s appshared.Scope, token shared.Secret) (domcustomer.Document, bool, error) {
	var doc domcustomer.Document
	var ok bool
	err := h.Tx.WithinTx(appshared.WithScope(context.Background(), s), func(ctx context.Context) error {
		var err error
		doc, ok, err = h.Documents.OrderDocument(ctx, token)
		return err
	})
	return doc, ok, err
}

func pageOf(tenant shared.TenantID) appshared.Scope {
	return appshared.Scope{TenantID: tenant, Store: true}
}

func documentOf(t *testing.T, kind, value string) domcustomer.Document {
	t.Helper()
	d, err := domcustomer.ParseDocument("document", kind, value)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func documentsBack(t *testing.T, h DocumentsHarness) {
	s := h.NewStore(t)
	want := documentOf(t, "cnpj", "12.ABC.345/01DE-35")
	token := h.NewStoreOrder(t, s.Tenant, want)
	got, ok, err := h.read(pageOf(s.Tenant), token)
	if err != nil || !ok || !got.Equal(want) {
		t.Fatalf("OrderDocument = %s %s, %v, %v; want the order's CNPJ", got.Kind(), got.Masked(), ok, err)
	}
}

func documentsNone(t *testing.T, h DocumentsHarness) {
	a, b := h.NewStore(t), h.NewStore(t)
	bare := h.NewStoreOrder(t, a.Tenant, domcustomer.Document{})
	if _, ok, err := h.read(pageOf(a.Tenant), bare); err != nil || ok {
		t.Errorf("an order without one: %v, %v", ok, err)
	}
	var unknown shared.Secret
	unknown[0] = 7
	if _, ok, err := h.read(pageOf(a.Tenant), unknown); err != nil || ok {
		t.Errorf("an unknown token: %v, %v", ok, err)
	}
	theirs := h.NewStoreOrder(t, b.Tenant, documentOf(t, "cpf", "52998224725"))
	if _, ok, err := h.read(pageOf(a.Tenant), theirs); err != nil || ok {
		t.Errorf("another store's order: %v, %v", ok, err)
	}
}

func documentsScope(t *testing.T, h DocumentsHarness) {
	s := h.NewStore(t)
	token := h.NewStoreOrder(t, s.Tenant, documentOf(t, "cpf", "52998224725"))
	if _, _, err := h.read(appshared.Scope{TenantID: s.Tenant, UserID: s.User}, token); err == nil {
		t.Error("a staff scope read the document through the store page's port")
	}
}
