package billing

import (
	"context"
	"errors"
	"fmt"

	"github.com/bergsantana/encomendo/backend/internal/domain/billing"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Pay opens Asaas's page for an open invoice ("Pagar", payInvoice): one
// payment by Pix, boleto or a card in full (PayAny), or a card in up to 12
// installments of a yearly plan's invoice with the "Acréscimo do cartão",
// re-priced here from Encomendo's card rates (PayCardInstallments, Q2). A
// payment still pending at Asaas for the same invoice, mode and total is
// reused. Otherwise the payment is inserted as creating, with its id as
// Asaas's externalReference, Asaas is called with no transaction open, and
// its answer is recorded in the store's system scope (0045: only the system
// updates a payment); the worker settles a creating row a crash left, by
// that reference, and is asked, in that scope too, to look within 15
// minutes. A retry with the same Idempotency-Key answers the same payment.
//
// It returns ErrIdempotencyKeyRequired, a ValidationError on "mode",
// ErrInvoiceNotFound, billing.ErrDetailsRequired before the Dados de
// cobrança reached Asaas, billing.NewPayment's errors (ErrInvoiceNotOpen, a
// ValidationError on "installments"), a *RefusedError and
// ErrProviderUnavailable.
func (s *Service) Pay(ctx context.Context, in PayRequest) (PayView, error) {
	by, err := s.staff(ctx, identity.PermBillingManage)
	if err != nil {
		return PayView{}, err
	}
	if in.Key.IsZero() {
		return PayView{}, ErrIdempotencyKeyRequired
	}
	spec, err := s.paySpec(ctx, in)
	if err != nil {
		return PayView{}, err
	}
	tenant := by.TenantID()
	prep, err := s.preparePay(ctx, tenant, in, spec)
	if err != nil || prep.ready {
		return payView(prep.payment), err
	}
	if err := s.askWorker(ctx, tenant); err != nil {
		return PayView{}, err
	}
	ref, err := s.createAtAsaas(ctx, prep)
	if errors.Is(err, ErrProviderRefused) {
		if cerr := s.cancelCreating(ctx, tenant, prep.payment.ID()); cerr != nil {
			return PayView{}, errors.Join(err, cerr)
		}
	}
	if err != nil {
		return PayView{}, err
	}
	return s.markCreated(ctx, tenant, prep.payment.ID(), ref)
}

// paySpec checks the mode and, for installments, reads the rates before
// any transaction.
func (s *Service) paySpec(ctx context.Context, in PayRequest) (billing.PaymentSpec, error) {
	switch in.Mode {
	case PayAny:
		return billing.PaymentSpec{Source: billing.PaymentOneOff, Installments: 1}, nil
	case PayCardInstallments:
		return billing.PaymentSpec{Source: billing.PaymentInstallments, Installments: in.Installments, Rates: s.rates(ctx)}, nil
	}
	return billing.PaymentSpec{}, invalid("mode", "Escolha como pagar.")
}

// payPrep is what the staff transaction of Pay decided.
type payPrep struct {
	payment  *billing.Payment
	customer string
	// ready: the payment is pending at Asaas (reused or replayed); answer
	// its page.
	ready bool
	// lookup: the payment was already creating before this call (a retry);
	// ask Asaas by its reference before making another.
	lookup bool
	label  string
}

func (s *Service) preparePay(ctx context.Context, tenant shared.TenantID, in PayRequest, spec billing.PaymentSpec) (payPrep, error) {
	var prep payPrep
	err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		st, err := s.load(ctx, tenant)
		if err != nil {
			return err
		}
		prep.customer = st.sub.AsaasCustomer()
		if prep.customer == "" {
			return billing.ErrDetailsRequired
		}
		replayed, ok, err := s.replayPay(ctx, tenant, in)
		if err != nil {
			return err
		}
		if ok {
			prep.payment = replayed
			prep.ready = replayed.State() != billing.PaymentCreating
			prep.lookup = !prep.ready
			prep.label = invoiceLabel(replayed.Invoice(), st)
			return nil
		}
		return s.newPayment(ctx, st, in, spec, &prep)
	})
	return prep, err
}

// replayPay returns the payment the key already made, if any. A payment
// that can no longer be paid answers billing.ErrInvoiceNotOpen.
func (s *Service) replayPay(ctx context.Context, tenant shared.TenantID, in PayRequest) (*billing.Payment, bool, error) {
	resource, ok, err := s.d.Idempotency.Recall(ctx, in.Key)
	if err != nil || !ok {
		return nil, false, err
	}
	id, err := shared.ParseID(resource)
	if err != nil {
		return nil, false, fmt.Errorf("the idempotency key names a bad payment id: %w", err)
	}
	p, err := s.d.Repo.Payment(ctx, tenant, id)
	if err != nil {
		return nil, false, err
	}
	if p.State() == billing.PaymentCancelled {
		return nil, false, billing.ErrInvoiceNotOpen
	}
	return p, true, nil
}

