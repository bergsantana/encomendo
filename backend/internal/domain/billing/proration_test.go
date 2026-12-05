package billing_test

import (
	"errors"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/domain/billing"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/testkit"
)

func TestProrate(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name        string
		from, to    int64
		left, total int
		nextPaid    bool
		wantCents   int64
		wantWaived  bool
	}{
		// ADR 0049 section 4's examples.
		{"Básico mensal → Profissional mensal, day 10 of 30", 5_000, 11_000, 20, 30, false, 4_000, false},
		{"Básico anual → Avançado anual, 100 of 365 days left", 50_000, 180_000, 100, 365, false, 35_616, false},
		{"rounds down", 11_000, 22_000, 1, 3, false, 3_666, false},
		{"just at R$ 5,00", 5_000, 11_000, 25, 300, false, 500, false},
		{"below R$ 5,00 is waived", 11_000, 22_000, 1, 31, false, 0, true},
		{"no day left", 5_000, 11_000, 0, 30, false, 0, true},
		{"the next period prepaid adds the whole difference", 5_000, 11_000, 20, 30, true, 10_000, false},
		{"prepaid with no day left", 5_000, 11_000, 0, 30, true, 6_000, false},
		{"the whole period", 5_000, 11_000, 30, 30, false, 6_000, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			got, err := billing.Prorate(billing.ProrationInput{
				From: testkit.BRL(t, c.from), To: testkit.BRL(t, c.to), DaysLeft: c.left, DaysInPeriod: c.total, NextPeriodPaid: c.nextPaid,
			})
			if err != nil {
				t.Fatal(err)
			}
			if got.Amount.Cents() != c.wantCents || got.Waived != c.wantWaived || got.Amount.Currency() != "BRL" {
				t.Errorf("Prorate = %v waived %v, want %d waived %v", got.Amount, got.Waived, c.wantCents, c.wantWaived)
			}
		})
	}
}

func TestProrate_RefusesWhatIsNotAnUpgrade(t *testing.T) {
	t.Parallel()

	usd, _ := shared.NewMoney(11_000, "USD")
	cases := map[string]billing.ProrationInput{
		"a downgrade":         {From: testkit.BRL(t, 11_000), To: testkit.BRL(t, 5_000), DaysLeft: 1, DaysInPeriod: 30},
		"the same price":      {From: testkit.BRL(t, 5_000), To: testkit.BRL(t, 5_000), DaysLeft: 1, DaysInPeriod: 30},
		"two currencies":      {From: testkit.BRL(t, 5_000), To: usd, DaysLeft: 1, DaysInPeriod: 30},
		"no currency":         {DaysLeft: 1, DaysInPeriod: 30},
		"a negative price":    {From: testkit.BRL(t, -1), To: testkit.BRL(t, 5_000), DaysLeft: 1, DaysInPeriod: 30},
		"above the bound":     {From: testkit.BRL(t, 5_000), To: testkit.BRL(t, 100_000_001), DaysLeft: 1, DaysInPeriod: 30},
		"no period":           {From: testkit.BRL(t, 5_000), To: testkit.BRL(t, 11_000), DaysLeft: 0, DaysInPeriod: 0},
		"negative days":       {From: testkit.BRL(t, 5_000), To: testkit.BRL(t, 11_000), DaysLeft: -1, DaysInPeriod: 30},
		"more days than held": {From: testkit.BRL(t, 5_000), To: testkit.BRL(t, 11_000), DaysLeft: 31, DaysInPeriod: 30},
	}
	for name, in := range cases {
		if _, err := billing.Prorate(in); !errors.Is(err, shared.ErrInvalid) {
			t.Errorf("%s: err = %v, want shared.ErrInvalid", name, err)
		}
	}
}

// FuzzProrate checks that a proration is never negative, never above the
// price difference for the days left, and never above twice the
// difference with the next period prepaid; and that it is either waived
// (zero) or at least R$ 5,00.
func FuzzProrate(f *testing.F) {
	f.Add(int64(5_000), int64(11_000), 20, 30, false)
	f.Add(int64(50_000), int64(180_000), 100, 365, true)
	f.Add(int64(0), int64(1), 0, 1, false)
	f.Fuzz(func(t *testing.T, from, to int64, left, total int, nextPaid bool) {
		from, to = from%200_000_000, to%200_000_000
		got, err := billing.Prorate(billing.ProrationInput{
			From: testkit.BRL(t, from), To: testkit.BRL(t, to), DaysLeft: left, DaysInPeriod: total, NextPeriodPaid: nextPaid,
		})
		if err != nil {
			if !errors.Is(err, shared.ErrInvalid) {
				t.Fatalf("err = %v, want shared.ErrInvalid", err)
			}
			return
		}
		diff, cents := to-from, got.Amount.Cents()
		limit := diff
		if nextPaid {
			limit = 2 * diff
		}
		switch {
		case cents < 0:
			t.Fatalf("Prorate(%d → %d, %d/%d) = %d, negative", from, to, left, total, cents)
		case cents > limit:
			t.Fatalf("Prorate(%d → %d, %d/%d, prepaid %v) = %d, above %d", from, to, left, total, nextPaid, cents, limit)
		case got.Waived != (cents == 0) || (!got.Waived && cents < billing.MinInvoiceCents):
			t.Fatalf("Prorate = %d waived %v", cents, got.Waived)
		case !nextPaid && cents > diff*int64(left)/int64(total):
			t.Fatalf("Prorate = %d, above the days left", cents)
		}
	})
}
