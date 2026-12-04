package shippingports

import (
	"context"
	"testing"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	appshipping "github.com/bergsantana/encomendo/backend/internal/app/shipping"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// FreightCases are the contract of OrderFreights (ADR 0040): the owner's
// view of an order's shipments reads its frete and posting fee through it.
var FreightCases = []reposCase{
	{"an order's Melhor Envio frete is read with its posting fee", freightFound},
	{"a fee stored before 0031 (null) and an order without a choice read as a zero fee", freightZeroFee},
	{"another store's order and an unknown one are not found", freightNotFound},
	{"the store page and a client cannot ask", freightScopes},
}

func (h Harness) freight(t *testing.T, s Store, order shared.OrderID) (appshipping.OrderFreight, bool) {
	t.Helper()
	var (
		f  appshipping.OrderFreight
		ok bool
	)
	h.must(t, s.Staff(), func(ctx context.Context) error {
		var err error
		f, ok, err = h.Freights.Freight(ctx, order)
		return err
	})
	return f, ok
}

func freightFound(t *testing.T, h Harness) {
	s := h.NewStore(t)
	order := h.NewOrder(t, s.Tenant)
	h.ChooseMelhorEnvio(t, s.Tenant, order, 2939, ptr(int64(449)))
	f, ok := h.freight(t, s, order)
	if !ok || f.Freight != brl(t, 2939) || f.PostingFee != brl(t, 449) {
		t.Errorf("freight = %+v, %v; want R$ 29,39 with R$ 4,49", f, ok)
	}
	var sys appshipping.OrderFreight
	h.must(t, s.System(), func(ctx context.Context) error {
		var err error
		sys, _, err = h.Freights.Freight(ctx, order)
		return err
	})
	if sys != f {
		t.Errorf("a system scope reads %+v, staff %+v", sys, f)
	}
}

func freightZeroFee(t *testing.T, h Harness) {
	s := h.NewStore(t)
	legacy, plain := h.NewOrder(t, s.Tenant), h.NewOrder(t, s.Tenant)
	h.ChooseMelhorEnvio(t, s.Tenant, legacy, 2890, nil)
	if f, ok := h.freight(t, s, legacy); !ok || f.Freight != brl(t, 2890) || f.PostingFee != brl(t, 0) {
		t.Errorf("a choice from before 0031 = %+v, %v; want a zero fee in BRL", f, ok)
	}
	if f, ok := h.freight(t, s, plain); !ok || f.Freight != brl(t, 0) || f.PostingFee != brl(t, 0) {
		t.Errorf("an order without a choice = %+v, %v; want a zero frete and fee", f, ok)
	}
}

func freightNotFound(t *testing.T, h Harness) {
	a, b := h.NewStore(t), h.NewStore(t)
	order := h.NewOrder(t, a.Tenant)
	h.ChooseMelhorEnvio(t, a.Tenant, order, 2939, ptr(int64(449)))
	if f, ok := h.freight(t, b, order); ok || f != (appshipping.OrderFreight{}) {
		t.Errorf("another store reads %+v, %v", f, ok)
	}
	if _, ok := h.freight(t, a, shared.OrderID(h.NewID())); ok {
		t.Error("an unknown order was found")
	}
}

func freightScopes(t *testing.T, h Harness) {
	s := h.NewStore(t)
	order := h.NewOrder(t, s.Tenant)
	account := h.LinkClient(t, s.Tenant, order)
	for name, scope := range map[string]appshared.Scope{"store page": s.Page(), "client": scopeOfClient(account)} {
		err := h.in(scope, func(ctx context.Context) error {
			_, _, err := h.Freights.Freight(ctx, order)
			return err
		})
		if err == nil {
			t.Errorf("a %s scope read an order's frete", name)
		}
	}
	if _, _, err := h.Freights.Freight(appshared.WithScope(context.Background(), s.Staff()), order); err == nil {
		t.Error("Freight outside a transaction succeeded")
	}
}
