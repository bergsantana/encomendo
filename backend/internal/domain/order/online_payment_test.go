package order_test

import (
	"errors"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/workflow"
	"github.com/bergsantana/encomendo/backend/internal/testkit"
)

func system(t *testing.T, o *order.Order) shared.Principal {
	t.Helper()
	p, err := shared.NewSystemPrincipal(o.TenantID())
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// online is a Pix payment of cents, as the worker records it.
func online(t *testing.T, o *order.Order, kind order.PaymentKind, cents int64) order.OnlinePaymentSpec {
	t.Helper()
	return order.OnlinePaymentSpec{
		PaymentSpec: order.PaymentSpec{
			ID: shared.PaymentID(testkit.NextID()), Kind: kind, Amount: brl(t, cents), Method: order.MethodPix,
			By: system(t, o), At: day1, Today: date(t, "2026-12-02"),
		},
		Charge: shared.ChargeID(testkit.NextID()), Attempt: shared.ChargeAttemptID(testkit.NextID()),
		CardCost: brl(t, 0),
	}
}

func TestRecordOnlinePayment_SinalReleasesAndMovesOn_EveryPreset(t *testing.T) {
	t.Parallel()
	for _, p := range testkit.PresetSpecs() {
		t.Run(p.Key, func(t *testing.T) {
			t.Parallel()
			o := waitingOrder(t, p.Key)
			s := online(t, o, order.PaymentDeposit, 50_000)
			confirmed, err := o.RecordOnlinePayment(s)
			if err != nil || !confirmed {
				t.Fatalf("confirmed %v err %v", confirmed, err)
			}
			if got, ok := o.ReleaseDate(); !ok || got != date(t, "2026-12-02") {
				t.Errorf("release = %s %v", got, ok)
			}
			if o.Status().Key != nextAfterWaiting(t, o.Workflow()).Key {
				t.Errorf("status %q, want moved on", o.Status().Key)
			}
			pay := o.Payments()[0]
			charge, attempt, ok := pay.Charge()
			if !pay.Online() || !ok || charge != s.Charge || attempt != s.Attempt {
				t.Errorf("payment charge %v %v %v, want the spec's", charge, attempt, ok)
			}
			if by, _ := pay.RecordedBy(); !by.IsZero() {
				t.Errorf("recorded by %v, want the system", by)
			}
			var entry order.HistoryEntry
			for _, e := range o.PendingHistory() {
				if e.Kind == order.HistoryPayment {
					entry = e
				}
			}
			// "O sistema registrou o sinal de R$ 500,00 (Pix, Asaas)".
			if !entry.Online || !entry.By.IsZero() || entry.PaymentMethod != order.MethodPix || entry.Amount.Cents() != 50_000 || entry.Installments != 0 {
				t.Errorf("history = %+v", entry)
			}
		})
	}
}

func TestRecordOnlinePayment_CardCostNeverCounts(t *testing.T) {
	t.Parallel()

	o := waitingOrder(t, testkit.PresetEncomendaMontagem) // R$ 1.000,00 at 50%
	s := online(t, o, order.PaymentDeposit, 50_000)
	s.Method, s.Installments, s.CardCost = order.MethodCreditCard, 3, brl(t, 1_862)
	if _, err := o.RecordOnlinePayment(s); err != nil {
		t.Fatal(err)
	}
	if o.Paid().Cents() != 50_000 || o.BalanceDue().Cents() != 50_000 || !o.DepositPaid() {
		t.Errorf("paid %v balance %v deposit paid %v: the card cost counted", o.Paid(), o.BalanceDue(), o.DepositPaid())
	}
	total, _ := o.Total()
	if total.Cents() != 100_000 || o.RefundDue().Cents() != 0 {
		t.Errorf("total %v refund due %v", total, o.RefundDue())
	}
	pay := o.Payments()[0]
	if pay.CardCost().Cents() != 1_862 || pay.Installments() != 3 || pay.Counted().Cents() != 50_000 {
		t.Errorf("payment card cost %v installments %d counted %v", pay.CardCost(), pay.Installments(), pay.Counted())
	}
	// "O sistema registrou o sinal de R$ 500,00 (Cartão de crédito, Asaas, 3x)".
	h := o.PendingHistory()
	var entry order.HistoryEntry
	for _, e := range h {
		if e.Kind == order.HistoryPayment {
			entry = e
		}
	}
	if !entry.Online || entry.Installments != 3 || entry.PaymentMethod != order.MethodCreditCard {
		t.Errorf("history = %+v", entry)
	}
	// The balance can be paid to the cent: the card cost never made it
	// smaller.
	bal := online(t, o, order.PaymentBalance, 50_000)
	if _, err := o.RecordOnlinePayment(bal); err != nil {
		t.Errorf("the whole balance: %v", err)
	}
}

func TestRecordOnlinePayment_Refusals(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		change func(t *testing.T, o *order.Order, s *order.OnlinePaymentSpec)
		check  func(err error) bool
	}{
		{"staff principal", func(t *testing.T, o *order.Order, s *order.OnlinePaymentSpec) { s.By = owner(t, o) },
			func(err error) bool { return err != nil && !errors.Is(err, shared.ErrInvalid) }},
		{"another store's system", func(t *testing.T, _ *order.Order, s *order.OnlinePaymentSpec) {
			p, _ := shared.NewSystemPrincipal(shared.TenantID(testkit.NextID()))
			s.By = p
		}, func(err error) bool { return err != nil && !errors.Is(err, shared.ErrInvalid) }},
		{"no attempt", func(_ *testing.T, _ *order.Order, s *order.OnlinePaymentSpec) { s.Attempt = shared.ChargeAttemptID{} },
			func(err error) bool { return errors.Is(err, shared.ErrInvalid) }},
		{"no charge", func(_ *testing.T, _ *order.Order, s *order.OnlinePaymentSpec) { s.Charge = shared.ChargeID{} },
			func(err error) bool { return errors.Is(err, shared.ErrInvalid) }},
		{"cash", func(_ *testing.T, _ *order.Order, s *order.OnlinePaymentSpec) { s.Method = order.MethodCash },
			func(err error) bool { return fieldsOf(err)["method"] != "" }},
		{"card in 13x", func(_ *testing.T, _ *order.Order, s *order.OnlinePaymentSpec) {
			s.Method, s.Installments = order.MethodCreditCard, 13
		}, func(err error) bool { return fieldsOf(err)["installments"] != "" }},
		{"card in 0x", func(_ *testing.T, _ *order.Order, s *order.OnlinePaymentSpec) { s.Method = order.MethodCreditCard },
			func(err error) bool { return fieldsOf(err)["installments"] != "" }},
		{"Pix in 2x", func(_ *testing.T, _ *order.Order, s *order.OnlinePaymentSpec) { s.Installments = 2 },
			func(err error) bool { return fieldsOf(err)["installments"] != "" }},
		{"Pix with a card cost", func(t *testing.T, _ *order.Order, s *order.OnlinePaymentSpec) { s.CardCost = brl(t, 100) },
			func(err error) bool { return fieldsOf(err)["cardCostCents"] != "" }},
		{"negative card cost", func(t *testing.T, _ *order.Order, s *order.OnlinePaymentSpec) {
			s.Method, s.Installments, s.CardCost = order.MethodCreditCard, 2, brl(t, -1)
		}, func(err error) bool { return fieldsOf(err)["cardCostCents"] != "" }},
		{"above the balance", func(t *testing.T, _ *order.Order, s *order.OnlinePaymentSpec) { s.Amount = brl(t, 100_001) },
			func(err error) bool { return errors.Is(err, order.ErrPaymentExceedsDue) }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			o := waitingOrder(t, testkit.PresetEncomendaMontagem)
			s := online(t, o, order.PaymentDeposit, 50_000)
			tc.change(t, o, &s)
			_, err := o.RecordOnlinePayment(s)
			if !tc.check(err) {
				t.Errorf("err = %v", err)
			}
			if len(o.Payments()) != 0 {
				t.Error("a refused payment was recorded")
			}
		})
	}
}

