package shipping

import (
	"errors"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

func TestParseOptionID(t *testing.T) {
	t.Parallel()

	ruleID := shared.ShippingRuleID(shared.NewV7(9, [10]byte{9}))
	for _, ok := range []string{"me-1", "me-123456", "me-0", string(RuleOptionID(ruleID))} {
		if _, err := ParseOptionID(ok); err != nil {
			t.Errorf("ParseOptionID(%q) = %v", ok, err)
		}
	}
	for _, bad := range []string{
		"", "me-", "me-1234567", "me-12a", "me- 1", "me--1", "ME-1", "rule-", "rule-123", "rule-" + "0190F3C4-5E1A-7B2C-8D3E-4F5A6B7C8D9E",
		"rule-00000000-0000-0000-0000-000000000000", "table-1", "1", "me-1\n",
	} {
		if _, err := ParseOptionID(bad); !errors.Is(err, ErrUnknownOption) || !errors.Is(err, shared.ErrInvalid) {
			t.Errorf("ParseOptionID(%q) = %v, want ErrUnknownOption", bad, err)
		}
	}
}

func TestOptionID_Builders(t *testing.T) {
	t.Parallel()

	ruleID := shared.ShippingRuleID(shared.NewV7(9, [10]byte{9}))
	if got := MelhorEnvioOptionID("1"); got != "me-1" || got.Source() != SourceMelhorEnvio {
		t.Errorf("MelhorEnvioOptionID = %q (%q)", got, got.Source())
	}
	if got := RuleOptionID(ruleID); got.Source() != SourceTable || got != OptionID("rule-"+ruleID.String()) {
		t.Errorf("RuleOptionID = %q (%q)", got, got.Source())
	}
	if OptionID("x").Source() != "" {
		t.Error("an id of neither source names a source")
	}
	if _, err := ParseOptionID(string(RuleOptionID(ruleID))); err != nil {
		t.Errorf("a built rule id does not parse: %v", err)
	}
}

func TestSortOptions(t *testing.T) {
	t.Parallel()

	opts := []Option{
		{ID: "me-2", Source: SourceMelhorEnvio, CarrierName: "Correios", ServiceName: "SEDEX", Price: money(3000), Days: 2},
		{ID: "me-1", Source: SourceMelhorEnvio, CarrierName: "Correios", ServiceName: "PAC", Price: money(2000), Days: 6},
		{ID: "me-7", Source: SourceMelhorEnvio, CarrierName: "Jadlog", ServiceName: ".Package", Price: money(2000), Days: 4},
		{ID: "rule-a", Source: SourceTable, ServiceName: "Entrega local", Price: money(2000), Days: 4},
		{ID: "rule-b", Source: SourceTable, ServiceName: "Grátis", Price: money(0), Days: 9, Free: true},
	}
	SortOptions(opts)
	var got []OptionID
	for _, o := range opts {
		got = append(got, o.ID)
	}
	want := []OptionID{"rule-b", "rule-a", "me-7", "me-1", "me-2"}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("order = %v, want %v", got, want)
		}
	}
	// Equal quotes always list the same way, whatever order they arrive in.
	again := []Option{opts[3], opts[0], opts[4], opts[2], opts[1]}
	SortOptions(again)
	for i := range again {
		if again[i].ID != want[i] {
			t.Fatalf("order after a shuffle = %v", again)
		}
	}
}
