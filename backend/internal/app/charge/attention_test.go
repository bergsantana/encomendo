package charge_test

import (
	"testing"

	appcharge "github.com/bergsantana/encomendo/backend/internal/app/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

func TestAttention_ListsContestedPaymentsForStaffAndRefusesTheViewer(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approvedAccount()
	o := w.newOrder(100000, 40000)
	_, _, pay := w.paidPix(o)
	w.provider.SetPaymentStatus(pay, appcharge.StatusChargebackRequested)
	if _, err := w.svc.ApplyPayment(w.as(w.system), w.tenant, pay); err != nil {
		t.Fatal(err)
	}

	for _, p := range []shared.Principal{w.owner, w.admin, w.staff} {
		list, err := w.svc.Attention(w.as(p))
		if err != nil || len(list) != 1 {
			t.Fatalf("%s: %v, %v", p.Role(), list, err)
		}
		got := list[0]
		if got.Order != o.ID || got.Number != "P-0231" || got.CustomerName != "Maria Souza" || got.Kind != appcharge.AttentionContested || got.Amount.Cents() != 40000 {
			t.Errorf("%s: row = %+v", p.Role(), got)
		}
	}
	if _, err := w.svc.Attention(w.as(w.viewer)); err == nil {
		t.Error("the viewer read what needs attention")
	}
}

func TestAttention_IsEmptyWhenNothingNeedsTheStore(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approvedAccount()
	o := w.newOrder(100000, 40000)
	w.paidPix(o)
	list, err := w.svc.Attention(w.as(w.owner))
	if err != nil || len(list) != 0 {
		t.Errorf("a payment that fits is not a need: %v, %v", list, err)
	}
}
