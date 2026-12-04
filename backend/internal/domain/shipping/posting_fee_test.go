package shipping

import (
	"errors"
	"math"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

func TestNewPostingFee_Limits(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		in        PostingFeeInput
		badFields []string
	}{
		"none":                {PostingFeeInput{}, nil},
		"100% and R$ 100,00":  {PostingFeeInput{BasisPoints: 10_000, FixedCents: 10_000}, nil},
		"12,34% only":         {PostingFeeInput{BasisPoints: 1234}, nil},
		"fixed only":          {PostingFeeInput{FixedCents: 200}, nil},
		"percent below zero":  {PostingFeeInput{BasisPoints: -1}, []string{"postingFee.basisPoints"}},
		"percent above 100%":  {PostingFeeInput{BasisPoints: 10_001}, []string{"postingFee.basisPoints"}},
		"fixed below zero":    {PostingFeeInput{FixedCents: -1}, []string{"postingFee.fixedCents"}},
		"fixed above R$ 100":  {PostingFeeInput{FixedCents: 10_001}, []string{"postingFee.fixedCents"}},
		"both wrong together": {PostingFeeInput{BasisPoints: 20_000, FixedCents: 20_000}, []string{"postingFee.basisPoints", "postingFee.fixedCents"}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f, err := NewPostingFee(c.in)
			if len(c.badFields) == 0 {
				if err != nil {
					t.Fatalf("NewPostingFee(%+v) = %v", c.in, err)
				}
				if f.Input() != c.in || f.BasisPoints() != c.in.BasisPoints || f.Fixed() != money(c.in.FixedCents) {
					t.Errorf("fee = %+v, want %+v", f.Input(), c.in)
				}
				return
			}
			if !errors.Is(err, shared.ErrInvalid) {
				t.Fatalf("NewPostingFee(%+v) = %v, want a validation error", c.in, err)
			}
			got := fieldMessages(t, err)
			if len(got) != len(c.badFields) {
				t.Errorf("fields = %v, want %v", got, c.badFields)
			}
			for _, field := range c.badFields {
				if got[field] == "" {
					t.Errorf("no message on %s: %v", field, got)
				}
			}
		})
	}
}

func TestNewPostingFee_Messages(t *testing.T) {
	t.Parallel()

	_, err := NewPostingFee(PostingFeeInput{BasisPoints: 10_001, FixedCents: 10_001})
	assertField(t, err, "postingFee.basisPoints", "Use uma porcentagem de 0 a 100, com até duas casas decimais.")
	assertField(t, err, "postingFee.fixedCents", "Use um valor de R$ 0,00 a R$ 100,00.")
}

func fee(t *testing.T, bp int, fixed int64) PostingFee {
	t.Helper()
	f, err := NewPostingFee(PostingFeeInput{BasisPoints: bp, FixedCents: fixed})
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func TestPostingFee_Apply(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		bp               int
		fixed, price     int64
		wantTotal, wantF int64
	}{
		"no fee":                                   {0, 0, 2490, 2490, 0},
		"10% + R$ 2,00 (the user's case)":          {1000, 200, 2490, 2939, 449},
		"0% leaves the fixed amount":               {0, 200, 2490, 2690, 200},
		"100% doubles the price":                   {10_000, 0, 2490, 4980, 2490},
		"half a cent rounds up":                    {50, 0, 100, 101, 1},       // 0,5% of R$ 1,00 = 0,5 cent
		"just below half rounds down":              {49, 0, 100, 100, 0},       // 0,49 cent
		"just above half rounds up":                {51, 0, 100, 101, 1},       // 0,51 cent
		"12,34% of R$ 19,99":                       {1234, 0, 1999, 2246, 247}, // 246,67 cents
		"a free carrier price gets only the fixed": {1000, 150, 0, 150, 150},
		"the largest fee on a large price":         {10_000, 10_000, 10_000_000, 20_010_000, 10_010_000},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			total, f := fee(t, c.bp, c.fixed).Apply(money(c.price))
			if total != money(c.wantTotal) || f != money(c.wantF) {
				t.Errorf("Apply(%d) = %s + fee %s, want %d + fee %d", c.price, total, f, c.wantTotal, c.wantF)
			}
		})
	}
}

