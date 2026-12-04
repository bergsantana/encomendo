package inproc_test

import (
	"context"
	"errors"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/adapter/inproc"
	appleads "github.com/bergsantana/encomendo/backend/internal/app/leads"
	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

type leadsForOrders struct {
	got appleads.ConvertInput
	err error
}

func (l *leadsForOrders) ConvertForOrder(_ context.Context, in appleads.ConvertInput) error {
	l.got = in
	return l.err
}

func TestOrderLeads_MapsTheConversionAndPassesErrorsThrough(t *testing.T) {
	t.Parallel()
	leads := &leadsForOrders{}
	in := apporder.LeadConversion{Lead: shared.ID{1}, Order: shared.OrderID{2}, Number: 231}
	if err := inproc.NewOrderLeads(leads).ConvertForOrder(context.Background(), in); err != nil {
		t.Fatal(err)
	}
	if leads.got != (appleads.ConvertInput{Lead: in.Lead, Order: in.Order, Number: 231}) {
		t.Errorf("leads got %+v", leads.got)
	}
	boom := errors.New("boom")
	if err := inproc.NewOrderLeads(&leadsForOrders{err: boom}).ConvertForOrder(context.Background(), in); !errors.Is(err, boom) {
		t.Errorf("err = %v, want the leads error", err)
	}
}
