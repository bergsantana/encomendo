package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/middleware"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/tenancy"
)

// StoreResolver implements middleware.StoreResolver over
// Tenants.TenantBySlugForStore: the lookup of a store page host's store,
// which runs before any store is known, so in a transaction whose scope is
// empty (ADR 0033). middleware.CachedStores wraps it.
type StoreResolver struct {
	tx      appshared.TxManager
	tenants *Tenants
}

var _ middleware.StoreResolver = (*StoreResolver)(nil)

// NewStoreResolver returns the resolver over tx and tenants.
func NewStoreResolver(tx appshared.TxManager, tenants *Tenants) *StoreResolver {
	return &StoreResolver{tx: tx, tenants: tenants}
}

// Resolve returns the store with slug, suspended, unpaid or not, or an
// error matching shared.ErrNotFound. An unpaid store is served like an
// active one: its page stays published, and whether it takes orders is
// read live from its status by the store functions on every request
// (store_payment_settings, store_takes_online; ADR 0049 C5), never from
// this cached answer.
func (r *StoreResolver) Resolve(ctx context.Context, slug tenancy.Slug) (middleware.StoreRef, error) {
	var out middleware.StoreRef
	err := r.tx.WithinTx(ctx, func(ctx context.Context) error {
		st, err := r.tenants.TenantBySlugForStore(ctx, slug.String())
		if err != nil {
			return err
		}
		out = middleware.StoreRef{Tenant: st.ID, Suspended: st.Status == tenancy.StatusSuspended}
		return nil
	})
	if err != nil {
		return middleware.StoreRef{}, fmt.Errorf("resolve store %q: %w", slug.String(), err)
	}
	if out.Tenant.IsZero() {
		return middleware.StoreRef{}, errors.New("postgres: the store lookup answered no store and no error")
	}
	return out, nil
}
