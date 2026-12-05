package charge

import (
	"errors"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// clientPaysBoth are the terms of a store whose client pays the
// installments and anticipation, with anticipation on and the table's
// rates.
func clientPaysBoth(t *testing.T) CardTerms {
	return payers{InstallmentCostClient, AnticipationPayerClient}.terms(asaasRates(t), tableRates(t))
}

// ADR 0048 sections 4 and 5: the fee is the store's rate of the grossed-up
// total, and a card made while anticipation is on keeps the estimate on
// that total and the rates' source.
func TestPriceOf_FeeOnTheGrossAndTheAnticipationEstimate(t *testing.T) {
	t.Parallel()

	p, err := PriceOf(PriceSpec{Amount: brl(t, 30_000), Method: MethodCard, Installments: 3, Terms: clientPaysBoth(t), FeeRate: 250})
	if err != nil {
		t.Fatal(err)
	}
	// Gross 31797 (card_test.go); 2,5% of it is 794,925 → 795; the
	// estimate is ⌈31797 × 249 × 4 ÷ 20000⌉ = 1584.
	if p.CardCost.Cents() != 1_797 || p.Total.Cents() != 31_797 || p.Fee.Cents() != 795 || p.FeeRate != 250 {
		t.Errorf("price = %+v", p)
	}
	if p.Anticipation.Cents() != 1_584 || p.AnticipationSource != AnticipationFromTable {
		t.Errorf("anticipation = %v from %q", p.Anticipation, p.AnticipationSource)
	}

	// The store paying anticipation: no surcharge for it, the estimate
	// still kept for the owner.
	storePays := payers{InstallmentCostStore, AnticipationPayerStore}.terms(asaasRates(t), tableRates(t))
	p, err = PriceOf(PriceSpec{Amount: brl(t, 30_000), Method: MethodCard, Installments: 1, Terms: storePays, FeeRate: DefaultFeeRate})
	if err != nil || !p.CardCost.IsZero() || p.Fee.Cents() != 300 || p.Anticipation.Cents() != 600 || p.AnticipationSource != AnticipationFromTable {
		t.Errorf("store pays: %+v, %v", p, err)
	}

	// Asaas's own rates keep their source.
	asaas := clientPaysBoth(t)
	asaas.AnticipationRates = ResolveAnticipation(ReportedAnticipation{OneBP: 180, InstallmentBP: 230}, tableRates(t))
	if p, err := PriceOf(PriceSpec{Amount: brl(t, 30_000), Method: MethodCard, Installments: 2, Terms: asaas, FeeRate: DefaultFeeRate}); err != nil ||
		p.AnticipationSource != AnticipationFromAsaas {
		t.Errorf("Asaas's rates: %+v, %v", p, err)
	}
}

// A Pix never carries a card cost or an anticipation estimate, and a card
// with anticipation off carries no estimate: both or neither.
func TestPriceOf_NoAnticipationEstimate(t *testing.T) {
	t.Parallel()

	pix, err := PriceOf(PriceSpec{Amount: brl(t, 30_000), Method: MethodPix, Terms: clientPaysBoth(t), FeeRate: 250})
	if err != nil || !pix.CardCost.IsZero() || pix.Total.Cents() != 30_000 || pix.Fee.Cents() != 750 ||
		!pix.Anticipation.IsZero() || pix.Anticipation.Currency() != "BRL" || pix.AnticipationSource != "" {
		t.Errorf("Pix = %+v, %v", pix, err)
	}
	off := clientPaysBoth(t)
	off.Anticipation = false
	card, err := PriceOf(PriceSpec{Amount: brl(t, 30_000), Method: MethodCard, Installments: 3, Terms: off, FeeRate: DefaultFeeRate})
	if err != nil || card.CardCost.Cents() != 156 || card.Fee.Cents() != 302 || !card.Anticipation.IsZero() || card.AnticipationSource != "" {
		t.Errorf("anticipation off = %+v, %v", card, err)
	}
}

func TestPriceOf_Refusals(t *testing.T) {
	t.Parallel()

	for _, rate := range []FeeRate{0, -1, MaxFeeRate + 1} {
		if _, err := PriceOf(PriceSpec{Amount: brl(t, 30_000), Method: MethodPix, FeeRate: rate}); !errors.Is(err, ErrInvalidFeeRate) {
			t.Errorf("rate %d: %v", rate, err)
		}
	}
	// The minimum is checked first, as before.
	if _, err := PriceOf(PriceSpec{Amount: brl(t, 499), Method: MethodPix}); !errors.Is(err, ErrBelowMinimum) {
		t.Errorf("below the minimum: %v", err)
	}
	noRates := clientPaysBoth(t)
	noRates.AnticipationRates = AnticipationRates{}
	if _, err := PriceOf(PriceSpec{Amount: brl(t, 30_000), Method: MethodCard, Installments: 2, Terms: noRates, FeeRate: DefaultFeeRate}); !errors.Is(err, ErrInvalidAnticipationRates) {
		t.Errorf("no anticipation rates: %v", err)
	}
	// The store paying anticipation still needs the rates for the estimate.
	noRates.AnticipationPayer = AnticipationPayerStore
	if _, err := PriceOf(PriceSpec{Amount: brl(t, 30_000), Method: MethodCard, Installments: 2, Terms: noRates, FeeRate: DefaultFeeRate}); !errors.Is(err, ErrInvalidAnticipationRates) {
		t.Errorf("estimate without rates: %v", err)
	}
}

// An attempt keeps the rate and the estimate it was priced with, through
// its record, and a stored attempt that breaks their rules is refused.
func TestAddAttempt_KeepsTheRateAndTheEstimate(t *testing.T) {
	t.Parallel()

	c := staffCharge(t, 30_000)
	pix := pixSpec(nextAttemptID())
	pix.FeeRate = 250
	addAttempt(t, c, pix)
	card := cardSpec(t, nextAttemptID(), 3, InstallmentCostClient)
	card.Terms, card.FeeRate = clientPaysBoth(t), 250
	a := addAttempt(t, c, card)
	if p := a.Price(); p.FeeRate != 250 || p.Fee.Cents() != 795 || p.Anticipation.Cents() != 1_584 || p.AnticipationSource != AnticipationFromTable {
		t.Errorf("card attempt price = %+v", p)
	}
	r := c.Record()
	back, err := Restore(r)
	if err != nil || back.Record().Attempts[1] != r.Attempts[1] || back.Record().Attempts[0] != r.Attempts[0] {
		t.Fatalf("round trip = %+v, %v", back, err)
	}

	bad := map[string]func(r *Record){
		"no fee rate":             func(r *Record) { r.Attempts[0].Price.FeeRate = 0 },
		"estimate without source": func(r *Record) { r.Attempts[1].Price.AnticipationSource = "" },
		"source without estimate": func(r *Record) { r.Attempts[1].Price.Anticipation = brl(t, 0) },
		"negative estimate":       func(r *Record) { r.Attempts[1].Price.Anticipation = brl(t, -1) },
		"unknown source":          func(r *Record) { r.Attempts[1].Price.AnticipationSource = "estimado" },
		"estimate on a Pix": func(r *Record) {
			r.Attempts[0].Price.Anticipation, r.Attempts[0].Price.AnticipationSource = brl(t, 1), AnticipationFromAsaas
		},
		"estimate in another money": func(r *Record) { r.Attempts[0].Price.Anticipation = shared.Money{} },
	}
	for name, edit := range bad {
		rr := c.Record()
		rr.Attempts = append([]AttemptRecord(nil), rr.Attempts...)
		edit(&rr)
		if _, err := Restore(rr); !errors.Is(err, ErrInvalidRecord) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	if _, err := c.AddAttempt(AttemptSpec{ID: nextAttemptID(), Method: MethodPix, Provider: pix.Provider, Now: now}); !errors.Is(err, ErrInvalidFeeRate) {
		t.Errorf("an attempt with no rate: %v", err)
	}
}