func TestRecordOnlinePayment_ClosedOrder(t *testing.T) {
	t.Parallel()

	o := waitingOrder(t, testkit.PresetEncomendaMontagem)
	if err := o.Cancel("Cliente desistiu", owner(t, o), day1); err != nil {
		t.Fatal(err)
	}
	// The charge context marks the attempt "A devolver" (ADR 0039 section 6).
	if _, err := o.RecordOnlinePayment(online(t, o, order.PaymentDeposit, 50_000)); !errors.Is(err, order.ErrOrderClosed) {
		t.Errorf("err = %v, want ErrOrderClosed", err)
	}
}

func TestVoidPayment_RefusesAnOnlinePayment(t *testing.T) {
	t.Parallel()

	o := waitingOrder(t, testkit.PresetEncomendaMontagem)
	s := online(t, o, order.PaymentDeposit, 50_000)
	if _, err := o.RecordOnlinePayment(s); err != nil {
		t.Fatal(err)
	}
	err := o.VoidPayment(s.ID, "Pix errado", owner(t, o), day1)
	if !errors.Is(err, order.ErrOnlinePaymentNotVoidable) || !errors.Is(err, shared.ErrInvalid) {
		t.Fatalf("err = %v, want ErrOnlinePaymentNotVoidable", err)
	}
	if fieldsOf(err)["paymentId"] != "Pagamento online: devolva pelo Asaas." {
		t.Errorf("fields = %v", fieldsOf(err))
	}
	if o.Payments()[0].Voided() {
		t.Error("the payment was voided")
	}
}

