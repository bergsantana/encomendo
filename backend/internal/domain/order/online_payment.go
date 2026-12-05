package order

import (
	"errors"
	"fmt"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// maxInstallments is the most installments a card payment takes (ADR 0039,
// the user's answer 3).
const maxInstallments = 12

// RefundReason is the reason the system writes when a full refund through
// the provider voids a payment (ADR 0039 section 7).
const RefundReason = "Devolvido pelo Asaas"

// errNotSystem means an online payment or refund came from a caller other
// than the system: a bug in the app layer, never bad input, so it matches no
// sentinel and becomes a logged 500.
var errNotSystem = errors.New("order: only the system records online payments and refunds")

// OnlinePaymentSpec is a payment made through the store's payment provider
// account, as the worker records it once the provider confirms it (ADR 0039
// section 3). By must be the system principal of the order's store. Amount
// is what counts towards the order; CardCost is what the client paid on top
// ("Acréscimo do cartão"), zero unless the client pays the card cost (the
// zero Money reads as zero). Method is MethodPix or MethodCreditCard:
// PaymentMethod does not change, the history adds "Asaas".
type OnlinePaymentSpec struct {
	PaymentSpec
	Charge       shared.ChargeID
	Attempt      shared.ChargeAttemptID
	Installments int // 1 to 12 for a card, 0 or 1 for Pix
	CardCost     shared.Money
}

// RecordOnlinePayment records a payment made online, as the system, and
// reports whether it confirmed the deposit. It follows RecordPayment
// exactly: the sinal releases the order and moves it on as a payment
// recorded by hand does. On an order awaiting its checkout payment (ADR
// 0046), a payment that covers CheckoutDue marks the term paid first, and
// then releases the order and moves it on, a sinal or the whole order
// alike. It returns the errors of RecordPayment, so a
// payment above the balance due is ErrPaymentExceedsDue: the rule stays,
// and the charge context marks the attempt "A devolver" instead (ADR 0039
// section 6). It returns a ValidationError for a method other than Pix or
// card, installments out of range, or a card cost that is negative, in
// another currency or on a Pix; shared.ErrInvalid without the charge or the
// attempt; and a plain error when By is not the system principal of the
// order's store.
func (o *Order) RecordOnlinePayment(s OnlinePaymentSpec) (depositConfirmed bool, err error) {
	// A Pix has no card cost, so a caller may leave it the zero Money.
	s.CardCost = orZero(s.CardCost, o.currency())
	if err := o.checkSystem(s.By); err != nil {
		return false, err
	}
	if s.Charge.IsZero() || s.Attempt.IsZero() {
		return false, fmt.Errorf("order: an online payment needs its charge and attempt: %w", shared.ErrInvalid)
	}
	if err := o.checkOnline(s); err != nil {
		return false, err
	}
	if err := o.admit(s.PaymentSpec); err != nil {
		return false, err
	}
	installments := s.Installments
	if s.Method == MethodPix {
		installments = 0
	}
	settled := o.settleCheckout(s.Amount)
	confirmed := o.addPayment(Payment{
		id: s.ID, kind: s.Kind, amount: s.Amount, method: s.Method, at: s.At,
		charge: s.Charge, attempt: s.Attempt, installments: installments,
		cardCost: s.CardCost, refunded: mustMoney(0, o.currency()),
	}, s.Today)
	if settled {
		o.releaseCheckout(s.Today, s.At)
	}
	return confirmed, nil
}

// checkSystem refuses a caller other than the system principal of the
// order's store.
func (o *Order) checkSystem(by shared.Principal) error {
	if by.Audience() != shared.AudienceSystem || by.TenantID() != o.tenant {
		return errNotSystem
	}
	return nil
}

// checkOnline checks what only an online payment carries.
func (o *Order) checkOnline(s OnlinePaymentSpec) error {
	var errs []error
	switch s.Method {
	case MethodPix:
		if s.Installments > 1 || s.Installments < 0 {
			errs = append(errs, fieldError("installments", msgInstallments))
		}
		if !s.CardCost.IsZero() {
			errs = append(errs, fieldError("cardCostCents", msgCardCost))
		}
	case MethodCreditCard:
		if s.Installments < 1 || s.Installments > maxInstallments {
			errs = append(errs, fieldError("installments", msgInstallments))
		}
	default:
		errs = append(errs, fieldError("method", msgPaymentMethod))
	}
	if s.CardCost.Currency() != o.currency() || s.CardCost.IsNegative() || s.CardCost.Cents() > maxAmountCents {
		errs = append(errs, fieldError("cardCostCents", msgCardCost))
	}
	return shared.MergeValidation(errs...)
}

// RefundSpec is a refund the provider confirmed for one online payment.
type RefundSpec struct {
	Payment shared.PaymentID
	Amount  shared.Money // what went back this time, towards the order; never the card cost
	By      shared.Principal
	At      time.Time
}

// RefundPayment applies a refund the provider confirmed, as the system,
// and reports whether it voided the payment (ADR 0039 section 7):
//
//   - a refund of everything the payment still counts voids it with the
//     reason RefundReason, "Devolvido pelo Asaas";
//   - a partial one raises what was refunded, and the payment counts that
//     much less towards the deposit and the balance.
//
// Neither undoes the release, as a void by hand doesn't: purchases and
// dates may already depend on it. It returns ErrPaymentNotFound,
// ErrNotOnlinePayment for a payment recorded by hand, a ValidationError on
// "paymentId" for a payment already void, ErrRefundExceedsPayment for an
// amount not above zero or above what the payment still counts,
// shared.ErrInvalid without the time, and a plain
// error when By is not the system principal of the order's store. A refund
// may reach a closed order: the money goes back all the same.
func (o *Order) RefundPayment(s RefundSpec) (voided bool, err error) {
	if err := o.checkSystem(s.By); err != nil {
		return false, err
	}
	if s.At.IsZero() {
		return false, fmt.Errorf("order: a refund needs its time: %w", shared.ErrInvalid)
	}
	i := o.paymentIndex(s.Payment)
	if i < 0 {
		return false, ErrPaymentNotFound
	}
	p := &o.payments[i]
	switch {
	case !p.Online():
		return false, ErrNotOnlinePayment
	case p.Voided():
		return false, fieldError("paymentId", msgPaymentVoided)
	}
	left := p.Counted()
	if s.Amount.Currency() != left.Currency() || s.Amount.Cents() <= 0 || s.Amount.Cents() > left.Cents() {
		return false, refuse(ErrRefundExceedsPayment, "amountCents", fmt.Sprintf(msgRefundAmount, left.PtBR()))
	}
	p.refunded = mustMoney(p.refunded.Cents()+s.Amount.Cents(), left.Currency())
	if s.Amount.Cents() < left.Cents() {
		o.addHistory(HistoryEntry{Kind: HistoryPaymentRefunded, At: s.At, Payment: p.id, Amount: s.Amount, Online: true})
		return false, nil
	}
	p.voidedAt, p.voidReason = s.At, RefundReason
	o.addHistory(HistoryEntry{Kind: HistoryPaymentVoided, At: s.At, Payment: p.id, Amount: p.amount, Reason: RefundReason, Online: true})
	return true, nil
}
