package customerports

import (
	"context"
	"testing"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// StoreCustomers is what the store page asks of the customers: the one
// method apporder.Customers has for a store page scope, which Postgres
// answers through store_customer (ADR 0033).
type StoreCustomers interface {
	ForStoreOrder(ctx context.Context, phone, name string) (shared.CustomerID, error)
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
	// one, and returns its id.
	AddStaffCustomer func(t *testing.T, tenant shared.TenantID, phone, name string) shared.CustomerID
}

// RunStoreCustomerContract checks ForStoreOrder: a phone finds the store's
// customer and never renames it, another store keeps its own, and the bad
// input and wrong scopes store_customer refuses.
func RunStoreCustomerContract(t *testing.T, newHarness func(t *testing.T) StoreHarness) {
	t.Run("a phone finds the store's customer and keeps its name", func(t *testing.T) { storeKeepsName(t, newHarness(t)) })
	t.Run("another store with the phone has its own customer", func(t *testing.T) { storeOwnCustomer(t, newHarness(t)) })
	t.Run("a customer the team registered is found, its name kept, in its store only", func(t *testing.T) { storeStaffCustomer(t, newHarness(t)) })
	t.Run("bad input and scopes other than the store page fail", func(t *testing.T) { storeRefusals(t, newHarness(t)) })
}

func (h StoreHarness) forOrder(s appshared.Scope, phone, name string) (shared.CustomerID, error) {
	var id shared.CustomerID
	err := h.Tx.WithinTx(appshared.WithScope(context.Background(), s), func(ctx context.Context) error {
		var err error
		id, err = h.Customers.ForStoreOrder(ctx, phone, name)
		return err
	})
	return id, err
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
	staff := h.AddStaffCustomer(t, a, phone, "João da Oficina")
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
}
