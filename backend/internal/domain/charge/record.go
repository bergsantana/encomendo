package charge

import (
	"fmt"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Record is a charge as a repository stores it.
type Record struct {
	Tenant    shared.TenantID
	ID        shared.ChargeID
	Order     shared.OrderID
	Kind      order.PaymentKind
	Amount    shared.Money
	Origin    Origin
	State     State
	ExpiresAt time.Time
	CreatedBy shared.UserID
	CreatedAt time.Time
	Attempts  []AttemptRecord
	Version   int
}

// AttemptRecord is an attempt as a repository stores it.
type AttemptRecord struct {
	ID           shared.ChargeAttemptID
	Method       Method
	Installments int
	Price        Price
	Provider     ProviderRefs
	State        AttemptState
	Refunded     shared.Money
	FeeRefunded  shared.Money
	Payment      shared.PaymentID
	CreatedAt    time.Time
}

// Record returns every field of the charge.
func (c *Charge) Record() Record {
	r := Record{
		Tenant: c.tenant, ID: c.id, Order: c.order, Kind: c.kind, Amount: c.amount, Origin: c.origin, State: c.state,
		ExpiresAt: c.expiresAt, CreatedBy: c.createdBy, CreatedAt: c.createdAt, Version: c.version,
	}
	for _, a := range c.attempts {
		r.Attempts = append(r.Attempts, AttemptRecord{
			ID: a.id, Method: a.method, Installments: a.installments, Price: a.price, Provider: a.refs, State: a.state,
			Refunded: a.refunded, FeeRefunded: a.feeRefunded, Payment: a.payment, CreatedAt: a.createdAt,
		})
	}
	return r
}

// Restore rebuilds a stored charge. It returns ErrInvalidRecord for a
// record that breaks a rule a charge always keeps: an unknown state, a
// staff charge without its expiry, or an attempt whose amounts don't add
// up, whose amount is not the charge's, or a second attempt with an order
// payment. It does not apply MinOnlineCents, so a stored charge stays
// readable if the minimum changes.
func Restore(r Record) (*Charge, error) {
	spec := NewSpec{
		Tenant: r.Tenant, ID: r.ID, Order: r.Order, Kind: r.Kind, Amount: r.Amount, Origin: r.Origin, By: r.CreatedBy, Now: r.CreatedAt,
	}
	if spec.check() != nil || !r.State.Valid() || r.Version < 1 || (r.Origin == OriginStaff) == r.ExpiresAt.IsZero() {
		return nil, fmt.Errorf("%w: charge %v", ErrInvalidRecord, r.ID)
	}
	c := &Charge{
		tenant: r.Tenant, id: r.ID, order: r.Order, kind: r.Kind, amount: r.Amount, origin: r.Origin, state: r.State,
		expiresAt: r.ExpiresAt, createdBy: r.CreatedBy, createdAt: r.CreatedAt, version: r.Version,
	}
	payments := 0
	for _, ar := range r.Attempts {
		if !validAttempt(ar, r.Amount) {
			return nil, fmt.Errorf("%w: attempt %v of charge %v", ErrInvalidRecord, ar.ID, r.ID)
		}
		if !ar.Payment.IsZero() {
			payments++
		}
		c.attempts = append(c.attempts, Attempt{
			id: ar.ID, method: ar.Method, installments: ar.Installments, price: ar.Price, refs: ar.Provider, state: ar.State,
			refunded: ar.Refunded, feeRefunded: ar.FeeRefunded, payment: ar.Payment, createdAt: ar.CreatedAt,
		})
	}
	if payments > 1 {
		return nil, fmt.Errorf("%w: charge %v has %d paid attempts", ErrInvalidRecord, r.ID, payments)
	}
	return c, nil
}

// validAttempt reports whether a stored attempt keeps the rules every
// attempt keeps. The stored fee is not recomputed: it is what was split
// when the attempt was made, at the attempt's own rate.
func validAttempt(a AttemptRecord, amount shared.Money) bool {
	p := a.Price
	cur := amount.Currency()
	sameCurrency := p.CardCost.Currency() == cur && p.Total.Currency() == cur && p.Fee.Currency() == cur &&
		p.Anticipation.Currency() == cur && a.Refunded.Currency() == cur && a.FeeRefunded.Currency() == cur
	switch {
	case a.ID.IsZero(), !a.Method.Valid(), !a.State.Valid(), a.CreatedAt.IsZero(), !sameCurrency:
		return false
	case a.Installments < 1 || a.Installments > MaxInstallments || (a.Method == MethodPix && a.Installments != 1):
		return false
	case p.Amount != amount, p.CardCost.IsNegative(), p.Total.Cents() != p.Amount.Cents()+p.CardCost.Cents():
		return false
	case p.Fee.IsNegative(), p.Fee.Cents() > p.Total.Cents(), !p.FeeRate.Valid(), !validAnticipation(a.Method, p):
		return false
	case a.Refunded.IsNegative(), a.Refunded.Cents() > p.Amount.Cents(), a.FeeRefunded.IsNegative(), a.FeeRefunded.Cents() > p.Fee.Cents():
		return false
	}
	return checkRefs(a.Method, a.Provider) == nil
}

// validAnticipation reports whether a stored price keeps the anticipation
// estimate's rule: an estimate above zero and a known source, both or
// neither, on a card only (ADR 0048 section 5).
func validAnticipation(m Method, p Price) bool {
	if p.AnticipationSource == "" {
		return p.Anticipation.IsZero()
	}
	return m == MethodCard && p.AnticipationSource.Valid() && p.Anticipation.Cents() > 0
}
