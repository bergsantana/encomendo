package asaasfake

import (
	"errors"
	"fmt"
	"sort"
	"time"
)

// failure is a refusal with Asaas's code and text.
type failure struct{ code, desc string }

func (f *failure) Error() string { return f.desc }

// ErrNotFound is returned by the actions for an id the fake does not hold.
var ErrNotFound = errors.New("asaasfake: not found")

// setStatus sets the account's general status and the three parts with it,
// and queues ACCOUNT_STATUS_GENERAL_APPROVAL_<status>; mu is held.
func (s *Server) setStatus(acc *account, status string) {
	acc.general = status
	c, b, d := statusParts(status)
	s.enqueue(acc, "ACCOUNT_STATUS_GENERAL_APPROVAL_"+status, map[string]any{
		"accountStatus": map[string]any{"id": s.uuid(), "commercialInfo": c, "bankAccountInfo": b, "documentation": d, "general": status},
	})
}

// SetStatus sets an account's approval to PENDING, AWAITING_APPROVAL,
// APPROVED or REJECTED and sends the matching webhook.
func (s *Server) SetStatus(accountID, status string) error {
	switch status {
	case "PENDING", "AWAITING_APPROVAL", "APPROVED", "REJECTED":
	default:
		return fmt.Errorf("asaasfake: unknown status %q", status)
	}
	s.mu.Lock()
	acc := s.accounts[accountID]
	if acc == nil {
		s.mu.Unlock()
		return ErrNotFound
	}
	s.setStatus(acc, status)
	s.mu.Unlock()
	s.flush()
	return nil
}

// Approve approves an account (ACCOUNT_STATUS_GENERAL_APPROVAL_APPROVED).
func (s *Server) Approve(accountID string) error { return s.SetStatus(accountID, "APPROVED") }

// DisableKey makes an account's key answer 401, as Asaas does for a key
// unused for three months.
func (s *Server) DisableKey(accountID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	acc := s.accounts[accountID]
	if acc == nil {
		return ErrNotFound
	}
	acc.keyDisabled = true
	return nil
}

// pay marks a payment paid, a Pix or boleto as RECEIVED and a card as
// CONFIRMED, and queues the event; mu is held. A payment of billingType
// UNDEFINED takes the method the payer picked on the invoice page (PIX,
// BOLETO or CREDIT_CARD, Pix when none), and shows it from then on; any
// other keeps its own, and a different pick is refused.
func (s *Server) pay(p *payment, base, method string) error {
	if p.deleted || p.status != "PENDING" && p.status != "OVERDUE" {
		return fmt.Errorf("a cobrança %s não está aguardando pagamento", p.id)
	}
	switch {
	case p.billingType == "UNDEFINED" && method == "":
		p.billingType = "PIX"
	case p.billingType == "UNDEFINED":
		p.billingType = method
	case method != "" && method != p.billingType:
		return fmt.Errorf("a cobrança %s é %s, não %s", p.id, p.billingType, method)
	}
	event := "PAYMENT_CONFIRMED"
	p.status = "CONFIRMED"
	if p.billingType != "CREDIT_CARD" {
		p.status, event = "RECEIVED", "PAYMENT_RECEIVED"
	}
	p.paidAt = s.opts.Now()
	s.enqueue(s.owner(p), event, map[string]any{"payment": s.paymentJSON(p, base)})
	return nil
}

// Pay pays a payment, and every payment of its installment: a Pix or a
// boleto becomes RECEIVED (PAYMENT_RECEIVED), a card CONFIRMED
// (PAYMENT_CONFIRMED). A payment of the parent account that the payer has
// not chosen a method for is paid by Pix.
func (s *Server) Pay(paymentID string) error { return s.PayWith(paymentID, "") }

// PayWith is Pay with the method the payer picked on the invoice page of a
// payment of billingType UNDEFINED: PIX, BOLETO or CREDIT_CARD.
func (s *Server) PayWith(paymentID, method string) error {
	s.mu.Lock()
	err := s.payAll(paymentID, method)
	s.mu.Unlock()
	s.flush()
	return err
}

