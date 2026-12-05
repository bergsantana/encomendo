package charge

import (
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

var (
	orderID  = shared.OrderID(newID(10))
	staffID  = shared.UserID(newID(11))
	idSerial atomic.Int64
)

func nextAttemptID() shared.ChargeAttemptID {
	return shared.ChargeAttemptID(shared.NewV7(1_800_000_000_000+idSerial.Add(1), [10]byte{7}))
}

func staffCharge(t *testing.T, cents int64) *Charge {
	t.Helper()
	c, err := New(NewSpec{
		Tenant: tenantID, ID: shared.ChargeID(newID(12)), Order: orderID, Kind: order.PaymentBalance,
		Amount: brl(t, cents), Origin: OriginStaff, By: staffID, Now: now,
	})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func pixSpec(id shared.ChargeAttemptID) AttemptSpec {
	return AttemptSpec{
		ID: id, Method: MethodPix, FeeRate: DefaultFeeRate, Provider: ProviderRefs{Payment: "pay_" + id.String(), PixExpiry: now.Add(2 * time.Hour)}, Now: now,
	}
}

func cardSpec(t *testing.T, id shared.ChargeAttemptID, n int, who InstallmentCost) AttemptSpec {
	return AttemptSpec{
		ID: id, Method: MethodCard, Installments: n, Terms: terms(asaasRates(t), who), FeeRate: DefaultFeeRate,
		Provider: ProviderRefs{Payment: "pay_" + id.String(), InvoiceURL: "https://www.asaas.com/i/" + id.String()}, Now: now,
	}
}

func addAttempt(t *testing.T, c *Charge, s AttemptSpec) Attempt {
	t.Helper()
	a, err := c.AddAttempt(s)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func attemptOf(t *testing.T, c *Charge, id shared.ChargeAttemptID) Attempt {
	t.Helper()
	for _, a := range c.Attempts() {
		if a.ID() == id {
			return a
		}
	}
	t.Fatalf("no attempt %v", id)
	return Attempt{}
}

func TestNew(t *testing.T) {
	t.Parallel()

	c := staffCharge(t, 30_000)
	if exp, ok := c.ExpiresAt(); !ok || !exp.Equal(now.Add(72*time.Hour)) {
		t.Errorf("staff charge expires %v %v, want in 3 days", exp, ok)
	}
	if c.State() != StateOpen || c.Origin() != OriginStaff || c.CreatedBy() != staffID || c.Kind() != order.PaymentBalance || c.Version() != 1 {
		t.Errorf("charge = %+v", c.Record())
	}
	store, err := New(NewSpec{Tenant: tenantID, ID: shared.ChargeID(newID(13)), Order: orderID, Kind: order.PaymentDeposit, Amount: brl(t, 500), Origin: OriginStorePage, Now: now})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := store.ExpiresAt(); ok {
		t.Error("a store page charge expires")
	}

	base := NewSpec{Tenant: tenantID, ID: shared.ChargeID(newID(14)), Order: orderID, Kind: order.PaymentDeposit, Amount: brl(t, 500), Origin: OriginStaff, By: staffID, Now: now}
	bad := map[string]struct {
		edit func(s *NewSpec)
		want error
	}{
		"below the minimum":       {func(s *NewSpec) { s.Amount = brl(t, 499) }, ErrBelowMinimum},
		"zero":                    {func(s *NewSpec) { s.Amount = brl(t, 0) }, shared.ErrInvalid},
		"no order":                {func(s *NewSpec) { s.Order = shared.OrderID{} }, shared.ErrInvalid},
		"unknown kind":            {func(s *NewSpec) { s.Kind = "tip" }, shared.ErrInvalid},
		"unknown origin":          {func(s *NewSpec) { s.Origin = "email" }, shared.ErrInvalid},
		"staff without an author": {func(s *NewSpec) { s.By = shared.UserID{} }, shared.ErrInvalid},
		"store page with one":     {func(s *NewSpec) { s.Origin = OriginStorePage }, shared.ErrInvalid},
	}
	for name, tc := range bad {
		s := base
		tc.edit(&s)
		if _, err := New(s); !errors.Is(err, tc.want) {
			t.Errorf("%s: err = %v, want %v", name, err, tc.want)
		}
	}
}

func TestAddAttempt_Prices(t *testing.T) {
	t.Parallel()

	c := staffCharge(t, 30_000)
	pix := addAttempt(t, c, pixSpec(nextAttemptID()))
	if p := pix.Price(); p.CardCost.Cents() != 0 || p.Total.Cents() != 30_000 || p.Fee.Cents() != 300 || pix.Installments() != 1 {
		t.Errorf("Pix price = %+v", p)
	}
	card := addAttempt(t, c, cardSpec(t, nextAttemptID(), 3, InstallmentCostClient))
	// The Taxa do Encomendo is 1% of what the client pays, card cost included.
	if p := card.Price(); p.CardCost.Cents() != 156 || p.Total.Cents() != 30_156 || p.Fee.Cents() != 302 {
		t.Errorf("card price = %+v", p)
	}
	free := addAttempt(t, c, cardSpec(t, nextAttemptID(), 12, InstallmentCostStore))
	if p := free.Price(); !p.CardCost.IsZero() || p.Fee.Cents() != 300 {
		t.Errorf("sem juros price = %+v", p)
	}
	if card.State() != AttemptPending || card.Provider().InvoiceURL == "" || !card.CreatedAt().Equal(now) {
		t.Errorf("card attempt = %+v", card)
	}
}

func TestAddAttempt_Refusals(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		edit func(t *testing.T, s *AttemptSpec)
		want error
	}{
		"no id":               {func(_ *testing.T, s *AttemptSpec) { s.ID = shared.ChargeAttemptID{} }, shared.ErrInvalid},
		"unknown method":      {func(_ *testing.T, s *AttemptSpec) { s.Method = "boleto" }, shared.ErrInvalid},
		"Pix in 3x":           {func(_ *testing.T, s *AttemptSpec) { s.Installments = 3 }, shared.ErrInvalid},
		"no provider id":      {func(_ *testing.T, s *AttemptSpec) { s.Provider.Payment = " " }, shared.ErrInvalid},
		"Pix without expiry":  {func(_ *testing.T, s *AttemptSpec) { s.Provider.PixExpiry = time.Time{} }, shared.ErrInvalid},
		"Pix with an invoice": {func(_ *testing.T, s *AttemptSpec) { s.Provider.InvoiceURL = "https://x" }, shared.ErrInvalid},
		"card without invoice": {func(t *testing.T, s *AttemptSpec) {
			*s = cardSpec(t, s.ID, 2, InstallmentCostStore)
			s.Provider.InvoiceURL = ""
		}, shared.ErrInvalid},
		"card in 13x":  {func(t *testing.T, s *AttemptSpec) { *s = cardSpec(t, s.ID, 13, InstallmentCostStore) }, shared.ErrInvalid},
		"after expiry": {func(_ *testing.T, s *AttemptSpec) { s.Now = now.Add(StaffLifetime) }, ErrChargeNotOpen},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			c := staffCharge(t, 30_000)
			s := pixSpec(nextAttemptID())
			tc.edit(t, &s)
			if _, err := c.AddAttempt(s); !errors.Is(err, tc.want) {
				t.Errorf("err = %v, want %v", err, tc.want)
			}
			if len(c.Attempts()) != 0 {
				t.Error("a refused attempt was added")
			}
		})
	}
	c := staffCharge(t, 30_000)
	s := pixSpec(nextAttemptID())
	addAttempt(t, c, s)
	if _, err := c.AddAttempt(s); !errors.Is(err, shared.ErrInvalid) {
		t.Errorf("same id twice: %v", err)
	}
	if err := c.Cancel(); err != nil {
		t.Fatal(err)
	}
	if _, err := c.AddAttempt(pixSpec(nextAttemptID())); !errors.Is(err, ErrChargeNotOpen) {
		t.Errorf("cancelled charge: %v", err)
	}
}

