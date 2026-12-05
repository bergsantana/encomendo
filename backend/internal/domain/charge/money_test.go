package charge

import (
	"errors"
	"math"
	"math/bits"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

func brl(t testing.TB, cents int64) shared.Money {
	t.Helper()
	m, err := shared.NewMoney(cents, "BRL")
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// asaasRates are Asaas's public card rates (ADR 0039, the user's answer
// 21): 2,99% in 1x, 3,49% in 2 to 6x, 3,99% in 7 to 12x, plus R$ 0,49.
func asaasRates(t testing.TB) Rates {
	t.Helper()
	r, err := NewRates([]RateBand{{UpTo: 1, BasisPoints: 299}, {UpTo: 6, BasisPoints: 349}, {UpTo: 12, BasisPoints: 399}}, 49)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// terms are the card terms of who pays the installment cost, with
// anticipation off: the terms of every store before ADR 0048.
func terms(r Rates, who InstallmentCost) CardTerms { return CardTerms{Rates: r, InstallmentCost: who} }

func TestFee_OnePercentHalfUp(t *testing.T) {
	t.Parallel()

	tests := []struct{ paid, want int64 }{
		{0, 0}, {-500, 0}, {49, 0}, {50, 1}, {149, 1}, {150, 2}, {30_000, 300}, {30_156, 302}, {31_086, 311},
		{100_000_000_000, 1_000_000_000}, {math.MaxInt64, math.MaxInt64 / 100}, // ...807: the 7 rounds down
	}
	for _, tc := range tests {
		got := Fee(brl(t, tc.paid), DefaultFeeRate)
		if got.Cents() != tc.want || got.Currency() != "BRL" {
			t.Errorf("Fee(%d) = %v, want %d", tc.paid, got, tc.want)
		}
	}
}

func FuzzFee(f *testing.F) {
	for _, seed := range []int64{0, 1, 49, 50, 99, 150, 30_000, math.MaxInt64} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, paid int64) {
		fee := Fee(brl(t, paid), DefaultFeeRate).Cents()
		if paid <= 0 {
			if fee != 0 {
				t.Fatalf("Fee(%d) = %d, want 0", paid, fee)
			}
			return
		}
		// fee is the integer nearest paid/100, halves up: |100·fee − paid| ≤ 50
		// and an exact half goes up. Work in 128-bit-safe terms.
		lo, hi := paid/100, paid/100+1
		if fee != lo && fee != hi {
			t.Fatalf("Fee(%d) = %d, want %d or %d", paid, fee, lo, hi)
		}
		if r := paid % 100; (r >= 50) != (fee == hi) {
			t.Fatalf("Fee(%d) = %d rounds the wrong way", paid, fee)
		}
	})
}

func TestFeeRefund(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name                                   string
		fee, feeRefunded, paid, before, refund int64
		want                                   int64
	}{
		{"whole", 300, 0, 30_000, 0, 30_000, 300},
		{"a third", 300, 0, 30_000, 0, 10_000, 100},
		{"half up", 101, 0, 10_050, 0, 3_350, 34},
		{"second third, cumulative", 101, 34, 10_050, 3_350, 3_350, 33},
		{"last third returns the rest", 101, 67, 10_050, 6_700, 3_350, 34},
		{"never above the fee left", 101, 100, 10_050, 0, 10_050, 1},
		{"nothing left", 300, 300, 30_000, 10_000, 10_000, 0},
		{"refund above paid is capped", 300, 0, 30_000, 0, 50_000, 300},
		{"zero refund", 300, 0, 30_000, 0, 0, 0},
		{"zero paid", 300, 0, 0, 0, 100, 0},
		{"provider returned more before", 300, 250, 30_000, 10_000, 10_000, 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := FeeRefund(FeeRefundSpec{
				Fee: brl(t, tc.fee), FeeRefunded: brl(t, tc.feeRefunded), Paid: brl(t, tc.paid),
				RefundedBefore: brl(t, tc.before), Refund: brl(t, tc.refund),
			})
			if got.Cents() != tc.want {
				t.Errorf("FeeRefund = %v, want %d", got, tc.want)
			}
		})
	}
}

func FuzzFeeRefund(f *testing.F) {
	f.Add(int64(10_050), int64(3_350), int64(3_350))
	f.Add(int64(500), int64(1), int64(498))
	f.Add(int64(100_000_000_000), int64(1), int64(99_999_999_998))
	f.Fuzz(func(t *testing.T, paid, first, second int64) {
		if paid < MinOnlineCents || paid > maxAmountCents || first <= 0 || second <= 0 || first+second >= paid {
			t.Skip()
		}
		fee := Fee(brl(t, paid), DefaultFeeRate)
		var back, refunded int64
		for _, r := range []int64{first, second, paid - first - second} {
			part := FeeRefund(FeeRefundSpec{
				Fee: fee, FeeRefunded: brl(t, back), Paid: brl(t, paid), RefundedBefore: brl(t, refunded), Refund: brl(t, r),
			}).Cents()
			if part < 0 || part > fee.Cents()-back {
				t.Fatalf("part %d with %d of %d returned", part, back, fee.Cents())
			}
			back += part
			refunded += r
		}
		// Every partial refund added up gives back exactly the fee.
		if back != fee.Cents() {
			t.Fatalf("returned %d, want the whole fee %d", back, fee.Cents())
		}
	})
}