func TestRefundPayment_PartialThenFull(t *testing.T) {
	t.Parallel()

	o := waitingOrder(t, testkit.PresetEncomendaMontagem)
	s := online(t, o, order.PaymentDeposit, 50_000)
	if _, err := o.RecordOnlinePayment(s); err != nil {
		t.Fatal(err)
	}
	released, _ := o.ReleaseDate()

	voided, err := o.RefundPayment(order.RefundSpec{Payment: s.ID, Amount: brl(t, 20_000), By: system(t, o), At: day1})
	if err != nil || voided {
		t.Fatalf("partial: voided %v err %v", voided, err)
	}
	pay := o.Payments()[0]
	if pay.Refunded().Cents() != 20_000 || pay.Counted().Cents() != 30_000 || o.Paid().Cents() != 30_000 || o.BalanceDue().Cents() != 70_000 {
		t.Errorf("refunded %v counted %v paid %v balance %v", pay.Refunded(), pay.Counted(), o.Paid(), o.BalanceDue())
	}
	if o.DepositPaid() {
		t.Error("the sinal still counts as paid after part of it went back")
	}
	if got, ok := o.ReleaseDate(); !ok || got != released {
		t.Error("a refund undid the release")
	}
	last := o.PendingHistory()[len(o.PendingHistory())-1]
	// "O sistema registrou a devolução de R$ 200,00 (Asaas)".
	if last.Kind != order.HistoryPaymentRefunded || !last.By.IsZero() || !last.Online || last.Amount.Cents() != 20_000 || last.Payment != s.ID {
		t.Errorf("history = %+v", last)
	}

	if _, err := o.RefundPayment(order.RefundSpec{Payment: s.ID, Amount: brl(t, 30_001), By: system(t, o), At: day1}); !errors.Is(err, order.ErrRefundExceedsPayment) ||
		fieldsOf(err)["amountCents"] != "O valor passa do que pode ser devolvido (R$ 300,00)." {
		t.Errorf("above what is left: err = %v %v", err, fieldsOf(err))
	}
	voided, err = o.RefundPayment(order.RefundSpec{Payment: s.ID, Amount: brl(t, 30_000), By: system(t, o), At: day1})
	if err != nil || !voided {
		t.Fatalf("the rest: voided %v err %v", voided, err)
	}
	pay = o.Payments()[0]
	by, _, reason, ok := pay.Void()
	if !ok || !by.IsZero() || reason != order.RefundReason || o.Paid().Cents() != 0 || pay.Refunded().Cents() != 50_000 {
		t.Errorf("void %v by %v reason %q paid %v refunded %v", ok, by, reason, o.Paid(), pay.Refunded())
	}
	last = o.PendingHistory()[len(o.PendingHistory())-1]
	// "O sistema anulou o pagamento de R$ 500,00: Devolvido pelo Asaas".
	if last.Kind != order.HistoryPaymentVoided || !last.By.IsZero() || !last.Online || last.Reason != "Devolvido pelo Asaas" || last.Amount.Cents() != 50_000 {
		t.Errorf("history = %+v", last)
	}
	if _, err := o.RefundPayment(order.RefundSpec{Payment: s.ID, Amount: brl(t, 1), By: system(t, o), At: day1}); fieldsOf(err)["paymentId"] == "" {
		t.Errorf("refund of a void payment: err = %v", err)
	}
}

