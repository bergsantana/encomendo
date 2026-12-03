package charge_test

import (
	"errors"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Holding lists the payments whose money Asaas accepted since a time, for
// the daily read-back of refunds and chargebacks; a pending one is the
// 15-minute read-back's, and is not listed.
func TestHolding_ThePaymentsThatHoldMoney(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approvedAccount()
	paid, pending := w.newOrder(100000, 40000), w.newOrder(100000, 40000)
	for _, o := range []storeOrder{paid, pending} {
		if _, err := w.svc.Storefront().PayPix(w.page(), w.pix(o)); err != nil {
			t.Fatal(err)
		}
	}
	sys := w.as(w.system)
	w.provider.Pay(w.firstPayment(paid))
	if _, err := w.svc.ApplyPayment(sys, w.tenant, w.firstPayment(paid)); err != nil {
		t.Fatal(err)
	}
	ids, err := w.svc.Holding(sys, w.tenant, start.Add(-time.Hour), 10)
	if err != nil || len(ids) != 1 || ids[0] != w.firstPayment(paid) {
		t.Errorf("Holding = %v, %v; want the paid one only", ids, err)
	}
	if ids, err := w.svc.Holding(sys, w.tenant, start.Add(time.Hour), 10); err != nil || len(ids) != 0 {
		t.Errorf("since after it was made = %v, %v", ids, err)
	}
	if _, err := w.svc.Holding(w.as(w.owner), w.tenant, start, 10); !errors.Is(err, shared.ErrForbidden) {
		t.Errorf("the owner: %v", err)
	}
}