func TestReusable(t *testing.T) {
	t.Parallel()

	c := staffCharge(t, 30_000)
	pix := addAttempt(t, c, pixSpec(nextAttemptID()))
	card := addAttempt(t, c, cardSpec(t, nextAttemptID(), 3, InstallmentCostStore))
	if got, ok := c.Reusable(MethodPix, 0, now); !ok || got.ID() != pix.ID() {
		t.Errorf("Pix reuse = %v %v", got.ID(), ok)
	}
	if got, ok := c.Reusable(MethodCard, 3, now); !ok || got.ID() != card.ID() {
		t.Errorf("card reuse = %v %v", got.ID(), ok)
	}
	if _, ok := c.Reusable(MethodCard, 4, now); ok {
		t.Error("another number of installments reused the 3x try")
	}
	if _, ok := c.Reusable(MethodPix, 1, now.Add(2*time.Hour)); ok {
		t.Error("an expired Pix code was reused")
	}
	if !pix.Expired(now.Add(2*time.Hour)) || card.Expired(now.Add(48*time.Hour)) {
		t.Error("Expired is wrong")
	}
	if err := c.CancelAttempt(pix.ID()); err != nil {
		t.Fatal(err)
	}
	if _, ok := c.Reusable(MethodPix, 1, now); ok {
		t.Error("a cancelled code was reused")
	}
}

