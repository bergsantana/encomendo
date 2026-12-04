package inproc

import (
	"context"
	"errors"

	"github.com/bergsantana/encomendo/backend/internal/domain/customer"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// StoreCustomers is what OrderCustomers needs to find or make the customer of
// a store page order: *postgres.Customers.ForStoreOrder, which calls the
// store_customer function in a store page scope (ADR 0033). It is declared
// here so inproc never imports an adapter; cmd/api passes the repository.
type StoreCustomers interface {
	ForStoreOrder(ctx context.Context, phone, name string, doc customer.Document) (shared.CustomerID, bool, error)
}

// errNoStoreCustomers is what ForStoreOrder answers on an OrderCustomers
// built without WithStoreCustomers: a wiring bug, so it is no domain error
// and answers 500.
var errNoStoreCustomers = errors.New("inproc: the order's customer port has no store page customers")

// WithStoreCustomers returns c with store as the finder of store page
// customers. The staff methods (Get, FindOrCreate, AddAddress) keep going
// through app/customer: a store page scope has no customer:read.
func (c *OrderCustomers) WithStoreCustomers(store StoreCustomers) *OrderCustomers {
	out := *c
	out.store = store
	return &out
}

// ForStoreOrder implements apporder.Customers for the store page. It does
// not go through app/customer: the store page has no user and the customer
// tables are staff-only (0021), so the store_customer function is the only
// way in. It returns the id of the store's customer with phone, or of a new
// one named name, and nothing else of the customer; doc goes to a customer
// without one, and differs says the customer keeps another (ADR 0042).
func (c *OrderCustomers) ForStoreOrder(ctx context.Context, phone, name string, doc customer.Document) (shared.CustomerID, bool, error) {
	if c.store == nil {
		return shared.CustomerID{}, false, errNoStoreCustomers
	}
	return c.store.ForStoreOrder(ctx, phone, name, doc)
}
