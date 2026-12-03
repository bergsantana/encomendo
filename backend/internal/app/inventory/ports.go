package inventory

import (
	"context"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/catalog"
	"github.com/bergsantana/encomendo/backend/internal/domain/inventory"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// UseCases is the driving port of Estoque, which the HTTP adapter calls
// (docs/plans/m6-code-design.md section 3.2). Every method checks its
// permission first and returns an error matching shared.ErrForbidden
// without it, then answers ErrStockDisabled when the store turned Estoque
// off (Today excepted: it answers no entries).
type UseCases interface {
	// Stock lists the stock items with what is on hand, reserved and
	// available, and, apart, the ones to revise ("Revise o estoque")
	// (order:read).
	Stock(ctx context.Context, f StockFilter) (StockView, error)
	// Movements lists a stock item's movements, newest first (order:read).
	Movements(ctx context.Context, id shared.StockItemID, p shared.PageRequest) (shared.Page[MovementView], error)
	// Entry adds units to the stock item of a catalog item and choices,
	// creating it the first time (inventory:adjust, Idempotency-Key). A
	// replay answers the stock item as it is now.
	Entry(ctx context.Context, in EntryInput) (StockItemView, error)
	// Adjust sets the on-hand quantity of one stock item, at the version
	// the caller read (inventory:adjust).
	Adjust(ctx context.Context, in AdjustInput) (StockItemView, error)
	// Count saves a Contagem: the counted quantities of many stock items,
	// each at the version the caller read, whole or not at all
	// (inventory:adjust, Idempotency-Key). A replay answers the stock items
	// the first save adjusted, as they are now.
	Count(ctx context.Context, in CountInput) (CountView, error)
	// SetMinimum sets the "Estoque mínimo" of one stock item, at the
	// version the caller read (inventory:adjust).
	SetMinimum(ctx context.Context, in MinimumInput) (StockItemView, error)
	// Today is Hoje's "Estoque baixo" (inventory:adjust); with Estoque off
	// it answers no entries.
	Today(ctx context.Context) (TodayView, error)
}

// ForOrders is what app/order holds stock through (adapter/inproc/
// stock_reserver.go translates app/order's StockReserver to it; ADR 0032).
// Every method joins the caller's transaction and acts for an order write:
// it needs order:write, never inventory:adjust. It works whether or not
// Estoque is on, because app/order decides what to ask and the holds that
// exist must end normally. Hold, Consume and WriteOff lock the stock items
// they touch in a fixed order, so two orders never hold the same unit and
// never deadlock; Available takes no lock. AvailableForStore is the store
// page's question instead: it needs a store page scope, not order:write
// (ADR 0033).
type ForOrders interface {
	// AvailableForStore reports, per request in order, whether its whole
	// quantity is available now, for the store page's "Pronta entrega": yes
	// or no, never a count, false with Estoque off or for an item not on the
	// page. Requests of the same stock item count together. Nothing is held
	// or locked.
	AvailableForStore(ctx context.Context, reqs []StockRequest) ([]bool, error)
	// Available reports, per request in order, whether its whole quantity
	// is available now, counting what the request's own order item already
	// holds as free for it; requests of the same stock item count
	// together. Nothing is held.
	Available(ctx context.Context, reqs []StockRequest) ([]bool, error)
	// Hold makes the order's active reservations exactly holds: a
	// reservation of an order item not in holds is released; one with the
	// same stock item and quantity is kept; any other is released and made
	// again, whole or not at all. It answers per hold, in order, whether it
	// is held. A request matches the stock item of its catalog item and
	// exactly its choices.
	Hold(ctx context.Context, order shared.OrderID, holds []StockRequest) ([]bool, error)
	// Consume turns the active reservations of items into consumption
	// movements, with ref the order number ("P-0231"). An item with no
	// active reservation of the order is skipped.
	Consume(ctx context.Context, order shared.OrderID, items []shared.OrderItemID, ref string) error
	// WriteOff writes one unit of the item's reservation off as defective,
	// with the note and ref, and reports whether the reservation still holds
	// whole; when it does not it was released. An item with no active
	// reservation of the order answers false and changes nothing.
	WriteOff(ctx context.Context, order shared.OrderID, item shared.OrderItemID, note, ref string) (bool, error)
}

// StockRequest is one order item's ask of the stock: its catalog item, the
// choices that split its stock (from the order's snapshot) and its
// quantity. It mirrors app/order's StockRequest; the inproc adapter
// translates.
type StockRequest struct {
	Item        shared.OrderItemID
	CatalogItem shared.ItemID
	Choices     []shared.ChoiceID
	Quantity    int
}

// ForPurchasing is what purchasing uses for restock lines and leftovers
// (adapter/inproc/purchasing_stock.go; ADR 0032). Every method joins the
// caller's transaction and needs purchase:write or receiving:write. Suggest
// and Accepts are answered whether or not Estoque is on; Item and Receive
// need it, so "Repor estoque" is refused while it is off (a restock line
// already in Compras keeps its own facts).
type ForPurchasing interface {
	// Item returns the facts purchasing shows and sends for a stock item,
	// ErrStockDisabled with Estoque off, or an error matching
	// inventory.ErrStockItemNotFound.
	Item(ctx context.Context, id shared.StockItemID) (PurchasingItem, error)
	// Suggest returns the quantity to restock: the minimum less what is
	// available, at least 1 (1 with no minimum).
	Suggest(ctx context.Context, id shared.StockItemID) (int, error)
	// Accepts reports whether a catalog item with choices may go into the
	// stock now: Estoque is on, the item is of origin Estoque and not
	// archived, and the choices fit its options that split the stock
	// (choices of the other options are ignored).
	Accepts(ctx context.Context, item shared.ItemID, choices []shared.ChoiceID) (bool, error)
	// Receive writes a receipt movement of in.Quantity units to the stock
	// item of in.CatalogItem and its splitting choices, creating the stock
	// item when it is new, and returns it. It returns ErrStockDisabled with
	// Estoque off, inventory.ErrNotStockItem for an item that is not of
	// origin Estoque or is archived, and inventory.ErrChoicesMismatch for
	// choices that do not fit.
	Receive(ctx context.Context, in ReceiveInput) (shared.StockItemID, error)
}

// Repository stores stock items, movements and reservations
// (adapter/postgres/inventory_repo.go; the fake in fake/ holds to the same
// contract, test/contract/inventoryports). Every method runs inside
// TxManager.WithinTx (else appshared.ErrNoTransaction), in the scope of
// tenant: a tenant other than the scope's is refused, as RLS would. Every
// stock table is staff only, so a scope without a staff user sees nothing
// and writes nothing, but for the store's own system scope (0029, ADR
// 0039): the worker holds a released order's stock, so StockItemOf, Levels,
// LockLevels, the active reservations and InsertReservation and
// UpdateReservation answer it too; everything else refuses it.
//
// Quantities are never stored: a level is the sum of a stock item's
// movements and of its active reservations. A stock item's version rises
// with every change to the item and with every InsertMovements that touches
// it (once per call, however many movements it writes for the item), so a
// count read earlier shows as stale. Reservations never raise it.
type Repository interface {
	// StockItem returns the stock item, or inventory.ErrStockItemNotFound.
	StockItem(ctx context.Context, tenant shared.TenantID, id shared.StockItemID) (*inventory.StockItem, error)
	// StockItemOf returns the stock item of a catalog item and choice key,
	// or inventory.ErrStockItemNotFound.
	StockItemOf(ctx context.Context, tenant shared.TenantID, item shared.ItemID, key inventory.ChoiceKey) (*inventory.StockItem, error)
	// StockItems returns every stock item of the store, ordered by catalog
	// item id and then choice key.
	StockItems(ctx context.Context, tenant shared.TenantID) ([]*inventory.StockItem, error)
	// StockItemsByID returns the stock items of ids that exist, in the
	// order of ids, each once.
	StockItemsByID(ctx context.Context, tenant shared.TenantID, ids []shared.StockItemID) ([]*inventory.StockItem, error)
	// InsertStockItem stores a new stock item (version 1). It returns
	// ErrStockItemTaken, storing nothing, when its catalog item and key
	// already have one or its id is taken, and shared.ErrInvalid for a
	// catalog item the store does not have.
	InsertStockItem(ctx context.Context, s *inventory.StockItem) error
	// UpdateStockItem stores what changes on a stock item: its minimum. The
	// stored version must be s.Version(), else it returns
	// shared.ErrVersionConflict; the next version is stored. It returns
	// inventory.ErrStockItemNotFound for an unknown id.
	UpdateStockItem(ctx context.Context, s *inventory.StockItem) error
	// Levels returns each stock item's level as it is now, with no lock.
	// An id the store does not have is left out.
	Levels(ctx context.Context, tenant shared.TenantID, ids []shared.StockItemID) (map[shared.StockItemID]inventory.Level, error)
	// LockLevels is Levels that locks the stock items until the
	// transaction ends, in id order so two callers never deadlock. A stock
	// item read after it in the same transaction is stable.
	LockLevels(ctx context.Context, tenant shared.TenantID, ids []shared.StockItemID) (map[shared.StockItemID]inventory.Level, error)
	// InsertMovements stores movements of one store, all or none, and
	// raises the version of each stock item they touch. It returns
	// shared.ErrConflict when an id is taken and
	// inventory.ErrStockItemNotFound for a stock item the store does not
	// have.
	InsertMovements(ctx context.Context, tenant shared.TenantID, ms []inventory.Movement) error
	// Movements returns one page of a stock item's movements, newest
	// first (ties by id, newest first). A cursor the repository did not
	// issue is a *shared.ValidationError on "cursor".
	Movements(ctx context.Context, tenant shared.TenantID, id shared.StockItemID, p shared.PageRequest) (shared.Page[inventory.Movement], error)
	// MovementsOfCount returns the movements a Contagem wrote, in the order
	// they were written; none for an id that wrote nothing.
	MovementsOfCount(ctx context.Context, tenant shared.TenantID, count shared.ID) ([]inventory.Movement, error)
	// ActiveReservationsOfOrder returns the active reservations of an
	// order's items, in the order they were made.
	ActiveReservationsOfOrder(ctx context.Context, tenant shared.TenantID, order shared.OrderID) ([]*inventory.Reservation, error)
	// ActiveReservationsOfItems returns the active reservations of the
	// order items in items; an item with none is left out.
	ActiveReservationsOfItems(ctx context.Context, tenant shared.TenantID, items []shared.OrderItemID) ([]*inventory.Reservation, error)
	// InsertReservation stores a new active reservation. It returns
	// ErrReservationTaken, storing nothing, when its order item already has
	// an active one, and another shared.ErrConflict when the id is taken.
	InsertReservation(ctx context.Context, r *inventory.Reservation) error
	// UpdateReservation stores the closing of a reservation: its state and
	// closing time. It returns inventory.ErrReservationClosed when the
	// stored one is no longer active, and shared.ErrNotFound for an
	// unknown id.
	UpdateReservation(ctx context.Context, r *inventory.Reservation) error
	// StaffNames returns the names of the users in ids who are members of
	// tenant; any other id is left out (never a read of users by id alone).
	StaffNames(ctx context.Context, tenant shared.TenantID, ids []shared.UserID) (map[shared.UserID]string, error)
	// StoreAvailable answers, in a store page scope, whether quantity units
	// (1 to 99) of the stock item of item and key are available now, through
	// store_stock_available: false unless Estoque is on and item is
	// published, not archived and of origin Estoque. It is the only stock
	// read a store page scope has: the stock tables are staff-only, so the
	// answer is a yes or no, never a count (ADR 0033).
	StoreAvailable(ctx context.Context, item shared.ItemID, key inventory.ChoiceKey, quantity int) (bool, error)
}

// Catalog reads the catalog items stock needs (inproc over app/catalog).
type Catalog interface {
	// Items returns the items of ids the store has, by id, archived ones
	// included; an id it does not have is left out.
	Items(ctx context.Context, ids []shared.ItemID) (map[shared.ItemID]CatalogItem, error)
}

// CatalogItem is a catalog item as stock needs it.
type CatalogItem struct {
	ID       shared.ItemID
	Name     string
	Mode     catalog.SourcingMode
	Archived bool
	Options  []CatalogOption
	// Supplier and SupplierName are the item's main supplier, zero and ""
	// when it has none.
	Supplier     shared.SupplierID
	SupplierName string
}

// CatalogOption is a customization option, with the flag "Separa o
// estoque" (ADR 0032).
type CatalogOption struct {
	ID          shared.OptionID
	Name        string
	SplitsStock bool
	Choices     []CatalogChoice
}

// CatalogChoice is one choice of an option, as the client reads it.
type CatalogChoice struct {
	ID    shared.ChoiceID
	Label string
}

// Store gives the store's facts stock needs (inproc over tenancy and the
// clock).
type Store interface {
	// StockEnabled is "Usar Estoque".
	StockEnabled(ctx context.Context) (bool, error)
	// Today returns the store's current day in its time zone.
	Today(ctx context.Context) (shared.CivilDate, error)
	// Location returns the store's time zone, to turn an instant into the
	// day it fell on in the store.
	Location(ctx context.Context) (*time.Location, error)
}
