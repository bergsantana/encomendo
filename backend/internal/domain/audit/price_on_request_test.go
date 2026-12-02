package audit

import (
	"strings"
	"testing"
)

func TestExplain_PriceOnRequest(t *testing.T) {
	t.Parallel()
	// Marking "Preço sob consulta" (ADR 0037) clears the price in the same
	// write: both changes show, the price going to none.
	for _, table := range []string{"items", "kits"} {
		r := row(1, 10, table, RowUpdate,
			data(t, "id", "x1", "name", "Banco", "price_cents", 40000, "price_on_request", false, "currency", "BRL"),
			data(t, "id", "x1", "name", "Banco", "price_cents", nil, "price_on_request", true, "currency", "BRL"))
		got := Explain([]Row{r}, admin)
		if len(got) != 1 {
			t.Fatalf("%s: entries = %+v", table, got)
		}
		if f := strings.Join(fields(got[0]), " "); f != table+".price_cents "+table+".price_on_request" {
			t.Errorf("%s changes = %s", table, f)
		}
		price, flag := got[0].Changes[0], got[0].Changes[1]
		if string(price.From) != "40000" || string(price.To) != "null" || price.Currency != "BRL" {
			t.Errorf("%s price = %s -> %s %s", table, price.From, price.To, price.Currency)
		}
		if flag.Label != "Preço sob consulta" || string(flag.From) != "false" || string(flag.To) != "true" {
			t.Errorf("%s flag = %+v", table, flag)
		}
	}
}
