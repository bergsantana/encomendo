package dto

import (
	"time"

	appbilling "github.com/bergsantana/encomendo/backend/internal/app/billing"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/billing"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Configurações › Plano (ADR 0049 section 13). Every amount is in cents of
// BRL, calculated by the backend; the web only shows it. No schema here is
// ever part of a store page, tracking or client area answer: a client never
// learns of the store's bill (ADR 0049 section 8).

// PlanRef is the PlanRef schema: one row of the plan catalogue.
type PlanRef struct {
	Plan    billing.PlanKey `json:"plan"`
	Cycle   billing.Cycle   `json:"cycle"`
	Version int             `json:"version"`
}

func newPlanRef(r billing.PlanRef) PlanRef {
	return PlanRef{Plan: r.Key, Cycle: r.Cycle, Version: r.Version}
}

func (r PlanRef) ref() billing.PlanRef {
	return billing.PlanRef{Key: r.Plan, Cycle: r.Cycle, Version: r.Version}
}

// PendingPlanChange is the PendingPlanChange schema: the plan marked for
// later. effectiveOn is left out for a reactivation choice, which applies
// when its invoice is paid.
type PendingPlanChange struct {
	PlanRef
	EffectiveOn *shared.CivilDate `json:"effectiveOn,omitempty"`
}

// StorePlan is the StorePlan schema (getStorePlan): what every role reads
// for the menu and the banners. The dates are days in Brazil; each is left
// out while it does not apply.
type StorePlan struct {
	PlanRef
	State         billing.State      `json:"state"`
	TrialEndsAt   *shared.CivilDate  `json:"trialEndsAt,omitempty"`
	PeriodEnd     *shared.CivilDate  `json:"periodEnd,omitempty"`
	GraceEndsAt   *shared.CivilDate  `json:"graceEndsAt,omitempty"`
	Features      []billing.Feature  `json:"features"`
	PendingChange *PendingPlanChange `json:"pendingChange,omitempty"`
	CancelOn      *shared.CivilDate  `json:"cancelOn,omitempty"`
	// The countdowns and days the screens name, worked out by the backend
	// so the web counts no days (CLAUDE.md).
	TrialDaysLeft  *int              `json:"trialDaysLeft,omitempty"`
	CancelDaysLeft *int              `json:"cancelDaysLeft,omitempty"`
	FirstInvoiceOn *shared.CivilDate `json:"firstInvoiceOn,omitempty"`
	SuspendedOn    *shared.CivilDate `json:"suspendedOn,omitempty"`
	OverdueOn      *shared.CivilDate `json:"overdueOn,omitempty"`
	Unpaid         bool              `json:"unpaid"`
}

// dateOrNil is d, or nil for the zero date.
func dateOrNil(d shared.CivilDate) *shared.CivilDate {
	if d.IsZero() {
		return nil
	}
	return &d
}

// NewStorePlan maps the plan view.
func NewStorePlan(v appbilling.PlanView) StorePlan {
	out := StorePlan{
		PlanRef: newPlanRef(v.Plan), State: v.State, TrialEndsAt: dateOrNil(v.TrialEndsOn), PeriodEnd: dateOrNil(v.PeriodEnd),
		GraceEndsAt: dateOrNil(v.GraceEndsOn), Features: v.Features, CancelOn: dateOrNil(v.CancelOn),
		TrialDaysLeft: v.TrialDaysLeft, CancelDaysLeft: v.CancelDaysLeft, FirstInvoiceOn: dateOrNil(v.FirstInvoiceOn),
		SuspendedOn: dateOrNil(v.SuspendedOn), OverdueOn: dateOrNil(v.OverdueOn), Unpaid: v.Unpaid,
	}
	if out.Features == nil {
		out.Features = []billing.Feature{}
	}
	if v.Pending != nil {
		out.PendingChange = &PendingPlanChange{PlanRef: newPlanRef(v.Pending.Plan), EffectiveOn: dateOrNil(v.Pending.EffectiveOn)}
	}
	return out
}

// BillingDetails is the BillingDetails schema: the Dados de cobrança with
// the document masked; the whole one is never stored (C15).
type BillingDetails struct {
	Name     string `json:"name"`
	Email    string `json:"email"`
	Document string `json:"document"`
}

// PlanOffer is the PlanOffer schema: one card of "Planos".
type PlanOffer struct {
	PlanRef
	PriceCents     int64             `json:"priceCents"`
	FeeBasisPoints int               `json:"feeBasisPoints"`
	Rank           int               `json:"rank"`
	Features       []billing.Feature `json:"features"`
	// YearlySavingCents is set on a yearly row only: twelve months of the
	// plan less the yearly price, "Economize R$ …".
	YearlySavingCents *int64 `json:"yearlySavingCents,omitempty"`
}

// BillingInvoice is the BillingInvoice schema: one Fatura.
type BillingInvoice struct {
	ID                 shared.ID            `json:"id"`
	Kind               billing.InvoiceKind  `json:"kind"`
	Plan               PlanRef              `json:"plan"`
	PeriodStart        shared.CivilDate     `json:"periodStart"`
	PeriodEnd          shared.CivilDate     `json:"periodEnd"`
	AmountCents        int64                `json:"amountCents"`
	DueOn              shared.CivilDate     `json:"dueOn"`
	State              billing.InvoiceState `json:"state"`
	PaidAt             *time.Time           `json:"paidAt,omitempty"`
	PaidOn             *shared.CivilDate    `json:"paidOn,omitempty"`
	VoidReason         billing.VoidReason   `json:"voidReason,omitempty"`
	AllowsInstallments bool                 `json:"allowsInstallments"`
	Overdue            bool                 `json:"overdue"`
	// Installments and SurchargeCents are set only on an invoice paid on
	// the card in installments: "Paga no cartão em {n}x · Acréscimo do
	// cartão: R$ {valor}".
	Installments   *int   `json:"installments,omitempty"`
	SurchargeCents *int64 `json:"surchargeCents,omitempty"`
}

func newBillingInvoice(v appbilling.InvoiceView) BillingInvoice {
	out := BillingInvoice{
		ID: v.ID, Kind: v.Kind, Plan: newPlanRef(v.Plan), PeriodStart: v.PeriodStart, PeriodEnd: v.PeriodEnd,
		AmountCents: v.Amount.Cents(), DueOn: v.Due, State: v.State, VoidReason: v.VoidReason, AllowsInstallments: v.AllowsInstallments,
		Overdue: v.Overdue, PaidOn: dateOrNil(v.PaidOn),
	}
	if v.Installments > 0 {
		n, surcharge := v.Installments, v.Surcharge.Cents()
		out.Installments, out.SurchargeCents = &n, &surcharge
	}
	if !v.PaidAt.IsZero() {
		at := v.PaidAt.UTC()
		out.PaidAt = &at
	}
	return out
}

func newBillingInvoices(vs []appbilling.InvoiceView) []BillingInvoice {
	out := make([]BillingInvoice, len(vs))
	for i, v := range vs {
		out[i] = newBillingInvoice(v)
	}
	return out
}

// CancelOutcome is the CancelOutcome schema: when "Cancelar assinatura"
// asked now takes effect, for the confirmation that names the date.
type CancelOutcome struct {
	EffectiveOn shared.CivilDate `json:"effectiveOn"`
	AtOnce      bool             `json:"atOnce"`
}

// Billing is the Billing schema (getBilling): Configurações › Plano for the
// Dono.
type Billing struct {
	StorePlan
	Version       int              `json:"version"`
	Details       *BillingDetails  `json:"details,omitempty"`
	TermsVersion  int              `json:"termsVersion"`
	TermsAccepted int              `json:"termsAccepted"`
	Plans         []PlanOffer      `json:"plans"`
	OpenInvoices  []BillingInvoice `json:"openInvoices"`
	CancelOutcome *CancelOutcome   `json:"cancelOutcome,omitempty"`
}

// NewBilling maps the Dono's view.
func NewBilling(v appbilling.View) Billing {
	out := Billing{
		StorePlan: NewStorePlan(v.PlanView), Version: v.Version, TermsVersion: v.TermsVersion, TermsAccepted: v.TermsAccepted,
		Plans: make([]PlanOffer, len(v.Plans)), OpenInvoices: newBillingInvoices(v.OpenInvoices),
	}
	if v.Details != nil {
		out.Details = &BillingDetails{Name: v.Details.Name, Email: v.Details.Email, Document: v.Details.Document}
	}
	for i, p := range v.Plans {
		features := p.Features
		if features == nil {
			features = []billing.Feature{}
		}
		out.Plans[i] = PlanOffer{PlanRef: newPlanRef(p.Plan), PriceCents: p.Price.Cents(), FeeBasisPoints: p.FeeBasisPoints, Rank: p.Rank, Features: features}
		if p.Plan.Cycle == billing.CycleYearly {
			saving := p.YearlySaving.Cents()
			out.Plans[i].YearlySavingCents = &saving
		}
	}
	if v.CancelOutcome != nil {
		out.CancelOutcome = &CancelOutcome{EffectiveOn: v.CancelOutcome.EffectiveOn, AtOnce: v.CancelOutcome.AtOnce}
	}
	return out
}

// BillingDetailsRequest is the BillingDetailsInput schema.
type BillingDetailsRequest struct {
	Name          *string          `json:"name"`
	Document      *DocumentRequest `json:"document"`
	Email         *string          `json:"email"`
	AcceptedTerms *bool            `json:"acceptedTerms"`
}

// Input returns the use case's input; the domain checks every field, with
// the customer form's messages for the document.
func (r BillingDetailsRequest) Input(key appshared.IdempotencyKey) appbilling.DetailsRequest {
	in := appbilling.DetailsRequest{
		Details:       billing.DetailsInput{Name: valueOr(r.Name), Email: valueOr(r.Email)},
		AcceptedTerms: valueOr(r.AcceptedTerms), Key: key,
	}
	if r.Document != nil {
		in.Details.DocumentKind, in.Details.DocumentValue = r.Document.Kind, r.Document.Value
	}
	return in
}

// PlanChoiceRequest is the PlanChoice schema: a catalogue row, for
// previewPlanChange and changePlan.
type PlanChoiceRequest struct {
	Plan    *billing.PlanKey `json:"plan"`
	Cycle   *billing.Cycle   `json:"cycle"`
	Version *int             `json:"version"`
}

// Input returns the row asked, or a ValidationError naming each field
// missing or unknown.
func (r PlanChoiceRequest) Input() (billing.PlanRef, error) {
	var f fields
	ref := PlanRef{Plan: need(&f, r.Plan, "plan"), Cycle: need(&f, r.Cycle, "cycle"), Version: need(&f, r.Version, "version")}
	if r.Plan != nil && !ref.Plan.Valid() {
		f.add("plan", "Escolha Básico, Profissional ou Avançado.")
	}
	if r.Cycle != nil && !ref.Cycle.Valid() {
		f.add("cycle", "Escolha mensal ou anual.")
	}
	if r.Version != nil && ref.Version < 1 {
		f.add("version", "Recarregue a página e escolha o plano de novo.")
	}
	if err := f.err(); err != nil {
		return billing.PlanRef{}, err
	}
	return ref.ref(), nil
}

// PlanChangePreview is the PlanChangePreview schema (previewPlanChange).
type PlanChangePreview struct {
	PlanRef
	Effective       billing.Effective `json:"effective"`
	EffectiveOn     *shared.CivilDate `json:"effectiveOn,omitempty"`
	ChargeCents     int64             `json:"chargeCents"`
	Waived          bool              `json:"waived"`
	FeeBasisPoints  int               `json:"feeBasisPoints"`
	RemovesFeatures []billing.Feature `json:"removesFeatures"`
	Reissues        bool              `json:"reissues"`
	// DaysLeft and Until are set on an upgrade's proration only: "pelos
	// {n} dias que faltam até {data}".
	DaysLeft *int              `json:"daysLeft,omitempty"`
	Until    *shared.CivilDate `json:"until,omitempty"`
}

// NewPlanChangePreview maps the preview.
func NewPlanChangePreview(v appbilling.ChangePreviewView) PlanChangePreview {
	removes := v.RemovesFeatures
	if removes == nil {
		removes = []billing.Feature{}
	}
	out := PlanChangePreview{
		PlanRef: newPlanRef(v.To), Effective: v.Effective, EffectiveOn: dateOrNil(v.EffectiveOn), ChargeCents: v.Charge.Cents(),
		Waived: v.Waived, FeeBasisPoints: v.FeeBasisPoints, RemovesFeatures: removes, Reissues: v.Reissues, Until: dateOrNil(v.Until),
	}
	if out.Until != nil {
		days := v.DaysLeft
		out.DaysLeft = &days
	}
	return out
}

// SubscriptionVersionRequest is the SubscriptionVersion schema: the
// subscription's version the Dono saw, for cancelSubscription.
type SubscriptionVersionRequest struct {
	Version *int `json:"version"`
}

// Input returns the version, or a ValidationError when it is missing.
func (r SubscriptionVersionRequest) Input() (int, error) {
	var f fields
	v := need(&f, r.Version, "version")
	return v, f.err()
}

// BillingInvoicePage is the BillingInvoicePage schema: Faturas, newest
// first, with the cursor of the next page.
type BillingInvoicePage struct {
	Items      []BillingInvoice `json:"items"`
	NextCursor *string          `json:"nextCursor,omitempty"`
}

// NewBillingInvoicePage maps a page.
func NewBillingInvoicePage(p appbilling.InvoicePage) BillingInvoicePage {
	out := BillingInvoicePage{Items: newBillingInvoices(p.Items)}
	if p.Next != "" {
		out.NextCursor = &p.Next
	}
	return out
}

// InstallmentLine is the BillingInstallmentLine schema: one line of "Em
// quantas vezes?", with the "Acréscimo do cartão" the Dono pays (Q2).
type InstallmentLine struct {
	Installments     int   `json:"installments"`
	InstallmentCents int64 `json:"installmentCents"`
	TotalCents       int64 `json:"totalCents"`
	SurchargeCents   int64 `json:"surchargeCents"`
}

// InstallmentLineList is the answer of listInvoiceInstallments.
type InstallmentLineList struct {
	Items []InstallmentLine `json:"items"`
}

// NewInstallmentLineList maps the lines.
func NewInstallmentLineList(vs []appbilling.InstallmentLineView) InstallmentLineList {
	out := InstallmentLineList{Items: make([]InstallmentLine, len(vs))}
	for i, v := range vs {
		out.Items[i] = InstallmentLine{
			Installments: v.Installments, InstallmentCents: v.Installment.Cents(), TotalCents: v.Total.Cents(), SurchargeCents: v.Surcharge.Cents(),
		}
	}
	return out
}

// PayInvoiceRequest is the PayInvoiceInput schema. installments is read
// only with mode card_installments.
type PayInvoiceRequest struct {
	Mode         *appbilling.PayMode `json:"mode"`
	Installments *int                `json:"installments"`
}

// Input returns the use case's input; the use case checks the mode and the
// installments against the invoice and the rates.
func (r PayInvoiceRequest) Input(invoice shared.ID, key appshared.IdempotencyKey) (appbilling.PayRequest, error) {
	var f fields
	mode := need(&f, r.Mode, "mode")
	if mode == appbilling.PayCardInstallments && r.Installments == nil {
		f.add("installments", "Escolha em quantas vezes.")
	}
	if err := f.err(); err != nil {
		return appbilling.PayRequest{}, err
	}
	return appbilling.PayRequest{Invoice: invoice, Mode: mode, Installments: valueOr(r.Installments), Key: key}, nil
}

// PayInvoice is the PayInvoice schema: Asaas's page, opened in a new tab,
// and what it charges in all.
type PayInvoice struct {
	InvoiceURL     string `json:"invoiceUrl"`
	TotalCents     int64  `json:"totalCents"`
	SurchargeCents int64  `json:"surchargeCents"`
}

// NewPayInvoice maps the payment.
func NewPayInvoice(v appbilling.PayView) PayInvoice {
	return PayInvoice{InvoiceURL: v.InvoiceURL, TotalCents: v.Total.Cents(), SurchargeCents: v.Surcharge.Cents()}
}