func TestNewRates_Refusals(t *testing.T) {
	t.Parallel()

	bad := map[string]struct {
		bands []RateBand
		fixed int64
	}{
		"none":               {nil, 0},
		"not up to 12":       {[]RateBand{{UpTo: 6, BasisPoints: 300}}, 0},
		"past 12":            {[]RateBand{{UpTo: 13, BasisPoints: 300}}, 0},
		"not rising":         {[]RateBand{{UpTo: 6, BasisPoints: 300}, {UpTo: 6, BasisPoints: 300}, {UpTo: 12, BasisPoints: 300}}, 0},
		"starting at 0":      {[]RateBand{{UpTo: 0, BasisPoints: 300}, {UpTo: 12, BasisPoints: 300}}, 0},
		"100%":               {[]RateBand{{UpTo: 12, BasisPoints: 10_000}}, 0},
		"negative percent":   {[]RateBand{{UpTo: 12, BasisPoints: -1}}, 0},
		"negative fixed fee": {[]RateBand{{UpTo: 12, BasisPoints: 300}}, -1},
	}
	for name, tc := range bad {
		if _, err := NewRates(tc.bands, tc.fixed); !errors.Is(err, ErrInvalidRates) || !errors.Is(err, shared.ErrInvalid) {
			t.Errorf("%s: err = %v, want ErrInvalidRates", name, err)
		}
	}
	r := asaasRates(t)
	for n, want := range map[int]int{1: 299, 2: 349, 6: 349, 7: 399, 12: 399} {
		if got, ok := r.BasisPoints(n); !ok || got != want {
			t.Errorf("BasisPoints(%d) = %d %v, want %d", n, got, ok, want)
		}
	}
	for _, n := range []int{0, 13} {
		if _, ok := r.BasisPoints(n); ok {
			t.Errorf("BasisPoints(%d) ok", n)
		}
	}
	if r.FixedCents() != 49 || len(r.Bands()) != 3 {
		t.Errorf("fixed %d bands %v", r.FixedCents(), r.Bands())
	}
}

func TestCardCost(t *testing.T) {
	t.Parallel()

	rates := asaasRates(t)
	tests := []struct {
		name         string
		amount       int64
		installments int
		who          InstallmentCost
		want         int64
	}{
		{"store pays", 30_000, 3, InstallmentCostStore, 0},
		{"store pays in 12x", 30_000, 12, InstallmentCostStore, 0},
		{"client pays in 1x", 30_000, 1, InstallmentCostClient, 0},
		// ⌈30000 × 9701 ÷ 9651⌉ = 30156.
		{"client pays in 2x", 30_000, 2, InstallmentCostClient, 156},
		{"client pays in 6x", 30_000, 6, InstallmentCostClient, 156},
		// ⌈30000 × 9701 ÷ 9601⌉ = 30313.
		{"client pays in 7x", 30_000, 7, InstallmentCostClient, 313},
		{"client pays in 12x", 30_000, 12, InstallmentCostClient, 313},
		{"the minimum in 12x", 500, 12, InstallmentCostClient, 6},
		{"zero", 0, 12, InstallmentCostClient, 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := CardCost(brl(t, tc.amount), tc.installments, terms(rates, tc.who))
			if err != nil || got.Cents() != tc.want || got.Currency() != "BRL" {
				t.Errorf("CardCost = %v, %v; want %d", got, err, tc.want)
			}
		})
	}
}

