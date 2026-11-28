package inproc

import (
	"context"
	"fmt"
	"time"

	appinventory "github.com/bergsantana/encomendo/backend/internal/app/inventory"
	appproduction "github.com/bergsantana/encomendo/backend/internal/app/production"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// InventoryStore implements appinventory.Store over the store's settings and
// the clock: whether "Usar Estoque" is on, and the store's day in its time
// zone (ADR 0032).
type InventoryStore struct {
	tenancy storeDefaults
	clock   appshared.Clock
}

var _ appinventory.Store = (*InventoryStore)(nil)

// NewInventoryStore returns the adapter over t and clock.
func NewInventoryStore(t storeDefaults, clock appshared.Clock) *InventoryStore {
	return &InventoryStore{tenancy: t, clock: clock}
}

// StockEnabled implements appinventory.Store.
func (a *InventoryStore) StockEnabled(ctx context.Context) (bool, error) {
	v, err := a.tenancy.StoreDefaults(ctx)
	if err != nil {
		return false, err
	}
	return v.StockEnabled, nil
}

// Today implements appinventory.Store.
func (a *InventoryStore) Today(ctx context.Context) (shared.CivilDate, error) {
	loc, err := a.Location(ctx)
	if err != nil {
		return shared.CivilDate{}, err
	}
	return shared.DateOf(a.clock.Now(), loc), nil
}

// Location implements appinventory.Store.
func (a *InventoryStore) Location(ctx context.Context) (*time.Location, error) {
	v, err := a.tenancy.StoreDefaults(ctx)
	if err != nil {
		return nil, err
	}
	loc, err := v.TimeZone.Location()
	if err != nil {
		return nil, fmt.Errorf("store time zone %q: %w", v.TimeZone, err)
	}
	return loc, nil
}

// ProductionStore implements appproduction.Store over the store's settings:
// whether "Usar Produção própria" is on.
type ProductionStore struct{ tenancy storeDefaults }

var _ appproduction.Store = (*ProductionStore)(nil)

// NewProductionStore returns the adapter over t.
func NewProductionStore(t storeDefaults) *ProductionStore { return &ProductionStore{tenancy: t} }

// ProductionEnabled implements appproduction.Store.
func (a *ProductionStore) ProductionEnabled(ctx context.Context) (bool, error) {
	v, err := a.tenancy.StoreDefaults(ctx)
	if err != nil {
		return false, err
	}
	return v.ProductionEnabled, nil
}
