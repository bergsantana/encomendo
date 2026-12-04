package inproc

import (
	"context"

	appleads "github.com/bergsantana/encomendo/backend/internal/app/leads"
	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// LeadsForOrders is what OrderLeads needs of app/leads: *appleads.Service.
type LeadsForOrders interface {
	ConvertForOrder(ctx context.Context, in appleads.ConvertInput) (shared.ID, error)
}

// OrderLeads implements apporder.Leads over app/leads, so order never
// imports leads: "Criar pedido" marks the Interessado "Virou pedido" in the
// order's own transaction (ADR 0043). It maps types and nothing more; the
// leads context checks order:write in the caller's scope again.
type OrderLeads struct{ leads LeadsForOrders }

var _ apporder.Leads = (*OrderLeads)(nil)

// NewOrderLeads returns the adapter over leads.
func NewOrderLeads(leads LeadsForOrders) *OrderLeads { return &OrderLeads{leads: leads} }

// ConvertForOrder implements apporder.Leads.
func (a *OrderLeads) ConvertForOrder(ctx context.Context, in apporder.LeadConversion) (shared.ID, error) {
	return a.leads.ConvertForOrder(ctx, appleads.ConvertInput{Lead: in.Lead, Order: in.Order, Number: in.Number})
}
