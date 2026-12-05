package models

import (
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"

	appbilling "github.com/bergsantana/encomendo/backend/internal/app/billing"
	"github.com/bergsantana/encomendo/backend/internal/domain/billing"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// BillingPlan maps billing_plans (0045), the global catalogue. Features are
// read joined by commas (array_to_string), so no array codec is needed.
type BillingPlan struct {
	Key            string `gorm:"column:key"`
	Cycle          string `gorm:"column:cycle"`
	Version        int    `gorm:"column:version"`
	PriceCents     int64  `gorm:"column:price_cents"`
	Currency       string `gorm:"column:currency"`
	FeeBasisPoints int    `gorm:"column:fee_basis_points"`
	Rank           int    `gorm:"column:rank"`
	Features       string `gorm:"column:features"`
}

// BillingPlanColumns reads a billing_plans row into BillingPlan.
const BillingPlanColumns = "key, cycle, version, price_cents, currency, fee_basis_points, rank, " +
	"array_to_string(features, ',') AS features"

// ToDomain returns the catalogue row.
func (m BillingPlan) ToDomain() (billing.PlanPrice, error) {
	price, err := shared.NewMoney(m.PriceCents, strings.TrimSpace(m.Currency))
	if err != nil {
		return billing.PlanPrice{}, err
	}
	p := billing.PlanPrice{
		Ref:   billing.PlanRef{Key: billing.PlanKey(m.Key), Cycle: billing.Cycle(m.Cycle), Version: m.Version},
		Price: price, FeeBasisPoints: m.FeeBasisPoints, Rank: m.Rank,
	}
	if m.Features != "" {
		for _, f := range strings.Split(m.Features, ",") {
			p.Features = append(p.Features, billing.Feature(f))
		}
	}
	return p, nil
}

// Subscription maps subscriptions (0045). Dates are date columns, read as
// UTC midnight; the next action is the worker's, beside the domain's
// fields.
type Subscription struct {
	TenantID              string     `gorm:"column:tenant_id"`
	ID                    string     `gorm:"column:id;primaryKey"`
	State                 string     `gorm:"column:state"`
	PlanKey               string     `gorm:"column:plan_key"`
	PlanCycle             string     `gorm:"column:plan_cycle"`
	PlanVersion           int        `gorm:"column:plan_version"`
	TrialEndsOn           *time.Time `gorm:"column:trial_ends_on"`
	PeriodStart           *time.Time `gorm:"column:period_start"`
	PeriodEnd             *time.Time `gorm:"column:period_end"`
	PendingPlanKey        *string    `gorm:"column:pending_plan_key"`
	PendingPlanCycle      *string    `gorm:"column:pending_plan_cycle"`
	PendingPlanVersion    *int       `gorm:"column:pending_plan_version"`
	PendingEffectiveOn    *time.Time `gorm:"column:pending_effective_on"`
	CancelEffectiveOn     *time.Time `gorm:"column:cancel_effective_on"`
	CancelRequestedBy     *string    `gorm:"column:cancel_requested_by"`
	CancelRequestedAt     *time.Time `gorm:"column:cancel_requested_at"`
	GraceEndsOn           *time.Time `gorm:"column:grace_ends_on"`
	SuspendedAt           *time.Time `gorm:"column:suspended_at"`
	AsaasCustomerID       *string    `gorm:"column:asaas_customer_id"`
	AsaasSubscriptionID   *string    `gorm:"column:asaas_subscription_id"`
	BillingName           *string    `gorm:"column:billing_name"`
	BillingEmail          *string    `gorm:"column:billing_email"`
	BillingDocumentMasked *string    `gorm:"column:billing_document_masked"`
	TermsVersion          *int       `gorm:"column:terms_version"`
	TermsAcceptedBy       *string    `gorm:"column:terms_accepted_by"`
	TermsAcceptedAt       *time.Time `gorm:"column:terms_accepted_at"`
	NextActionAt          *time.Time `gorm:"column:next_action_at"`
	Version               int        `gorm:"column:version"`
}

// TableName returns subscriptions.
func (Subscription) TableName() string { return "subscriptions" }

// SubscriptionColumns reads a subscriptions row into Subscription.
const SubscriptionColumns = "tenant_id, id, state, plan_key, plan_cycle, plan_version, trial_ends_on, period_start, " +
	"period_end, pending_plan_key, pending_plan_cycle, pending_plan_version, pending_effective_on, cancel_effective_on, " +
	"cancel_requested_by, cancel_requested_at, grace_ends_on, suspended_at, asaas_customer_id, asaas_subscription_id, " +
	"billing_name, billing_email, billing_document_masked, terms_version, terms_accepted_by, terms_accepted_at, " +
	"next_action_at, version"

func optInt(n int) *int {
	if n == 0 {
		return nil
	}
	return &n
}

// SubscriptionFromDomain returns the row of s with its next action (zero
// for none).
func SubscriptionFromDomain(s *billing.Subscription, next time.Time) Subscription {
	m := Subscription{
		TenantID: s.TenantID().String(), ID: s.ID().String(), State: string(s.State()), PlanKey: string(s.Plan().Key),
		PlanCycle: string(s.Plan().Cycle), PlanVersion: s.Plan().Version, TrialEndsOn: dateOrNil(s.TrialEndsOn()),
		PeriodStart: dateOrNil(s.PeriodStart()), PeriodEnd: dateOrNil(s.PeriodEnd()), GraceEndsOn: dateOrNil(s.GraceEndsOn()),
		SuspendedAt: timeOrNil(s.SuspendedAt()), AsaasCustomerID: optString(s.AsaasCustomer()),
		AsaasSubscriptionID: optString(s.AsaasSubscription()), NextActionAt: timeOrNil(next), Version: s.Version(),
	}
	if p, ok := s.PendingChange(); ok {
		key, cycle := string(p.Plan.Key), string(p.Plan.Cycle)
		m.PendingPlanKey, m.PendingPlanCycle, m.PendingPlanVersion = &key, &cycle, optInt(p.Plan.Version)
		m.PendingEffectiveOn = dateOrNil(p.EffectiveOn)
	}
	if c, ok := s.Cancel(); ok {
		m.CancelEffectiveOn, m.CancelRequestedBy, m.CancelRequestedAt = dateOrNil(c.EffectiveOn), optID(c.By), timeOrNil(c.At)
	}
	if d, ok := s.Details(); ok {
		m.BillingName, m.BillingEmail, m.BillingDocumentMasked = optString(d.Name), optString(d.Email), optString(d.Document)
	}
	if t := s.Terms(); !t.IsZero() {
		m.TermsVersion, m.TermsAcceptedBy, m.TermsAcceptedAt = optInt(t.Version), optID(t.By), timeOrNil(t.At)
	}
	return m
}

// SubscriptionUpdate returns the columns an update writes, every one 0045
// grants, with the new version.
func SubscriptionUpdate(s *billing.Subscription, next time.Time, version int) map[string]any {
	m := SubscriptionFromDomain(s, next)
	return map[string]any{
		"state": m.State, "plan_key": m.PlanKey, "plan_cycle": m.PlanCycle, "plan_version": m.PlanVersion,
		"trial_ends_on": m.TrialEndsOn, "period_start": m.PeriodStart, "period_end": m.PeriodEnd,
		"pending_plan_key": m.PendingPlanKey, "pending_plan_cycle": m.PendingPlanCycle,
		"pending_plan_version": m.PendingPlanVersion, "pending_effective_on": m.PendingEffectiveOn,
		"cancel_effective_on": m.CancelEffectiveOn, "cancel_requested_by": m.CancelRequestedBy,
		"cancel_requested_at": m.CancelRequestedAt, "grace_ends_on": m.GraceEndsOn, "suspended_at": m.SuspendedAt,
		"asaas_customer_id": m.AsaasCustomerID, "asaas_subscription_id": m.AsaasSubscriptionID,
		"billing_name": m.BillingName, "billing_email": m.BillingEmail, "billing_document_masked": m.BillingDocumentMasked,
		"terms_version": m.TermsVersion, "terms_accepted_by": m.TermsAcceptedBy, "terms_accepted_at": m.TermsAcceptedAt,
		"next_action_at": m.NextActionAt, "version": version, "updated_at": gorm.Expr("now()"),
	}
}

// ToDomain rebuilds the subscription.
func (m Subscription) ToDomain() (*billing.Subscription, error) {
	r := billing.SubscriptionRecord{
		State: billing.State(m.State), Plan: billing.PlanRef{Key: billing.PlanKey(m.PlanKey), Cycle: billing.Cycle(m.PlanCycle), Version: m.PlanVersion},
		TrialEndsOn: dateOf(m.TrialEndsOn), PeriodStart: dateOf(m.PeriodStart), PeriodEnd: dateOf(m.PeriodEnd),
		GraceEndsOn: dateOf(m.GraceEndsOn), SuspendedAt: zeroTime(m.SuspendedAt), AsaasCustomer: deref(m.AsaasCustomerID),
		AsaasSubscription: deref(m.AsaasSubscriptionID), Version: m.Version,
		Details: billing.MaskedDetails{Name: deref(m.BillingName), Email: deref(m.BillingEmail), Document: deref(m.BillingDocumentMasked)},
	}
	var err error
	if r.Tenant, err = parseID[shared.TenantID](m.TenantID); err != nil {
		return nil, err
	}
	if r.ID, err = parseID[shared.ID](m.ID); err != nil {
		return nil, err
	}
	if m.PendingPlanKey != nil && m.PendingPlanCycle != nil && m.PendingPlanVersion != nil {
		r.Pending = &billing.PendingChange{
			Plan:        billing.PlanRef{Key: billing.PlanKey(*m.PendingPlanKey), Cycle: billing.Cycle(*m.PendingPlanCycle), Version: *m.PendingPlanVersion},
			EffectiveOn: dateOf(m.PendingEffectiveOn),
		}
	}
	if m.CancelEffectiveOn != nil {
		by, err := parseOptID[shared.UserID](m.CancelRequestedBy)
		if err != nil {
			return nil, err
		}
		r.Cancel = &billing.CancelFact{EffectiveOn: dateOf(m.CancelEffectiveOn), By: by, At: zeroTime(m.CancelRequestedAt)}
	}
	if m.TermsVersion != nil {
		by, err := parseOptID[shared.UserID](m.TermsAcceptedBy)
		if err != nil {
			return nil, err
		}
		r.Terms = billing.Terms{Version: *m.TermsVersion, By: by, At: zeroTime(m.TermsAcceptedAt)}
	}
	return billing.RestoreSubscription(r)
}

// BillingInvoice maps billing_invoices (0045).
type BillingInvoice struct {
	TenantID       string     `gorm:"column:tenant_id"`
	ID             string     `gorm:"column:id;primaryKey"`
	SubscriptionID string     `gorm:"column:subscription_id"`
	Kind           string     `gorm:"column:kind"`
	PlanKey        string     `gorm:"column:plan_key"`
	PlanCycle      string     `gorm:"column:plan_cycle"`
	PlanVersion    int        `gorm:"column:plan_version"`
	PeriodStart    time.Time  `gorm:"column:period_start"`
	PeriodEnd      time.Time  `gorm:"column:period_end"`
	AmountCents    int64      `gorm:"column:amount_cents"`
	Currency       string     `gorm:"column:currency"`
	DueDate        time.Time  `gorm:"column:due_date"`
	State          string     `gorm:"column:state"`
	PaidAt         *time.Time `gorm:"column:paid_at"`
	VoidReason     *string    `gorm:"column:void_reason"`
	IssuedAt       time.Time  `gorm:"column:issued_at"`
	Version        int        `gorm:"column:version"`
}

// TableName returns billing_invoices.
func (BillingInvoice) TableName() string { return "billing_invoices" }

// BillingInvoiceColumns reads a billing_invoices row into BillingInvoice.
const BillingInvoiceColumns = "tenant_id, id, subscription_id, kind, plan_key, plan_cycle, plan_version, period_start, " +
	"period_end, amount_cents, currency, due_date, state, paid_at, void_reason, issued_at, version"

// BillingInvoiceFromDomain returns the row of inv.
func BillingInvoiceFromDomain(inv *billing.Invoice) BillingInvoice {
	return BillingInvoice{
		TenantID: inv.TenantID().String(), ID: inv.ID().String(), SubscriptionID: inv.Subscription().String(),
		Kind: string(inv.Kind()), PlanKey: string(inv.Plan().Key), PlanCycle: string(inv.Plan().Cycle),
		PlanVersion: inv.Plan().Version, PeriodStart: dateValue(inv.PeriodStart()), PeriodEnd: dateValue(inv.PeriodEnd()),
		AmountCents: inv.Amount().Cents(), Currency: inv.Amount().Currency(), DueDate: dateValue(inv.Due()),
		State: string(inv.State()), PaidAt: timeOrNil(inv.PaidAt()), VoidReason: optString(string(inv.VoidReason())),
		IssuedAt: inv.IssuedAt().UTC(), Version: inv.Version(),
	}
}

// BillingInvoiceUpdate returns the columns an update writes (0045's
// grant), with the new version.
func BillingInvoiceUpdate(inv *billing.Invoice, version int) map[string]any {
	m := BillingInvoiceFromDomain(inv)
	return map[string]any{
		"period_start": m.PeriodStart, "period_end": m.PeriodEnd, "due_date": m.DueDate, "state": m.State,
		"paid_at": m.PaidAt, "void_reason": m.VoidReason, "version": version, "updated_at": gorm.Expr("now()"),
	}
}

// ToDomain rebuilds the invoice.
func (m BillingInvoice) ToDomain() (*billing.Invoice, error) {
	amount, err := shared.NewMoney(m.AmountCents, strings.TrimSpace(m.Currency))
	if err != nil {
		return nil, err
	}
	r := billing.InvoiceRecord{
		Kind: billing.InvoiceKind(m.Kind), Plan: billing.PlanRef{Key: billing.PlanKey(m.PlanKey), Cycle: billing.Cycle(m.PlanCycle), Version: m.PlanVersion},
		PeriodStart: dateOfValue(m.PeriodStart), PeriodEnd: dateOfValue(m.PeriodEnd), Amount: amount, Due: dateOfValue(m.DueDate),
		State: billing.InvoiceState(m.State), PaidAt: zeroTime(m.PaidAt), VoidReason: billing.VoidReason(deref(m.VoidReason)),
		IssuedAt: m.IssuedAt.UTC(), Version: m.Version,
	}
	if r.Tenant, err = parseID[shared.TenantID](m.TenantID); err != nil {
		return nil, err
	}
	if r.ID, err = parseID[shared.ID](m.ID); err != nil {
		return nil, err
	}
	if r.Subscription, err = parseID[shared.ID](m.SubscriptionID); err != nil {
		return nil, err
	}
	return billing.RestoreInvoice(r)
}

// BillingPayment maps billing_payments (0045). Asaas's ids and the page are
// NULL until Asaas answers: 0045's staff insert demands it.
type BillingPayment struct {
	TenantID            string     `gorm:"column:tenant_id"`
	ID                  string     `gorm:"column:id;primaryKey"`
	InvoiceID           string     `gorm:"column:invoice_id"`
	Source              string     `gorm:"column:source"`
	Installments        int        `gorm:"column:installments"`
	AmountCents         int64      `gorm:"column:amount_cents"`
	SurchargeCents      int64      `gorm:"column:surcharge_cents"`
	Currency            string     `gorm:"column:currency"`
	State               string     `gorm:"column:state"`
	Method              *string    `gorm:"column:method"`
	AsaasPaymentID      *string    `gorm:"column:asaas_payment_id"`
	AsaasInstallmentID  *string    `gorm:"column:asaas_installment_id"`
	AsaasSubscriptionID *string    `gorm:"column:asaas_subscription_id"`
	InvoiceURL          *string    `gorm:"column:invoice_url"`
	ConfirmedAt         *time.Time `gorm:"column:confirmed_at"`
	Version             int        `gorm:"column:version"`
	CreatedAt           time.Time  `gorm:"column:created_at"`
}

// TableName returns billing_payments.
func (BillingPayment) TableName() string { return "billing_payments" }

// BillingPaymentColumns reads a billing_payments row into BillingPayment.
const BillingPaymentColumns = "tenant_id, id, invoice_id, source, installments, amount_cents, surcharge_cents, currency, " +
	"state, method, asaas_payment_id, asaas_installment_id, asaas_subscription_id, invoice_url, confirmed_at, version, created_at"

// BillingPaymentFromDomain returns the row of p.
func BillingPaymentFromDomain(p *billing.Payment) BillingPayment {
	ref := p.Asaas()
	return BillingPayment{
		TenantID: p.TenantID().String(), ID: p.ID().String(), InvoiceID: p.Invoice().String(), Source: string(p.Source()),
		Installments: p.Installments(), AmountCents: p.Amount().Cents(), SurchargeCents: p.Surcharge().Cents(),
		Currency: p.Amount().Currency(), State: string(p.State()), Method: optString(string(p.Method())),
		AsaasPaymentID: optString(ref.PaymentID), AsaasInstallmentID: optString(ref.InstallmentID),
		AsaasSubscriptionID: optString(ref.SubscriptionID), InvoiceURL: optString(ref.InvoiceURL),
		ConfirmedAt: timeOrNil(p.ConfirmedAt()), Version: p.Version(), CreatedAt: p.CreatedAt().UTC(),
	}
}

// BillingPaymentUpdate returns the columns an update writes (0045's
// grant), with the new version.
func BillingPaymentUpdate(p *billing.Payment, version int) map[string]any {
	m := BillingPaymentFromDomain(p)
	return map[string]any{
		"state": m.State, "method": m.Method, "asaas_payment_id": m.AsaasPaymentID,
		"asaas_installment_id": m.AsaasInstallmentID, "asaas_subscription_id": m.AsaasSubscriptionID,
		"invoice_url": m.InvoiceURL, "confirmed_at": m.ConfirmedAt, "version": version, "updated_at": gorm.Expr("now()"),
	}
}

// ToDomain rebuilds the payment.
func (m BillingPayment) ToDomain() (*billing.Payment, error) {
	currency := strings.TrimSpace(m.Currency)
	amount, err := shared.NewMoney(m.AmountCents, currency)
	if err != nil {
		return nil, err
	}
	surcharge, err := shared.NewMoney(m.SurchargeCents, currency)
	if err != nil {
		return nil, err
	}
	r := billing.PaymentRecord{
		Source: billing.PaymentSource(m.Source), Installments: m.Installments, Amount: amount, Surcharge: surcharge,
		State: billing.PaymentState(m.State), Method: billing.Method(deref(m.Method)), ConfirmedAt: zeroTime(m.ConfirmedAt),
		CreatedAt: m.CreatedAt.UTC(), Version: m.Version,
		Asaas: billing.AsaasRef{
			PaymentID: deref(m.AsaasPaymentID), InstallmentID: deref(m.AsaasInstallmentID),
			SubscriptionID: deref(m.AsaasSubscriptionID), InvoiceURL: deref(m.InvoiceURL),
		},
	}
	if r.Tenant, err = parseID[shared.TenantID](m.TenantID); err != nil {
		return nil, err
	}
	if r.ID, err = parseID[shared.ID](m.ID); err != nil {
		return nil, err
	}
	if r.Invoice, err = parseID[shared.ID](m.InvoiceID); err != nil {
		return nil, err
	}
	return billing.RestorePayment(r)
}

// BillingEvent maps billing_events (0045), the parent's webhook inbox.
type BillingEvent struct {
	ID           string    `gorm:"column:id"`
	AsaasEventID string    `gorm:"column:asaas_event_id"`
	EventType    string    `gorm:"column:event_type"`
	Body         string    `gorm:"column:body"`
	ReceivedAt   time.Time `gorm:"column:received_at"`
	Attempts     int       `gorm:"column:attempts"`
}

// BillingEventColumns reads a pending billing_events row into BillingEvent.
const BillingEventColumns = "id, asaas_event_id, event_type, body::text AS body, received_at, attempts"

// ToDomain returns the inbox event.
func (m BillingEvent) ToDomain() (appbilling.InboxEvent, error) {
	id, err := shared.ParseID(m.ID)
	if err != nil {
		return appbilling.InboxEvent{}, fmt.Errorf("stored billing event: %w", err)
	}
	return appbilling.InboxEvent{
		ID: id, AsaasID: m.AsaasEventID, Type: m.EventType, Body: []byte(m.Body), ReceivedAt: m.ReceivedAt.UTC(), Attempts: m.Attempts,
	}, nil
}
