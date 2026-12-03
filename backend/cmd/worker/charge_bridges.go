package main

// Temporary, step 10.6: the charge context's ports onto the order and
// tenancy contexts, for the worker only, until the m10/endpoints branch
// lands adapter/inproc's own (inproc.NewChargeOrders and the store facts).
// The final commit of step 10.6 replaces this file with those constructors.
// Each maps types and nothing more, as an inproc adapter does.

import (
	"context"
	"time"

	appcharge "github.com/bergsantana/encomendo/backend/internal/app/charge"
	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	apptenancy "github.com/bergsantana/encomendo/backend/internal/app/tenancy"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// workerOrders implements appcharge.OrderPayments over apporder.System, in
// the store's system scope, the only scope the worker has.
type workerOrders struct{ system *apporder.System }

func chargeOrders(s *apporder.System) appcharge.OrderPayments { return workerOrders{system: s} }

func (o workerOrders) DueFor(ctx context.Context, tenant shared.TenantID, id shared.OrderID) (appcharge.OrderDue, error) {
	d, err := o.system.DueFor(ctx, tenant, id)
	if err != nil {
		return appcharge.OrderDue{}, err
	}
	return appcharge.OrderDue{
		Order: d.Order, Number: d.Number, Currency: d.Currency, DepositOwed: d.DepositOwed, BalanceDue: d.BalanceDue,
		Total: d.Total, AwaitingDeposit: d.AwaitingDeposit, Closed: d.Closed,
	}, nil
}

func (o workerOrders) RecordOnlinePayment(ctx context.Context, p appcharge.OnlinePayment) (shared.PaymentID, bool, error) {
	res, err := o.system.RecordOnlinePayment(ctx, apporder.OnlinePaymentInput{
		Tenant: p.Tenant, Order: p.Order, Kind: p.Kind, Amount: p.Amount, CardCost: p.CardCost, Method: p.Method,
		Installments: p.Installments, Charge: p.Charge, Attempt: p.Attempt, At: p.At,
	})
	return res.Payment, res.DepositConfirmed, err
}

func (o workerOrders) RefundOnlinePayment(ctx context.Context, tenant shared.TenantID, ord shared.OrderID, payment shared.PaymentID, amount shared.Money, at time.Time) (bool, error) {
	return o.system.RefundOnlinePayment(ctx, apporder.OnlineRefundInput{Tenant: tenant, Order: ord, Payment: payment, Amount: amount, At: at})
}

// workerStore implements appcharge.Store over the store's defaults.
type workerStore struct{ defaults *apptenancy.Defaults }

func chargeStore(d *apptenancy.Defaults) appcharge.Store { return workerStore{defaults: d} }

func (s workerStore) Facts(ctx context.Context) (appcharge.StoreFacts, error) {
	v, err := s.defaults.StoreDefaults(ctx)
	if err != nil {
		return appcharge.StoreFacts{}, err
	}
	zone, err := v.TimeZone.Location()
	if err != nil {
		return appcharge.StoreFacts{}, err
	}
	return appcharge.StoreFacts{Slug: v.Slug, Zone: zone}, nil
}
