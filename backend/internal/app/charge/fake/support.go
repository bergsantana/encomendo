package fake

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	appcharge "github.com/bergsantana/encomendo/backend/internal/app/charge"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	sharedfake "github.com/bergsantana/encomendo/backend/internal/app/shared/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Vault is an appcharge.KeyVault that "encrypts" by tagging the text with
// its key id and its bind, so Open fails for the wrong bind, as secretbox
// does, and the plaintext never appears in what is stored.
type Vault struct{}

var _ appcharge.KeyVault = Vault{}

// Seal implements appcharge.KeyVault.
func (Vault) Seal(plain, bind []byte) ([]byte, string, error) {
	out := append([]byte("vault1|"), bind...)
	out = append(out, '|')
	for _, b := range plain {
		out = append(out, b^0x5a)
	}
	return out, "fake-1", nil
}

// Open implements appcharge.KeyVault.
func (Vault) Open(ciphertext []byte, keyID string, bind []byte) ([]byte, error) {
	prefix := append([]byte("vault1|"), bind...)
	prefix = append(prefix, '|')
	if keyID != "fake-1" || !bytes.HasPrefix(ciphertext, prefix) {
		return nil, errors.New("fake vault: ciphertext cannot be opened")
	}
	body := ciphertext[len(prefix):]
	plain := make([]byte, len(body))
	for i, b := range body {
		plain[i] = b ^ 0x5a
	}
	return plain, nil
}

// Orders is an appcharge.OrderPayments over orders a test sets with SetDue.
// A payment above what is owed is order.ErrPaymentExceedsDue, as the
// domain says, and a closed order is order.ErrOrderClosed.
type Orders struct {
	mu       sync.Mutex
	ids      appshared.IDGenerator
	due      map[shared.OrderID]appcharge.OrderDue
	recorded []appcharge.OnlinePayment
	refunds  []Refunded
	fail     error
	// The checkout side (ADR 0046): now says which deadlines passed (nil:
	// every one), and expired and lates record the system's writes.
	now     func() time.Time
	expired []shared.OrderID
	lates   []appcharge.LateNote
}

// Refunded is one RefundOnlinePayment call.
type Refunded struct {
	Order   shared.OrderID
	Payment shared.PaymentID
	Amount  shared.Money
	At      time.Time
}

var _ appcharge.OrderPayments = (*Orders)(nil)

// NewOrders returns an order side that makes payment ids with ids.
func NewOrders(ids appshared.IDGenerator) *Orders {
	return &Orders{ids: ids, due: map[shared.OrderID]appcharge.OrderDue{}}
}

// SetDue sets what an order owes.
func (o *Orders) SetDue(d appcharge.OrderDue) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.due[d.Order] = d
}

// FailWith makes every later call return err; nil heals it.
func (o *Orders) FailWith(err error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.fail = err
}

// Recorded returns the payments recorded so far.
func (o *Orders) Recorded() []appcharge.OnlinePayment {
	o.mu.Lock()
	defer o.mu.Unlock()
	return append([]appcharge.OnlinePayment(nil), o.recorded...)
}

// Refunds returns the refunds applied so far.
func (o *Orders) Refunds() []Refunded {
	o.mu.Lock()
	defer o.mu.Unlock()
	return append([]Refunded(nil), o.refunds...)
}

// DueFor implements appcharge.OrderPayments.
func (o *Orders) DueFor(_ context.Context, _ shared.TenantID, id shared.OrderID) (appcharge.OrderDue, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.fail != nil {
		return appcharge.OrderDue{}, o.fail
	}
	d, ok := o.due[id]
	if !ok {
		return appcharge.OrderDue{}, fmt.Errorf("fake orders: %w", shared.ErrNotFound)
	}
	return d, nil
}