func (s *Server) payAll(paymentID, method string) error {
	p := s.payments[paymentID]
	if p == nil {
		return ErrNotFound
	}
	for _, q := range s.siblings(p) {
		if err := s.pay(q, s.publicBase(), method); err != nil {
			return err
		}
	}
	return nil
}

// Overdue makes a pending payment OVERDUE (PAYMENT_OVERDUE), as when its
// due date passes unpaid. An overdue payment can still be paid.
func (s *Server) Overdue(paymentID string) error {
	s.mu.Lock()
	p := s.payments[paymentID]
	var err error
	switch {
	case p == nil:
		err = ErrNotFound
	case p.deleted || p.status != "PENDING":
		err = fmt.Errorf("a cobrança %s não está aguardando pagamento", p.id)
	default:
		p.status = "OVERDUE"
		s.enqueue(s.owner(p), "PAYMENT_OVERDUE", map[string]any{"payment": s.paymentJSON(p, s.publicBase())})
	}
	s.mu.Unlock()
	s.flush()
	return err
}

// owner is the account a payment belongs to: a subaccount, or the parent.
func (s *Server) owner(p *payment) *account {
	if p.accountID == s.parent.id {
		return s.parent
	}
	return s.accounts[p.accountID]
}

// siblings are the payments of p's installment in order, or p alone.
func (s *Server) siblings(p *payment) []*payment {
	if p.installmentID == "" {
		return []*payment{p}
	}
	var out []*payment
	for _, id := range s.installments[p.installmentID] {
		out = append(out, s.payments[id])
	}
	return out
}

// Settle moves a confirmed card payment to RECEIVED (PAYMENT_RECEIVED), as
// when its money becomes available weeks later.
func (s *Server) Settle(paymentID string) error {
	s.mu.Lock()
	p := s.payments[paymentID]
	var err error
	switch {
	case p == nil:
		err = ErrNotFound
	case p.status != "CONFIRMED":
		err = fmt.Errorf("a cobrança %s não está confirmada", p.id)
	default:
		p.status = "RECEIVED"
		s.enqueue(s.owner(p), "PAYMENT_RECEIVED", map[string]any{"payment": s.paymentJSON(p, s.publicBase())})
	}
	s.mu.Unlock()
	s.flush()
	return err
}

// Chargeback marks a paid payment as charged back (PAYMENT_CHARGEBACK_REQUESTED).
func (s *Server) Chargeback(paymentID string) error {
	s.mu.Lock()
	p := s.payments[paymentID]
	var err error
	switch {
	case p == nil:
		err = ErrNotFound
	case !p.paid():
		err = fmt.Errorf("a cobrança %s não foi paga", p.id)
	default:
		p.status, p.chargeback = "CHARGEBACK_REQUESTED", "REQUESTED"
		s.enqueue(s.owner(p), "PAYMENT_CHARGEBACK_REQUESTED", map[string]any{"payment": s.paymentJSON(p, s.publicBase())})
	}
	s.mu.Unlock()
	s.flush()
	return err
}

// ChargebackLost makes a chargeback the store lost: the payment turns
// REFUNDED with its chargeback DISPUTE_LOST (PAYMENT_REFUNDED), the money
// taken back (adapter/asaas billing_assumptions.go, check B8). It needs a
// paid payment, or one whose chargeback is still open.
func (s *Server) ChargebackLost(paymentID string) error {
	s.mu.Lock()
	p := s.payments[paymentID]
	var err error
	switch {
	case p == nil:
		err = ErrNotFound
	case !p.paid() && p.chargeback == "":
		err = fmt.Errorf("a cobrança %s não foi paga", p.id)
	default:
		p.status, p.chargeback = "REFUNDED", "DISPUTE_LOST"
		s.enqueue(s.owner(p), "PAYMENT_REFUNDED", map[string]any{"payment": s.paymentJSON(p, s.publicBase())})
	}
	s.mu.Unlock()
	s.flush()
	return err
}

