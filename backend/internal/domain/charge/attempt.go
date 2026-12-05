package charge

import (
	"fmt"
	"strings"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Method is how the client pays an attempt. The values are part of the API
// contract. Pix maps to order.MethodPix and card to order.MethodCreditCard
// on the order payment (ADR 0039 section 3).
type Method string

// The methods.
const (
	MethodPix  Method = "pix"
	MethodCard Method = "card"
)

// Valid reports whether m is a known method.
func (m Method) Valid() bool { return m == MethodPix || m == MethodCard }

// Price is what one attempt asks the provider for: the amount towards the
// order, the card cost on top, what the client pays and the Taxa do
// Encomendo on it, sent as a fixed split (ADR 0039 section 4), with the
// rate it was computed at (ADR 0048 choice E). A card made while
// anticipation is on also keeps the estimate of what anticipating it costs
// the store and where the rates came from, both or neither (ADR 0048
// section 5); the owner alone sees them.
type Price struct {
	Amount             shared.Money
	CardCost           shared.Money
	Total              shared.Money // Amount + CardCost: what the client pays
	Fee                shared.Money // Fee(Total, FeeRate)
	FeeRate            FeeRate
	Anticipation       shared.Money       // AnticipationEstimate of Total; zero when none
	AnticipationSource AnticipationSource // "" exactly when Anticipation is zero
}

// PriceSpec is what PriceOf needs.
type PriceSpec struct {
	Amount       shared.Money
	Method       Method
	Installments int       // 1 to 12 for a card; 1 (or 0) for Pix
	Terms        CardTerms // a card's terms; a Pix ignores them
	FeeRate      FeeRate   // the store's Taxa do Encomendo
}

// PriceOf prices an attempt: a Pix has no card cost (the store pays the
// provider's Pix fee, the user's answer 20); a card has CardCost, and,
// while anticipation is on, the estimate of what anticipating what the
// client pays costs (AnticipationEstimate on Total, since the provider
// anticipates the whole card), whoever pays it. The fee is Fee(Total,
// FeeRate). The app calls it before asking the provider for the payment,
// and AddAttempt prices the same way, so both agree. It returns
// ErrBelowMinimum for an amount below MinOnlineCents, ErrInvalidFeeRate, a
// ValidationError on "method" or "installments", the errors of CardCost,
// and ErrInvalidAnticipationRates for a card while anticipation is on with
// no usable rates.
func PriceOf(s PriceSpec) (Price, error) {
	if !PayableOnline(s.Amount) {
		return Price{}, ErrBelowMinimum
	}
	if !s.FeeRate.Valid() {
		return Price{}, fmt.Errorf("%w: %d basis points", ErrInvalidFeeRate, s.FeeRate)
	}
	zero := money(0, s.Amount.Currency())
	p := Price{Amount: s.Amount, CardCost: zero, Total: s.Amount, Anticipation: zero, FeeRate: s.FeeRate}
	switch s.Method {
	case MethodPix:
		if s.Installments > 1 || s.Installments < 0 {
			return Price{}, fieldError("installments", msgInstallments)
		}
	case MethodCard:
		if err := p.priceCard(s.Installments, s.Terms); err != nil {
			return Price{}, err
		}
	default:
		return Price{}, fieldError("method", msgMethod)
	}
	p.Fee = Fee(p.Total, s.FeeRate)
	return p, nil
}

// priceCard sets the card cost, the total and, while anticipation is on,
// the anticipation estimate of p.
func (p *Price) priceCard(installments int, terms CardTerms) error {
	cost, err := CardCost(p.Amount, installments, terms)
	if err != nil {
		return err
	}
	p.CardCost = cost
	p.Total = money(p.Amount.Cents()+cost.Cents(), p.Amount.Currency())
	if !terms.Anticipation {
		return nil
	}
	est, err := AnticipationEstimate(p.Total, installments, terms.AnticipationRates)
	if err != nil {
		return err
	}
	p.Anticipation, p.AnticipationSource = est, terms.AnticipationRates.Source()
	return nil
}

// ProviderRefs is what the provider answered for one attempt. Every id is
// opaque text (ADR 0039 section 14).
type ProviderRefs struct {
	Payment     string    // the provider's payment id
	Installment string    // the installment id of a card in installments; "" otherwise
	PixExpiry   time.Time // when a Pix code stops working; zero for a card
	InvoiceURL  string    // the provider's page where the client types the card; "" for Pix
}

// Attempt is one provider payment made for a Cobrança: one Pix code, or one
// card try in some installments. Only the Charge changes it.
type Attempt struct {
	id           shared.ChargeAttemptID
	method       Method
	installments int
	price        Price
	refs         ProviderRefs
	state        AttemptState
	refunded     shared.Money // towards the order, by refunds the provider confirmed
	feeRefunded  shared.Money
	payment      shared.PaymentID // the order payment it produced; zero before, and for "A devolver"
	createdAt    time.Time
}

// ID returns the attempt's id, also sent to the provider as its external
// reference.
func (a Attempt) ID() shared.ChargeAttemptID { return a.id }

// Method returns Pix or card.
func (a Attempt) Method() Method { return a.method }

// Installments returns the card's installments, 1 to 12; 1 for Pix.
func (a Attempt) Installments() int { return a.installments }

// Price returns the amount, the card cost, the total and the fee.
func (a Attempt) Price() Price { return a.price }

// Provider returns what the provider answered for it.
func (a Attempt) Provider() ProviderRefs { return a.refs }

// State returns the attempt's state.
func (a Attempt) State() AttemptState { return a.state }

// Refunded returns what was refunded of it, towards the order, and the
// part of the fee returned with it.
func (a Attempt) Refunded() (amount, fee shared.Money) { return a.refunded, a.feeRefunded }

// OrderPayment returns the order payment it produced, and false before or
// when it is "A devolver".
func (a Attempt) OrderPayment() (shared.PaymentID, bool) { return a.payment, !a.payment.IsZero() }

// CreatedAt returns when the attempt was made.
func (a Attempt) CreatedAt() time.Time { return a.createdAt }

// Expired reports whether a pending Pix code stopped working at now, so
// the page offers "Gerar outro código".
func (a Attempt) Expired(now time.Time) bool {
	return a.method == MethodPix && !a.refs.PixExpiry.IsZero() && !now.Before(a.refs.PixExpiry)
}

// Refundable returns the most a refund may ask for now, towards the order
// (what it counts less what was refunded), and whether it must be asked
// whole (a card in installments, and a payment "A devolver", which never
// counted on the order). It is zero for an attempt that holds no
// money to give back: pending, cancelled, refunded or contested.
func (a Attempt) Refundable() (max shared.Money, wholeOnly bool) {
	left := a.price.Amount.Cents() - a.refunded.Cents()
	if a.state == AttemptContested || !CanMoveAttempt(a.state, AttemptRefunded) || left <= 0 {
		return money(0, a.price.Amount.Currency()), false
	}
	return money(left, a.price.Amount.Currency()), a.state == AttemptToRefund || (a.method == MethodCard && a.installments > 1)
}

// FeeRefundFor returns the fee a refund of amount would give back, for the
// provider's split refund sent with it (ADR 0039 section 14).
func (a Attempt) FeeRefundFor(amount shared.Money) shared.Money {
	return FeeRefund(FeeRefundSpec{
		Fee: a.price.Fee, FeeRefunded: a.feeRefunded, Paid: a.price.Amount, RefundedBefore: a.refunded, Refund: amount,
	})
}

// checkRefs checks what the provider must have answered for method.
func checkRefs(method Method, r ProviderRefs) error {
	r.Payment, r.InvoiceURL = strings.TrimSpace(r.Payment), strings.TrimSpace(r.InvoiceURL)
	switch {
	case r.Payment == "":
		return fmt.Errorf("charge: attempt without the provider's payment id: %w", shared.ErrInvalid)
	case method == MethodPix && (r.PixExpiry.IsZero() || r.InvoiceURL != "" || r.Installment != ""):
		return fmt.Errorf("charge: a Pix attempt needs its expiry and nothing of a card: %w", shared.ErrInvalid)
	case method == MethodCard && (r.InvoiceURL == "" || !r.PixExpiry.IsZero()):
		return fmt.Errorf("charge: a card attempt needs its invoice page and no Pix expiry: %w", shared.ErrInvalid)
	}
	return nil
}
