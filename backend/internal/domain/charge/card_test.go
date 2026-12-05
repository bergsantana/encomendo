package charge

import (
	"errors"
	"fmt"
	"math/big"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// tableRates is the server's anticipation table by default (ADR 0048
// choice F): 2,00% ao mês in 1x and 2,49% parcelado.
func tableRates(t testing.TB) AnticipationRates {
	t.Helper()
	r, err := NewAnticipationTable(200, 249)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// payers is one combination of who pays the installment cost and, with
// anticipation on, who pays anticipation; anticipation off when ant is "".
type payers struct {
	inst InstallmentCost
	ant  AnticipationPayer
}

func (p payers) String() string {
	return fmt.Sprintf("installments %s, anticipation %q", p.inst, p.ant)
}

func (p payers) terms(r Rates, a AnticipationRates) CardTerms {
	return CardTerms{Rates: r, InstallmentCost: p.inst, Anticipation: p.ant != "", AnticipationPayer: p.ant, AnticipationRates: a}
}

// everyPayer is every combination of the two settings, anticipation off
// included.
var everyPayer = []payers{
	{InstallmentCostStore, ""}, {InstallmentCostStore, AnticipationPayerStore}, {InstallmentCostStore, AnticipationPayerClient},
	{InstallmentCostClient, ""}, {InstallmentCostClient, AnticipationPayerStore}, {InstallmentCostClient, AnticipationPayerClient},
}

// ADR 0048 section 5: the client's anticipation is grossed up into the
// same "Acréscimo do cartão", on 1x too. Worked by hand for R$ 300,00 at
// Asaas's card rates and the default table, for example 1x with the
// client paying anticipation: ⌈30000 × 9701 ÷ (9701 − 200)⌉ = 30632.
func TestCardCost_WithAnticipation(t *testing.T) {
	t.Parallel()

	rates, ant := asaasRates(t), tableRates(t)
	// installment cost × anticipation: store×store, store×client, client×store, client×client.
	want := map[int][4]int64{
		1:  {0, 632, 0, 632},
		2:  {0, 1_208, 156, 1_370},
		3:  {0, 1_633, 156, 1_797},
		6:  {0, 2_978, 156, 3_149},
		7:  {0, 3_473, 313, 3_822},
		12: {0, 6_083, 313, 6_459},
	}
	combos := []payers{
		{InstallmentCostStore, AnticipationPayerStore}, {InstallmentCostStore, AnticipationPayerClient},
		{InstallmentCostClient, AnticipationPayerStore}, {InstallmentCostClient, AnticipationPayerClient},
	}
	for n, w := range want {
		for i, p := range combos {
			got, err := CardCost(brl(t, 30_000), n, p.terms(rates, ant))
			if err != nil || got.Cents() != w[i] || got.Currency() != "BRL" {
				t.Errorf("%dx, %v: CardCost = %v, %v; want %d", n, p, got, err, w[i])
			}
		}
	}
}

// With anticipation off, or paid by the store, the card costs what it
// cost before ADR 0048, whatever the anticipation payer setting says.
func TestCardCost_StorePayingAnticipationIsTheCostBefore(t *testing.T) {
	t.Parallel()

	rates, ant := asaasRates(t), tableRates(t)
	for _, who := range []InstallmentCost{InstallmentCostStore, InstallmentCostClient} {
		for n := 1; n <= MaxInstallments; n++ {
			before, err := CardCost(brl(t, 30_000), n, terms(rates, who))
			if err != nil {
				t.Fatal(err)
			}
			for _, kept := range []CardTerms{
				{Rates: rates, InstallmentCost: who, Anticipation: true, AnticipationPayer: AnticipationPayerStore, AnticipationRates: ant},
				{Rates: rates, InstallmentCost: who, AnticipationPayer: AnticipationPayerClient, AnticipationRates: ant},
				{Rates: rates, InstallmentCost: who, AnticipationPayer: "kept while off"},
			} {
				got, err := CardCost(brl(t, 30_000), n, kept)
				if err != nil || got != before {
					t.Errorf("%s %dx %+v: %v, %v; want %v", who, n, kept, got, err, before)
				}
			}
		}
	}
}

// exactGross is ADR 0048's gross-up in exact fractions, with anticipation's
// share as r(n) × (n + 1) ÷ 2 and no doubling: the reference CardCost's
// integer form must agree with.
func exactGross(amount int64, n, r1, rn, ant int, p payers) int64 {
	base := rn
	if p.inst == InstallmentCostClient {
		base = min(r1, rn)
	}
	share := new(big.Rat)
	if p.ant == AnticipationPayerClient {
		share.SetFrac64(int64(ant*(n+1)), 2)
	}
	num := new(big.Rat).SetInt(new(big.Int).Mul(big.NewInt(amount), big.NewInt(int64(basisPoints-base))))
	den := new(big.Rat).Sub(new(big.Rat).SetInt64(int64(basisPoints-rn)), share)
	q := new(big.Rat).Quo(num, den)
	ceil := new(big.Int).Quo(q.Num(), q.Denom())
	if new(big.Int).Mul(ceil, q.Denom()).Cmp(q.Num()) != 0 {
		ceil.Add(ceil, big.NewInt(1))
	}
	return ceil.Int64()
}

// Every combination of the two payers, 1x to 12x, on Asaas's rates and on
// rates where installments cost less than 1x, against the exact formula.
func TestCardCost_EveryTermAgainstTheExactFormula(t *testing.T) {
	t.Parallel()

	cheap, err := NewRates([]RateBand{{UpTo: 1, BasisPoints: 400}, {UpTo: 6, BasisPoints: 300}, {UpTo: 12, BasisPoints: 400}}, 0)
	if err != nil {
		t.Fatal(err)
	}
	ant := tableRates(t)
	for name, rates := range map[string]Rates{"asaas": asaasRates(t), "r_n ≤ r_1": cheap} {
		r1, _ := rates.BasisPoints(1)
		for _, p := range everyPayer {
			for n := 1; n <= MaxInstallments; n++ {
				rn, _ := rates.BasisPoints(n)
				a, _ := ant.BasisPoints(n)
				for _, amount := range []int64{0, 1, MinOnlineCents, 30_000, 87_651, maxAmountCents} {
					got, err := CardCost(brl(t, amount), n, p.terms(rates, ant))
					if want := exactGross(amount, n, r1, rn, a, p) - amount; err != nil || got.Cents() != want {
						t.Errorf("%s, %v, %dx, %d: CardCost = %v, %v; want %d", name, p, n, amount, got, err, want)
					}
				}
			}
		}
	}
}

// A band cheaper than 1x leaves the client nothing to pay for the
// installments, never a discount: only anticipation is grossed up, as if
// the store paid the installments.
func TestCardCost_CheaperBandChargesAnticipationOnly(t *testing.T) {
	t.Parallel()

	cheap, err := NewRates([]RateBand{{UpTo: 1, BasisPoints: 400}, {UpTo: 12, BasisPoints: 300}}, 0)
	if err != nil {
		t.Fatal(err)
	}
	ant := tableRates(t)
	for n := 1; n <= MaxInstallments; n++ {
		both, err1 := CardCost(brl(t, 30_000), n, payers{InstallmentCostClient, AnticipationPayerClient}.terms(cheap, ant))
		alone, err2 := CardCost(brl(t, 30_000), n, payers{InstallmentCostStore, AnticipationPayerClient}.terms(cheap, ant))
		none, err3 := CardCost(brl(t, 30_000), n, payers{InstallmentCostClient, ""}.terms(cheap, ant))
		if err := errors.Join(err1, err2, err3); err != nil || both != alone || both.Cents() <= 0 || !none.IsZero() {
			t.Errorf("%dx: both %v, anticipation alone %v, installments alone %v, %v", n, both, alone, none, err)
		}
	}
}

func TestCardCost_TermsRefusals(t *testing.T) {
	t.Parallel()

	rates, ant := asaasRates(t), tableRates(t)
	tests := map[string]struct {
		terms CardTerms
		want  error
	}{
		"unknown anticipation payer": {
			CardTerms{Rates: rates, InstallmentCost: InstallmentCostStore, Anticipation: true, AnticipationPayer: "bank", AnticipationRates: ant},
			shared.ErrInvalid,
		},
		"client pays, no anticipation rates": {
			CardTerms{Rates: rates, InstallmentCost: InstallmentCostStore, Anticipation: true, AnticipationPayer: AnticipationPayerClient},
			ErrInvalidAnticipationRates,
		},
	}
	for name, tc := range tests {
		if _, err := CardCost(brl(t, 30_000), 3, tc.terms); !errors.Is(err, tc.want) {
			t.Errorf("%s: err = %v, want %v", name, err, tc.want)
		}
	}
	var ve *shared.ValidationError
	_, err := CardCost(brl(t, 30_000), 13, CardTerms{Rates: rates, InstallmentCost: "x", Anticipation: true})
	if !errors.As(err, &ve) || len(ve.Fields) != 3 {
		t.Errorf("every field at once: %v", err)
	}
	// The store paying anticipation never reads its rates.
	storePays := CardTerms{Rates: rates, InstallmentCost: InstallmentCostClient, Anticipation: true, AnticipationPayer: AnticipationPayerStore}
	if got, err := CardCost(brl(t, 30_000), 3, storePays); err != nil || got.Cents() != 156 {
		t.Errorf("store pays, no rates: %v, %v", got, err)
	}
}

// The integer gross-up holds at the bounds: the catalog's largest amount
// over the smallest denominator fits in int64, and a card rate that leaves
// no room for anticipation's share is refused, never divided by.
func TestCardCost_OverflowBounds(t *testing.T) {
	t.Parallel()

	ant, err := NewAnticipationTable(399, 399) // 12x: 399 × 13 = 5187 doubled
	if err != nil {
		t.Fatal(err)
	}
	ratesAt := func(rn int) Rates {
		r, err := NewRates([]RateBand{{UpTo: 1, BasisPoints: 0}, {UpTo: 12, BasisPoints: rn}}, 0)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	both := payers{InstallmentCostClient, AnticipationPayerClient}
	// 2 × (10000 − 7406) − 5187 = 1, so gross = 10^11 × 20000.
	got, err := CardCost(brl(t, maxAmountCents), 12, both.terms(ratesAt(7_406), ant))
	if want := maxAmountCents*2*basisPoints - maxAmountCents; err != nil || got.Cents() != want {
		t.Errorf("largest gross-up = %v, %v; want %d", got, err, want)
	}
	for _, rn := range []int{7_407, 9_999} {
		if _, err := CardCost(brl(t, maxAmountCents), 12, both.terms(ratesAt(rn), ant)); !errors.Is(err, ErrInvalidRates) {
			t.Errorf("rate %d: err = %v, want ErrInvalidRates", rn, err)
		}
	}
}

func FuzzCardCost_WithAnticipation(f *testing.F) {
	f.Add(int64(30_000), 3, 299, 349, 200, 249, true)
	f.Add(int64(500), 1, 299, 299, 400, 400, false)
	f.Add(int64(100_000_000_000), 12, 0, 7_406, 1, 399, true)
	f.Fuzz(func(t *testing.T, amount int64, n, r1, rn, a1, an int, clientInst bool) {
		if amount < 0 || amount > maxAmountCents || n < 1 || n > MaxInstallments || r1 < 0 || r1 >= basisPoints ||
			rn < 0 || rn >= basisPoints || !anticipationRateOK(a1) || !anticipationRateOK(an) {
			t.Skip()
		}
		rates, err := NewRates([]RateBand{{UpTo: 1, BasisPoints: r1}, {UpTo: MaxInstallments, BasisPoints: rn}}, 49)
		if err != nil {
			t.Fatal(err)
		}
		ant, err := NewAnticipationTable(a1, an)
		if err != nil {
			t.Fatal(err)
		}
		p := payers{InstallmentCostStore, AnticipationPayerClient}
		rnN, _ := rates.BasisPoints(n)
		base := rnN
		if clientInst {
			p.inst, base = InstallmentCostClient, min(r1, rnN)
		}
		share := int(ant.doubledShare(n))
		den := 2*(basisPoints-rnN) - share
		cost, err := CardCost(brl(t, amount), n, p.terms(rates, ant))
		if den <= 0 {
			if !errors.Is(err, ErrInvalidRates) {
				t.Fatalf("no room: %v, %v", cost, err)
			}
			return
		}
		if err != nil || cost.IsNegative() {
			t.Fatalf("CardCost = %v, %v", cost, err)
		}
		// The store keeps at least amount × (1 − base), and one cent less
		// would not: gross × den ≥ amount × 2(10000 − base) > (gross − 1) × den.
		gross := amount + cost.Cents()
		keep, want, less := mulExact(gross, den), mulExact(amount, 2*(basisPoints-base)), mulExact(gross-1, den)
		if keep.cmp(want) < 0 || (cost.Cents() > 0 && less.cmp(want) >= 0) {
			t.Fatalf("CardCost(%d, %dx) = %d: not the smallest gross-up", amount, n, cost.Cents())
		}
	})
}

func TestCardTerms_NoInterest(t *testing.T) {
	t.Parallel()

	want := map[payers]bool{
		{InstallmentCostStore, ""}: true, {InstallmentCostStore, AnticipationPayerStore}: true,
		{InstallmentCostStore, AnticipationPayerClient}: false, {InstallmentCostClient, ""}: false,
		{InstallmentCostClient, AnticipationPayerStore}: false, {InstallmentCostClient, AnticipationPayerClient}: false,
	}
	for p, w := range want {
		if got := p.terms(asaasRates(t), tableRates(t)).NoInterest(); got != w {
			t.Errorf("%v: NoInterest = %v, want %v", p, got, w)
		}
	}
}

// ADR 0048 section 5: the store page's line says "sem juros" only when the
// store pays both, else "ou até {n}x no cartão" with no value.
func TestOfferCard_SemJurosOnlyWhenTheStorePaysBoth(t *testing.T) {
	t.Parallel()

	price := money(120_000, "BRL")
	for _, p := range everyPayer {
		got, ok := OfferCard(price, p.terms(Rates{}, AnticipationRates{}))
		wantFree := p.inst == InstallmentCostStore && p.ant != AnticipationPayerClient
		if !ok || got.Count != 12 || got.NoInterest != wantFree || got.Installment.IsZero() == wantFree {
			t.Errorf("%v: OfferCard = %+v, %v", p, got, ok)
		}
	}
	bad := CardTerms{InstallmentCost: InstallmentCostStore, Anticipation: true, AnticipationPayer: "bank"}
	if _, ok := OfferCard(price, bad); ok {
		t.Error("an unknown anticipation payer gave an offer")
	}
}

func TestInstallmentLines_OneXCarriesAnticipation(t *testing.T) {
	t.Parallel()

	lines, err := InstallmentLines(brl(t, 30_000), 3, payers{InstallmentCostStore, AnticipationPayerClient}.terms(asaasRates(t), tableRates(t)))
	if err != nil || len(lines) != 3 {
		t.Fatalf("lines = %v, %v", lines, err)
	}
	if l := lines[0]; l.CardCost.Cents() != 632 || l.Total.Cents() != 30_632 || l.First != l.Total {
		t.Errorf("1x = %+v", l)
	}
	if _, err := InstallmentLines(brl(t, 30_000), 3, payers{InstallmentCostStore, AnticipationPayerClient}.terms(asaasRates(t), AnticipationRates{})); !errors.Is(err, ErrInvalidAnticipationRates) {
		t.Errorf("no anticipation rates: %v", err)
	}
}