// Refund refunds cents of a paid payment, all of what is left when cents is
// zero, giving back the splits named. It is what POST /payments/{id}/refund
// does.
func (s *Server) Refund(paymentID string, cents int64, splits map[string]int64) error {
	s.mu.Lock()
	p := s.payments[paymentID]
	var err error
	if p == nil {
		err = ErrNotFound
	} else {
		err = s.refund(p, cents, splits, s.publicBase())
	}
	s.mu.Unlock()
	s.flush()
	return err
}

// refund applies Asaas's rules; mu is held. A full refund with no
// splitRefunds gives every split back (docs: "os repasses relacionados
// também são estornados"); a partial one gives back only the named ones.
func (s *Server) refund(p *payment, cents int64, named map[string]int64, base string) error {
	if !p.paid() {
		return &failure{"invalid_action", "Somente cobranças confirmadas ou recebidas podem ser estornadas."}
	}
	left := p.value - p.refunded()
	if cents == 0 {
		cents = left
	}
	if cents <= 0 || cents > left {
		return &failure{"invalid_value", "O valor do estorno excede o valor que pode ser estornado."}
	}
	r := refund{at: s.opts.Now(), amount: cents}
	ids := make([]string, 0, len(named))
	for id := range named {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		sp := findSplit(p, id)
		if sp == nil || named[id] <= 0 || named[id] > sp.amount-sp.refunded {
			return &failure{"invalid_split", "O estorno do split informado é inválido."}
		}
		sp.refunded += named[id]
		r.splits = append(r.splits, splitRefund{id: id, amount: named[id]})
	}
	if len(named) == 0 && cents == left {
		for i := range p.splits {
			sp := &p.splits[i]
			if back := sp.amount - sp.refunded; back > 0 {
				sp.refunded += back
				r.splits = append(r.splits, splitRefund{id: sp.id, amount: back})
			}
		}
	}
	p.refunds = append(p.refunds, r)
	event := "PAYMENT_PARTIALLY_REFUNDED"
	if p.refunded() == p.value {
		p.status, event = "REFUNDED", "PAYMENT_REFUNDED"
		for i := range p.splits {
			p.splits[i].status = "REFUNDED"
		}
	}
	s.enqueue(s.owner(p), event, map[string]any{"payment": s.paymentJSON(p, base)})
	return nil
}

func findSplit(p *payment, id string) *split {
	for i := range p.splits {
		if p.splits[i].id == id {
			return &p.splits[i]
		}
	}
	return nil
}

// PaymentInfo is a payment as the dev pages and tests see it.
type PaymentInfo struct {
	ID, AccountID, InstallmentID string
	Number                       int
	Method, Status               string
	AmountCents, RefundedCents   int64
	InvoiceURL                   string
	DueDate                      time.Time
	SuccessURL                   string
	// SubscriptionID is the subscription that generated the payment.
	SubscriptionID string
	// Parent is true for a payment of Encomendo's own account.
	Parent bool
}

// Payments lists the payments, oldest first.
func (s *Server) Payments() []PaymentInfo {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]PaymentInfo, 0, len(s.order))
	for _, id := range s.order {
		p := s.payments[id]
		status := p.status
		if p.deleted {
			status = "DELETED"
		}
		out = append(out, PaymentInfo{
			ID: p.id, AccountID: p.accountID, InstallmentID: p.installmentID, Number: p.installmentNumber,
			Method: p.billingType, Status: status, AmountCents: p.value, RefundedCents: p.refunded(),
			InvoiceURL: s.publicBase() + "/i/" + p.id, DueDate: p.dueDate, SuccessURL: p.successURL,
			SubscriptionID: p.subscriptionID, Parent: p.accountID == s.parent.id,
		})
	}
	return out
}
