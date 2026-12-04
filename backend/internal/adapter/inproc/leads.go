package inproc

import (
	"context"
	"errors"
	"fmt"

	appcustomer "github.com/bergsantana/encomendo/backend/internal/app/customer"
	appleads "github.com/bergsantana/encomendo/backend/internal/app/leads"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// The leads context's ports onto customers and tenancy (ADR 0043, phase 3).
// Each maps types; the other side authorizes in the caller's scope.

// CustomersForLeads is what LeadCustomers needs of app/customer:
// *appcustomer.Service (order:read).
type CustomersForLeads interface {
	ByPhone(ctx context.Context, phone string) (appcustomer.View, error)
}

// LeadCustomers implements appleads.Customers: the store's customer with a
// WhatsApp, by its id and name only ("Já é cliente: {nome}"), never its
// document or anything else.
type LeadCustomers struct{ customers CustomersForLeads }

var _ appleads.Customers = (*LeadCustomers)(nil)

// NewLeadCustomers returns the port over c.
func NewLeadCustomers(c CustomersForLeads) *LeadCustomers { return &LeadCustomers{customers: c} }

// ByPhone implements appleads.Customers: no customer with the number is
// found false, not an error.
func (c *LeadCustomers) ByPhone(ctx context.Context, phone string) (appleads.Ref, bool, error) {
	v, err := c.customers.ByPhone(ctx, phone)
	if errors.Is(err, shared.ErrNotFound) {
		return appleads.Ref{}, false, nil
	}
	if err != nil {
		return appleads.Ref{}, false, err
	}
	return appleads.Ref{ID: shared.ID(v.ID), Name: v.Name}, true, nil
}

// LeadStore implements appleads.Store over the store's defaults
// (*apptenancy.Defaults or *apptenancy.Service), which any scope of the
// store reads: its name and time zone.
type LeadStore struct{ defaults DefaultsForAds }

var _ appleads.Store = (*LeadStore)(nil)

// NewLeadStore returns the port over d.
func NewLeadStore(d DefaultsForAds) *LeadStore { return &LeadStore{defaults: d} }

// Facts implements appleads.Store.
func (s *LeadStore) Facts(ctx context.Context) (appleads.StoreFacts, error) {
	d, err := s.defaults.StoreDefaults(ctx)
	if err != nil {
		return appleads.StoreFacts{}, fmt.Errorf("read the store's defaults: %w", err)
	}
	loc, err := d.TimeZone.Location()
	if err != nil {
		return appleads.StoreFacts{}, fmt.Errorf("the store's time zone: %w", err)
	}
	return appleads.StoreFacts{Name: d.StoreName, Location: loc}, nil
}
