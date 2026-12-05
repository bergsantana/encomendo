package order_test

import (
	"errors"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/workflow"
	"github.com/bergsantana/encomendo/backend/internal/testkit"
)

// oldStoreOrder is a store page order placed without the checkout term, as
// those open before ADR 0048 are stored, with its sourcing filled by the
// team's first save.
func oldStoreOrder(t *testing.T, preset string) *order.Order {
	t.Helper()
	o := testkit.NewOrder().WithPreset(preset).FromStore().PlacedBeforeTheTerm().WithItem(testkit.ItemOpts{Price: 2_000, LeadDays: 5}).Build(t)
	fillAll(t, o)
	return o
}

func TestOnlineOnly_IsTheStorePageOrigin(t *testing.T) {
	t.Parallel()
	// ADR 0048 choice A: no column of its own, old store page orders included.
	tests := map[string]struct {
		build func(t *testing.T) *order.Order
		want  bool
	}{
		"staff order": {build: func(t *testing.T) *order.Order { return testkit.NewOrder().Build(t) }},
		"store page order without the checkout term": {
			build: func(t *testing.T) *order.Order { return testkit.NewOrder().FromStore().PlacedBeforeTheTerm().Build(t) }, want: true,
		},
		"store page order under the checkout term": {
			build: func(t *testing.T) *order.Order { return testkit.NewOrder().FromStore().PaidAtCheckout().Build(t) }, want: true,
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if got := tc.build(t).OnlineOnly(); got != tc.want {
				t.Errorf("OnlineOnly = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestRecordPayment_OldStorePageOrderIsPaidOnlyOnline_EveryPreset(t *testing.T) {
	t.Parallel()
	for _, p := range testkit.PresetSpecs() {
		t.Run(p.Key, func(t *testing.T) {
			t.Parallel()
			// ADR 0048 answer 3: no grandfathering; the order keeps no
			// checkout term (choice B), and its sinal still goes online.
			o := oldStoreOrder(t, p.Key)
			if _, ok := o.Checkout(); ok {
				t.Fatal("an old store page order has a checkout term")
			}
			history := len(o.PendingHistory())
			_, err := pay(t, o, order.PaymentDeposit, o.DepositDue().Cents(), "2026-12-01")
			if !errors.Is(err, order.ErrOnlineOnly) || !errors.Is(err, shared.ErrConflict) {
				t.Fatalf("a payment by hand = %v, want ErrOnlineOnly matching shared.ErrConflict", err)
			}
			if len(o.Payments()) != 0 || len(o.PendingHistory()) != history || o.Phase() != workflow.PhaseAwaitingDeposit {
				t.Fatal("a refused payment by hand changed the order")
			}
			confirmed, err := payOnline(t, o, order.PaymentDeposit, o.DepositDue().Cents(), "2026-12-02")
			if err != nil || !confirmed {
				t.Fatalf("the sinal through Asaas: confirmed %v err %v", confirmed, err)
			}
			if _, err := pay(t, o, order.PaymentBalance, o.BalanceDue().Cents(), "2026-12-03"); !errors.Is(err, order.ErrOnlineOnly) {
				t.Errorf("the saldo by hand = %v, want ErrOnlineOnly", err)
			}
		})
	}
}

func TestRecordPayment_CheckoutOrderAfterItsPaymentIsPaidOnlyOnline(t *testing.T) {
	t.Parallel()
	o := checkoutOrder(t, testkit.PresetEncomendaMontagem, 2_000, 50)
	if _, err := pay(t, o, order.PaymentDeposit, 1_000, "2026-12-01"); !errors.Is(err, order.ErrAwaitingCheckout) {
		t.Fatalf("while awaiting = %v, want ErrAwaitingCheckout first", err)
	}
	if _, err := o.RecordOnlinePayment(online(t, o, order.PaymentDeposit, 1_000)); err != nil {
		t.Fatal(err)
	}
	if _, err := pay(t, o, order.PaymentBalance, 1_000, "2026-12-03"); !errors.Is(err, order.ErrOnlineOnly) {
		t.Errorf("the saldo by hand = %v, want ErrOnlineOnly", err)
	}
}

func TestVoidPayment_OldHandPaymentOnAStorePageOrder(t *testing.T) {
	t.Parallel()
	// ADR 0048 choice B: a payment recorded by hand before this shipped
	// stays, counts and can still be voided, which only corrects the record.
	o := oldStoreOrder(t, testkit.PresetEncomendaMontagem)
	old := payment(t, order.PaymentBalance, 500)
	o = restoreAt(t, o, o.Status().Key, func(r *order.Record) { r.Payments = append(r.Payments, old) })
	if o.Paid().Cents() != 500 {
		t.Fatalf("paid %d, want the old payment counted", o.Paid().Cents())
	}
	if err := o.VoidPayment(old.ID, "Lançado no pedido errado.", owner(t, o), day1); err != nil {
		t.Fatalf("void = %v, want nil", err)
	}
	if !o.Payments()[0].Voided() || !o.Paid().IsZero() {
		t.Errorf("payment %+v paid %d, want voided and nothing counted", o.Payments()[0], o.Paid().Cents())
	}
}

func TestRecordPayment_StaffOrderStillTakesPaymentsByHand(t *testing.T) {
	t.Parallel()
	o := testkit.NewOrder().WithItem(testkit.ItemOpts{Price: 2_000, LeadDays: 5}).Build(t)
	if o.OnlineOnly() {
		t.Fatal("a staff order is online only")
	}
	if _, err := pay(t, o, order.PaymentDeposit, o.DepositDue().Cents(), "2026-12-01"); err != nil {
		t.Fatalf("a payment by hand = %v, want nil", err)
	}
	if _, err := pay(t, o, order.PaymentBalance, o.BalanceDue().Cents(), "2026-12-02"); err != nil {
		t.Errorf("the saldo by hand = %v, want nil", err)
	}
}