func TestMarkPaid_CancelsTheOthers(t *testing.T) {
	t.Parallel()

	c := staffCharge(t, 30_000)
	pix := addAttempt(t, c, pixSpec(nextAttemptID()))
	card := addAttempt(t, c, cardSpec(t, nextAttemptID(), 3, InstallmentCostClient))
	payment := shared.PaymentID(newID(50))
	if err := c.MarkPaid(PaidSpec{Attempt: card.ID(), Payment: payment}); err != nil {
		t.Fatal(err)
	}
	if c.State() != StatePaid || attemptOf(t, c, card.ID()).State() != AttemptConfirmed || attemptOf(t, c, pix.ID()).State() != AttemptCancelled {
		t.Errorf("charge %s card %s pix %s", c.State(), attemptOf(t, c, card.ID()).State(), attemptOf(t, c, pix.ID()).State())
	}
	if got, ok := attemptOf(t, c, card.ID()).OrderPayment(); !ok || got != payment {
		t.Errorf("order payment = %v %v", got, ok)
	}
	if err := c.Received(card.ID()); err != nil || attemptOf(t, c, card.ID()).State() != AttemptReceived {
		t.Errorf("received: %v", err)
	}
	// The Pix the client still paid, as the card went through: never
	// recorded twice; it is "A devolver".
	if err := c.MarkPaid(PaidSpec{Attempt: pix.ID(), Received: true, Payment: shared.PaymentID(newID(51))}); !errors.Is(err, ErrAlreadyPaid) {
		t.Fatalf("second paid attempt: %v", err)
	}
	if err := c.MarkToRefund(pix.ID()); err != nil {
		t.Fatal(err)
	}
	if c.State() != StatePaid || !c.NeedsRefund() || attemptOf(t, c, pix.ID()).State() != AttemptToRefund {
		t.Errorf("charge %s needs refund %v", c.State(), c.NeedsRefund())
	}
	if err := c.MarkPaid(PaidSpec{Attempt: pix.ID(), Received: true}); !errors.Is(err, shared.ErrInvalid) {
		t.Errorf("no payment: %v", err)
	}
	if err := c.MarkPaid(PaidSpec{Attempt: nextAttemptID(), Payment: payment}); !errors.Is(err, ErrAttemptNotFound) {
		t.Errorf("unknown attempt: %v", err)
	}
}

func TestMarkToRefund_LatePayment(t *testing.T) {
	t.Parallel()

	// ADR 0039 section 6: the amount changed, the worker cancelled the
	// charge, and the Pix still arrived and no longer fits.
	c := staffCharge(t, 30_000)
	pix := addAttempt(t, c, pixSpec(nextAttemptID()))
	if err := c.Cancel(); err != nil {
		t.Fatal(err)
	}
	if attemptOf(t, c, pix.ID()).State() != AttemptCancelled {
		t.Fatal("cancel left the attempt pending")
	}
	if err := c.MarkToRefund(pix.ID()); err != nil {
		t.Fatal(err)
	}
	if c.State() != StateToRefund || !c.NeedsRefund() {
		t.Errorf("charge %s", c.State())
	}
	// The order owes it again: the owner records it after all.
	if err := c.MarkPaid(PaidSpec{Attempt: pix.ID(), Received: true, Payment: shared.PaymentID(newID(52))}); err != nil {
		t.Fatal(err)
	}
	if c.State() != StatePaid || c.NeedsRefund() {
		t.Errorf("charge %s needs refund %v", c.State(), c.NeedsRefund())
	}
	if err := c.MarkToRefund(pix.ID()); !errors.Is(err, ErrInvalidMove) {
		t.Errorf("a recorded attempt to refund: %v", err)
	}
}

