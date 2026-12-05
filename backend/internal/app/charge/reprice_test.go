package charge_test

import (
	"testing"

	appcharge "github.com/bergsantana/encomendo/backend/internal/app/charge"
	"github.com/bergsantana/encomendo/backend/internal/app/charge/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
)

// ADR 0049 section 7, "the race": a plan change between pricing a store
// page attempt and recording it changes tenants.fee_basis_points, so
// store_add_charge_attempt refuses the attempt whose Asaas payment carries
// the old split. That payment is cancelled and the attempt priced once more
// at the store's new rate.

// ratedWorld is a store whose fee rate (the store's facts and the ledger's
// tenants.fee_basis_points alike) moves to the next of rates at each Asaas
// payment made, starting at the default.
func ratedWorld(t *testing.T, rates ...charge.FeeRate) *world {
	t.Helper()
	rate := charge.DefaultFeeRate
	w := newWorldWith(t, fake.Store{
		Value:      appcharge.StoreFacts{Slug: "motopecas", Zone: storeZone},
		FeeRateNow: func() charge.FeeRate { return rate },
	})
	w.approvedAccount()
	w.provider.OnCreatePayment = func() {
		if len(rates) == 0 {
			return
		}
		rate, rates = rates[0], rates[1:]
		w.ledger.SetFeeRate(w.tenant, rate)
	}
	return w
}

// createdRefs are the external references of the Asaas payments made, in
// order.
func (w *world) createdRefs() []string {
	var out []string
	for _, c := range w.provider.Calls() {
		if c.Method == "CreatePayment" {
			out = append(out, c.Arg)
		}
	}
	return out
}

func TestPayPix_RepricesOnceWhenThePlanChangedTheRate(t *testing.T) {
	t.Parallel()
	w := ratedWorld(t, 250)
	o := w.newOrder(100000, 0)

	v, err := w.svc.Storefront().PayPix(w.page(), w.pix(o))
	if err != nil {
		t.Fatal(err)
	}
	a := w.newestAttempt(o)
	if p := a.Price(); p.FeeRate != 250 || p.Fee.Cents() != 2500 {
		t.Errorf("price = %+v, want the new 2,5%%: R$ 25,00", p)
	}
	refs := w.createdRefs()
	if len(refs) != 2 || refs[0] == refs[1] || refs[1] != a.ID().String() || v.Attempt != a.ID() {
		t.Errorf("payments made for %v, recorded %v, answered %v: want two, the second under the recorded attempt", refs, a.ID(), v.Attempt)
	}
	if w.provider.Count("CancelPayment") != 1 {
		t.Errorf("calls = %v, want the first payment cancelled", w.provider.Calls())
	}
	pay, _ := w.provider.Payment(a.Provider().Payment)
	if pay.Deleted || len(pay.Splits) != 1 || pay.Splits[0].AmountCents != 2500 {
		t.Errorf("recorded payment = %+v, want it alive with R$ 25,00 to Encomendo", pay)
	}
	if v.Payload == "" || v.Payload != "00020126-"+a.Provider().Payment {
		t.Errorf("pix = %+v, want the code of the recorded payment", v)
	}
}

func TestPayCard_RepricesOnceWhenThePlanChangedTheRate(t *testing.T) {
	t.Parallel()
	w := ratedWorld(t, 70)
	o := w.newOrder(50000, 0)
	c := w.staffCharge(o, order.PaymentBalance, "staff-1")

	v, err := w.svc.Storefront().PayCard(w.page(), appcharge.CardInput{PixInput: appcharge.PixInput{Token: o.Token, Charge: c.ID, Payer: payer()}, Installments: 2})
	if err != nil {
		t.Fatal(err)
	}
	p := w.newestAttempt(o).Price()
	if p.FeeRate != 70 || p.Fee != charge.Fee(v.Total, 70) || p.Total != v.Total {
		t.Errorf("price = %+v, answered %+v, want the fee at 0,7%% of the total answered", p, v)
	}
	if w.provider.Count("CreatePayment") != 2 || w.provider.Count("CancelInstallment") != 1 {
		t.Errorf("calls = %v, want the first installment cancelled and one more made", w.provider.Calls())
	}
}

func TestPayPix_RepricesOnlyOnce(t *testing.T) {
	t.Parallel()
	w := ratedWorld(t, 250, 300) // the rate moves again while the second payment is made
	o := w.newOrder(100000, 0)

	_, err := w.svc.Storefront().PayPix(w.page(), w.pix(o))
	errIs(t, err, appcharge.ErrOnlinePaymentOff)
	if w.provider.Count("CreatePayment") != 2 || w.provider.Count("CancelPayment") != 2 {
		t.Errorf("calls = %v, want two payments made and both cancelled", w.provider.Calls())
	}
	if list := w.charges(o); len(list) != 1 || len(list[0].Attempts()) != 0 {
		t.Errorf("charges = %+v, want no attempt recorded", list)
	}
}