func TestRefundPayment_FullAtOnceOnACancelledOrder(t *testing.T) {
	t.Parallel()

	o := waitingOrder(t, testkit.PresetEncomendaMontagem)
	s := online(t, o, order.PaymentDeposit, 50_000)
	if _, err := o.RecordOnlinePayment(s); err != nil {
		t.Fatal(err)
	}
	if err := o.Cancel("Cliente desistiu", owner(t, o), day1); err != nil {
		t.Fatal(err)
	}
	voided, err := o.RefundPayment(order.RefundSpec{Payment: s.ID, Amount: brl(t, 50_000), By: system(t, o), At: day1})
	if err != nil || !voided || o.Phase() != workflow.PhaseCancelled {
		t.Errorf("voided %v err %v phase %s", voided, err, o.Phase())
	}
}

func TestRefundPayment_Refusals(t *testing.T) {
	t.Parallel()

	o := waitingOrder(t, testkit.PresetEncomendaMontagem)
	s := online(t, o, order.PaymentDeposit, 30_000)
	if _, err := o.RecordOnlinePayment(s); err != nil {
		t.Fatal(err)
	}
	byHand := shared.PaymentID(testkit.NextID())
	if _, err := o.RecordPayment(order.PaymentSpec{ID: byHand, Kind: order.PaymentDeposit, Amount: brl(t, 20_000), Method: order.MethodCash, By: owner(t, o), At: day1, Today: date(t, "2026-12-02")}); err != nil {
		t.Fatal(err)
	}
	refund := func(id shared.PaymentID, cents int64, by shared.Principal) error {
		_, err := o.RefundPayment(order.RefundSpec{Payment: id, Amount: brl(t, cents), By: by, At: day1})
		return err
	}
	if err := refund(byHand, 100, system(t, o)); !errors.Is(err, order.ErrNotOnlinePayment) {
		t.Errorf("hand payment: %v", err)
	}
	if err := refund(shared.PaymentID(testkit.NextID()), 100, system(t, o)); !errors.Is(err, order.ErrPaymentNotFound) {
		t.Errorf("unknown payment: %v", err)
	}
	if err := refund(s.ID, 0, system(t, o)); !errors.Is(err, order.ErrRefundExceedsPayment) {
		t.Errorf("zero: %v", err)
	}
	if err := refund(s.ID, 100, owner(t, o)); err == nil || errors.Is(err, shared.ErrInvalid) {
		t.Errorf("staff principal: %v, want the system's only", err)
	}
	if _, err := o.RefundPayment(order.RefundSpec{Payment: s.ID, Amount: brl(t, 100), By: system(t, o)}); !errors.Is(err, shared.ErrInvalid) {
		t.Errorf("no time: %v", err)
	}
	if o.Payments()[0].Refunded().Cents() != 0 {
		t.Error("a refused refund changed the payment")
	}
}

func TestOnlinePayment_RecordRoundTrip(t *testing.T) {
	t.Parallel()

	o := waitingOrder(t, testkit.PresetEncomendaMontagem)
	s := online(t, o, order.PaymentDeposit, 50_000)
	s.Method, s.Installments, s.CardCost = order.MethodCreditCard, 6, brl(t, 2_000)
	if _, err := o.RecordOnlinePayment(s); err != nil {
		t.Fatal(err)
	}
	if _, err := o.RefundPayment(order.RefundSpec{Payment: s.ID, Amount: brl(t, 10_000), By: system(t, o), At: day1}); err != nil {
		t.Fatal(err)
	}
	r := o.Record()
	back, err := order.Restore(r, o.Workflow())
	if err != nil {
		t.Fatal(err)
	}
	if got, want := back.Payments()[0], o.Payments()[0]; got != want {
		t.Errorf("restored %+v, want %+v", got, want)
	}

	bad := map[string]func(p *order.PaymentRecord){
		"charge without attempt":  func(p *order.PaymentRecord) { p.Attempt = shared.ChargeAttemptID{} },
		"attempt without charge":  func(p *order.PaymentRecord) { p.Charge = shared.ChargeID{} },
		"refund above the amount": func(p *order.PaymentRecord) { p.Refunded = brl(t, 50_001) },
		"negative card cost":      func(p *order.PaymentRecord) { p.CardCost = brl(t, -1) },
		"hand payment with a card cost": func(p *order.PaymentRecord) {
			p.Charge, p.Attempt, p.Refunded = shared.ChargeID{}, shared.ChargeAttemptID{}, shared.Money{}
		},
	}
	for name, edit := range bad {
		rr := o.Record()
		edit(&rr.Payments[0])
		if _, err := order.Restore(rr, o.Workflow()); !errors.Is(err, order.ErrInvalidRecord) {
			t.Errorf("%s: err = %v, want ErrInvalidRecord", name, err)
		}
	}

	// A payment stored before ADR 0039 has no card cost or refund at all.
	old := o.Record()
	old.Payments[0] = payment(t, order.PaymentDeposit, 50_000)
	back, err = order.Restore(old, o.Workflow())
	if err != nil {
		t.Fatal(err)
	}
	if p := back.Payments()[0]; p.Online() || !p.CardCost().IsZero() || p.CardCost().Currency() != "BRL" || p.Counted().Cents() != 50_000 {
		t.Errorf("old payment = %+v", p)
	}
}