func TestLatePaymentThatFits_OnAnExpiredCharge(t *testing.T) {
	t.Parallel()

	c := staffCharge(t, 30_000)
	pix := addAttempt(t, c, pixSpec(nextAttemptID()))
	if c.Expire(now.Add(StaffLifetime - time.Second)) {
		t.Fatal("expired early")
	}
	if !c.Expire(now.Add(StaffLifetime)) || c.State() != StateExpired || attemptOf(t, c, pix.ID()).State() != AttemptCancelled {
		t.Fatalf("expire: %s", c.State())
	}
	if c.Expire(now.Add(2 * StaffLifetime)) {
		t.Error("expired twice")
	}
	if err := c.MarkPaid(PaidSpec{Attempt: pix.ID(), Received: true, Payment: shared.PaymentID(newID(53))}); err != nil || c.State() != StatePaid {
		t.Errorf("late Pix that fits: %v, %s", err, c.State())
	}
	if err := c.Cancel(); !errors.Is(err, ErrChargeNotOpen) {
		t.Errorf("cancel a paid charge: %v", err)
	}
}

func TestRefund_PartialThenFull(t *testing.T) {
	t.Parallel()

	c := staffCharge(t, 30_000)
	pix := addAttempt(t, c, pixSpec(nextAttemptID()))
	if err := c.MarkPaid(PaidSpec{Attempt: pix.ID(), Received: true, Payment: shared.PaymentID(newID(54))}); err != nil {
		t.Fatal(err)
	}
	fee, err := c.Refund(pix.ID(), brl(t, 10_000))
	if err != nil || fee.Cents() != 100 {
		t.Fatalf("partial: fee %v err %v", fee, err)
	}
	a := attemptOf(t, c, pix.ID())
	if amount, feeBack := a.Refunded(); a.State() != AttemptPartiallyRefunded || amount.Cents() != 10_000 || feeBack.Cents() != 100 || c.State() != StatePaid {
		t.Errorf("attempt %s refunded %v fee %v charge %s", a.State(), amount, feeBack, c.State())
	}
	if _, err := c.Refund(pix.ID(), brl(t, 20_001)); !errors.Is(err, ErrRefundExceeds) {
		t.Errorf("above what is left: %v", err)
	}
	if _, err := c.Refund(pix.ID(), brl(t, 0)); !errors.Is(err, ErrRefundExceeds) {
		t.Errorf("zero: %v", err)
	}
	if got := a.FeeRefundFor(brl(t, 20_000)); got.Cents() != 200 {
		t.Errorf("FeeRefundFor the rest = %v", got)
	}
	fee, err = c.Refund(pix.ID(), brl(t, 20_000))
	if err != nil || fee.Cents() != 200 || c.State() != StateRefunded || attemptOf(t, c, pix.ID()).State() != AttemptRefunded {
		t.Errorf("the rest: fee %v err %v charge %s", fee, err, c.State())
	}
	if _, err := c.Refund(pix.ID(), brl(t, 1)); !errors.Is(err, ErrRefundExceeds) {
		t.Errorf("after a full refund: %v", err)
	}
}

