package meta_test

import (
	"errors"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/adapter/meta"
	"github.com/bergsantana/encomendo/backend/internal/domain/ads"
)

func TestParseInsights(t *testing.T) {
	t.Parallel()
	body := []byte(`{"data":[
	 {"date_start":"2026-12-10","date_stop":"2026-12-10","spend":"12.34","reach":"900","impressions":"1500","clicks":"37",
	  "actions":[{"action_type":"onsite_conversion.messaging_conversation_started_7d","value":"4"},
	             {"action_type":"lead","value":"2"},{"action_type":"link_click","value":"37"}]},
	 {"date_start":"2026-12-11","spend":"0.005","impressions":"10"}
	],"paging":{"cursors":{"after":"x"}}}`)
	got, err := meta.ParseInsights(body)
	if err != nil {
		t.Fatal(err)
	}
	want := []ads.Results{
		{Day: mustDate(t, "2026-12-10"), Spend: mustMoney(t, 1234), Reach: 900, Impressions: 1500, Clicks: 37, Conversations: 4, Leads: 2},
		{Day: mustDate(t, "2026-12-11"), Spend: mustMoney(t, 1), Impressions: 10},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d rows, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("row %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestParseInsights_Amounts(t *testing.T) {
	t.Parallel()
	tests := map[string]int64{
		"": 0, "0": 0, "5": 500, "5.5": 550, "5.50": 550, "12.34": 1234, "12.344": 1234, "12.345": 1235,
		"0.004": 0, ".5": 50, "1000000.99": 100000099,
	}
	for in, want := range tests {
		body := []byte(`{"data":[{"date_start":"2026-12-10","spend":"` + in + `"}]}`)
		rows, err := meta.ParseInsights(body)
		if err != nil || rows[0].Spend.Cents() != want {
			t.Errorf("spend %q = %v, %v; want %d centavos", in, rows, err, want)
		}
	}
}

func TestParseInsights_Empty(t *testing.T) {
	t.Parallel()
	rows, err := meta.ParseInsights([]byte(`{"data":[]}`))
	if err != nil || len(rows) != 0 {
		t.Errorf("rows = %v, error = %v", rows, err)
	}
}

func TestParseInsights_Refuses(t *testing.T) {
	t.Parallel()
	tests := map[string]string{
		"not json":          `<html>`,
		"bad date":          `{"data":[{"date_start":"10/12/2026","spend":"1"}]}`,
		"no date":           `{"data":[{"spend":"1"}]}`,
		"negative spend":    `{"data":[{"date_start":"2026-12-10","spend":"-1.00"}]}`,
		"spend with a word": `{"data":[{"date_start":"2026-12-10","spend":"abc"}]}`,
		"spend sign inside": `{"data":[{"date_start":"2026-12-10","spend":"1.-5"}]}`,
		"spend overflow":    `{"data":[{"date_start":"2026-12-10","spend":"99999999999999999999"}]}`,
		"negative reach":    `{"data":[{"date_start":"2026-12-10","reach":"-3"}]}`,
		"fractional clicks": `{"data":[{"date_start":"2026-12-10","clicks":"1.5"}]}`,
		"bad action value":  `{"data":[{"date_start":"2026-12-10","actions":[{"action_type":"lead","value":"x"}]}]}`,
	}
	for name, body := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if _, err := meta.ParseInsights([]byte(body)); err == nil {
				t.Error("no error")
			} else if name != "not json" && !errors.Is(err, meta.ErrBadInsights) {
				t.Errorf("error = %v, want ErrBadInsights", err)
			}
		})
	}
}
