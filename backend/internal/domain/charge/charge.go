package charge

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Origin is who asked for a Cobrança. The values are part of the API
// contract.
type Origin string

// The origins.
const (
	OriginStorePage Origin = "store_page" // the client tapped "Pagar" on the store page or tracking page
	OriginStaff     Origin = "staff"      // "Cobrar pelo Asaas" on the order
)

// Valid reports whether o is a known origin.
func (o Origin) Valid() bool { return o == OriginStorePage || o == OriginStaff }

// StaffLifetime is how long a staff Cobrança stays payable: 3 days, then
// staff create a new one (the user's answer 18).
const StaffLifetime = 72 * time.Hour

// Charge is a Cobrança: one online request for an amount of one order,
// paid on Encomendo's pages by Pix or card (ADR 0039 section 2). Each Pix
// code or card try is an Attempt; at most one is paid. Never called
// "pagamento": that is the order.Payment a paid attempt produces.
type Charge struct {
	tenant    shared.TenantID
	id        shared.ChargeID
	order     shared.OrderID
	kind      order.PaymentKind
	amount    shared.Money // towards the order
	origin    Origin
	state     State
	expiresAt time.Time // zero for a store page charge: its Pix codes expire, it doesn't
	createdBy shared.UserID
	createdAt time.Time
	attempts  []Attempt
	version   int
}

// NewSpec is what New needs.
type NewSpec struct {
	Tenant shared.TenantID
	ID     shared.ChargeID
	Order  shared.OrderID
	Kind   order.PaymentKind
	Amount shared.Money // the deposit owed or the balance due, read from the order
	Origin Origin
	By     shared.UserID // staff who asked; zero for a store page charge
	Now    time.Time
}

// New returns an open charge with no attempt yet. Charges are made on
// demand, never when an order is placed (ADR 0039 section 2). A staff
// charge expires StaffLifetime after Now. It returns ErrBelowMinimum for an
// amount below MinOnlineCents (or above the catalog's bound), and
// shared.ErrInvalid for a missing id, order or time, an unknown kind or
// origin, a staff charge with no author or a store page charge with one.
func New(s NewSpec) (*Charge, error) {
	if err := s.check(); err != nil {
		return nil, err
	}
	if !PayableOnline(s.Amount) {
		return nil, ErrBelowMinimum
	}
	c := &Charge{
		tenant: s.Tenant, id: s.ID, order: s.Order, kind: s.Kind, amount: s.Amount, origin: s.Origin,
		state: StateOpen, createdBy: s.By, createdAt: s.Now, version: 1,
	}
	if s.Origin == OriginStaff {
		c.expiresAt = s.Now.Add(StaffLifetime)
	}
	return c, nil
}

// check checks everything New needs but the minimum, which Restore does
// not apply: a stored charge stays readable if the minimum changes.
func (s NewSpec) check() error {
	switch {
	case s.Tenant.IsZero(), s.ID.IsZero(), s.Order.IsZero(), s.Now.IsZero():
		return fmt.Errorf("charge: tenant, id, order and time are required: %w", shared.ErrInvalid)
	case !s.Kind.Valid(), !s.Origin.Valid():
		return fmt.Errorf("charge: kind %q origin %q: %w", s.Kind, s.Origin, shared.ErrInvalid)
	case (s.Origin == OriginStaff) == s.By.IsZero():
		return fmt.Errorf("charge: only a staff charge has an author: %w", shared.ErrInvalid)
	case s.Amount.Cents() <= 0 || s.Amount.Cents() > maxAmountCents:
		return fmt.Errorf("charge: amount %v: %w", s.Amount, shared.ErrInvalid)
	}
	return nil
}

// TenantID returns the store.
func (c *Charge) TenantID() shared.TenantID { return c.tenant }

// ID returns the charge's id.
func (c *Charge) ID() shared.ChargeID { return c.id }

// Order returns the order it asks payment for.
func (c *Charge) Order() shared.OrderID { return c.order }

// Kind returns what it pays: the sinal or the saldo.
func (c *Charge) Kind() order.PaymentKind { return c.kind }

// Amount returns the amount towards the order.
func (c *Charge) Amount() shared.Money { return c.amount }

// Origin returns who asked for it.
func (c *Charge) Origin() Origin { return c.origin }

// State returns the charge's state.
func (c *Charge) State() State { return c.state }

// ExpiresAt returns when a staff charge stops being payable, and false for
// a store page charge.
func (c *Charge) ExpiresAt() (time.Time, bool) { return c.expiresAt, !c.expiresAt.IsZero() }

// CreatedBy returns the staff member who asked for it; zero for a store
// page charge.
func (c *Charge) CreatedBy() shared.UserID { return c.createdBy }