// newPayment prices a payment for the invoice now, reuses one still
// pending at Asaas with the same source, installments and total, or
// inserts it as creating.
func (s *Service) newPayment(ctx context.Context, st *state, in PayRequest, spec billing.PaymentSpec, prep *payPrep) error {
	inv, err := s.d.Repo.Invoice(ctx, st.sub.TenantID(), in.Invoice)
	if err != nil {
		return err
	}
	spec.ID, spec.Invoice, spec.Now = s.newID(), inv, s.d.Clock.Now()
	candidate, err := billing.NewPayment(spec)
	if err != nil {
		return err
	}
	prep.label = planLabel(inv.Plan())
	siblings, err := s.d.Repo.InvoicePayments(ctx, inv.TenantID(), inv.ID())
	if err != nil {
		return fmt.Errorf("read the invoice's payments: %w", err)
	}
	for _, p := range siblings {
		if p.Reusable(candidate) {
			prep.payment, prep.ready = p, true
			return s.d.Idempotency.Remember(ctx, in.Key, p.ID().String(), idempotencyTTL)
		}
	}
	if err := s.d.Repo.InsertPayment(ctx, candidate); err != nil {
		return fmt.Errorf("save the payment: %w", err)
	}
	prep.payment = candidate
	return s.d.Idempotency.Remember(ctx, in.Key, candidate.ID().String(), idempotencyTTL)
}

// createAtAsaas makes the payment at Asaas, or finds the one a crashed
// attempt made, by its reference.
func (s *Service) createAtAsaas(ctx context.Context, prep payPrep) (billing.AsaasRef, error) {
	p := prep.payment
	if prep.lookup {
		found, err := s.d.Provider.PaymentsByReference(ctx, p.ID().String())
		if err != nil {
			return billing.AsaasRef{}, fmt.Errorf("look the payment up at Asaas: %w", err)
		}
		if len(found) > 0 {
			return refOf(found[0]), nil
		}
	}
	pp, err := s.d.Provider.CreatePayment(ctx, PaymentInput{
		CustomerID: prep.customer, ExternalReference: p.ID().String(), AmountCents: p.Total().Cents(),
		Installments: p.Installments(), CardInstallments: p.Source() == billing.PaymentInstallments,
		DueDate: billing.Today(s.d.Clock.Now()), Description: "Encomendo, fatura do " + prep.label,
	})
	if err != nil {
		return billing.AsaasRef{}, fmt.Errorf("create the payment at Asaas: %w", err)
	}
	return refOf(pp), nil
}

// askWorker brings the store's next action within settleAfter, in the
// store's system scope, so the worker settles the payment being made when
// its webhook is lost or Pay stops halfway. A staff scope could only move
// a next action earlier and never set one from none (0045), and a
// suspended or cancelled subscription has none.
func (s *Service) askWorker(ctx context.Context, tenant shared.TenantID) error {
	sctx, err := asSystem(ctx, tenant)
	if err != nil {
		return err
	}
	if err := s.schedule(sctx, tenant); err != nil {
		return fmt.Errorf("ask the worker to settle the payment: %w", err)
	}
	return nil
}

// markCreated records Asaas's answer in the store's system scope. A payment
// the worker already settled is answered as it is.
func (s *Service) markCreated(ctx context.Context, tenant shared.TenantID, id shared.ID, ref billing.AsaasRef) (PayView, error) {
	sctx, err := asSystem(ctx, tenant)
	if err != nil {
		return PayView{}, err
	}
	var out *billing.Payment
	err = s.d.Tx.WithinTx(sctx, func(ctx context.Context) error {
		p, err := s.d.Repo.Payment(ctx, tenant, id)
		if err != nil {
			return err
		}
		out = p
		if p.State() != billing.PaymentCreating {
			return nil
		}
		if err := p.MarkCreated(ref); err != nil {
			return err
		}
		return s.d.Repo.SavePayment(ctx, p)
	})
	if err != nil {
		return PayView{}, fmt.Errorf("record the payment Asaas made: %w", err)
	}
	return payView(out), nil
}

// cancelCreating marks a payment Asaas refused to make as cancelled, in the
// store's system scope.
func (s *Service) cancelCreating(ctx context.Context, tenant shared.TenantID, id shared.ID) error {
	sctx, err := asSystem(ctx, tenant)
	if err != nil {
		return err
	}
	return s.d.Tx.WithinTx(sctx, func(ctx context.Context) error {
		p, err := s.d.Repo.Payment(ctx, tenant, id)
		if err != nil || p.State() != billing.PaymentCreating {
			return err
		}
		if err := p.Cancel(); err != nil {
			return err
		}
		return s.d.Repo.SavePayment(ctx, p)
	})
}

func payView(p *billing.Payment) PayView {
	if p == nil {
		return PayView{}
	}
	return PayView{InvoiceURL: p.Asaas().InvoiceURL, Total: p.Total(), Surcharge: p.Surcharge()}
}

// refOf is what Pay keeps of Asaas's answer.
func refOf(pp ProviderPayment) billing.AsaasRef {
	return billing.AsaasRef{
		PaymentID: pp.ID, InstallmentID: pp.InstallmentID, SubscriptionID: pp.SubscriptionID, InvoiceURL: pp.InvoiceURL,
	}
}

// invoiceLabel names the plan of an invoice of st's ledger, else the
// subscription's plan.
func invoiceLabel(invoice shared.ID, st *state) string {
	for _, inv := range st.invoices {
		if inv.ID() == invoice {
			return planLabel(inv.Plan())
		}
	}
	return planLabel(st.sub.Plan())
}

// planLabel is "plano Profissional (mensal)", as Asaas's descriptions say it.
func planLabel(ref billing.PlanRef) string {
	name := map[billing.PlanKey]string{
		billing.PlanBasico: "Básico", billing.PlanProfissional: "Profissional", billing.PlanAvancado: "Avançado",
	}[ref.Key]
	cycle := "mensal"
	if ref.Cycle == billing.CycleYearly {
		cycle = "anual"
	}
	return "plano " + name + " (" + cycle + ")"
}