// RecordOnlinePayment implements appcharge.OrderPayments.
func (o *Orders) RecordOnlinePayment(ctx context.Context, p appcharge.OnlinePayment) (shared.PaymentID, bool, error) {
	if !sharedfake.InTx(ctx) {
		return shared.PaymentID{}, false, appshared.ErrNoTransaction
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.fail != nil {
		return shared.PaymentID{}, false, o.fail
	}
	d, ok := o.due[p.Order]
	switch {
	case !ok:
		return shared.PaymentID{}, false, fmt.Errorf("fake orders: %w", shared.ErrNotFound)
	case d.Closed:
		return shared.PaymentID{}, false, order.ErrOrderClosed
	case p.Amount.Cents() > d.BalanceDue.Cents() || (p.Kind == order.PaymentDeposit && p.Amount.Cents() > d.DepositOwed.Cents()):
		return shared.PaymentID{}, false, order.ErrPaymentExceedsDue
	}
	before := d
	d.BalanceDue = cents(d.BalanceDue.Cents() - p.Amount.Cents())
	confirmed := false
	if p.Kind == order.PaymentDeposit {
		d.DepositOwed = cents(d.DepositOwed.Cents() - p.Amount.Cents())
		confirmed = d.DepositOwed.IsZero()
		d.AwaitingDeposit = !confirmed
	}
	if c := d.Checkout; c != nil && c.State == order.CheckoutAwaiting && p.Amount.Cents() >= c.Amount.Cents() {
		cc := *c
		cc.State = order.CheckoutPaid
		d.Checkout = &cc
	}
	o.due[p.Order] = d
	o.recorded = append(o.recorded, p)
	n := len(o.recorded)
	sharedfake.OnRollback(ctx, func() {
		o.mu.Lock()
		defer o.mu.Unlock()
		o.due[p.Order] = before
		o.recorded = o.recorded[:n-1]
	})
	return shared.PaymentID(o.ids.NewID()), confirmed, nil
}

// RefundOnlinePayment implements appcharge.OrderPayments: the refunded
// amount is owed again.
func (o *Orders) RefundOnlinePayment(ctx context.Context, _ shared.TenantID, ord shared.OrderID, payment shared.PaymentID, amount shared.Money, at time.Time) (bool, error) {
	if !sharedfake.InTx(ctx) {
		return false, appshared.ErrNoTransaction
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.fail != nil {
		return false, o.fail
	}
	d := o.due[ord]
	before := d
	d.BalanceDue = cents(d.BalanceDue.Cents() + amount.Cents())
	o.due[ord] = d
	o.refunds = append(o.refunds, Refunded{Order: ord, Payment: payment, Amount: amount, At: at})
	n := len(o.refunds)
	sharedfake.OnRollback(ctx, func() {
		o.mu.Lock()
		defer o.mu.Unlock()
		o.due[ord] = before
		o.refunds = o.refunds[:n-1]
	})
	return false, nil
}

// Store is an appcharge.Store with fixed facts. A zero FeeRate reads as
// charge.DefaultFeeRate, the rate every store starts with.
type Store struct {
	Value appcharge.StoreFacts
	// FeeRateNow, when set, gives the fee rate at each read instead of
	// Value's, as tenants.fee_basis_points changes under a payment being
	// made when the plan changes (ADR 0049 section 7).
	FeeRateNow func() charge.FeeRate
}

var _ appcharge.Store = Store{}

// Facts implements appcharge.Store.
func (s Store) Facts(ctx context.Context) (appcharge.StoreFacts, error) {
	if !sharedfake.InTx(ctx) {
		return appcharge.StoreFacts{}, appshared.ErrNoTransaction
	}
	v := s.Value
	if s.FeeRateNow != nil {
		v.FeeRate = s.FeeRateNow()
	}
	if v.FeeRate == 0 {
		v.FeeRate = charge.DefaultFeeRate
	}
	return v, nil
}

// Limiter is an appcharge.CheckLimiter that allows a number of reads of
// each attempt, then refuses.
type Limiter struct {
	mu    sync.Mutex
	Max   int
	reads map[shared.ChargeAttemptID]int
}

var _ appcharge.CheckLimiter = (*Limiter)(nil)

// NewLimiter returns a limiter that allows max reads of an attempt.
func NewLimiter(max int) *Limiter {
	return &Limiter{Max: max, reads: map[shared.ChargeAttemptID]int{}}
}

// Allow implements appcharge.CheckLimiter.
func (l *Limiter) Allow(_ context.Context, _ shared.TenantID, a shared.ChargeAttemptID) (bool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.reads[a] >= l.Max {
		return false, nil
	}
	l.reads[a]++
	return true, nil
}

// UseClock makes ExpiredCheckouts list only the deadlines not after the
// clock's now.
func (o *Orders) UseClock(now func() time.Time) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.now = now
}

// Expired returns the orders ExpireCheckout cancelled, in order.
func (o *Orders) Expired() []shared.OrderID {
	o.mu.Lock()
	defer o.mu.Unlock()
	return append([]shared.OrderID(nil), o.expired...)
}

// Lates returns the late payment notes recorded, in order.
func (o *Orders) Lates() []appcharge.LateNote {
	o.mu.Lock()
	defer o.mu.Unlock()
	return append([]appcharge.LateNote(nil), o.lates...)
}

// awaits reports whether d waits for its checkout payment past now.
func (o *Orders) awaitsPast(d appcharge.OrderDue) bool {
	c := d.Checkout
	if c == nil || c.State != order.CheckoutAwaiting || d.Closed {
		return false
	}
	return o.now == nil || !c.ExpiresAt.After(o.now())
}

// ExpiredCheckouts implements appcharge.OrderPayments: the orders whose
// checkout awaits past the clock, by deadline.
func (o *Orders) ExpiredCheckouts(_ context.Context, _ shared.TenantID, limit int) ([]shared.OrderID, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.fail != nil {
		return nil, o.fail
	}
	var due []appcharge.OrderDue
	for _, d := range o.due {
		if o.awaitsPast(d) {
			due = append(due, d)
		}
	}
	slices.SortFunc(due, func(a, b appcharge.OrderDue) int { return a.Checkout.ExpiresAt.Compare(b.Checkout.ExpiresAt) })
	var out []shared.OrderID
	for _, d := range due {
		if limit > 0 && len(out) == limit {
			break
		}
		out = append(out, d.Order)
	}
	return out, nil
}

// ExpireCheckout implements appcharge.OrderPayments: an order still
// awaiting past its deadline becomes cancelled and expired.
func (o *Orders) ExpireCheckout(ctx context.Context, _ shared.TenantID, id shared.OrderID) error {
	if !sharedfake.InTx(ctx) {
		return appshared.ErrNoTransaction
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.fail != nil {
		return o.fail
	}
	d, ok := o.due[id]
	if !ok || !o.awaitsPast(d) {
		return nil
	}
	cc := *d.Checkout
	cc.State = order.CheckoutExpired
	d.Checkout, d.Closed, d.Cancelled = &cc, true, true
	o.due[id] = d
	o.expired = append(o.expired, id)
	return nil
}

// NoteLatePayment implements appcharge.OrderPayments.
func (o *Orders) NoteLatePayment(ctx context.Context, n appcharge.LateNote) error {
	if !sharedfake.InTx(ctx) {
		return appshared.ErrNoTransaction
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.fail != nil {
		return o.fail
	}
	d, ok := o.due[n.Order]
	if !ok || d.Checkout == nil || d.Checkout.State != order.CheckoutExpired {
		return fmt.Errorf("fake orders: a late payment needs an expired checkout: %w", shared.ErrInvalid)
	}
	if d.Checkout.Late == n.State || d.Checkout.Late == order.LateRefunded {
		return nil
	}
	before := d
	cc := *d.Checkout
	cc.Late = n.State
	d.Checkout = &cc
	o.due[n.Order] = d
	o.lates = append(o.lates, n)
	k := len(o.lates)
	sharedfake.OnRollback(ctx, func() {
		o.mu.Lock()
		defer o.mu.Unlock()
		o.due[n.Order] = before
		o.lates = o.lates[:k-1]
	})
	return nil
}
