package postgres

import (
	"context"
	"errors"
	"time"

	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/inventory"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// errStoreStep711 is what the store page and client area repository
// methods answer until step 7.11 implements them over 0021's store
// functions and client views. Only those new methods return it; no staff
// method changed.
var errStoreStep711 = errors.New("postgres: the store page and client area queries land in step 7.11")

// InsertFromStore implements apporder.Repository (step 7.11).
func (*Orders) InsertFromStore(context.Context, *order.Order) error { return errStoreStep711 }

// StoreStartedUnits implements apporder.Repository (step 7.11).
func (*Orders) StoreStartedUnits(context.Context, shared.CivilDate, shared.CivilDate) (int, error) {
	return 0, errStoreStep711
}

// ClientByToken implements apporder.Repository (step 7.11).
func (*Orders) ClientByToken(context.Context, shared.Secret) (apporder.ClientOrderRecord, error) {
	return apporder.ClientOrderRecord{}, errStoreStep711
}

// ClientOrders implements apporder.Repository (step 7.11).
func (*Orders) ClientOrders(context.Context, shared.PageRequest) (shared.Page[apporder.ClientOrderRecord], error) {
	return shared.Page[apporder.ClientOrderRecord]{}, errStoreStep711
}

// ClientOrder implements apporder.Repository (step 7.11).
func (*Orders) ClientOrder(context.Context, shared.OrderID) (apporder.ClientOrderRecord, error) {
	return apporder.ClientOrderRecord{}, errStoreStep711
}

// Claim implements apporder.Repository (step 7.11).
func (*Orders) Claim(context.Context, shared.Secret, shared.ClientAccountID, time.Time) (apporder.ClaimOutcome, error) {
	return "", errStoreStep711
}

// UnlinkClient implements apporder.Repository (step 7.11).
func (*Orders) UnlinkClient(context.Context, shared.OrderID, shared.ClientAccountID) (bool, error) {
	return false, errStoreStep711
}

// StoreAvailable implements appinventory.Repository (step 7.11).
func (*Inventory) StoreAvailable(context.Context, shared.ItemID, inventory.ChoiceKey, int) (bool, error) {
	return false, errStoreStep711
}