// CreatedAt returns when it was made.
func (c *Charge) CreatedAt() time.Time { return c.createdAt }

// Attempts returns its attempts in the order they were made, as a new
// slice.
func (c *Charge) Attempts() []Attempt { return slices.Clone(c.attempts) }

// Version returns the version the charge was read at, for optimistic
// locking.
func (c *Charge) Version() int { return c.version }

// NeedsRefund reports whether an attempt is "A devolver": paid after its
// amount stopped fitting the order. It is true on a paid charge too when a
// second attempt was paid in a race with the first.
func (c *Charge) NeedsRefund() bool {
	return slices.ContainsFunc(c.attempts, func(a Attempt) bool { return a.state == AttemptToRefund })
}

// Payable reports whether the charge takes a new attempt at now: open and
// not past its expiry.
func (c *Charge) Payable(now time.Time) bool {
	return c.state == StateOpen && (c.expiresAt.IsZero() || now.Before(c.expiresAt))
}

// Reusable returns a pending attempt of the same method and installments
// that still works at now, so tapping "Pagar" again reuses it instead of
// asking the provider for another (ADR 0039 section 2), and false when
// there is none.
func (c *Charge) Reusable(method Method, installments int, now time.Time) (Attempt, bool) {
	if !c.Payable(now) {
		return Attempt{}, false
	}
	for _, a := range c.attempts {
		if a.state == AttemptPending && a.method == method && a.installments == max(installments, 1) && !a.Expired(now) {
			return a, true
		}
	}
	return Attempt{}, false
}

// AttemptSpec is a new attempt, with what the provider answered for it.
type AttemptSpec struct {
	ID           shared.ChargeAttemptID
	Method       Method
	Installments int
	Terms        CardTerms // the store's card terms when the attempt is made
	FeeRate      FeeRate   // the store's Taxa do Encomendo when the attempt is made
	Provider     ProviderRefs
	Now          time.Time
}

// AddAttempt adds a pending attempt priced by PriceOf for the charge's
// amount, and returns it. It returns ErrChargeNotOpen when the charge is
// not Payable at Now, shared.ErrInvalid for a missing id or time, provider
// refs that don't fit the method, or an id already used, and the errors of
// PriceOf.
func (c *Charge) AddAttempt(s AttemptSpec) (Attempt, error) {
	if s.ID.IsZero() || s.Now.IsZero() || c.attemptIndex(s.ID) >= 0 {
		return Attempt{}, fmt.Errorf("charge: attempt id and time: %w", shared.ErrInvalid)
	}
	if !c.Payable(s.Now) {
		return Attempt{}, ErrChargeNotOpen
	}
	price, err := PriceOf(PriceSpec{Amount: c.amount, Method: s.Method, Installments: s.Installments, Terms: s.Terms, FeeRate: s.FeeRate})
	if err != nil {
		return Attempt{}, err
	}
	if err := checkRefs(s.Method, s.Provider); err != nil {
		return Attempt{}, err
	}
	refs := s.Provider
	refs.Payment, refs.InvoiceURL = strings.TrimSpace(refs.Payment), strings.TrimSpace(refs.InvoiceURL)
	zero := money(0, c.amount.Currency())
	a := Attempt{
		id: s.ID, method: s.Method, installments: max(s.Installments, 1), price: price, refs: refs,
		state: AttemptPending, refunded: zero, feeRefunded: zero, createdAt: s.Now,
	}
	c.attempts = append(c.attempts, a)
	return a, nil
}

func (c *Charge) attemptIndex(id shared.ChargeAttemptID) int {
	return slices.IndexFunc(c.attempts, func(a Attempt) bool { return a.id == id })
}

// attempt returns a pointer to the attempt with id, or ErrAttemptNotFound.
func (c *Charge) attempt(id shared.ChargeAttemptID) (*Attempt, error) {
	i := c.attemptIndex(id)
	if i < 0 {
		return nil, ErrAttemptNotFound
	}
	return &c.attempts[i], nil
}

// moveAttempt moves a to to, or returns ErrInvalidMove.
func moveAttempt(a *Attempt, to AttemptState) error {
	if !CanMoveAttempt(a.state, to) {
		return fmt.Errorf("%w: attempt %s to %s", ErrInvalidMove, a.state, to)
	}
	a.state = to
	return nil
}

// cancelPending cancels every pending attempt but keep: paying one cancels
// the others, so at most one is paid (ADR 0039 section 2). The app cancels
// them with the provider too.
func (c *Charge) cancelPending(keep shared.ChargeAttemptID) {
	for i := range c.attempts {
		if a := &c.attempts[i]; a.state == AttemptPending && a.id != keep {
			a.state = AttemptCancelled
		}
	}
}