func TestPostingFee_ApplyLeavesWhatItCannotPrice(t *testing.T) {
	t.Parallel()

	f := fee(t, 1000, 200)
	usd, err := shared.NewMoney(1000, "USD")
	if err != nil {
		t.Fatal(err)
	}
	huge := money(math.MaxInt64 - 100)
	// At 100% the fee equals the price, so a price just above half of the
	// largest amount overflows in the total, not in the fee.
	half := money(math.MaxInt64/2 + 1)
	for name, price := range map[string]shared.Money{
		"another currency": usd, "a negative price": money(-1), "the zero value": {}, "a sum that would overflow": huge,
	} {
		total, got := f.Apply(price)
		if total != price || got != money(0) {
			t.Errorf("%s: Apply = %s + fee %s, want the price as it was and no fee", name, total, got)
		}
	}
	if total, got := fee(t, 10_000, 0).Apply(half); total != half || got != money(0) {
		t.Errorf("100%% of %s = %s + fee %s, want the price as it was and no fee", half, total, got)
	}
	if total, got := (PostingFee{}).Apply(money(2490)); total != money(2490) || got != money(0) || !(PostingFee{}).IsZero() {
		t.Errorf("the zero fee = %s + fee %s", total, got)
	}
	if fee(t, 0, 1).IsZero() || fee(t, 1, 0).IsZero() {
		t.Error("a fee of one cent or one basis point reads as none")
	}
}

func TestSettings_KeepsThePostingFee(t *testing.T) {
	t.Parallel()

	st := NewSettings(testTenant)
	if !st.PostingFee().IsZero() {
		t.Fatalf("new settings have a fee: %+v", st.PostingFee().Input())
	}
	st.SetPostingFee(fee(t, 1000, 200))
	rec := st.Record()
	back, err := RestoreSettings(rec)
	if err != nil {
		t.Fatal(err)
	}
	if back.PostingFee() != fee(t, 1000, 200) || back.Version() != st.Version() {
		t.Errorf("restored fee = %+v, version %d", back.PostingFee().Input(), back.Version())
	}
}

func TestNewChoice_PostingFee(t *testing.T) {
	t.Parallel()

	withFee := func(o Option, cents int64) Option {
		o.Fee = money(cents)
		return o
	}
	usd, _ := shared.NewMoney(10, "USD")
	foreign := meOption()
	foreign.Fee = usd
	cases := map[string]struct {
		o       Option
		ok      bool
		wantFee int64
	}{
		"a Melhor Envio option without a fee": {meOption(), true, 0},
		"a Melhor Envio option with a fee":    {withFee(meOption(), 449), true, 449},
		"a fee equal to the price":            {withFee(meOption(), 2490), true, 2490},
		"a table option with a zero fee":      {withFee(tableOption(), 0), true, 0},
		"a table option without one":          {tableOption(), true, 0},
		"a fee below zero":                    {withFee(meOption(), -1), false, 0},
		"a fee above the price":               {withFee(meOption(), 2491), false, 0},
		"a fee on a table option":             {withFee(tableOption(), 1), false, 0},
		"a fee in another currency":           {foreign, false, 0},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got, err := NewChoice(c.o, "01310100", testNow, goodKey)
			if !c.ok {
				if !errors.Is(err, ErrInvalidChoice) {
					t.Errorf("NewChoice = %v, want ErrInvalidChoice", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			// The fee is always kept in BRL, so a choice read back from
			// Postgres (shipping_fee_cents) equals the one saved.
			if got.Option.Fee != money(c.wantFee) {
				t.Errorf("fee = %#v, want %d cents of BRL", got.Option.Fee, c.wantFee)
			}
		})
	}
}
