package handler_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// TestRestockLine_CostOwnerOnly: a restock line's unit cost and price paid
// are the owner's, on "A comprar", on a pedido de compra and on the line a
// "Repor estoque" makes (ADR 0031, ADR 0032). The fake use cases here give a
// cost to every caller, as a buggy use case would, so what is tested is the
// DTO's own gate.
func TestRestockLine_CostOwnerOnly(t *testing.T) {
	t.Parallel()

	const base = "/api/v1/admin/purchasing"
	cases := []struct {
		name, method, path, body string
		// restockPath is where the restock lines sit in the answer.
		restockPath string
	}{
		{"A comprar", "GET", base + "/to-buy", "", "$.suppliers[].restockLines[]"},
		{"pedido de compra", "GET", puPaths.Replace(base + "/supplier-orders/{supplierOrderId}"), "", "$.restockLines[]"},
		{"pedido de compra sent", "POST", base + "/supplier-orders", puPick, "$.supplierOrder.restockLines[]"},
		{"Repor estoque", "POST", base + "/restock-lines", puRestock, "$"},
	}
	for _, role := range []shared.Role{shared.RoleOwner, shared.RoleAdmin, shared.RoleStaff, shared.RoleViewer} {
		for _, c := range cases {
			t.Run(string(role)+" "+c.name, func(t *testing.T) {
				t.Parallel()

				f := newPuFixture(t)
				f.uc.costs = true
				rec := f.callAs(t, role, c.method, c.path, c.body)
				if rec.Code != 200 && rec.Code != 201 {
					t.Fatalf("answer %d %s", rec.Code, rec.Body.String())
				}
				var decoded any
				if err := json.Unmarshal(rec.Body.Bytes(), &decoded); err != nil {
					t.Fatal(err)
				}
				lines := 0
				found := map[string]bool{}
				walkRestock(decoded, "$", func(path string, line map[string]any) {
					if !strings.HasPrefix(restockShape(path), c.restockPath) {
						return
					}
					lines++
					for _, key := range []string{"cost", "paidCost"} {
						if _, ok := line[key]; ok {
							found[key] = true
						}
					}
				})
				if lines == 0 {
					t.Fatalf("no restock line at %s: %s", c.restockPath, rec.Body.String())
				}
				if role != shared.RoleOwner {
					if len(found) > 0 {
						t.Errorf("as %s a restock line has %v, which only the owner sees", role, found)
					}
					return
				}
				if !found["cost"] {
					t.Errorf("as the owner a restock line has no cost: %s", rec.Body.String())
				}
			})
		}
	}
}

// restockShape drops the indexes of a JSON path: "$.suppliers[0].restockLines[1]"
// becomes "$.suppliers[].restockLines[]".
func restockShape(path string) string {
	var b strings.Builder
	skip := false
	for _, r := range path {
		switch {
		case r == '[':
			b.WriteRune(r)
			skip = true
		case r == ']':
			skip = false
			b.WriteRune(r)
		case !skip:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// walkRestock calls visit for every object in v that has a stockItemId, which
// only a restock line does, with its path.
func walkRestock(v any, path string, visit func(path string, line map[string]any)) {
	switch x := v.(type) {
	case map[string]any:
		if _, ok := x["stockItemId"]; ok {
			visit(path, x)
		}
		for k, val := range x {
			walkRestock(val, path+"."+k, visit)
		}
	case []any:
		for i, val := range x {
			walkRestock(val, fmt.Sprintf("%s[%d]", path, i), visit)
		}
	}
}
