package inproc

import (
	"context"
	"fmt"
	"time"

	appcharge "github.com/bergsantana/encomendo/backend/internal/app/charge"
	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	appstorefront "github.com/bergsantana/encomendo/backend/internal/app/storefront"
	apptenancy "github.com/bergsantana/encomendo/backend/internal/app/tenancy"
	"github.com/bergsantana/encomendo/backend/internal/domain/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/workflow"
)

// ChargeStaffReads is what ChargeOrders reads of an order in a staff scope:
// *apporder.Service.Get, which needs order:read.
type ChargeStaffReads interface {
	Get(ctx context.Context, id shared.OrderID) (apporder.View, error)
}

// ChargeStoreReads is what ChargeOrders reads of an order in a store page
// scope: *apporder.Storefront.DueFor, which reads the client read model.
type ChargeStoreReads interface {
	DueFor(ctx context.Context, id shared.OrderID) (apporder.OrderDue, error)
}

// ChargeOrders implements appcharge.OrderPayments on top of app/order
// (ADR 0039; a context never calls another's service directly). It only
// translates, and it adds no power: the caller's context (principal, scope
// and transaction) goes through unchanged.
//
//   - Recording and refunding an online payment are the system's writes,
//     app/order.System, which refuses any caller but the store's own system
//     principal.
//   - What an order owes is read in the scope the call runs in: the system
//     through System.DueFor, staff through Get (order:read) and the store
//     page through the client read model. A scope never reads through
//     another's, because a transaction keeps the scope it opened with.
type ChargeOrders struct {
	system *apporder.System
	staff  ChargeStaffReads
	store  ChargeStoreReads
}

var _ appcharge.OrderPayments = (*ChargeOrders)(nil)

// NewChargeOrders returns the adapter over the order's system writes and
// its staff and store page reads.
func NewChargeOrders(system *apporder.System, staff ChargeStaffReads, store ChargeStoreReads) *ChargeOrders {
	return &ChargeOrders{system: system, staff: staff, store: store}
}

// DueFor implements appcharge.OrderPayments.
func (o *ChargeOrders) DueFor(ctx context.Context, tenant shared.TenantID, id shared.OrderID) (appcharge.OrderDue, error) {
	scope := appshared.ScopeFrom(ctx)
	if scope.TenantID != tenant {
		return appcharge.OrderDue{}, fmt.Errorf("order due for another store: %w", shared.ErrForbidden)
	}
	switch {
	case scope.System:
		due, err := o.system.DueFor(ctx, tenant, id)
		return dueOf(due), err
	case scope.Store:
		due, err := o.store.DueFor(ctx, id)
		return dueOf(due), err
	}
	v, err := o.staff.Get(ctx, id)
	if err != nil {
		return appcharge.OrderDue{}, err
	}
	cancelled := v.Status.Phase == workflow.PhaseCancelled
	closed := v.Status.Phase == workflow.PhaseHandedOver || cancelled
	out := appcharge.OrderDue{
		Order: v.ID, Number: v.Number, CustomerName: v.Customer.Name, Currency: v.Total.Currency(), DepositOwed: v.DepositOwed, BalanceDue: v.BalanceDue,
		Total: v.Total, Closed: closed, Cancelled: cancelled,
		AwaitingDeposit: !closed && v.Status.Phase == workflow.PhaseAwaitingDeposit && !v.DepositOwed.IsZero(),
	}
	if c := v.Checkout; c != nil {
		out.Checkout = &appcharge.DueCheckout{State: c.State, Kind: c.Kind, Amount: c.Amount, ExpiresAt: c.ExpiresAt, Late: c.Late}
	}
	return out, nil
}

func dueOf(d apporder.OrderDue) appcharge.OrderDue {
	out := appcharge.OrderDue{
		Order: d.Order, Number: d.Number, Currency: d.Currency, DepositOwed: d.DepositOwed, BalanceDue: d.BalanceDue,
		Total: d.Total, AwaitingDeposit: d.AwaitingDeposit, Closed: d.Closed, Cancelled: d.Cancelled,
	}
	if c := d.Checkout; c != nil {
		out.Checkout = &appcharge.DueCheckout{State: c.State, Kind: c.Kind, Amount: c.Amount, ExpiresAt: c.ExpiresAt, Late: c.Late}
	}
	return out
}

// ExpiredCheckouts implements appcharge.OrderPayments.
func (o *ChargeOrders) ExpiredCheckouts(ctx context.Context, tenant shared.TenantID, limit int) ([]shared.OrderID, error) {
	return o.system.ExpiredCheckouts(ctx, tenant, limit)
}

