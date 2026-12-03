package charge

import (
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// AccountView is the owner's Pagamento screen: the account's state, its
// settings and what Asaas can do for it. It never carries the key, the
// webhook token or its reference.
type AccountView struct {
	// Exists is false for a store with no account yet: "Receber pelo
	// Asaas".
	Exists          bool
	ID              shared.PaymentAccountID
	State           charge.AccountState
	Reason          string // Asaas's reason for a rejection
	Approved        bool
	Anticipation    bool
	InstallmentCost charge.InstallmentCost
	// AnticipationAvailable is false when the account does not answer for
	// automatic anticipation (the screen says it is unavailable).
	AnticipationAvailable bool
	// OwnRates is false when the installment lines use the configured
	// table: "Se a loja negociou outra tarifa, ela não aparece aqui".
	OwnRates bool
	// Rates is the card rates table the installment lines use, the account's
	// own or the configured one (OwnRates says which). Its zero value for an
	// account that is not approved.
	Rates charge.Rates
	// TermsAccepted is the version the owner accepted, TermsCurrent the
	// version now; NeedsTerms is true when the owner must accept again.
	TermsAccepted, TermsCurrent int
	NeedsTerms                  bool
	// Minimum is the least an online payment may be.
	Minimum shared.Money
}

// MonthFeeView is one row of "Taxa do Encomendo › Ver por mês".
type MonthFeeView struct {
	Month                      shared.CivilDate
	Payments                   int
	Received, Fee, FeeReturned shared.Money
}

// AttemptView is one Pix code or card try of a Cobrança, for staff. Fee and
// FeeRefunded are the owner's alone and are nil in every other role's.
type AttemptView struct {
	ID           shared.ChargeAttemptID
	Method       charge.Method
	Installments int
	Amount       shared.Money // towards the order
	CardCost     shared.Money // "Acréscimo do cartão"
	Total        shared.Money // what the client pays
	State        charge.AttemptState
	Refunded     shared.Money // towards the order
	Payment      shared.PaymentID
	PixExpiresAt time.Time
	CreatedAt    time.Time
	Fee          *shared.Money
	FeeRefunded  *shared.Money
}

// OrderCharge is a Cobrança for staff, on the order screen.
type OrderCharge struct {
	ID     shared.ChargeID
	Order  shared.OrderID
	Kind   order.PaymentKind
	Amount shared.Money
	Origin charge.Origin
	// State is the charge's state, with an open staff charge past its
	// expiry shown as expired.
	State       charge.State
	ExpiresAt   time.Time
	CreatedBy   shared.UserID
	CreatedAt   time.Time
	NeedsRefund bool
	Attempts    []AttemptView
}

func chargeView(c *charge.Charge, role shared.Role, now time.Time) OrderCharge {
	exp, _ := c.ExpiresAt()
	v := OrderCharge{
		ID: c.ID(), Order: c.Order(), Kind: c.Kind(), Amount: c.Amount(), Origin: c.Origin(), State: c.State(),
		ExpiresAt: exp, CreatedBy: c.CreatedBy(), CreatedAt: c.CreatedAt(), NeedsRefund: c.NeedsRefund(),
	}
	if v.State == charge.StateOpen && !exp.IsZero() && !now.Before(exp) {
		v.State = charge.StateExpired
	}
	owner := identity.SeesCosts(role)
	for _, a := range c.Attempts() {
		p := a.Price()
		refunded, feeBack := a.Refunded()
		pay, _ := a.OrderPayment()
		av := AttemptView{
			ID: a.ID(), Method: a.Method(), Installments: a.Installments(), Amount: p.Amount, CardCost: p.CardCost,
			Total: p.Total, State: a.State(), Refunded: refunded, Payment: pay, PixExpiresAt: a.Provider().PixExpiry,
			CreatedAt: a.CreatedAt(),
		}
		if owner {
			fee := p.Fee
			av.Fee, av.FeeRefunded = &fee, &feeBack
		}
		v.Attempts = append(v.Attempts, av)
	}
	return v
}
