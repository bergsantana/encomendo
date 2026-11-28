package inventory

import (
	"fmt"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// ReservationState is where a reservation stands. The values are the
// contract's and the table's.
type ReservationState string

// The reservation states.
const (
	// ReservationActive: the units are held for the order item.
	ReservationActive ReservationState = "active"
	// ReservationConsumed: the item was installed, or its last held unit
	// was written off as defective.
	ReservationConsumed ReservationState = "consumed"
	// ReservationReleased: the order ended or changed and the units are free.
	ReservationReleased ReservationState = "released"
)

// Valid reports whether s is one of the three states.
func (s ReservationState) Valid() bool {
	switch s {
	case ReservationActive, ReservationConsumed, ReservationReleased:
		return true
	default:
		return false
	}
}

// Hold decides one request against a level: held when quantity is 1..99 and
// Available is at least quantity. A reservation is whole, so there is no
// partial hold; when Hold is false the order item takes the bought path
// (ADR 0032).
func Hold(l Level, quantity int) bool {
	return quantity >= 1 && quantity <= maxReservation && l.Available() >= quantity
}

// Reservation is an order item's hold on a stock item, whole, from release
// to install (ADR 0032). It is active until it is closed, once.
type Reservation struct {
	tenant    shared.TenantID
	id        shared.ReservationID
	stockItem shared.StockItemID
	order     shared.OrderID
	orderItem shared.OrderItemID
	quantity  int
	state     ReservationState
	createdAt time.Time
	closedAt  time.Time
}

// ReservationSpec is the input of NewReservation.
type ReservationSpec struct {
	Tenant    shared.TenantID
	ID        shared.ReservationID
	StockItem shared.StockItemID
	Order     shared.OrderID
	OrderItem shared.OrderItemID
	Quantity  int
	// Level is the stock item as it is now, read under its lock.
	Level Level
	Now   time.Time
}

// NewReservation returns an active reservation of s.Quantity units. It
// returns ErrNotEnoughStock when the level does not hold that many (see
// Hold), and a *shared.ValidationError on "quantity" for a quantity outside
// 1..99.
func NewReservation(s ReservationSpec) (*Reservation, error) {
	if s.Tenant.IsZero() || s.ID.IsZero() || s.StockItem.IsZero() || s.Order.IsZero() || s.OrderItem.IsZero() || s.Now.IsZero() {
		return nil, fmt.Errorf("reservation %v: %w", s.ID, errArgument)
	}
	if s.Quantity < 1 || s.Quantity > maxReservation {
		return nil, fieldError("quantity", msgReserveRange)
	}
	if !Hold(s.Level, s.Quantity) {
		return nil, ErrNotEnoughStock
	}
	return &Reservation{
		tenant: s.Tenant, id: s.ID, stockItem: s.StockItem, order: s.Order, orderItem: s.OrderItem,
		quantity: s.Quantity, state: ReservationActive, createdAt: s.Now,
	}, nil
}

// ID returns the reservation's id.
func (r *Reservation) ID() shared.ReservationID { return r.id }

// StockItem returns the stock item it holds units of.
func (r *Reservation) StockItem() shared.StockItemID { return r.stockItem }

// OrderItem returns the order item it holds them for.
func (r *Reservation) OrderItem() shared.OrderItemID { return r.orderItem }

// Quantity returns the units it holds (or held, once closed).
func (r *Reservation) Quantity() int { return r.quantity }

// State returns where the reservation stands.
func (r *Reservation) State() ReservationState { return r.state }

// Active reports whether the reservation still holds its units.
func (r *Reservation) Active() bool { return r.state == ReservationActive }

// Release frees the units: the order was cancelled, the item removed, or its
// quantity or choices changed. It returns ErrReservationClosed when the
// reservation is not active, so it cannot be closed twice.
func (r *Reservation) Release(now time.Time) error {
	if !r.Active() {
		return ErrReservationClosed
	}
	r.state = ReservationReleased
	r.closedAt = now
	return nil
}

// Consume takes the held units out of the stock because the item was
// installed, and closes the reservation. It returns the consumption, of
// minus the reservation's quantity, which the repository stores with the
// new state. The tenant, stock item and order refs come from the
// reservation, not from s. It returns ErrReservationClosed when the
// reservation is not active, and ErrNotEnoughStock when onHand is below the
// quantity; in both cases nothing changes.
func (r *Reservation) Consume(onHand int, s MovementSpec) (Movement, error) {
	if !r.Active() {
		return Movement{}, ErrReservationClosed
	}
	m, err := NewConsumption(r.bind(s), onHand, r.quantity)
	if err != nil {
		return Movement{}, err
	}
	r.state = ReservationConsumed
	r.closedAt = s.At
	return m, nil
}

// WriteOff takes one defective held unit out of the stock ("Com defeito"),
// given the stock item's level before it (l.Reserved counts this
// reservation). The order item still needs its whole quantity, so another
// unit takes the defective one's place (ADR 0032): the reservation keeps its
// quantity and reports held while what is on hand still covers every
// reservation. When it no longer does, the reservation is released and
// held is false, and the order item goes to be bought whole. It returns
// ErrReservationClosed when the reservation is not active and
// ErrNotEnoughStock when nothing is on hand; in both cases nothing changes.
func (r *Reservation) WriteOff(l Level, s MovementSpec) (m Movement, held bool, err error) {
	if !r.Active() {
		return Movement{}, false, ErrReservationClosed
	}
	m, err = NewWriteOff(r.bind(s), l.OnHand)
	if err != nil {
		return Movement{}, false, err
	}
	if l.OnHand-1 >= l.Reserved {
		return m, true, nil
	}
	r.state = ReservationReleased
	r.closedAt = s.At
	return m, false, nil
}

// bind gives s the reservation's own tenant, stock item and order refs, so a
// caller cannot consume against the wrong ones.
func (r *Reservation) bind(s MovementSpec) MovementSpec {
	s.Tenant, s.StockItem, s.Order, s.OrderItem = r.tenant, r.stockItem, r.order, r.orderItem
	return s
}

// ReservationRecord is every field of a reservation, as repositories store
// it. ClosedAt is zero while the reservation is active.
type ReservationRecord struct {
	Tenant    shared.TenantID
	ID        shared.ReservationID
	StockItem shared.StockItemID
	Order     shared.OrderID
	OrderItem shared.OrderItemID
	Quantity  int
	State     ReservationState
	CreatedAt time.Time
	ClosedAt  time.Time
}

// Record returns every field of the reservation, for the repository to store.
func (r *Reservation) Record() ReservationRecord {
	return ReservationRecord{
		Tenant: r.tenant, ID: r.id, StockItem: r.stockItem, Order: r.order, OrderItem: r.orderItem,
		Quantity: r.quantity, State: r.state, CreatedAt: r.createdAt, ClosedAt: r.closedAt,
	}
}

// RestoreReservation rebuilds a stored reservation. It returns
// ErrInvalidRecord for a row no rule could have written: a missing id or
// time, a quantity outside 1..99, an unknown state, an active reservation
// with a closing time, or a closed one without.
func RestoreReservation(rec ReservationRecord) (*Reservation, error) {
	bad := func(why string) (*Reservation, error) {
		return nil, fmt.Errorf("reservation %v: %s: %w", rec.ID, why, ErrInvalidRecord)
	}
	switch {
	case rec.Tenant.IsZero() || rec.ID.IsZero() || rec.StockItem.IsZero() || rec.Order.IsZero() ||
		rec.OrderItem.IsZero() || rec.CreatedAt.IsZero():
		return bad("missing id or time")
	case rec.Quantity < 1 || rec.Quantity > maxReservation:
		return bad("quantity outside 1..99")
	case !rec.State.Valid():
		return bad("unknown state " + string(rec.State))
	case (rec.State == ReservationActive) != rec.ClosedAt.IsZero():
		return bad("closing time does not fit the state")
	}
	return &Reservation{
		tenant: rec.Tenant, id: rec.ID, stockItem: rec.StockItem, order: rec.Order, orderItem: rec.OrderItem,
		quantity: rec.Quantity, state: rec.State, createdAt: rec.CreatedAt, closedAt: rec.ClosedAt,
	}, nil
}
