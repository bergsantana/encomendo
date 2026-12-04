package fake

import (
	"context"
	"errors"
	"sync"

	appcharge "github.com/bergsantana/encomendo/backend/internal/app/charge"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/customer"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// OrderDocuments is an appcharge.OrderDocuments: the documents of store
// page orders by their tracking token, per store, as store_order_document
// answers them. It refuses any scope but the store page's.
type OrderDocuments struct {
	mu   sync.Mutex
	docs map[shared.TenantID]map[shared.SecretHash]customer.Document
}

var _ appcharge.OrderDocuments = (*OrderDocuments)(nil)

// NewOrderDocuments returns an empty reader.
func NewOrderDocuments() *OrderDocuments {
	return &OrderDocuments{docs: map[shared.TenantID]map[shared.SecretHash]customer.Document{}}
}

// Add gives the order of token in tenant the document doc (the zero
// Document for an order without one).
func (d *OrderDocuments) Add(tenant shared.TenantID, token shared.Secret, doc customer.Document) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.docs[tenant] == nil {
		d.docs[tenant] = map[shared.SecretHash]customer.Document{}
	}
	d.docs[tenant][token.Hash()] = doc
}

// OrderDocument implements appcharge.OrderDocuments.
func (d *OrderDocuments) OrderDocument(ctx context.Context, token shared.Secret) (customer.Document, bool, error) {
	scope := appshared.ScopeFrom(ctx)
	if !scope.Store || scope.TenantID.IsZero() {
		return customer.Document{}, false, errors.New("fake: store_order_document runs only in a store page scope (42501)")
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	doc := d.docs[scope.TenantID][token.Hash()]
	return doc, !doc.IsZero(), nil
}