// ExpireCheckout implements appcharge.OrderPayments.
func (o *ChargeOrders) ExpireCheckout(ctx context.Context, tenant shared.TenantID, id shared.OrderID) error {
	return o.system.ExpireCheckout(ctx, tenant, id)
}

// NoteLatePayment implements appcharge.OrderPayments.
func (o *ChargeOrders) NoteLatePayment(ctx context.Context, n appcharge.LateNote) error {
	return o.system.NoteLatePayment(ctx, apporder.LatePaymentInput{
		Tenant: n.Tenant, Order: n.Order, State: n.State, Amount: n.Amount, Method: n.Method, At: n.At,
	})
}

// RecordOnlinePayment implements appcharge.OrderPayments.
func (o *ChargeOrders) RecordOnlinePayment(ctx context.Context, p appcharge.OnlinePayment) (shared.PaymentID, bool, error) {
	r, err := o.system.RecordOnlinePayment(ctx, apporder.OnlinePaymentInput{
		Tenant: p.Tenant, Order: p.Order, Kind: p.Kind, Amount: p.Amount, CardCost: p.CardCost, Method: p.Method,
		Installments: p.Installments, Charge: p.Charge, Attempt: p.Attempt, At: p.At,
	})
	if err != nil {
		return shared.PaymentID{}, false, err
	}
	return r.Payment, r.DepositConfirmed, nil
}

// RefundOnlinePayment implements appcharge.OrderPayments.
func (o *ChargeOrders) RefundOnlinePayment(ctx context.Context, tenant shared.TenantID, order shared.OrderID, payment shared.PaymentID, amount shared.Money, at time.Time) (bool, error) {
	return o.system.RefundOnlinePayment(ctx, apporder.OnlineRefundInput{
		Tenant: tenant, Order: order, Payment: payment, Amount: amount, At: at,
	})
}

// ChargeStore implements appcharge.Store on top of app/tenancy's
// StoreDefaults, which answers staff, store page and system scopes alike.
type ChargeStore struct{ tenancy TenancyDefaults }

var _ appcharge.Store = (*ChargeStore)(nil)

// NewChargeStore returns the store facts port of the charge context.
func NewChargeStore(t TenancyDefaults) *ChargeStore { return &ChargeStore{tenancy: t} }

// Facts implements appcharge.Store.
func (s *ChargeStore) Facts(ctx context.Context) (appcharge.StoreFacts, error) {
	v, err := s.tenancy.StoreDefaults(ctx)
	if err != nil {
		return appcharge.StoreFacts{}, err
	}
	zone, err := v.TimeZone.Location()
	if err != nil {
		return appcharge.StoreFacts{}, fmt.Errorf("the store's time zone: %w", err)
	}
	rate, err := charge.NewFeeRate(v.FeeBasisPoints)
	if err != nil {
		return appcharge.StoreFacts{}, fmt.Errorf("the store's fee rate: %w", err)
	}
	return appcharge.StoreFacts{Slug: v.Slug, Zone: zone, FeeRate: rate}, nil
}

var _ TenancyDefaults = (*apptenancy.Service)(nil)

// StorefrontPayments implements appstorefront.OnlinePayments: the store page
// hides its manual PIX key once the store's Asaas account is approved (ADR
// 0039 sections 1 and 12). It reads through the store page's own
// store_payment_settings(), so it answers in a store page scope only.
type StorefrontPayments struct {
	settings interface {
		Settings(ctx context.Context) (appcharge.StoreSettings, error)
	}
	tx appshared.TxManager
}

var _ appstorefront.OnlinePayments = (*StorefrontPayments)(nil)

// NewStorefrontPayments returns the port over the store page's charge
// repository, reading in its own transaction.
func NewStorefrontPayments(charges appcharge.StoreCharges, tx appshared.TxManager) *StorefrontPayments {
	return &StorefrontPayments{settings: charges, tx: tx}
}

// Settings implements appstorefront.OnlinePayments.
func (p *StorefrontPayments) Settings(ctx context.Context) (appstorefront.OnlineSettings, error) {
	var out appstorefront.OnlineSettings
	err := p.tx.WithinTx(ctx, func(ctx context.Context) error {
		s, err := p.settings.Settings(ctx)
		out = appstorefront.OnlineSettings{
			Approved: s.Approved, InstallmentCost: s.InstallmentCost, Anticipation: s.Anticipation, AnticipationPayer: s.AnticipationPayer,
		}
		return err
	})
	return out, err
}
