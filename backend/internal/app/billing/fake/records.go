package fake

import "github.com/bergsantana/encomendo/backend/internal/domain/billing"

// The fakes keep records and hand out fresh aggregates, so a use case that
// changes an aggregate it read changes nothing stored until it saves it, as
// with Postgres.

func subRecord(s *billing.Subscription) billing.SubscriptionRecord {
	r := billing.SubscriptionRecord{
		Tenant: s.TenantID(), ID: s.ID(), State: s.State(), Plan: s.Plan(), TrialEndsOn: s.TrialEndsOn(),
		PeriodStart: s.PeriodStart(), PeriodEnd: s.PeriodEnd(), GraceEndsOn: s.GraceEndsOn(), SuspendedAt: s.SuspendedAt(),
		Terms: s.Terms(), AsaasCustomer: s.AsaasCustomer(), AsaasSubscription: s.AsaasSubscription(), Version: s.Version(),
	}
	if p, ok := s.PendingChange(); ok {
		r.Pending = &p
	}
	if c, ok := s.Cancel(); ok {
		r.Cancel = &c
	}
	if d, ok := s.Details(); ok {
		r.Details = d
	}
	return r
}

func invoiceRecord(i *billing.Invoice) billing.InvoiceRecord {
	return billing.InvoiceRecord{
		Tenant: i.TenantID(), ID: i.ID(), Subscription: i.Subscription(), Kind: i.Kind(), Plan: i.Plan(),
		PeriodStart: i.PeriodStart(), PeriodEnd: i.PeriodEnd(), Amount: i.Amount(), Due: i.Due(), State: i.State(),
		PaidAt: i.PaidAt(), VoidReason: i.VoidReason(), IssuedAt: i.IssuedAt(), Version: i.Version(),
	}
}

func paymentRecord(p *billing.Payment) billing.PaymentRecord {
	return billing.PaymentRecord{
		Tenant: p.TenantID(), ID: p.ID(), Invoice: p.Invoice(), Source: p.Source(), Installments: p.Installments(),
		Amount: p.Amount(), Surcharge: p.Surcharge(), State: p.State(), Method: p.Method(), Asaas: p.Asaas(),
		CreatedAt: p.CreatedAt(), ConfirmedAt: p.ConfirmedAt(), Version: p.Version(),
	}
}
