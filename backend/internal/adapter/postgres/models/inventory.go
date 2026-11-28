package models

import (
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/bergsantana/encomendo/backend/internal/domain/inventory"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// StockItemColumns reads a stock_items row into StockItem. choice_ids is
// read as a comma list, which the uuid[] column's own text form is not.
const StockItemColumns = "tenant_id, id, catalog_item_id, choice_key, array_to_string(choice_ids, ',') AS choice_ids, min_quantity, version"

// StockItem maps stock_items (0017). created_at and updated_at are left to
// their defaults.
type StockItem struct {
	TenantID      string `gorm:"column:tenant_id"`
	ID            string `gorm:"column:id;primaryKey"`
	CatalogItemID string `gorm:"column:catalog_item_id"`
	ChoiceKey     string `gorm:"column:choice_key"`
	// ChoiceIDs is the sorted choice ids, comma separated; see
	// StockItemColumns and Insert.
	ChoiceIDs   string `gorm:"column:choice_ids"`
	MinQuantity *int   `gorm:"column:min_quantity"`
	Version     int    `gorm:"column:version"`
}

// TableName returns stock_items.
func (StockItem) TableName() string { return "stock_items" }

// StockItemFromDomain returns the row of s.
func StockItemFromDomain(s *inventory.StockItem) StockItem {
	rec := s.Record()
	ids := make([]string, len(rec.Choices))
	for i, c := range rec.Choices {
		ids[i] = c.String()
	}
	return StockItem{
		TenantID: rec.Tenant.String(), ID: rec.ID.String(), CatalogItemID: rec.Item.String(),
		ChoiceKey: string(rec.Key), ChoiceIDs: strings.Join(ids, ","), MinQuantity: rec.Minimum, Version: rec.Version,
	}
}

// Insert returns the values of a new row, for Create on the table. The
// choices go in through string_to_array, so the uuid[] column needs no
// driver support for arrays.
func (m StockItem) Insert() map[string]any {
	return map[string]any{
		"tenant_id": m.TenantID, "id": m.ID, "catalog_item_id": m.CatalogItemID, "choice_key": m.ChoiceKey,
		"choice_ids":   gorm.Expr("string_to_array(?, ',')::uuid[]", m.ChoiceIDs),
		"min_quantity": nilable(m.MinQuantity), "version": m.Version,
	}
}

// StockItemUpdate returns the columns of stock_items an update may change,
// the ones 0017 grants. version is the new one.
func StockItemUpdate(minimum *int, version int) map[string]any {
	return map[string]any{"min_quantity": nilable(minimum), "version": version, "updated_at": gorm.Expr("now()")}
}

// ToDomain rebuilds the stock item.
func (m StockItem) ToDomain() (*inventory.StockItem, error) {
	rec := inventory.StockItemRecord{Key: inventory.ChoiceKey(m.ChoiceKey), Minimum: m.MinQuantity, Version: m.Version}
	var err error
	if rec.Tenant, err = parseID[shared.TenantID](m.TenantID); err != nil {
		return nil, err
	}
	if rec.ID, err = parseID[shared.StockItemID](m.ID); err != nil {
		return nil, err
	}
	if rec.Item, err = parseID[shared.ItemID](m.CatalogItemID); err != nil {
		return nil, err
	}
	if m.ChoiceIDs != "" {
		for _, part := range strings.Split(m.ChoiceIDs, ",") {
			c, err := parseID[shared.ChoiceID](part)
			if err != nil {
				return nil, err
			}
			rec.Choices = append(rec.Choices, c)
		}
	}
	return inventory.Restore(rec)
}

// StockMovement maps stock_movements (0017), an append-only table:
// created_at and updated_at are left to their defaults.
type StockMovement struct {
	TenantID    string    `gorm:"column:tenant_id"`
	ID          string    `gorm:"column:id;primaryKey"`
	StockItemID string    `gorm:"column:stock_item_id"`
	Kind        string    `gorm:"column:kind"`
	Quantity    int       `gorm:"column:quantity"`
	Reason      *string   `gorm:"column:reason"`
	Note        string    `gorm:"column:note"`
	Ref         string    `gorm:"column:ref"`
	OrderID     *string   `gorm:"column:order_id"`
	OrderItemID *string   `gorm:"column:order_item_id"`
	CountID     *string   `gorm:"column:count_id"`
	ByUser      *string   `gorm:"column:by_user"`
	At          time.Time `gorm:"column:at"`
}

// TableName returns stock_movements.
func (StockMovement) TableName() string { return "stock_movements" }

// StockMovementFromDomain returns the row of m.
func StockMovementFromDomain(m inventory.Movement) StockMovement {
	r := m.Record()
	return StockMovement{
		TenantID: r.Tenant.String(), ID: r.ID.String(), StockItemID: r.StockItem.String(), Kind: string(r.Kind),
		Quantity: r.Quantity, Reason: optString(string(r.Reason)), Note: r.Note, Ref: r.Ref,
		OrderID: optID(r.Order), OrderItemID: optID(r.OrderItem), CountID: optID(r.Count), ByUser: optID(r.By),
		At: r.At.UTC(),
	}
}

// ToDomain rebuilds the movement.
func (m StockMovement) ToDomain() (inventory.Movement, error) {
	rec := inventory.MovementRecord{
		Kind: inventory.MovementKind(m.Kind), Quantity: m.Quantity, Note: m.Note, Ref: m.Ref, At: m.At.UTC(),
	}
	if m.Reason != nil {
		rec.Reason = inventory.AdjustReason(*m.Reason)
	}
	var err error
	if rec.Tenant, err = parseID[shared.TenantID](m.TenantID); err != nil {
		return inventory.Movement{}, err
	}
	if rec.ID, err = parseID[shared.MovementID](m.ID); err != nil {
		return inventory.Movement{}, err
	}
	if rec.StockItem, err = parseID[shared.StockItemID](m.StockItemID); err != nil {
		return inventory.Movement{}, err
	}
	if rec.Order, err = parseOptID[shared.OrderID](m.OrderID); err != nil {
		return inventory.Movement{}, err
	}
	if rec.OrderItem, err = parseOptID[shared.OrderItemID](m.OrderItemID); err != nil {
		return inventory.Movement{}, err
	}
	if rec.Count, err = parseOptID[shared.ID](m.CountID); err != nil {
		return inventory.Movement{}, err
	}
	if rec.By, err = parseOptID[shared.UserID](m.ByUser); err != nil {
		return inventory.Movement{}, err
	}
	return inventory.RestoreMovement(rec)
}

// StockReservation maps stock_reservations (0017). MadeAt is the column
// created_at: it holds the time the domain made the reservation, not the
// row's insert time, and carries a name GORM does not manage by itself.
type StockReservation struct {
	TenantID    string     `gorm:"column:tenant_id"`
	ID          string     `gorm:"column:id;primaryKey"`
	StockItemID string     `gorm:"column:stock_item_id"`
	OrderID     string     `gorm:"column:order_id"`
	OrderItemID string     `gorm:"column:order_item_id"`
	Quantity    int        `gorm:"column:quantity"`
	State       string     `gorm:"column:state"`
	MadeAt      time.Time  `gorm:"column:created_at"`
	ClosedAt    *time.Time `gorm:"column:closed_at"`
}

// TableName returns stock_reservations.
func (StockReservation) TableName() string { return "stock_reservations" }

// StockReservationFromDomain returns the row of r.
func StockReservationFromDomain(r *inventory.Reservation) StockReservation {
	rec := r.Record()
	return StockReservation{
		TenantID: rec.Tenant.String(), ID: rec.ID.String(), StockItemID: rec.StockItem.String(),
		OrderID: rec.Order.String(), OrderItemID: rec.OrderItem.String(), Quantity: rec.Quantity,
		State: string(rec.State), MadeAt: rec.CreatedAt.UTC(), ClosedAt: timeOrNil(rec.ClosedAt),
	}
}

// StockReservationClose returns the columns of stock_reservations an update
// may change, the ones 0017 grants: the closing of a reservation.
func StockReservationClose(r *inventory.Reservation) map[string]any {
	rec := r.Record()
	return map[string]any{
		"state": string(rec.State), "closed_at": nilable(timeOrNil(rec.ClosedAt)), "updated_at": gorm.Expr("now()"),
	}
}

// ToDomain rebuilds the reservation.
func (m StockReservation) ToDomain() (*inventory.Reservation, error) {
	rec := inventory.ReservationRecord{
		Quantity: m.Quantity, State: inventory.ReservationState(m.State), CreatedAt: m.MadeAt.UTC(), ClosedAt: zeroTime(m.ClosedAt),
	}
	var err error
	if rec.Tenant, err = parseID[shared.TenantID](m.TenantID); err != nil {
		return nil, err
	}
	if rec.ID, err = parseID[shared.ReservationID](m.ID); err != nil {
		return nil, err
	}
	if rec.StockItem, err = parseID[shared.StockItemID](m.StockItemID); err != nil {
		return nil, err
	}
	if rec.Order, err = parseID[shared.OrderID](m.OrderID); err != nil {
		return nil, err
	}
	if rec.OrderItem, err = parseID[shared.OrderItemID](m.OrderItemID); err != nil {
		return nil, err
	}
	return inventory.RestoreReservation(rec)
}

// LevelRow is one stock item's sums, as the level query reads them.
type LevelRow struct {
	ID       string `gorm:"column:id"`
	OnHand   int    `gorm:"column:on_hand"`
	Reserved int    `gorm:"column:reserved"`
}

// ToLevel returns the stock item's id and level.
func (r LevelRow) ToLevel() (shared.StockItemID, inventory.Level, error) {
	id, err := parseID[shared.StockItemID](r.ID)
	if err != nil {
		return shared.StockItemID{}, inventory.Level{}, fmt.Errorf("stored level: %w", err)
	}
	return id, inventory.Level{OnHand: r.OnHand, Reserved: r.Reserved}, nil
}