func TestCardCost_Refusals(t *testing.T) {
	t.Parallel()

	rates := asaasRates(t)
	if _, err := CardCost(brl(t, 30_000), 13, terms(rates, InstallmentCostClient)); !errors.Is(err, shared.ErrInvalid) {
		t.Errorf("13x: %v", err)
	}
	if _, err := CardCost(brl(t, 30_000), 0, terms(rates, InstallmentCostClient)); !errors.Is(err, shared.ErrInvalid) {
		t.Errorf("0x: %v", err)
	}
	if _, err := CardCost(brl(t, 30_000), 2, terms(rates, "bank")); !errors.Is(err, shared.ErrInvalid) {
		t.Errorf("unknown setting: %v", err)
	}
	if _, err := CardCost(brl(t, -1), 2, terms(rates, InstallmentCostClient)); !errors.Is(err, shared.ErrInvalid) {
		t.Errorf("negative: %v", err)
	}
	if _, err := CardCost(brl(t, maxAmountCents+1), 2, terms(rates, InstallmentCostClient)); !errors.Is(err, shared.ErrInvalid) {
		t.Errorf("above the bound: %v", err)
	}
	if _, err := CardCost(brl(t, 30_000), 2, terms(Rates{}, InstallmentCostClient)); !errors.Is(err, ErrInvalidRates) {
		t.Errorf("zero rates: %v", err)
	}
	// A band cheaper than 1x never gives a discount.
	cheap, err := NewRates([]RateBand{{UpTo: 1, BasisPoints: 400}, {UpTo: 12, BasisPoints: 300}}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := CardCost(brl(t, 30_000), 12, terms(cheap, InstallmentCostClient)); err != nil || !got.IsZero() {
		t.Errorf("cheaper band: %v, %v", got, err)
	}
}

func FuzzCardCost(f *testing.F) {
	f.Add(int64(30_000), 3, 299, 349)
	f.Add(int64(500), 12, 299, 399)
	f.Add(int64(100_000_000_000), 12, 0, 9_999)
	f.Fuzz(func(t *testing.T, amount int64, n, r1, rn int) {
		if amount < 0 || amount > maxAmountCents || n < 2 || n > MaxInstallments || r1 < 0 || rn <= r1 || rn >= basisPoints {
			t.Skip()
		}
		rates, err := NewRates([]RateBand{{UpTo: 1, BasisPoints: r1}, {UpTo: MaxInstallments, BasisPoints: rn}}, 49)
		if err != nil {
			t.Fatal(err)
		}
		cost, err := CardCost(brl(t, amount), n, terms(rates, InstallmentCostClient))
		if err != nil {
			t.Fatal(err)
		}
		gross := amount + cost.Cents()
		// The store keeps at least what it keeps in 1x, and one cent less
		// would not (the fixed fee is charged in both, so it cancels):
		// gross × (10000 − rN) ≥ amount × (10000 − r1) > (gross − 1) × (10000 − rN).
		keep, want, less := mulExact(gross, basisPoints-rn), mulExact(amount, basisPoints-r1), mulExact(gross-1, basisPoints-rn)
		if keep.cmp(want) < 0 || (cost.Cents() > 0 && less.cmp(want) >= 0) {
			t.Fatalf("CardCost(%d, %dx, %d/%d) = %d: not the smallest gross-up", amount, n, r1, rn, cost.Cents())
		}
	})
}

// u128 is an exact product for the fuzz checks.
type u128 struct{ hi, lo uint64 }

func mulExact(a int64, b int) u128 {
	hi, lo := bits.Mul64(uint64(a), uint64(b))
	return u128{hi, lo}
}

func (x u128) cmp(y u128) int {
	switch {
	case x.hi != y.hi:
		if x.hi < y.hi {
			return -1
		}
		return 1
	case x.lo < y.lo:
		return -1
	case x.lo > y.lo:
		return 1
	}
	return 0
}

func TestInstallmentLines(t *testing.T) {
	t.Parallel()

	rates := asaasRates(t)
	lines, err := InstallmentLines(brl(t, 30_000), 12, terms(rates, InstallmentCostClient))
	if err != nil || len(lines) != 12 {
		t.Fatalf("lines = %d, %v", len(lines), err)
	}
	want := map[int][4]int64{ // count: installment, first, total, card cost
		1:  {30_000, 30_000, 30_000, 0},
		3:  {10_052, 10_052, 30_156, 156},
		7:  {4_330, 4_333, 30_313, 313},
		12: {2_526, 2_527, 30_313, 313},
	}
	for _, l := range lines {
		w, ok := want[l.Count]
		if !ok {
			continue
		}
		if l.Installment.Cents() != w[0] || l.First.Cents() != w[1] || l.Total.Cents() != w[2] || l.CardCost.Cents() != w[3] {
			t.Errorf("%dx = %+v, want %v", l.Count, l, w)
		}
	}
	store, err := InstallmentLines(brl(t, 10_000), 3, terms(rates, InstallmentCostStore))
	if err != nil {
		t.Fatal(err)
	}
	// "3x de R$ 33,33 sem juros", the cent left on the first.
	if l := store[2]; l.Installment.Cents() != 3_333 || l.First.Cents() != 3_334 || l.Total.Cents() != 10_000 || !l.CardCost.IsZero() {
		t.Errorf("3x sem juros = %+v", l)
	}
	for _, limit := range []int{0, 13} {
		if _, err := InstallmentLines(brl(t, 10_000), limit, terms(rates, InstallmentCostStore)); !errors.Is(err, shared.ErrInvalid) {
			t.Errorf("max %d: %v", limit, err)
		}
	}
	if _, err := InstallmentLines(brl(t, 10_000), 3, terms(rates, "bank")); !errors.Is(err, shared.ErrInvalid) {
		t.Errorf("unknown setting: %v", err)
	}
}

func FuzzInstallmentLines(f *testing.F) {
	f.Add(int64(10_000), true)
	f.Add(int64(500), false)
	f.Add(int64(99_999_999_999), false)
	f.Fuzz(func(t *testing.T, amount int64, client bool) {
		if amount < 0 || amount > maxAmountCents {
			t.Skip()
		}
		who := InstallmentCostStore
		if client {
			who = InstallmentCostClient
		}
		lines, err := InstallmentLines(brl(t, amount), MaxInstallments, terms(asaasRates(t), who))
		if err != nil {
			t.Fatal(err)
		}
		for _, l := range lines {
			n := int64(l.Count)
			if l.First.Cents()+l.Installment.Cents()*(n-1) != l.Total.Cents() || l.First.Cents() < l.Installment.Cents() ||
				l.First.Cents()-l.Installment.Cents() >= n || l.Total.Cents() != amount+l.CardCost.Cents() {
				t.Fatalf("%d in %dx: %+v", amount, l.Count, l)
			}
		}
	})
}

func TestPayableOnline(t *testing.T) {
	t.Parallel()

	for cents, want := range map[int64]bool{499: false, 500: true, 0: false, -500: false, maxAmountCents: true, maxAmountCents + 1: false} {
		if got := PayableOnline(brl(t, cents)); got != want {
			t.Errorf("PayableOnline(%d) = %v, want %v", cents, got, want)
		}
	}
}

func TestMaxInstallmentsFor(t *testing.T) {
	t.Parallel()
	for cents, want := range map[int64]int{
		-1: 1, 0: 1, 499: 1, 500: 1, 999: 1, 1_000: 2, 1_499: 2, 5_999: 11, 6_000: 12, 100_000: 12,
	} {
		if got := MaxInstallmentsFor(money(cents, "BRL")); got != want {
			t.Errorf("MaxInstallmentsFor(%d) = %d, want %d", cents, got, want)
		}
	}
}

func TestOfferCard(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		cents int64
		who   InstallmentCost
		want  CardOffer
		ok    bool
	}{
		"store pays, 12x":           {120_000, InstallmentCostStore, CardOffer{Count: 12, NoInterest: true, Installment: money(10_000, "BRL")}, true},
		"store pays, cents left":    {100_000, InstallmentCostStore, CardOffer{Count: 12, NoInterest: true, Installment: money(8_333, "BRL")}, true},
		"store pays, fewer than 12": {2_500, InstallmentCostStore, CardOffer{Count: 5, NoInterest: true, Installment: money(500, "BRL")}, true},
		"client pays: no value":     {120_000, InstallmentCostClient, CardOffer{Count: 12}, true},
		"two installments only":     {1_000, InstallmentCostClient, CardOffer{Count: 2}, true},
		"too small to split":        {999, InstallmentCostStore, CardOffer{}, false},
		"under the online minimum":  {499, InstallmentCostClient, CardOffer{}, false},
		"unknown setting":           {120_000, "bank", CardOffer{}, false},
	} {
		got, ok := OfferCard(money(tc.cents, "BRL"), CardTerms{InstallmentCost: tc.who})
		if ok != tc.ok || got != tc.want {
			t.Errorf("%s: OfferCard(%d, %s) = %+v, %v; want %+v, %v", name, tc.cents, tc.who, got, ok, tc.want, tc.ok)
		}
	}
}

// What the store page promises is what the checkout offers: the line for
// the displayed count has the same installment as InstallmentLines.
func TestOfferCard_MatchesTheCheckoutLines(t *testing.T) {
	t.Parallel()
	amount := money(87_650, "BRL")
	offer, ok := OfferCard(amount, CardTerms{InstallmentCost: InstallmentCostStore})
	if !ok {
		t.Fatal("no offer")
	}
	lines, err := InstallmentLines(amount, MaxInstallmentsFor(amount), terms(asaasRates(t), InstallmentCostStore))
	if err != nil {
		t.Fatal(err)
	}
	line := lines[len(lines)-1]
	if line.Count != offer.Count || line.Installment != offer.Installment || !line.CardCost.IsZero() {
		t.Errorf("offer %+v, checkout line %+v", offer, line)
	}
}

func TestMinOnline_IsTheStorePageMinimum(t *testing.T) {
	t.Parallel()
	// ADR 0046 answer 6: the store page's minimum order is Asaas's online
	// minimum, so every checkout amount can be paid online.
	if MinOnlineCents != order.MinStoreOrderCents {
		t.Errorf("MinOnlineCents %d, order.MinStoreOrderCents %d: change both together", MinOnlineCents, order.MinStoreOrderCents)
	}
}
