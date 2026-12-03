package shipping

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

var goodKey = strings.Repeat("ab12", 16)

func meOption() Option {
	return Option{
		ID: MelhorEnvioOptionID("1"), Source: SourceMelhorEnvio, Service: "1", Carrier: CarrierCorreios,
		CarrierName: "Correios", ServiceName: "PAC", Price: money(2490), Days: 6,
		Packed: []Volume{{Package: Package{weight: 500, height: 10, width: 10, length: 10}}},
	}
}

func tableOption() Option {
	id := sequentialIDs()()
	return Option{ID: RuleOptionID(id), Source: SourceTable, Service: id.String(), ServiceName: "Entrega local", Price: money(1000), Days: 2}
}

func TestNewChoice(t *testing.T) {
	t.Parallel()

	c, err := NewChoice(meOption(), "01310100", testNow, goodKey)
	if err != nil {
		t.Fatal(err)
	}
	if c.Option.Packed != nil {
		t.Error("the volumes were kept")
	}
	if c.PostalCode != "01310100" || !c.QuotedAt.Equal(testNow) || c.LinesKey != goodKey || c.Option.Price.Cents() != 2490 {
		t.Errorf("choice = %+v", c)
	}
	if _, err := NewChoice(tableOption(), "01310100", testNow, goodKey); err != nil {
		t.Errorf("a table option = %v", err)
	}
}

// Free is how a quote was shown ("Grátis acima de" applied), not part of the
// snapshot: no column keeps it, so a choice read back from Postgres has it
// false and one restored from anywhere else must agree.
func TestNewChoice_DropsTheQuoteOnlyFlag(t *testing.T) {
	t.Parallel()

	o := tableOption()
	o.Free = true
	c, err := NewChoice(o, "01310100", testNow, goodKey)
	if err != nil {
		t.Fatal(err)
	}
	if c.Option.Free {
		t.Error("the free flag was kept")
	}
}

func TestNewChoice_Refuses(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		mutate func(*Option)
		cep    string
		at     time.Time
		key    string
	}{
		{name: "unknown source", mutate: func(o *Option) { o.Source = "x" }},
		{name: "id of the other source", mutate: func(o *Option) { o.ID = RuleOptionID(sequentialIDs()()) }},
		{name: "no service", mutate: func(o *Option) { o.Service = "" }},
		{name: "negative price", mutate: func(o *Option) { o.Price = money(-1) }},
		{name: "no price currency", mutate: func(o *Option) { o.Price = shared.Money{} }},
		{name: "too many days", mutate: func(o *Option) { o.Days = 91 }},
		{name: "negative days", mutate: func(o *Option) { o.Days = -1 }},
		{name: "no carrier on Melhor Envio", mutate: func(o *Option) { o.Carrier = "" }},
		{name: "unknown carrier", mutate: func(o *Option) { o.Carrier = "x" }},
		{name: "short cep", mutate: func(o *Option) {}, cep: "1310100"},
		{name: "cep with hyphen", mutate: func(o *Option) {}, cep: "01310-100"},
		{name: "no quoted time", mutate: func(o *Option) {}, at: time.Time{}},
		{name: "short key", mutate: func(o *Option) {}, key: "abc"},
		{name: "upper-case key", mutate: func(o *Option) {}, key: strings.ToUpper(goodKey)},
		{name: "non-hex key", mutate: func(o *Option) {}, key: strings.Repeat("zz", 32)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			o := meOption()
			tt.mutate(&o)
			cep, at, key := "01310100", testNow, goodKey
			if tt.cep != "" {
				cep = tt.cep
			}
			if tt.name == "no quoted time" {
				at = tt.at
			}
			if tt.key != "" {
				key = tt.key
			}
			if _, err := NewChoice(o, cep, at, key); !errors.Is(err, ErrInvalidChoice) {
				t.Errorf("error = %v, want ErrInvalidChoice", err)
			}
		})
	}
	t.Run("a table option with a carrier", func(t *testing.T) {
		t.Parallel()
		o := tableOption()
		o.Carrier = CarrierCorreios
		if _, err := NewChoice(o, "01310100", testNow, goodKey); !errors.Is(err, ErrInvalidChoice) {
			t.Errorf("error = %v", err)
		}
	})
}