func TestAttempt_Refundable(t *testing.T) {
	t.Parallel()

	c := staffCharge(t, 30_000)
	pix := addAttempt(t, c, pixSpec(nextAttemptID()))
	if max, whole := attemptOf(t, c, pix.ID()).Refundable(); !max.IsZero() || whole || max.Currency() != "BRL" {
		t.Errorf("pending: %v whole %v, want zero", max, whole)
	}
	if err := c.MarkPaid(PaidSpec{Attempt: pix.ID(), Received: true, Payment: shared.PaymentID(newID(61))}); err != nil {
		t.Fatal(err)
	}
	if max, whole := attemptOf(t, c, pix.ID()).Refundable(); max.Cents() != 30_000 || whole {
		t.Errorf("paid Pix: %v whole %v", max, whole)
	}
	if _, err := c.Refund(pix.ID(), brl(t, 10_000)); err != nil {
		t.Fatal(err)
	}
	if max, _ := attemptOf(t, c, pix.ID()).Refundable(); max.Cents() != 20_000 {
		t.Errorf("after R$ 100,00 back: %v, want R$ 200,00", max)
	}
	if _, err := c.Refund(pix.ID(), brl(t, 20_000)); err != nil {
		t.Fatal(err)
	}
	if max, _ := attemptOf(t, c, pix.ID()).Refundable(); !max.IsZero() {
		t.Errorf("refunded: %v, want zero", max)
	}

	card := staffCharge(t, 30_000)
	in3 := addAttempt(t, card, cardSpec(t, nextAttemptID(), 3, InstallmentCostClient))
	if err := card.MarkPaid(PaidSpec{Attempt: in3.ID(), Payment: shared.PaymentID(newID(62))}); err != nil {
		t.Fatal(err)
	}
	if max, whole := attemptOf(t, card, in3.ID()).Refundable(); max.Cents() != 30_000 || !whole {
		t.Errorf("card in 3x: %v whole %v", max, whole)
	}

	late := staffCharge(t, 30_000)
	lp := addAttempt(t, late, pixSpec(nextAttemptID()))
	if err := late.MarkToRefund(lp.ID()); err != nil {
		t.Fatal(err)
	}
	if max, whole := attemptOf(t, late, lp.ID()).Refundable(); max.Cents() != 30_000 || !whole {
		t.Errorf("A devolver: %v whole %v, want it whole only", max, whole)
	}
}

