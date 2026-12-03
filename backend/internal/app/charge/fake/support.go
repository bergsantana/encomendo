package fake

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	appcharge "github.com/bergsantana/encomendo/backend/internal/app/charge"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	sharedfake "github.com/bergsantana/encomendo/backend/internal/app/shared/fake"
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

// Store is an appcharge.Store with fixed facts.
type Store struct{ Value appcharge.StoreFacts }

var _ appcharge.Store = Store{}

// Facts implements appcharge.Store.
func (s Store) Facts(ctx context.Context) (appcharge.StoreFacts, error) {
	if !sharedfake.InTx(ctx) {
		return appcharge.StoreFacts{}, appshared.ErrNoTransaction
	}
	return s.Value, nil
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
