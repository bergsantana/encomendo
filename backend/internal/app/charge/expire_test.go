package charge_test

import (
	"errors"
	"testing"
	"time"

	appcharge "github.com/bergsantana/encomendo/backend/internal/app/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

func TestExpireCharges_ClosesAStaffChargePastItsThreeDays(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approvedAccount()
	o := w.newOrder(100000, 40000)
	c := w.staffCharge(o, order.PaymentDeposit, "k")
	if _, err := w.svc.Storefront().PayPix(w.page(), appcharge.PixInput{Token: o.Token, Charge: c.ID, Payer: payer()}); err != nil {
		t.Fatal(err)
	}
	// A store page charge has no expiry and is never closed.
	page := w.newOrder(100000, 40000)
	if _, err := w.svc.Storefront().PayPix(w.page(), w.pix(page)); err != nil {
		t.Fatal(err)
	}
	sys := w.as(w.system)

	w.clock.Advance(3*24*time.Hour - time.Minute)
	if n, err := w.svc.ExpireCharges(sys, w.tenant, 10); err != nil || n != 0 {
		t.Fatalf("before the 3 days: %d, %v", n, err)
	}
	w.clock.Advance(time.Minute)
	n, err := w.svc.ExpireCharges(sys, w.tenant, 10)
	if err != nil || n != 1 {
		t.Fatalf("at the 3 days: %d, %v", n, err)
	}
	if cs, as := w.state(o); cs != charge.StateExpired || as != charge.AttemptCancelled {
		t.Errorf("states = %s, %s", cs, as)
	}
	if p, _ := w.provider.Payment(w.firstPayment(o)); !p.Deleted {
		t.Error("the Asaas payment of an expired charge is alive")
	}
	if cs, _ := w.state(page); cs != charge.StateOpen {
		t.Errorf("a store page charge was closed: %s", cs)
	}
	if n, err := w.svc.ExpireCharges(sys, w.tenant, 10); err != nil || n != 0 {
		t.Errorf("again: %d, %v", n, err)
	}
}

func TestExpireCharges_LeavesAPaidChargeToApplyPayment(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approvedAccount()
	o := w.newOrder(100000, 40000)
	c := w.staffCharge(o, order.PaymentDeposit, "k")
	if _, err := w.svc.Storefront().PayPix(w.page(), appcharge.PixInput{Token: o.Token, Charge: c.ID, Payer: payer()}); err != nil {
		t.Fatal(err)
	}
	w.provider.Pay(w.firstPayment(o))
	w.clock.Advance(4 * 24 * time.Hour)
	if n, err := w.svc.ExpireCharges(w.as(w.system), w.tenant, 10); err != nil || n != 0 {
		t.Fatalf("%d, %v", n, err)
	}
	if cs, _ := w.state(o); cs != charge.StateOpen {
		t.Errorf("a paid charge was expired: %s", cs)
	}
	if res, err := w.svc.ApplyPayment(w.as(w.system), w.tenant, w.firstPayment(o)); err != nil || res.Outcome != appcharge.OutcomeRecorded {
		t.Errorf("ApplyPayment = %+v, %v", res, err)
	}
}

func TestExpireCharges_AnOutageClosesNothing(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approvedAccount()
	o := w.newOrder(100000, 40000)
	c := w.staffCharge(o, order.PaymentDeposit, "k")
	if _, err := w.svc.Storefront().PayPix(w.page(), appcharge.PixInput{Token: o.Token, Charge: c.ID, Payer: payer()}); err != nil {
		t.Fatal(err)
	}
	w.clock.Advance(4 * 24 * time.Hour)
	w.provider.FailWith("CancelPayment", appcharge.ErrProviderUnavailable)
	sys := w.as(w.system)
	if _, err := w.svc.ExpireCharges(sys, w.tenant, 10); !errors.Is(err, appcharge.ErrProviderUnavailable) {
		t.Fatalf("outage: %v", err)
	}
	if cs, as := w.state(o); cs != charge.StateOpen || as != charge.AttemptPending {
		t.Errorf("states after an outage = %s, %s", cs, as)
	}
	w.provider.FailWith("CancelPayment", nil)
	if n, err := w.svc.ExpireCharges(sys, w.tenant, 10); err != nil || n != 1 {
		t.Errorf("after the outage: %d, %v", n, err)
	}
}

func TestExpireCharges_WithoutAttemptsAndBounded(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approvedAccount()
	for i, k := range []string{"a", "b", "c"} {
		o := w.newOrder(100000+int64(i), 40000)
		w.staffCharge(o, order.PaymentDeposit, k)
		w.clock.Advance(time.Minute)
	}
	w.clock.Advance(3 * 24 * time.Hour)
	sys := w.as(w.system)
	if n, err := w.svc.ExpireCharges(sys, w.tenant, 2); err != nil || n != 2 {
		t.Fatalf("first batch: %d, %v", n, err)
	}
	if n, err := w.svc.ExpireCharges(sys, w.tenant, 2); err != nil || n != 1 {
		t.Errorf("second batch: %d, %v", n, err)
	}
	if got := w.provider.Count("CancelPayment"); got != 0 {
		t.Errorf("Asaas was called %d times for charges with no attempt", got)
	}
}

func TestExpireCharges_OnlyTheStoresSystemPrincipal(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	other, err := shared.NewSystemPrincipal(shared.TenantID(w.ids.NewID()))
	if err != nil {
		t.Fatal(err)
	}
	for name, p := range map[string]shared.Principal{"owner": w.owner, "another store's system": other} {
		if _, err := w.svc.ExpireCharges(w.as(p), w.tenant, 10); !errors.Is(err, shared.ErrForbidden) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
