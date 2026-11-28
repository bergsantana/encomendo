package inventory

import (
	"fmt"
	"time"
	"unicode/utf8"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Bounds of one movement, in whole units.
const (
	maxEntry       = 9999 // one entry or receipt
	maxReservation = 99   // one reservation, and so one consumption
	maxNoteRunes   = 500
	maxRefBytes    = 20 // "C-0012" or "P-0231"
)

// MovementKind says why a movement happened. The values are the
// contract's.
type MovementKind string

// The movement kinds.
const (
	// MoveEntry is an "Entrada": units counted into the stock. Positive.
	MoveEntry MovementKind = "entry"
	// MoveReceipt is a restock line received, or a leftover kept with
	// "Guardar no estoque". Positive.
	MoveReceipt MovementKind = "receipt"
	// MoveAdjustment is a correction of the count, with a reason. Positive
	// or negative.
	MoveAdjustment MovementKind = "adjustment"
	// MoveConsumption is a reserved item installed or handed over. Negative.
	MoveConsumption MovementKind = "consumption"
	// MoveWriteOff is a defective reserved unit leaving the stock: -1.
	MoveWriteOff MovementKind = "write_off"
)

// Valid reports whether k is one of the five kinds.
func (k MovementKind) Valid() bool {
	switch k {
	case MoveEntry, MoveReceipt, MoveAdjustment, MoveConsumption, MoveWriteOff:
		return true
	default:
		return false
	}
}

// AdjustReason is why an adjustment was made. The values are the
// contract's.
type AdjustReason string

// The adjustment reasons, worded "Contagem", "Perda", "Avaria" and
// "Correção" on screen.
const (
	ReasonCount      AdjustReason = "count"
	ReasonLoss       AdjustReason = "loss"
	ReasonDamage     AdjustReason = "damage"
	ReasonCorrection AdjustReason = "correction"
)

// Valid reports whether r is one of the four reasons.
func (r AdjustReason) Valid() bool {
	switch r {
	case ReasonCount, ReasonLoss, ReasonDamage, ReasonCorrection:
		return true
	default:
		return false
	}
}

// Movement is one append-only change of a stock item's on-hand quantity. It
// has no setters: a wrong movement is answered by another one.
type Movement struct {
	tenant    shared.TenantID
	id        shared.MovementID
	stockItem shared.StockItemID
	kind      MovementKind
	quantity  int // signed
	reason    AdjustReason
	note      string
	ref       string
	order     shared.OrderID
	orderItem shared.OrderItemID
	count     shared.ID
	by        shared.UserID
	at        time.Time
}

// MovementSpec is what every movement carries besides its quantity.
type MovementSpec struct {
	Tenant    shared.TenantID
	ID        shared.MovementID
	StockItem shared.StockItemID
	// Note is optional, up to 500 characters.
	Note string
	// Ref is optional and up to 20 bytes: the C-number of a receipt or the
	// order number of a consumption.
	Ref string
	// Order and OrderItem are set for a consumption, a write-off, and for
	// nothing else.
	Order     shared.OrderID
	OrderItem shared.OrderItemID
	// Count is the id of the Contagem that wrote an adjustment; zero for
	// any other movement.
	Count shared.ID
	// By is the staff member; zero when the system wrote it.
	By shared.UserID
	At time.Time
}

// validate checks what every movement needs. A note over 500 characters is
// a *shared.ValidationError on "note"; anything else wrong is a bug in the
// caller.
func (s MovementSpec) validate() error {
	if s.Tenant.IsZero() || s.ID.IsZero() || s.StockItem.IsZero() || s.At.IsZero() || len(s.Ref) > maxRefBytes {
		return fmt.Errorf("movement %v: %w", s.ID, errArgument)
	}
	if utf8.RuneCountInString(s.Note) > maxNoteRunes {
		return fieldError("note", msgNote)
	}
	return nil
}

func (s MovementSpec) movement(kind MovementKind, quantity int) Movement {
	return Movement{
		tenant: s.Tenant, id: s.ID, stockItem: s.StockItem, kind: kind, quantity: quantity,
		note: s.Note, ref: s.Ref, order: s.Order, orderItem: s.OrderItem, count: s.Count, by: s.By, at: s.At,
	}
}

// NewEntry returns an "Entrada" of quantity units, 1..9999. A quantity
// outside it is a *shared.ValidationError on "quantity".
func NewEntry(s MovementSpec, quantity int) (Movement, error) {
	return newPositive(MoveEntry, s, quantity)
}

// NewReceipt returns the movement of a restock line received, or of a
// leftover kept in the stock, of quantity units, 1..9999. A quantity
// outside it is a *shared.ValidationError on "quantity".
func NewReceipt(s MovementSpec, quantity int) (Movement, error) {
	return newPositive(MoveReceipt, s, quantity)
}

func newPositive(kind MovementKind, s MovementSpec, quantity int) (Movement, error) {
	if err := s.validate(); err != nil {
		return Movement{}, err
	}
	switch {
	case quantity < 1:
		return Movement{}, fieldError("quantity", msgQuantity)
	case quantity > maxEntry:
		return Movement{}, fieldError("quantity", msgEntryMax)
	}
	return s.movement(kind, quantity), nil
}

// AdjustmentSpec is the input of NewAdjustment: a movement that takes the
// count from Level.OnHand to NewOnHand. Count returns these, one per
// difference, for the caller to complete with ids, time and author.
type AdjustmentSpec struct {
	MovementSpec
	// Level is the stock item as it is now, read under its lock.
	Level Level
	// NewOnHand is "Nova quantidade em estoque", 0..1_000_000.
	NewOnHand int
	Reason    AdjustReason
}

// NewAdjustment returns the movement that makes the count NewOnHand: the
// difference, positive or negative. The fields are refused in this order,
// each as a *shared.ValidationError: "reason" ("Escolha o motivo."),
// "note" (over 500 characters), "onHand" (outside 0..1_000_000), and
// "onHand" again when the quantity is the same as now or below what is
// reserved, which would leave an order's reservation short.
func NewAdjustment(s AdjustmentSpec) (Movement, error) {
	if err := s.validate(); err != nil {
		return Movement{}, err
	}
	switch {
	case !s.Reason.Valid():
		return Movement{}, fieldError("reason", msgReason)
	case s.NewOnHand < 0 || s.NewOnHand > maxOnHand:
		return Movement{}, fieldError("onHand", msgOnHandRange)
	case s.NewOnHand == s.Level.OnHand:
		return Movement{}, fieldError("onHand", msgSameQuantity)
	case s.NewOnHand < s.Level.Reserved:
		return Movement{}, fieldError("onHand", msgBelowReserved(s.Level.Reserved))
	}
	m := s.movement(MoveAdjustment, s.NewOnHand-s.Level.OnHand)
	m.reason = s.Reason
	return m, nil
}

// NewConsumption returns the movement that takes quantity units (1..99) out
// of the stock because an item was installed or handed over. It returns
// ErrNotEnoughStock when onHand is less than quantity. The stored quantity
// is negative.
func NewConsumption(s MovementSpec, onHand, quantity int) (Movement, error) {
	if err := s.validate(); err != nil {
		return Movement{}, err
	}
	if quantity < 1 || quantity > maxReservation || s.Order.IsZero() || s.OrderItem.IsZero() {
		return Movement{}, fmt.Errorf("consumption %v: %w", s.ID, errArgument)
	}
	if onHand < quantity {
		return Movement{}, ErrNotEnoughStock
	}
	return s.movement(MoveConsumption, -quantity), nil
}

// NewWriteOff returns the movement that takes one defective unit out of the
// stock: exactly -1. It returns ErrNotEnoughStock when onHand is zero.
func NewWriteOff(s MovementSpec, onHand int) (Movement, error) {
	if err := s.validate(); err != nil {
		return Movement{}, err
	}
	if s.Order.IsZero() || s.OrderItem.IsZero() {
		return Movement{}, fmt.Errorf("write-off %v: %w", s.ID, errArgument)
	}
	if onHand < 1 {
		return Movement{}, ErrNotEnoughStock
	}
	return s.movement(MoveWriteOff, -1), nil
}

// ID returns the movement's id.
func (m Movement) ID() shared.MovementID { return m.id }

// StockItem returns the stock item it changed.
func (m Movement) StockItem() shared.StockItemID { return m.stockItem }

// Kind returns why it happened.
func (m Movement) Kind() MovementKind { return m.kind }

// Quantity returns the signed change of the on-hand quantity.
func (m Movement) Quantity() int { return m.quantity }

// Reason returns the reason of an adjustment, and "" for any other kind.
func (m Movement) Reason() AdjustReason { return m.reason }

// Note returns the free note, possibly empty.
func (m Movement) Note() string { return m.note }

// Ref returns the C-number or order number it refers to, possibly empty.
func (m Movement) Ref() string { return m.ref }

// At returns when it happened.
func (m Movement) At() time.Time { return m.at }

// MovementRecord is every field of a movement, as repositories store it.
type MovementRecord struct {
	Tenant    shared.TenantID
	ID        shared.MovementID
	StockItem shared.StockItemID
	Kind      MovementKind
	Quantity  int
	Reason    AdjustReason
	Note      string
	Ref       string
	Order     shared.OrderID
	OrderItem shared.OrderItemID
	Count     shared.ID
	By        shared.UserID
	At        time.Time
}

// Record returns every field of the movement, for the repository to store.
func (m Movement) Record() MovementRecord {
	return MovementRecord{
		Tenant: m.tenant, ID: m.id, StockItem: m.stockItem, Kind: m.kind, Quantity: m.quantity,
		Reason: m.reason, Note: m.note, Ref: m.ref, Order: m.order, OrderItem: m.orderItem,
		Count: m.count, By: m.by, At: m.at,
	}
}

// RestoreMovement rebuilds a stored movement. It returns ErrInvalidRecord
// for a row no rule could have written: a missing id or time, an unknown
// kind, a quantity whose sign or size does not fit its kind, a reason on a
// kind that has none (or none on an adjustment), or a long note or ref.
func RestoreMovement(r MovementRecord) (Movement, error) {
	bad := func(why string) (Movement, error) {
		return Movement{}, fmt.Errorf("movement %v: %s: %w", r.ID, why, ErrInvalidRecord)
	}
	switch {
	case r.Tenant.IsZero() || r.ID.IsZero() || r.StockItem.IsZero() || r.At.IsZero():
		return bad("missing id or time")
	case !r.Kind.Valid():
		return bad("unknown kind " + string(r.Kind))
	case !quantityFits(r.Kind, r.Quantity):
		return bad("quantity does not fit the kind")
	case (r.Kind == MoveAdjustment) != (r.Reason != ""):
		return bad("a reason belongs to adjustments only")
	case r.Reason != "" && !r.Reason.Valid():
		return bad("unknown reason " + string(r.Reason))
	case utf8.RuneCountInString(r.Note) > maxNoteRunes || len(r.Ref) > maxRefBytes:
		return bad("note or ref too long")
	}
	return Movement{
		tenant: r.Tenant, id: r.ID, stockItem: r.StockItem, kind: r.Kind, quantity: r.Quantity,
		reason: r.Reason, note: r.Note, ref: r.Ref, order: r.Order, orderItem: r.OrderItem,
		count: r.Count, by: r.By, at: r.At,
	}, nil
}

// quantityFits reports whether q is a quantity a movement of kind can have.
func quantityFits(kind MovementKind, q int) bool {
	switch kind {
	case MoveEntry, MoveReceipt:
		return q >= 1 && q <= maxEntry
	case MoveAdjustment:
		return q != 0 && q >= -maxOnHand && q <= maxOnHand
	case MoveConsumption:
		return q <= -1 && q >= -maxReservation
	case MoveWriteOff:
		return q == -1
	default:
		return false
	}
}
