package inproc

import (
	"context"

	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	appproduction "github.com/bergsantana/encomendo/backend/internal/app/production"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
)

// ProductionOrders implements appproduction.Orders on top of app/order's
// ForProduction (ADR 0032). It only translates: every permission and every
// rule is the order context's, and the caller's context (its principal,
// scope and transaction) goes through unchanged, so a board move and the
// job it saves commit together.
type ProductionOrders struct{ orders apporder.ForProduction }

var _ appproduction.Orders = (*ProductionOrders)(nil)

// NewProductionOrders returns the adapter over orders.
func NewProductionOrders(orders apporder.ForProduction) *ProductionOrders {
	return &ProductionOrders{orders: orders}
}

// Production implements appproduction.Orders.
func (a *ProductionOrders) Production(ctx context.Context) (appproduction.OrderBoard, error) {
	v, err := a.orders.Production(ctx)
	if err != nil {
		return appproduction.OrderBoard{}, err
	}
	out := appproduction.OrderBoard{
		Items: make([]appproduction.BoardItem, len(v.Items)), Today: v.Today, Week: v.Week,
		Capacity: v.Capacity, StartedThisWeek: v.StartedThisWeek, Truncated: v.Truncated,
	}
	for i, it := range v.Items {
		out.Items[i] = appproduction.BoardItem{
			Order: it.Order, Number: it.Number, Item: it.Item, Name: it.Name, Quantity: it.Quantity, Options: it.Options,
			Status: it.Status, StartedOn: it.StartedOn, Start: it.Start, Expected: it.Expected,
			ArrivalLimit: it.ArrivalLimit, Alerts: it.Alerts,
		}
	}
	return out, nil
}

// MoveMade implements appproduction.Orders.
func (a *ProductionOrders) MoveMade(ctx context.Context, moves []appproduction.ItemMove) error {
	in := make([]apporder.MadeMoveInput, len(moves))
	for i, m := range moves {
		in[i] = apporder.MadeMoveInput{Order: m.Order, Move: order.MadeMove{
			Item: m.Item, To: m.To, Check: m.Check, Note: m.Note, Stage: m.Stage,
		}}
	}
	return a.orders.MoveMade(ctx, in)
}
