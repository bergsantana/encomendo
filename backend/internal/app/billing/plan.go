package billing

import (
	"context"
	"errors"
	"fmt"

	"github.com/bergsantana/encomendo/backend/internal/domain/billing"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Plan returns the store's plan, state, dates, features, pending change and
// cancel (getStorePlan), for every role (settings:read, C14): the menu and
// the banners read it, an unpaid store's included. It returns
// ErrBillingOff while billing is off and ErrSubscriptionNotFound for a
// store with no row yet.
func (s *Service) Plan(ctx context.Context) (PlanView, error) {
	by, err := s.staff(ctx, identity.PermSettingsRead)
	if err != nil {
		return PlanView{}, err
	}
	var out PlanView
	err = s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		st, err := s.load(ctx, by.TenantID())
		if err != nil {
			return err
		}
		out = planView(st, s.d.Clock.Now())
		return nil
	})
	return out, err
}

// Billing returns Configurações › Plano for the Dono (getBilling,
// billing:manage): the subscription, its Dados de cobrança with the
// document masked, the plans with prices and rates, the open invoices, the
// terms version and when a cancel asked now would take effect.
func (s *Service) Billing(ctx context.Context) (View, error) {
	by, err := s.staff(ctx, identity.PermBillingManage)
	if err != nil {
		return View{}, err
	}
	return s.billingView(ctx, by.TenantID())
}

// billingView reads the view in its own transaction, after a write has
// committed, so its version is the stored one.
func (s *Service) billingView(ctx context.Context, tenant shared.TenantID) (View, error) {
	var out View
	err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		st, err := s.load(ctx, tenant)
		if err != nil {
			return err
		}
		out = s.viewOf(st)
		return nil
	})
	return out, err
}

func (s *Service) viewOf(st *state) View {
	now := s.d.Clock.Now()
	v := View{
		PlanView: planView(st, now), Version: st.sub.Version(), TermsVersion: TermsVersion,
		TermsAccepted: st.sub.Terms().Version, Plans: plansView(st.cat),
	}
	if d, ok := st.sub.Details(); ok {
		v.Details = &d
	}
	for _, inv := range st.invoices {
		if inv.Open() {
			v.OpenInvoices = append(v.OpenInvoices, invoiceView(inv, nil, now))
		}
	}
	if co, err := st.sub.CancelOutcome(st.invoices, now); err == nil {
		v.CancelOutcome = &CancelOutcomeView{EffectiveOn: co.EffectiveOn, AtOnce: co.AtOnce}
	}
	return v
}

// Features returns what the store's plan includes now, for the other
// contexts' PlanFeatures ports (adapter/inproc, ADR 0049 section 9), in
// the caller's transaction or a new one with the caller's scope: the
// caller has already authorized its own use case. Every feature is
// included while billing is off (C16) and while the store has no
// subscription row yet (it is on its trial, C26); none while the store is
// unpaid.
func (s *Service) Features(ctx context.Context, tenant shared.TenantID) ([]billing.Feature, error) {
	if !s.d.Enabled {
		return billing.AllFeatures(), nil
	}
	var out []billing.Feature
	err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		cat, err := s.d.Repo.Catalogue(ctx)
		if err != nil {
			return fmt.Errorf("read the plan catalogue: %w", err)
		}
		sub, err := s.d.Repo.Subscription(ctx, tenant)
		if errors.Is(err, ErrSubscriptionNotFound) {
			out = billing.AllFeatures()
			return nil
		}
		if err != nil {
			return err
		}
		out = sub.Features(cat)
		return nil
	})
	return out, err
}

// Includes reports whether the store's plan includes f now; see Features.
// A use case answers billing.ErrFeatureNotInPlan when it does not.
func (s *Service) Includes(ctx context.Context, tenant shared.TenantID, f billing.Feature) (bool, error) {
	features, err := s.Features(ctx, tenant)
	if err != nil {
		return false, err
	}
	for _, g := range features {
		if g == f {
			return true, nil
		}
	}
	return false, nil
}

// ListInvoices returns a page of the store's Faturas, newest first, at most
// limit (1 to 100; 0 means 20), for the Dono (listInvoices). A cursor the
// repository did not issue is a ValidationError on "cursor".
func (s *Service) ListInvoices(ctx context.Context, cursor string, limit int) (InvoicePage, error) {
	by, err := s.staff(ctx, identity.PermBillingManage)
	if err != nil {
		return InvoicePage{}, err
	}
	switch {
	case limit == 0:
		limit = 20
	case limit < 0 || limit > invoicePageMax:
		return InvoicePage{}, invalid("limit", "Use de 1 a 100.")
	}
	var out InvoicePage
	err = s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		invs, next, err := s.d.Repo.Invoices(ctx, by.TenantID(), cursor, limit)
		if err != nil {
			return err
		}
		out.Next = next
		now := s.d.Clock.Now()
		for _, inv := range invs {
			paidBy, err := s.paidBy(ctx, inv)
			if err != nil {
				return err
			}
			out.Items = append(out.Items, invoiceView(inv, paidBy, now))
		}
		return nil
	})
	return out, err
}

// paidBy returns the confirmed payment that paid inv, for the line "Paga no
// cartão em {n}x · Acréscimo do cartão"; nil unless inv is paid. At most
// one payment of an invoice is confirmed (C23). One read per paid invoice
// of a page: a store has about twelve invoices a year, and a page holds
// at most 100.
func (s *Service) paidBy(ctx context.Context, inv *billing.Invoice) (*billing.Payment, error) {
	if inv.State() != billing.InvoiceStatePaid {
		return nil, nil
	}
	payments, err := s.d.Repo.InvoicePayments(ctx, inv.TenantID(), inv.ID())
	if err != nil {
		return nil, fmt.Errorf("read the payments of invoice %s: %w", inv.ID(), err)
	}
	for _, p := range payments {
		if p.State() == billing.PaymentConfirmed {
			return p, nil
		}
	}
	return nil, nil
}

// InstallmentLines returns "Em quantas vezes?" for an open invoice of a
// yearly plan (listInvoiceInstallments): from 1x to 12x, each with its
// installment, total and "Acréscimo do cartão" the Dono pays (Q2), priced
// from Encomendo's own card rates, leaving out the counts whose
// installments fall below R$ 5,00. It returns ErrInvoiceNotFound,
// billing.ErrInvoiceNotOpen, and a ValidationError on "installments" for a
// monthly plan's invoice.
func (s *Service) InstallmentLines(ctx context.Context, invoice shared.ID) ([]InstallmentLineView, error) {
	by, err := s.staff(ctx, identity.PermBillingManage)
	if err != nil {
		return nil, err
	}
	var inv *billing.Invoice
	err = s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		inv, err = s.d.Repo.Invoice(ctx, by.TenantID(), invoice)
		return err
	})
	if err != nil {
		return nil, err
	}
	if !inv.Open() {
		return nil, billing.ErrInvoiceNotOpen
	}
	lines, err := inv.Installments(s.rates(ctx))
	if err != nil {
		return nil, err
	}
	return linesView(lines), nil
}