func TestChange_DueChanged(t *testing.T) {
	t.Parallel()

	// ADR 0039 section 6: open charges ask for the old amount, so a change
	// that moves what is still to pay cancels them; one that doesn't, and a
	// payment, never do.
	tests := []struct {
		name  string
		paid  int64 // sinal paid before the change
		edit  func(t *testing.T, s *order.ChangeSpec)
		moved bool
	}{
		{"discount, before payment", 0, func(t *testing.T, s *order.ChangeSpec) { s.Terms.Discount = brl(t, 10_000) }, true},
		{"deposit percent, before payment", 0, func(_ *testing.T, s *order.ChangeSpec) { s.Terms.DepositPercent = 30 }, true},
		{"a new line, before payment", 0, func(t *testing.T, s *order.ChangeSpec) {
			s.Lines = append(s.Lines, testkit.LooseLine(t, testkit.ItemOpts{Price: 5_000, LeadDays: 1}))
		}, true},
		{"days only", 0, func(_ *testing.T, s *order.ChangeSpec) { s.Terms.AssemblyDays = 10 }, false},
		{"deposit percent once the sinal is paid", 50_000, func(_ *testing.T, s *order.ChangeSpec) { s.Terms.DepositPercent = 30 }, false},
		{"discount once the sinal is paid", 50_000, func(t *testing.T, s *order.ChangeSpec) { s.Terms.Discount = brl(t, 10_000) }, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			o := waitingOrder(t, testkit.PresetEncomendaMontagem)
			if tc.paid > 0 {
				if _, err := pay(t, o, order.PaymentDeposit, tc.paid, "2026-12-01"); err != nil {
					t.Fatal(err)
				}
			}
			s := changeSpec(t, o, "2026-12-02")
			s.CustomerApproved = true
			tc.edit(t, &s)
			res, err := o.Change(s)
			if err != nil {
				t.Fatal(err)
			}
			if res.DueChanged != tc.moved {
				t.Errorf("DueChanged = %v, want %v", res.DueChanged, tc.moved)
			}
		})
	}
}

// releasedOnline is a waiting order whose R$ 500,00 sinal was paid online
// on 2026-12-02, with its promise.
func releasedOnline(t *testing.T) (*order.Order, order.OnlinePaymentSpec, shared.CivilDate) {
	t.Helper()
	o := waitingOrder(t, testkit.PresetEncomendaMontagem)
	s := online(t, o, order.PaymentDeposit, 50_000)
	if confirmed, err := o.RecordOnlinePayment(s); err != nil || !confirmed {
		t.Fatalf("sinal: confirmed %v err %v", confirmed, err)
	}
	return o, s, o.Promise()
}

// wantStillReleased fails t unless the order kept its 2026-12-02 release
// and promise.
func wantStillReleased(t *testing.T, o *order.Order, promise shared.CivilDate) {
	t.Helper()
	if got, _ := o.ReleaseDate(); got != date(t, "2026-12-02") || o.Promise() != promise {
		t.Errorf("release %s promise %s, want 2026-12-02 and %s: a refund re-armed the release", got, o.Promise(), promise)
	}
}

