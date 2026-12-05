package order

import (
	"strings"
	"time"
	"unicode/utf8"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// PaymentKind says what a payment pays: Sinal or Saldo. The values are part
// of the API contract.
type PaymentKind string

// The payment kinds.
const (
	PaymentDeposit PaymentKind = "deposit"
	PaymentBalance PaymentKind = "balance"
)

// Valid reports whether k is a known kind.
func (k PaymentKind) Valid() bool { return k == PaymentDeposit || k == PaymentBalance }

// PaymentMethod is how the store received a payment. Payments are recorded
// by hand, with no payment provider (ADR 0023). The values are part of the
// API contract.
type PaymentMethod string

// The payment methods.
const (
	MethodPix          PaymentMethod = "pix"
	MethodCash         PaymentMethod = "dinheiro"
	MethodCreditCard   PaymentMethod = "cartao_credito" //nolint:gosec // G101 reads "credito" as a credential; it is a payment method name of the API contract
	MethodDebitCard    PaymentMethod = "cartao_debito"
	MethodBankTransfer PaymentMethod = "transferencia"
	MethodOther        PaymentMethod = "outro"
)

// Valid reports whether m is a known method.
func (m PaymentMethod) Valid() bool {
	switch m {
	case MethodPix, MethodCash, MethodCreditCard, MethodDebitCard, MethodBankTransfer, MethodOther:
		return true
	}
	return false
}

// Payment is money the store received for an order. A wrong one is voided,
// never deleted.
//
// A payment made online (ADR 0039 section 3) also names the Cobrança and
// the attempt that produced it, carries the card cost the client paid on
// top ("Acréscimo do cartão"), which never counts towards the order, and
// what was refunded of it through the provider.
type Payment struct {
	id         shared.PaymentID
	kind       PaymentKind
	amount     shared.Money
	method     PaymentMethod
	by         shared.UserID
	at         time.Time
	voidedBy   shared.UserID
	voidedAt   time.Time
	voidReason string

	charge       shared.ChargeID
	attempt      shared.ChargeAttemptID
	installments int          // a card payment's installments; 0 otherwise
	cardCost     shared.Money // what the client paid on top of amount; zero unless the client pays the card cost
	refunded     shared.Money // what went back through the provider and no longer counts
}

// ID returns the payment's id.
func (p Payment) ID() shared.PaymentID { return p.id }

// Kind returns what the payment pays.
func (p Payment) Kind() PaymentKind { return p.kind }

// Amount returns how much was received.
func (p Payment) Amount() shared.Money { return p.amount }

// Method returns how it was received.
func (p Payment) Method() PaymentMethod { return p.method }

// RecordedBy returns who recorded it and when.
func (p Payment) RecordedBy() (shared.UserID, time.Time) { return p.by, p.at }

// Voided reports whether the payment was voided.
func (p Payment) Voided() bool { return !p.voidedAt.IsZero() }

// Online reports whether the payment came through the store's payment
// provider account, recorded by the system (ADR 0039 section 3). Nobody
// voids it by hand: money that arrived goes back through a refund.
func (p Payment) Online() bool { return !p.attempt.IsZero() }

// Charge returns the Cobrança and the attempt that produced an online
// payment, and false for one recorded by hand.
func (p Payment) Charge() (shared.ChargeID, shared.ChargeAttemptID, bool) {
	return p.charge, p.attempt, p.Online()
}

// Installments returns the number of installments of an online card
// payment, 1 to 12, and 0 for any other payment.
func (p Payment) Installments() int { return p.installments }

// CardCost returns "Acréscimo do cartão": what the client paid on top of
// Amount because the store passes the card cost on (ADR 0039 section 3). It
// never counts towards the deposit, the balance or the total; reports show
// it apart. It is zero for every other payment.
func (p Payment) CardCost() shared.Money { return p.cardCost }

// Refunded returns what went back to the client through the provider. A
// partial refund lowers what the payment counts by that much (ADR 0039
// section 7); a full one voids the payment.
func (p Payment) Refunded() shared.Money { return p.refunded }

// Counted returns what the payment counts towards the order: its amount
// less what was refunded, and zero once voided.
func (p Payment) Counted() shared.Money {
	if p.Voided() {
		return mustMoney(0, p.amount.Currency())
	}
	return mustMoney(p.amount.Cents()-p.refunded.Cents(), p.amount.Currency())
}

// Void returns who voided the payment, when and why, and false when it was
// not voided.
func (p Payment) Void() (by shared.UserID, at time.Time, reason string, ok bool) {
	return p.voidedBy, p.voidedAt, p.voidReason, p.Voided()
}

// PaymentSpec is a payment to record.
type PaymentSpec struct {
	ID     shared.PaymentID
	Kind   PaymentKind
	Amount shared.Money
	Method PaymentMethod
	By     shared.Principal
	At     time.Time
	Today  shared.CivilDate // At in the store's time zone
}

// RecordPayment records a payment and reports whether it confirmed the
// deposit: the deposit payments that are not voided by hand reach the
// deposit due, when they did not before; what went back through the
// provider still counts, so a refund never re-arms it (depositReached).
// The deposit due is then fixed at that amount. Unless the owner released
// the order, the release date becomes Today and every date counts from it;
// the promise follows unless it was changed by hand (ADR 0030). A confirmation on an order waiting for its deposit also
// moves the order on, as the system (see moveOnFromDeposit). It returns
// ErrAwaitingCheckout while the order awaits its checkout payment,
// ErrOnlineOnly for a store page order (OnlineOnly), ErrOrderClosed after
// handover or cancel, a ValidationError for an unknown
// kind or method or an amount that is not above zero, and
// ErrPaymentExceedsDue for an amount above the balance due.
func (o *Order) RecordPayment(s PaymentSpec) (depositConfirmed bool, err error) {
	if o.AwaitsCheckout() {
		// Only the system records the checkout payment, from Asaas: a
		// payment to the manual PIX key can't be enforced (ADR 0046 answer 2).
		return false, ErrAwaitingCheckout
	}
	if o.OnlineOnly() {
		// Product rule: a store page order, open before ADR 0048 included,
		// is paid only through Asaas; staff never record its money by hand
		// (ADR 0048 answers 2 and 3). Voiding an old entry stays allowed.
		return false, ErrOnlineOnly
	}
	if err := o.admit(s); err != nil {
		return false, err
	}
	zero := mustMoney(0, o.currency())
	return o.addPayment(Payment{
		id: s.ID, kind: s.Kind, amount: s.Amount, method: s.Method, by: s.By.UserID(), at: s.At,
		cardCost: zero, refunded: zero,
	}, s.Today), nil
}

// addPayment appends a payment already checked against the order, records
// it in the history, and applies a deposit it confirms (see RecordPayment).
// It reports whether it confirmed the deposit.
func (o *Order) addPayment(p Payment, today shared.CivilDate) bool {
	wasPaid := o.depositReached()
	o.payments = append(o.payments, p)
	o.addHistory(HistoryEntry{
		Kind: HistoryPayment, By: p.by, At: p.at, Payment: p.id, Amount: p.amount, PaymentKind: p.kind,
		PaymentMethod: p.method, Online: p.Online(), Installments: p.installments,
	})
	confirmed := !wasPaid && o.depositReached()
	if !confirmed {
		return false
	}
	if o.depositFrozen == nil {
		due := o.DepositDue().Cents()
		o.depositFrozen = &due
	}
	// A deposit paid again after a void releases the order again, from the
	// day it was paid; an owner's release stands.
	if o.releasedBy.IsZero() {
		o.release(today)
	}
	o.moveOnFromDeposit(p.at)
	return true
}

// admit returns why the order can't take payment s now, or nil.
func (o *Order) admit(s PaymentSpec) error {
	if o.Closed() {
		return ErrOrderClosed
	}
	if err := o.checkPayment(s); err != nil {
		return err
	}
	if o.HasPendingSourcing() {
		return ErrSourcingPending
	}
	if s.Amount.Cents() > o.BalanceDue().Cents() {
		return ErrPaymentExceedsDue
	}
	return nil
}

func (o *Order) checkPayment(s PaymentSpec) error {
	if s.ID.IsZero() || s.Today.IsZero() {
		return shared.ErrInvalid
	}
	var errs []error
	if !s.Kind.Valid() {
		errs = append(errs, fieldError("kind", msgPaymentKind))
	}
	if !s.Method.Valid() {
		errs = append(errs, fieldError("method", msgPaymentMethod))
	}
	if s.Amount.Cents() <= 0 || s.Amount.Currency() != o.currency() {
		errs = append(errs, fieldError("amountCents", msgAmount))
	}
	return shared.MergeValidation(errs...)
}

// VoidPayment marks a wrong payment void, on behalf of by, with a reason.
// It stays in the history and no longer counts toward the deposit or the
// balance. Voiding a deposit never undoes the release: purchases and dates
// may already depend on it. It returns ErrPaymentNotFound, a
// ValidationError for a payment already void or a reason that is empty or
// over 500 characters, and ErrOnlinePaymentNotVoidable for a payment made
// online, which only a refund through the provider takes back
// (RefundPayment). Only the owner may void (order:override), which the app
// layer checks.
func (o *Order) VoidPayment(id shared.PaymentID, reason string, by shared.Principal, now time.Time) error {
	i := o.paymentIndex(id)
	if i < 0 {
		return ErrPaymentNotFound
	}
	if o.payments[i].Voided() {
		return fieldError("paymentId", msgPaymentVoided)
	}
	if o.payments[i].Online() {
		// Product rule: real money that arrived goes back through a refund,
		// never a void by hand (ADR 0039 section 3).
		return refuse(ErrOnlinePaymentNotVoidable, "paymentId", msgOnlinePaymentVoid)
	}
	reason, err := requiredReason(reason)
	if err != nil {
		return err
	}
	p := &o.payments[i]
	p.voidedBy, p.voidedAt, p.voidReason = by.UserID(), now, reason
	o.addHistory(HistoryEntry{Kind: HistoryPaymentVoided, By: by.UserID(), At: now, Payment: id, Amount: p.amount, Reason: reason})
	return nil
}

func (o *Order) paymentIndex(id shared.PaymentID) int {
	for i, p := range o.payments {
		if p.id == id {
			return i
		}
	}
	return -1
}

const maxReasonLength = 500

// requiredReason trims a reason and refuses an empty one or one over 500
// characters.
func requiredReason(reason string) (string, error) {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return "", fieldError("reason", msgReason)
	}
	return optionalReason(reason)
}

// optionalReason trims a reason and refuses one over 500 characters.
func optionalReason(reason string) (string, error) {
	reason = strings.TrimSpace(reason)
	if utf8.RuneCountInString(reason) > maxReasonLength {
		return "", fieldError("reason", msgReasonTooLong)
	}
	return reason, nil
}
