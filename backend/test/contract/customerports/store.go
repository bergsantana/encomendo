package customerports

import (
	"context"
	"testing"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/customer"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// StoreCustomers is what the store page asks of the customers: the one
// method apporder.Customers has for a store page scope, which Postgres
// answers through store_customer (ADR 0033).
type StoreCustomers interface {
	ForStoreOrder(ctx context.Context, phone, name string, doc customer.Document) (shared.CustomerID, bool, error)
}

// StoreHarness is a StoreCustomers with what its suite needs.
type StoreHarness struct {
	Customers StoreCustomers
	Tx        appshared.TxManager
	// NewTenant returns a new store.
	NewTenant func(t *testing.T) shared.TenantID
	// NameOf returns the stored name of the customer, read past RLS, and
	// whether it exists in tenant.
	NameOf func(t *testing.T, tenant shared.TenantID, id shared.CustomerID) (string, bool)
	// NewUser returns a staff user of the store, for a staff scope.
	NewUser func(t *testing.T, tenant shared.TenantID) shared.UserID
	// AddStaffCustomer stores a customer of tenant as the team registers
	// one, with doc (the zero Document for one saved before ADR 0042), and
	// returns its id.
	AddStaffCustomer func(t *testing.T, tenant shared.TenantID, phone, name string, doc customer.Document) shared.CustomerID
	// DocumentOf returns the customer's stored document, read past RLS and
	// opened; the zero Document for none.
	DocumentOf func(t *testing.T, tenant shared.TenantID, id shared.CustomerID) customer.Document
}

// RunStoreCustomerContract checks ForStoreOrder: a phone finds the store's
// customer and never renames it, another store keeps its own, and the bad
// input and wrong scopes store_customer refuses.
func RunStoreCustomerContract(t *testing.T, newHarness func(t *testing.T) StoreHarness) {
	t.Run("a phone finds the store's customer and keeps its name", func(t *testing.T) { storeKeepsName(t, newHarness(t)) })
	t.Run("another store with the phone has its own customer", func(t *testing.T) { storeOwnCustomer(t, newHarness(t)) })
	t.Run("a customer the team registered is found, its name kept, in its store only", func(t *testing.T) { storeStaffCustomer(t, newHarness(t)) })
	t.Run("bad input and scopes other than the store page fail", func(t *testing.T) { storeRefusals(t, newHarness(t)) })
	t.Run("the first document is kept and a different one is reported", func(t *testing.T) { storeDocumentKept(t, newHarness(t)) })
	t.Run("only a customer the order creates gets its document", func(t *testing.T) { storeDocumentFilled(t, newHarness(t)) })
}

// Two valid documents of the suite (ADR 0042).
var (
	docCPF  = mustDocument("cpf", "529.982.247-25")
	docCNPJ = mustDocument("cnpj", "12.ABC.345/01DE-35")
)

func mustDocument(kind, value string) customer.Document {
	d, err := customer.ParseDocument("document", kind, value)
	if err != nil {
		panic(err)
	}
	return d
}

func (h StoreHarness) forOrder(s appshared.Scope, phone, name string) (shared.CustomerID, error) {
	id, _, err := h.forOrderDoc(s, phone, name, docCPF)
	return id, err
}

func (h StoreHarness) forOrderDoc(s appshared.Scope, phone, name string, doc customer.Document) (shared.CustomerID, bool, error) {
	var id shared.CustomerID
	var differs bool
	err := h.Tx.WithinTx(appshared.WithScope(context.Background(), s), func(ctx context.Context) error {
		var err error
		id, differs, err = h.Customers.ForStoreOrder(ctx, phone, name, doc)
		return err
	})
	return id, differs, err
}

func storePage(tenant shared.TenantID) appshared.Scope {
	return appshared.Scope{TenantID: tenant, Store: true}
}

func storeKeepsName(t *testing.T, h StoreHarness) {
	tenant := h.NewTenant(t)
	phone := newPhone()
	first, err := h.forOrder(storePage(tenant), phone, "Maria Souza")
	if err != nil {
		t.Fatal(err)
	}
	again, err := h.forOrder(storePage(tenant), phone, "Outro Nome")
	if err != nil || again != first {
		t.Fatalf("the same phone: %v (%v), want the first customer %v", again, err, first)
	}
	if name, ok := h.NameOf(t, tenant, first); !ok || name != "Maria Souza" {
		t.Errorf("stored name = %q (%v), want the first order's, unchanged", name, ok)
	}
	other, err := h.forOrder(storePage(tenant), newPhone(), "João Lima")
	if err != nil || other == first || other.IsZero() {
		t.Errorf("another phone: %v (%v), want a new customer", other, err)
	}
}

func storeOwnCustomer(t *testing.T, h StoreHarness) {
	a, b := h.NewTenant(t), h.NewTenant(t)
	phone := newPhone()
	inA, err := h.forOrder(storePage(a), phone, "Maria Souza")
	if err != nil {
		t.Fatal(err)
	}
	inB, err := h.forOrder(storePage(b), phone, "Maria B")
	if err != nil || inB == inA {
		t.Fatalf("store B: %v (%v), want its own customer", inB, err)
	}
	if _, ok := h.NameOf(t, a, inB); ok {
		t.Error("store B's customer is in store A")
	}
}

func storeStaffCustomer(t *testing.T, h StoreHarness) {
	a, b := h.NewTenant(t), h.NewTenant(t)
	phone := newPhone()
	staff := h.AddStaffCustomer(t, a, phone, "João da Oficina", docCPF)
	got, err := h.forOrder(storePage(a), phone, "Outro Nome")
	if err != nil || got != staff {
		t.Fatalf("the team's customer: %v (%v), want %v", got, err, staff)
	}
	if name, _ := h.NameOf(t, a, staff); name != "João da Oficina" {
		t.Errorf("stored name = %q, want the team's, unchanged", name)
	}
	if inB, err := h.forOrder(storePage(b), phone, "Maria"); err != nil || inB == staff {
		t.Errorf("another store with the phone: %v (%v), want its own customer", inB, err)
	}
}

func storeRefusals(t *testing.T, h StoreHarness) {
	tenant := h.NewTenant(t)
	for name, c := range map[string]struct {
		scope       appshared.Scope
		phone, name string
	}{
		"a staff scope":        {appshared.Scope{TenantID: tenant, UserID: h.NewUser(t, tenant)}, newPhone(), "Maria"},
		"a scope with no mark": {appshared.Scope{TenantID: tenant}, newPhone(), "Maria"},
		"a bad phone":          {storePage(tenant), "92999990000", "Maria"},
		"no name":              {storePage(tenant), newPhone(), ""},
		"an untrimmed name":    {storePage(tenant), newPhone(), " Maria"},
	} {
		if _, err := h.forOrder(c.scope, c.phone, c.name); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	if _, _, err := h.forOrderDoc(storePage(tenant), newPhone(), "Maria", customer.Document{}); err == nil {
		t.Error("no document: no error")
	}
}

// A store page order never changes the document of a customer it did not
// create: a visitor may type anyone's phone (ADR 0042). It only says the
// order's differs.
func storeDocumentKept(t *testing.T, h StoreHarness) {
	tenant := h.NewTenant(t)
	phone := newPhone()
	id, differs, err := h.forOrderDoc(storePage(tenant), phone, "Maria Souza", docCPF)
	if err != nil || differs {
		t.Fatalf("first order: differs %v, %v", differs, err)
	}
	if got := h.DocumentOf(t, tenant, id); !got.Equal(docCPF) {
		t.Fatalf("stored document = %s %s, want the first order's", got.Kind(), got.Masked())
	}
	if _, differs, err := h.forOrderDoc(storePage(tenant), phone, "Maria Souza", docCNPJ); err != nil || !differs {
		t.Errorf("another document: differs %v, %v; want true", differs, err)
	}
	if got := h.DocumentOf(t, tenant, id); !got.Equal(docCPF) {
		t.Errorf("after another document the customer holds %s %s, want the first, unchanged", got.Kind(), got.Masked())
	}
	if _, differs, err := h.forOrderDoc(storePage(tenant), phone, "Maria Souza", docCPF); err != nil || differs {
		t.Errorf("the same document again: differs %v, %v; want false", differs, err)
	}
}

// A customer that existed before the order, even one without a document,
// keeps none: anyone who knows its phone could otherwise set it (ADR 0042).
// The order's document differs from the customer's missing one.
func storeDocumentFilled(t *testing.T, h StoreHarness) {
	a := h.NewTenant(t)
	phone := newPhone()
	bare := h.AddStaffCustomer(t, a, phone, "Sem Documento", customer.Document{})
	id, differs, err := h.forOrderDoc(storePage(a), phone, "Outro Nome", docCNPJ)
	if err != nil || id != bare || !differs {
		t.Fatalf("the team's customer without one: %v, differs %v, %v; want the same customer, differs", id, differs, err)
	}
	if got := h.DocumentOf(t, a, bare); !got.IsZero() {
		t.Errorf("a store page order gave an existing customer the document %s %s", got.Kind(), got.Masked())
	}
	fresh, differs, err := h.forOrderDoc(storePage(a), newPhone(), "Nova Cliente", docCNPJ)
	if err != nil || differs || !h.DocumentOf(t, a, fresh).Equal(docCNPJ) {
		t.Errorf("a brand-new customer: differs %v, %v, document %s; want it filled", differs, err, h.DocumentOf(t, a, fresh).Masked())
	}
	withDoc := h.AddStaffCustomer(t, a, newPhone(), "Com Documento", docCPF)
	if got := h.DocumentOf(t, a, withDoc); !got.Equal(docCPF) {
		t.Errorf("the team's document = %s %s", got.Kind(), got.Masked())
	}
}