func TestRefund_InstallmentsAndToRefundGoBackWhole(t *testing.T) {
	t.Parallel()

	c := staffCharge(t, 30_000)
	card := addAttempt(t, c, cardSpec(t, nextAttemptID(), 3, InstallmentCostClient))
	if err := c.MarkPaid(PaidSpec{Attempt: card.ID(), Payment: shared.PaymentID(newID(55))}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Refund(card.ID(), brl(t, 10_000)); !errors.Is(err, ErrPartialInstallmentRefund) {
		t.Errorf("partial on 3x: %v", err)
	}
	fee, err := c.Refund(card.ID(), brl(t, 30_000))
	if err != nil || fee.Cents() != 302 || c.State() != StateRefunded {
		t.Errorf("whole 3x: fee %v err %v charge %s; the whole fee goes back, card cost included", fee, err, c.State())
	}

	late := staffCharge(t, 30_000)
	pix := addAttempt(t, late, pixSpec(nextAttemptID()))
	if err := late.MarkToRefund(pix.ID()); err != nil {
		t.Fatal(err)
	}
	if _, err := late.Refund(pix.ID(), brl(t, 10_000)); !errors.Is(err, ErrInvalidMove) {
		t.Errorf("partial of A devolver: %v", err)
	}
	if _, err := late.Refund(pix.ID(), brl(t, 30_000)); err != nil || late.State() != StateRefunded {
		t.Errorf("whole A devolver: %v %s", err, late.State())
	}

	pending := staffCharge(t, 30_000)
	p := addAttempt(t, pending, pixSpec(nextAttemptID()))
	if _, err := pending.Refund(p.ID(), brl(t, 30_000)); !errors.Is(err, ErrInvalidMove) {
		t.Errorf("refund of a pending attempt: %v", err)
	}
}

func TestContest(t *testing.T) {
	t.Parallel()

	paidCharge := func(t *testing.T) (*Charge, Attempt) {
		c := staffCharge(t, 30_000)
		a := addAttempt(t, c, cardSpec(t, nextAttemptID(), 1, InstallmentCostStore))
		if err := c.MarkPaid(PaidSpec{Attempt: a.ID(), Payment: shared.PaymentID(newID(56))}); err != nil {
			t.Fatal(err)
		}
		if err := c.Contest(a.ID()); err != nil {
			t.Fatal(err)
		}
		if c.State() != StateContested {
			t.Fatalf("charge %s", c.State())
		}
		return c, a
	}
	t.Run("won", func(t *testing.T) {
		c, a := paidCharge(t)
		if _, err := c.Refund(a.ID(), brl(t, 30_000)); !errors.Is(err, ErrInvalidMove) {
			t.Errorf("refund while contested: %v", err)
		}
		void, err := c.ResolveContest(ContestResult{Attempt: a.ID(), Won: true})
		if err != nil || void || c.State() != StatePaid || attemptOf(t, c, a.ID()).State() != AttemptReceived {
			t.Errorf("won: void %v err %v charge %s", void, err, c.State())
		}
	})
	t.Run("lost", func(t *testing.T) {
		c, a := paidCharge(t)
		void, err := c.ResolveContest(ContestResult{Attempt: a.ID(), FeeBack: brl(t, 1_000)})
		if err != nil || !void || c.State() != StateRefunded {
			t.Fatalf("lost: void %v err %v charge %s", void, err, c.State())
		}
		amount, fee := attemptOf(t, c, a.ID()).Refunded()
		if amount.Cents() != 30_000 || fee.Cents() != 300 {
			t.Errorf("refunded %v fee %v; the fee back is capped at the fee", amount, fee)
		}
		if _, err := c.ResolveContest(ContestResult{Attempt: a.ID()}); !errors.Is(err, ErrInvalidMove) {
			t.Errorf("resolved twice: %v", err)
		}
	})
	t.Run("won on money never recorded", func(t *testing.T) {
		c := staffCharge(t, 30_000)
		a := addAttempt(t, c, pixSpec(nextAttemptID()))
		if err := c.MarkToRefund(a.ID()); err != nil {
			t.Fatal(err)
		}
		if err := c.Contest(a.ID()); err != nil {
			t.Fatal(err)
		}
		if void, err := c.ResolveContest(ContestResult{Attempt: a.ID(), Won: true}); err != nil || void || c.State() != StateToRefund {
			t.Errorf("won: void %v err %v charge %s", void, err, c.State())
		}
	})
	t.Run("a pending attempt", func(t *testing.T) {
		c := staffCharge(t, 30_000)
		a := addAttempt(t, c, pixSpec(nextAttemptID()))
		if err := c.Contest(a.ID()); !errors.Is(err, ErrInvalidMove) {
			t.Errorf("contest a pending attempt: %v", err)
		}
	})
}

func TestCharge_RecordRoundTrip(t *testing.T) {
	t.Parallel()

	c := staffCharge(t, 30_000)
	addAttempt(t, c, pixSpec(nextAttemptID()))
	card := addAttempt(t, c, cardSpec(t, nextAttemptID(), 7, InstallmentCostClient))
	if err := c.MarkPaid(PaidSpec{Attempt: card.ID(), Payment: shared.PaymentID(newID(57))}); err != nil {
		t.Fatal(err)
	}
	r := c.Record()
	back, err := Restore(r)
	if err != nil {
		t.Fatal(err)
	}
	if got := back.Record(); len(got.Attempts) != 2 || got.Attempts[1] != r.Attempts[1] || got.State != StatePaid || got.ExpiresAt != r.ExpiresAt {
		t.Errorf("round trip = %+v, want %+v", got, r)
	}

	bad := map[string]func(r *Record){
		"unknown state":          func(r *Record) { r.State = "paga" },
		"staff without expiry":   func(r *Record) { r.ExpiresAt = time.Time{} },
		"version 0":              func(r *Record) { r.Version = 0 },
		"total that doesn't add": func(r *Record) { r.Attempts[1].Price.Total = brl(t, 1) },
		"another amount":         func(r *Record) { r.Attempts[0].Price.Amount = brl(t, 29_999) },
		"Pix in 2x":              func(r *Record) { r.Attempts[0].Installments = 2 },
		"refund above":           func(r *Record) { r.Attempts[1].Refunded = brl(t, 30_001) },
		"fee above the total":    func(r *Record) { r.Attempts[1].Price.Fee = brl(t, 40_000) },
		"two paid attempts":      func(r *Record) { r.Attempts[0].Payment = shared.PaymentID(newID(58)) },
		"unknown method":         func(r *Record) { r.Attempts[0].Method = "boleto" },
	}
	for name, edit := range bad {
		rr := c.Record()
		rr.Attempts = append([]AttemptRecord(nil), rr.Attempts...)
		edit(&rr)
		if _, err := Restore(rr); !errors.Is(err, ErrInvalidRecord) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	// A stored charge below today's minimum still reads: the minimum is an
	// assumption until the sandbox checks it (ADR 0039 section 13).
	small := c.Record()
	small.Amount, small.Attempts = brl(t, 100), nil
	if _, err := Restore(small); err != nil {
		t.Errorf("below the minimum: %v", err)
	}
}

// paidPixPair is a staff charge with two Pix codes, A paid and recorded,
// which cancels B, whose QR code the client still holds.
func paidPixPair(t *testing.T) (c *Charge, a, b Attempt) {
	t.Helper()
	c = staffCharge(t, 30_000)
	a = addAttempt(t, c, pixSpec(nextAttemptID()))
	b = addAttempt(t, c, pixSpec(nextAttemptID()))
	if err := c.MarkPaid(PaidSpec{Attempt: a.ID(), Received: true, Payment: shared.PaymentID(newID(60))}); err != nil {
		t.Fatal(err)
	}
	if attemptOf(t, c, b.ID()).State() != AttemptCancelled {
		t.Fatal("paying A left B pending")
	}
	return c, a, b
}

// wantLateToRefund fails t unless the late payment of b is "A devolver":
// never lost (ADR 0039 section 6), never recorded twice.
func wantLateToRefund(t *testing.T, c *Charge, b Attempt, state State) {
	t.Helper()
	if err := c.MarkPaid(PaidSpec{Attempt: b.ID(), Received: true, Payment: shared.PaymentID(newID(61))}); !errors.Is(err, ErrAlreadyPaid) {
		t.Errorf("MarkPaid(B) = %v, want ErrAlreadyPaid", err)
	}
	if err := c.MarkToRefund(b.ID()); err != nil {
		t.Fatalf("MarkToRefund(B) = %v; the late payment is lost", err)
	}
	if got := attemptOf(t, c, b.ID()).State(); got != AttemptToRefund || !c.NeedsRefund() || c.State() != state {
		t.Errorf("B %s, charge %s needs refund %v; want to_refund and the charge %s", got, c.State(), c.NeedsRefund(), state)
	}
	if _, err := c.Refund(b.ID(), brl(t, 30_000)); err != nil || c.State() != StateRefunded {
		t.Errorf("refund of B: %v, charge %s", err, c.State())
	}
}

func TestLatePayment_AfterAFullRefund(t *testing.T) {
	t.Parallel()

	c, a, b := paidPixPair(t)
	if _, err := c.Refund(a.ID(), brl(t, 30_000)); err != nil || c.State() != StateRefunded {
		t.Fatalf("refund of A: %v, charge %s", err, c.State())
	}
	wantLateToRefund(t, c, b, StateToRefund)
}

func TestLatePayment_AfterALostContest(t *testing.T) {
	t.Parallel()

	c, a, b := paidPixPair(t)
	if err := c.Contest(a.ID()); err != nil {
		t.Fatal(err)
	}
	if _, err := c.ResolveContest(ContestResult{Attempt: a.ID()}); err != nil || c.State() != StateRefunded {
		t.Fatalf("lost: %v, charge %s", err, c.State())
	}
	wantLateToRefund(t, c, b, StateToRefund)
}

func TestLatePayment_WhilePaid(t *testing.T) {
	t.Parallel()

	// A still counts on the order: the charge stays paid, B is "A devolver".
	c, _, b := paidPixPair(t)
	if err := c.MarkToRefund(b.ID()); err != nil {
		t.Fatal(err)
	}
	if c.State() != StatePaid || !c.NeedsRefund() {
		t.Errorf("charge %s needs refund %v", c.State(), c.NeedsRefund())
	}
}

func TestResolveContest_LostKeepsAnotherAttemptToRefund(t *testing.T) {
	t.Parallel()

	// B arrived late while A was disputed: losing A must not hide B.
	c, a, b := paidPixPair(t)
	if err := c.MarkToRefund(b.ID()); err != nil {
		t.Fatal(err)
	}
	if err := c.Contest(a.ID()); err != nil {
		t.Fatal(err)
	}
	if _, err := c.ResolveContest(ContestResult{Attempt: a.ID()}); err != nil {
		t.Fatal(err)
	}
	if c.State() != StateToRefund || !c.NeedsRefund() {
		t.Errorf("charge %s, want to_refund while B waits for its refund", c.State())
	}
	// A refund of A while B waits leaves the charge "A devolver" too.
	c2, a2, b2 := paidPixPair(t)
	if err := c2.MarkToRefund(b2.ID()); err != nil {
		t.Fatal(err)
	}
	if _, err := c2.Refund(a2.ID(), brl(t, 30_000)); err != nil || c2.State() != StateToRefund {
		t.Errorf("refund of A: %v, charge %s; want to_refund while B waits", err, c2.State())
	}
}
