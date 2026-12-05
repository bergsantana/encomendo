package billing

import (
	"time"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/billing"
	"github.com/bergsantana/encomendo/backend/internal/domain/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// TermsVersion is the version of the terms the Dono accepts with the Dados
// de cobrança (C18): the store terms with their plans section and the
// payment terms they point to, "versão {v}" on the box of Plano
// (docs/product/design-document.md, "Dados de cobrança"). It is the
// payment terms' own version, app/charge's TermsVersion, which this package
// may not import (one context never reaches into another's app layer);
// adapter/http/handler/dto's test keeps the two equal.
const TermsVersion = 2

// DetailsRequest is "Dados de cobrança" as sent.
type DetailsRequest struct {
	Details       billing.DetailsInput
	AcceptedTerms bool
	Key           appshared.IdempotencyKey
}

// ChangeRequest is "Mudar de plano", or the plan chosen to reactivate a
// cancelled subscription: the catalogue row, at its current version.
type ChangeRequest struct {
	To  billing.PlanRef
	Key appshared.IdempotencyKey
}

// PayMode is how the Dono pays an invoice.
type PayMode string

// The ways to pay (ADR 0049 section 6).
const (
	// PayAny is "Pagar": Pix, boleto or a card in full on Asaas's page.
	PayAny PayMode = "any"
	// PayCardInstallments is "Pagar no cartão em até 12x", yearly invoices
	// only, with the "Acréscimo do cartão".
	PayCardInstallments PayMode = "card_installments"
)

// PayRequest is "Pagar" on one invoice. Installments is read only for
// PayCardInstallments.
type PayRequest struct {
	Invoice      shared.ID
	Mode         PayMode
	Installments int
	Key          appshared.IdempotencyKey
}

// PendingView is the plan change marked for later. EffectiveOn is unset
// for the reactivation choice, which applies when paid.
type PendingView struct {
	Plan        billing.PlanRef
	EffectiveOn shared.CivilDate
}

// PlanView is the store's plan as every role reads it (getStorePlan): the
// features drive the menu and the banners.
type PlanView struct {
	Plan        billing.PlanRef
	State       billing.State
	TrialEndsOn shared.CivilDate
	PeriodEnd   shared.CivilDate
	GraceEndsOn shared.CivilDate
	Features    []billing.Feature
	Pending     *PendingView
	// CancelOn is the day a pending or taken cancel takes or took effect;
	// unset with none.
	CancelOn shared.CivilDate
	// TrialDaysLeft is the days from today to the trial's end, never below
	// zero; nil unless on a trial that started. CancelDaysLeft is the days
	// to a pending cancel; nil unless one is pending. Both count the
	// billing calendar's days, so the web counts none.
	TrialDaysLeft  *int
	CancelDaysLeft *int
	// SuspendedOn is the day the store was suspended for not paying; unset
	// unless suspended.
	SuspendedOn shared.CivilDate
	// OverdueOn is the due date of the invoice that made the subscription
	// past due; unset unless past due or suspended.
	OverdueOn shared.CivilDate
	// FirstInvoiceOn is the day the first invoice is due, the trial's end;
	// unset unless on a trial that started.
	FirstInvoiceOn shared.CivilDate
	// Unpaid reports the store unpaid for billing (suspended or cancelled,
	// C4): staff are refused and the Dono lands on Plano.
	Unpaid bool
}

// PlanPriceView is one card of "Planos".
type PlanPriceView struct {
	Plan           billing.PlanRef
	Price          shared.Money
	FeeBasisPoints int
	Rank           int
	Features       []billing.Feature
	// YearlySaving is what a yearly row saves against twelve months of the
	// same plan; zero on a monthly row.
	YearlySaving shared.Money
}

// InvoiceView is one Fatura.
type InvoiceView struct {
	ID          shared.ID
	Kind        billing.InvoiceKind
	Plan        billing.PlanRef
	PeriodStart shared.CivilDate
	PeriodEnd   shared.CivilDate
	Amount      shared.Money
	Due         shared.CivilDate
	State       billing.InvoiceState
	PaidAt      time.Time
	// PaidOn is PaidAt's day on the billing calendar ("Paga em {data}").
	PaidOn             shared.CivilDate
	VoidReason         billing.VoidReason
	AllowsInstallments bool
	// Overdue reports an open invoice past the day after its due date
	// ("Vencida").
	Overdue bool
	// Installments and Surcharge are the card's installments and the
	// "Acréscimo do cartão" of the confirmed payment that paid the invoice
	// in installments; 0 and zero otherwise.
	Installments int
	Surcharge    shared.Money
}

// CancelOutcomeView is when "Cancelar assinatura" asked now takes effect,
// for the confirmation that names the date.
type CancelOutcomeView struct {
	EffectiveOn shared.CivilDate
	AtOnce      bool
}

// View is Configurações › Plano for the Dono (getBilling).
type View struct {
	PlanView
	Version int
	// Details are the Dados de cobrança with the document masked; nil when
	// none were given.
	Details      *billing.MaskedDetails
	TermsVersion int
	// TermsAccepted is the version the Dono accepted; 0 for none.
	TermsAccepted int
	Plans         []PlanPriceView
	OpenInvoices  []InvoiceView
	// CancelOutcome is nil when the subscription can't be cancelled now
	// (suspended, cancelled, the trial not started, a proration open).
	CancelOutcome *CancelOutcomeView
}

// ChangePreviewView is what "Mudar de plano" would do (previewPlanChange).
type ChangePreviewView struct {
	To              billing.PlanRef
	Effective       billing.Effective
	EffectiveOn     shared.CivilDate
	Charge          shared.Money
	Waived          bool
	FeeBasisPoints  int
	RemovesFeatures []billing.Feature
	// Reissues reports a change at once on an unpaid period: the open
	// invoice is issued again at the new plan, with no proration.
	Reissues bool
	// DaysLeft and Until are the days an upgrade's proration prices, to
	// the period's end; 0 and unset for every other change.
	DaysLeft int
	Until    shared.CivilDate
}

// InvoicePage is one page of Faturas, newest first.
type InvoicePage struct {
	Items []InvoiceView
	Next  string
}

// InstallmentLineView is one line of "Em quantas vezes?".
type InstallmentLineView struct {
	Installments int
	Installment  shared.Money
	Total        shared.Money
	Surcharge    shared.Money
}

// PayView is where the Dono pays (payInvoice): Asaas's page, and what it
// charges in all.
type PayView struct {
	InvoiceURL string
	Total      shared.Money
	Surcharge  shared.Money
}

func planView(st *state, now time.Time) PlanView {
	s := st.sub
	v := PlanView{
		Plan: s.Plan(), State: s.State(), TrialEndsOn: s.TrialEndsOn(), PeriodEnd: s.PeriodEnd(),
		GraceEndsOn: s.GraceEndsOn(), Features: s.Features(st.cat), SuspendedOn: s.SuspendedOn(),
		OverdueOn: s.OverdueOn(st.invoices, now), Unpaid: s.State().StoreUnpaid(),
	}
	if p, ok := s.PendingChange(); ok {
		v.Pending = &PendingView{Plan: p.Plan, EffectiveOn: p.EffectiveOn}
	}
	if c, ok := s.Cancel(); ok {
		v.CancelOn = c.EffectiveOn
	}
	if n, ok := s.TrialDaysLeft(now); ok {
		v.TrialDaysLeft, v.FirstInvoiceOn = &n, s.TrialEndsOn()
	}
	if n, ok := s.CancelDaysLeft(now); ok {
		v.CancelDaysLeft = &n
	}
	return v
}

// invoiceView is inv as Faturas shows it; paidBy is the confirmed payment
// that paid it, nil for none.
func invoiceView(inv *billing.Invoice, paidBy *billing.Payment, now time.Time) InvoiceView {
	v := InvoiceView{
		ID: inv.ID(), Kind: inv.Kind(), Plan: inv.Plan(), PeriodStart: inv.PeriodStart(), PeriodEnd: inv.PeriodEnd(),
		Amount: inv.Amount(), Due: inv.Due(), State: inv.State(), PaidAt: inv.PaidAt(), VoidReason: inv.VoidReason(),
		AllowsInstallments: inv.AllowsInstallments(), Overdue: inv.Overdue(now),
	}
	if !v.PaidAt.IsZero() {
		v.PaidOn = billing.Today(v.PaidAt)
	}
	if paidBy != nil && paidBy.Source() == billing.PaymentInstallments {
		v.Installments, v.Surcharge = paidBy.Installments(), paidBy.Surcharge()
	}
	return v
}

func plansView(cat *billing.Catalogue) []PlanPriceView {
	plans := cat.Plans()
	out := make([]PlanPriceView, len(plans))
	for i, p := range plans {
		out[i] = PlanPriceView{
			Plan: p.Ref, Price: p.Price, FeeBasisPoints: p.FeeBasisPoints, Rank: p.Rank, Features: p.Features,
			YearlySaving: cat.YearlySaving(p),
		}
	}
	return out
}

func linesView(lines []charge.InstallmentLine) []InstallmentLineView {
	out := make([]InstallmentLineView, len(lines))
	for i, l := range lines {
		out[i] = InstallmentLineView{Installments: l.Count, Installment: l.Installment, Total: l.Total, Surcharge: l.CardCost}
	}
	return out
}
