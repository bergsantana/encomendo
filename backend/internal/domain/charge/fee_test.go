package charge

import (
	"errors"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

func TestNewFeeRate(t *testing.T) {
	t.Parallel()

	for bp, ok := range map[int]bool{-1: false, 0: false, 1: true, 100: true, 1_000: true, 1_001: false} {
		r, err := NewFeeRate(bp)
		if ok && (err != nil || r.BasisPoints() != bp || !r.Valid()) {
			t.Errorf("NewFeeRate(%d) = %v, %v", bp, r, err)
		}
		if !ok && (!errors.Is(err, ErrInvalidFeeRate) || !errors.Is(err, shared.ErrInvalid)) {
			t.Errorf("NewFeeRate(%d) err = %v, want ErrInvalidFeeRate", bp, err)
		}
	}
	if DefaultFeeRate.BasisPoints() != 100 {
		t.Errorf("DefaultFeeRate = %d, want 1%%", DefaultFeeRate)
	}
}

// ADR 0048 answer 6: the fee is the store's rate, half up.
func TestFee_AtTheStoreRate(t *testing.T) {
	t.Parallel()

	tests := []struct {
		paid int64
		rate FeeRate
		want int64
	}{
		{30_000, 1, 3},
		{4_999, 1, 0}, // 0,4999
		{5_000, 1, 1}, // 0,5 goes up
		{30_000, 250, 750},
		{31_797, 250, 795}, // 794,925
		{30_000, MaxFeeRate, 3_000},
		{maxAmountCents, MaxFeeRate, maxAmountCents / 10},
		{30_000, 0, 0},     // not a rate: PriceOf refuses it first
		{30_000, 1_001, 0}, // likewise
		{-30_000, 250, 0},
	}
	for _, tc := range tests {
		if got := Fee(brl(t, tc.paid), tc.rate); got.Cents() != tc.want || got.Currency() != "BRL" {
			t.Errorf("Fee(%d, %d) = %v, want %d", tc.paid, tc.rate, got, tc.want)
		}
	}
}

func FuzzFee_AnyRate(f *testing.F) {
	f.Add(int64(30_000), 100)
	f.Add(int64(1), 1)
	f.Add(maxAmountCents, 1_000)
	f.Fuzz(func(t *testing.T, paid int64, bp int) {
		rate, err := NewFeeRate(bp)
		if err != nil || paid <= 0 || paid > maxAmountCents {
			t.Skip()
		}
		// fee is the integer nearest paid × rate ÷ 10000, halves up:
		// 10000 × fee − paid × rate is in (−5000, 5000].
		fee := Fee(brl(t, paid), rate).Cents()
		diff := 10_000*fee - paid*int64(bp)
		if diff <= -5_000 || diff > 5_000 {
			t.Fatalf("Fee(%d, %d) = %d", paid, bp, fee)
		}
	})
}