func TestRefund_NeverReArmsTheRelease(t *testing.T) {
	t.Parallel()

	// ADR 0039 section 7, decided during the build: money that went back
	// through the provider never makes a later sinal release the order
	// again, nor confirm the deposit a second time.
	t.Run("partial refund, then a top-up", func(t *testing.T) {
		t.Parallel()
		o, s, promise := releasedOnline(t)
		if _, err := o.RefundPayment(order.RefundSpec{Payment: s.ID, Amount: brl(t, 1_000), By: system(t, o), At: day1}); err != nil {
			t.Fatal(err)
		}
		top := online(t, o, order.PaymentDeposit, 1_000)
		top.Today = date(t, "2026-12-20")
		if confirmed, err := o.RecordOnlinePayment(top); err != nil || confirmed {
			t.Errorf("top-up: confirmed %v err %v, want recorded and not confirmed again", confirmed, err)
		}
		wantStillReleased(t, o, promise)
		if !o.DepositPaid() {
			t.Error("the topped-up sinal does not count as paid")
		}
	})
	t.Run("full refund, then a new online sinal", func(t *testing.T) {
		t.Parallel()
		o, s, promise := releasedOnline(t)
		if _, err := o.RefundPayment(order.RefundSpec{Payment: s.ID, Amount: brl(t, 50_000), By: system(t, o), At: day1}); err != nil {
			t.Fatal(err)
		}
		again := online(t, o, order.PaymentDeposit, 50_000)
		again.Today = date(t, "2026-12-20")
		if confirmed, err := o.RecordOnlinePayment(again); err != nil || confirmed {
			t.Errorf("new sinal: confirmed %v err %v, want recorded and not confirmed again", confirmed, err)
		}
		wantStillReleased(t, o, promise)
	})
	t.Run("hand void, then a new payment still re-releases (ADR 0030)", func(t *testing.T) {
		t.Parallel()
		o := waitingOrder(t, testkit.PresetEncomendaMontagem)
		if _, err := pay(t, o, order.PaymentDeposit, 50_000, "2026-12-02"); err != nil {
			t.Fatal(err)
		}
		if err := o.VoidPayment(o.Payments()[0].ID(), "Pix devolvido", owner(t, o), day1); err != nil {
			t.Fatal(err)
		}
		confirmed, err := pay(t, o, order.PaymentDeposit, 50_000, "2026-12-20")
		if err != nil || !confirmed {
			t.Fatalf("new sinal: confirmed %v err %v", confirmed, err)
		}
		if got, _ := o.ReleaseDate(); got != date(t, "2026-12-20") {
			t.Errorf("release = %s, want the day it was paid again", got)
		}
	})
}

func TestRelease_RefusedAfterARefund(t *testing.T) {
	t.Parallel()

	// A list that goes straight to ready keeps the paid order waiting (a
	// guard fails), so the owner could try to release it after the sinal
	// went back: the refund does not re-arm the release.
	spec := testkit.NewOrder().Spec(t)
	spec.Workflow = directToReady(t)
	o, err := order.New(spec)
	if err != nil {
		t.Fatal(err)
	}
	o = restoreAt(t, o, "awaiting_deposit", nil)
	s := online(t, o, order.PaymentDeposit, 50_000)
	if _, err := o.RecordOnlinePayment(s); err != nil {
		t.Fatal(err)
	}
	if _, err := o.RefundPayment(order.RefundSpec{Payment: s.ID, Amount: brl(t, 50_000), By: system(t, o), At: day1}); err != nil {
		t.Fatal(err)
	}
	if err := o.Release(owner(t, o), date(t, "2026-12-10"), day1); !errors.Is(err, order.ErrAlreadyReleased) {
		t.Errorf("owner's release after a refund: %v, want ErrAlreadyReleased", err)
	}
}

// directToReady is a list that goes from the sinal straight to ready.
func directToReady(t *testing.T) workflow.Workflow {
	t.Helper()
	wf, err := workflow.New(shared.WorkflowID(testkit.NextID()), 1, "direto_pronto", "Direto para pronto", []workflow.Status{
		{Key: "draft", Label: "Rascunho", ClientLabel: "Pedido recebido", Phase: workflow.PhaseDraft},
		{Key: "awaiting_deposit", Label: "Aguardando sinal", ClientLabel: "Aguardando o sinal", Phase: workflow.PhaseAwaitingDeposit},
		{Key: "ready", Label: "Pronto", ClientLabel: "Pronto", Phase: workflow.PhaseReady},
		{Key: "delivered", Label: "Entregue", ClientLabel: "Entregue", Phase: workflow.PhaseHandedOver},
	})
	if err != nil {
		t.Fatal(err)
	}
	return wf
}

func TestRecordOnlinePayment_PixWithAZeroValueCardCost(t *testing.T) {
	t.Parallel()

	o := waitingOrder(t, testkit.PresetEncomendaMontagem)
	s := online(t, o, order.PaymentDeposit, 50_000)
	s.CardCost = shared.Money{}
	if _, err := o.RecordOnlinePayment(s); err != nil {
		t.Fatalf("Pix with Money{}: %v", err)
	}
	if c := o.Payments()[0].CardCost(); !c.IsZero() || c.Currency() != "BRL" {
		t.Errorf("card cost = %+v, want zero BRL", c)
	}
}
