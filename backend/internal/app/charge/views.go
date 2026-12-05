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
	// AnticipationPayer is who pays card anticipation ("Taxa de
	// antecipação", ADR 0048 choice H); it acts only while Anticipation is
	// on. Empty for a store with no account.
	AnticipationPayer charge.AnticipationPayer
	// FeeRate is the store's Taxa do Encomendo, for "{taxa} de cada
	// pagamento online" and the terms step, so it is set with no account too
	// (ADR 0048 section 4).
	FeeRate charge.FeeRate
	// AnticipationEstimate is what anticipating a card costs the store, for
	// the note by "Antecipação automática do cartão" (ADR 0048 section 5).
	// Nil for an account that is not approved.
	AnticipationEstimate *AnticipationEstimate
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
	// AnticipationCost is Asaas's monthly cost of anticipating the card, nil
	// when the account's fees don't say (the table in configuration has no
	// such figure).
	AnticipationCost *AnticipationCost
	// TermsAccepted is the version the owner accepted, TermsCurrent the
	// version now; NeedsTerms is true when the owner must accept again.
	TermsAccepted, TermsCurrent int
	NeedsTerms                  bool
	// Minimum is the least an online payment may be.
	Minimum shared.Money
}

// StatusView is all the staff roles that write orders, and those that edit
// Página da loja, learn of the store's account: whether it takes online
// payments, and the least an online payment may be. Never its details.
type StatusView struct {
	Approved bool
	Minimum  shared.Money
}

// AnticipationCost is what Asaas charges to anticipate card receivables, as
// it reports it for the account: a monthly percent in basis points (249 is
// 2,49% a month) for a card in 1x and for a card in installments.
type AnticipationCost struct{ OneBP, InstallmentBP int }

// AnticipationEstimate is the cost of anticipating a card as the store's
// card terms price it (ADR 0048 choices F and G): the rates in use, where
// they came from ("(estimado)" for the table), whether Asaas reported a
// rate so high the table replaced it, and the cost of R$ 1.000,00 in 1x
// and in 3x.
type AnticipationEstimate struct {
	Rates charge.AnticipationRates
	// SuspectBP is the highest rate Asaas reported, in basis points per
	// month, when it is above charge.MaxAnticipationBasisPoints ("O Asaas
	// informou {taxa} ao mês…"); zero otherwise.
	SuspectBP int
	Examples  []AnticipationExample
}

// AnticipationExample is "R$ 1.000,00 em 3x: cerca de R$ 49,80".
type AnticipationExample struct {
	Installments int
	Amount, Cost shared.Money
}

// exampleCents is the amount of the examples: R$ 1.000,00.
const exampleCents = 100_000

// estimateOf returns the estimate of the rates resolved from what Asaas
// reported.
func estimateOf(rates charge.AnticipationRates, reported Fees) *AnticipationEstimate {
	out := &AnticipationEstimate{Rates: rates}
	if rates.Suspect() {
		out.SuspectBP = max(reported.AnticipationOneBP, reported.AnticipationInstallmentBP)
	}
	amount := money(exampleCents, Currency)
	for _, n := range []int{1, 3} {
		cost, err := charge.AnticipationEstimate(amount, n, rates)
		if err != nil {
			return nil // resolved rates always price; a failure leaves the note out
		}
		out.Examples = append(out.Examples, AnticipationExample{Installments: n, Amount: amount, Cost: cost})
	}
	return out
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
	// Anticipation is the estimate of what anticipating a card made while
	// anticipation was on costs the store ("Antecipação: cerca de R$ …"),
	// and AnticipationEstimated is true when the server's table priced it
	// ("(estimado)"). The owner's alone (ADR 0048 section 5): nil and false
	// in every other role's view, and for a Pix or a card made with
	// anticipation off.
	Anticipation          *shared.Money
	AnticipationEstimated bool
	// Refundable is the most "Devolver pelo Asaas" may ask for now, towards
	// the order, zero while the attempt holds no money. RefundWholeOnly is
	// true for a card in installments: it goes back whole.
	Refundable      shared.Money
	RefundWholeOnly bool
}

// EventKind says what an OrderCharge's event records.
type EventKind string

// The kinds of a Cobrança's events, in the order screen's words: "Ana criou
// uma cobrança de {valor}", "Ana cancelou a cobrança" ("O sistema cancelou a
// cobrança de {valor} (o pedido mudou)" when By is zero), "Ana pediu a
// devolução de {valor}".
const (
	EventCreated         EventKind = "created"
	EventCancelled       EventKind = "cancelled"
	EventRefundRequested EventKind = "refund_requested"
)

// Event is one thing that happened to a Cobrança. By is zero for the
// system and for a Cobrança the client made; ByName is empty then, and for a
// person who left the team. Amount is the Cobrança's for created and
// cancelled, and the refund's for refund_requested.
type Event struct {
	Kind   EventKind
	At     time.Time
	By     shared.UserID
	ByName string
	Amount shared.Money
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
	// Events are what happened to it, oldest first: made (by staff only),
	// cancelled, refund asked.
	Events []Event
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
		max, whole := a.Refundable()
		av := AttemptView{Refundable: max, RefundWholeOnly: whole,
			ID: a.ID(), Method: a.Method(), Installments: a.Installments(), Amount: p.Amount, CardCost: p.CardCost,
			Total: p.Total, State: a.State(), Refunded: refunded, Payment: pay, PixExpiresAt: a.Provider().PixExpiry,
			CreatedAt: a.CreatedAt(),
		}
		if owner {
			fee := p.Fee
			av.Fee, av.FeeRefunded = &fee, &feeBack
			if p.AnticipationSource != "" {
				est := p.Anticipation
				av.Anticipation, av.AnticipationEstimated = &est, p.AnticipationSource == charge.AnticipationFromTable
			}
		}
		v.Attempts = append(v.Attempts, av)
	}
	return v
}
