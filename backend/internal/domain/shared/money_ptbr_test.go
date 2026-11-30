package shared

import (
	"math"
	"testing"
)

func TestMoney_PtBR(t *testing.T) {
	t.Parallel()

	usd, err := NewMoney(1200, "USD")
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name string
		m    Money
		want string
	}{
		{"zero", brl(t, 0), "R$ 0,00"},
		{"cents only", brl(t, 5), "R$ 0,05"},
		{"hundreds", brl(t, 99_999), "R$ 999,99"},
		{"thousands", brl(t, 100_000), "R$ 1.000,00"},
		{"thousands with cents", brl(t, 123_456), "R$ 1.234,56"},
		{"millions", brl(t, 12_345_678_900), "R$ 123.456.789,00"},
		{"negative", brl(t, -50), "-R$ 0,50"},
		{"negative thousands", brl(t, -123_456), "-R$ 1.234,56"},
		{"smallest amount", brl(t, math.MinInt64), "-R$ 92.233.720.368.547.758,08"},
		{"another currency", usd, "USD 12,00"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := tt.m.PtBR(); got != tt.want {
				t.Errorf("PtBR() = %q, want %q", got, tt.want)
			}
		})
	}
}
