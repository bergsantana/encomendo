package handler_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/respond"
	appinventory "github.com/bergsantana/encomendo/backend/internal/app/inventory"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/inventory"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

var (
	stEntry = fmt.Sprintf(`{"catalogItemId":%q,"choiceIds":[%q],"quantity":3,"note":"Contagem da loja"}`, ctItem.String(), stChoice.String())
	stCount = fmt.Sprintf(`{"lines":[{"stockItemId":%q,"counted":4,"version":3}]}`, stStockItem.String())
)

// stOp is one Estoque operation of the contract with a body that passes, the
// status it answers and whether it changes the stock (inventory:adjust).
type stOp struct {
	pattern string
	body    string
	status  int
	writes  bool
}

func (o stOp) method() string { m, _, _ := strings.Cut(o.pattern, " "); return m }

func (o stOp) path() string { _, p, _ := strings.Cut(o.pattern, " "); return stPaths.Replace(p) }

func stOps() []stOp {
	const base = "/api/v1/admin/inventory"
	return []stOp{
		{"GET " + base + "/stock?q=capa&low=true", "", 200, false},
		{"GET " + base + "/stock/{stockItemId}/movements?limit=10&cursor=abc", "", 200, false},
		{"POST " + base + "/entries", stEntry, 201, true},
		{"POST " + base + "/stock/{stockItemId}/adjustments", `{"onHand":4,"reason":"loss","note":"Caiu","version":3}`, 200, true},
		{"PUT " + base + "/stock/{stockItemId}/minimum", `{"minQuantity":2,"version":3}`, 200, true},
		{"POST " + base + "/counts", stCount, 200, true},
		{"GET " + base + "/today", "", 200, true},
	}
}

func TestInventory_ServesEveryOperation(t *testing.T) {
	t.Parallel()

	ops := stOps()
	if len(ops) != 7 {
		t.Fatalf("%d operations listed, the tag inventory has 7", len(ops))
	}
	for _, op := range ops {
		t.Run(op.pattern, func(t *testing.T) {
			t.Parallel()

			f := newInFixture(t)
			rec := f.call(t, op.method(), op.path(), op.body)
			if rec.Code != op.status {
				t.Fatalf("answer %d %s, want %d", rec.Code, rec.Body.String(), op.status)
			}
			if f.uc.calls != 1 {
				t.Errorf("%d use-case calls, want 1", f.uc.calls)
			}
		})
	}
}

// Every role reads Estoque; only the owner and the admin change it (and see
// Hoje's "Estoque baixo"). The use case decides, so the refusal is its 403.
func TestInventory_PermissionsByRole(t *testing.T) {
	t.Parallel()

	for _, op := range stOps() {
		for _, role := range []shared.Role{shared.RoleOwner, shared.RoleAdmin, shared.RoleStaff, shared.RoleViewer} {
			t.Run(op.pattern+" as "+string(role), func(t *testing.T) {
				t.Parallel()

				f := newInFixture(t)
				rec := f.callAs(t, role, op.method(), op.path(), op.body)
				mayWrite := role == shared.RoleOwner || role == shared.RoleAdmin
				want := op.status
				if op.writes && !mayWrite {
					want = 403
				}
				if rec.Code != want {
					t.Errorf("answer %d %s, want %d", rec.Code, rec.Body.String(), want)
				}
				if want == 403 && code(t, rec) != respond.CodeForbidden {
					t.Errorf("code = %s, want forbidden", code(t, rec))
				}
			})
		}
	}
}

// A path id that is not an id names nothing: 404, and no use case runs.
func TestInventory_MalformedPathIDIsNotFound(t *testing.T) {
	t.Parallel()

	for _, op := range stOps() {
		if !strings.Contains(op.pattern, "{") {
			continue
		}
		t.Run(op.pattern, func(t *testing.T) {
			t.Parallel()

			f := newInFixture(t)
			path := strings.ReplaceAll(strings.SplitN(op.pattern, " ", 2)[1], "{stockItemId}", "nope")
			rec := f.call(t, op.method(), path, op.body)
			if rec.Code != 404 || code(t, rec) != respond.CodeNotFound || f.uc.calls != 0 {
				t.Errorf("answer %d %s after %d use-case calls, want 404 not_found and none", rec.Code, rec.Body.String(), f.uc.calls)
			}
		})
	}
}

// An unknown field in any body is 400 invalid, and no use case runs.
func TestInventory_RefusesUnknownFields(t *testing.T) {
	t.Parallel()

	for _, op := range stOps() {
		if op.body == "" {
			continue
		}
		t.Run(op.pattern, func(t *testing.T) {
			t.Parallel()

			f := newInFixture(t)
			body := strings.TrimSuffix(op.body, "}") + `,"surprise":1}`
			rec := f.call(t, op.method(), op.path(), body)
			if rec.Code != 400 || code(t, rec) != respond.CodeInvalid || f.uc.calls != 0 {
				t.Errorf("answer %d %s after %d use-case calls, want 400 invalid and none", rec.Code, rec.Body.String(), f.uc.calls)
			}
		})
	}
}

// Each use case's refusals reach the client with the contract's code.
func TestInventory_ProblemCodes(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		op         string // the operation, by its method and path after the base
		err        error
		wantStatus int
		wantCode   string
	}{
		{"list: Estoque off", "GET stock", appinventory.ErrStockDisabled, 409, respond.CodeStockDisabled},
		{"entry: Estoque off", "POST entries", appinventory.ErrStockDisabled, 409, respond.CodeStockDisabled},
		{"entry: the key was used for another request", "POST entries", appshared.ErrIdempotencyKeyReused, 422, respond.CodeIdempotencyKeyReused},
		{"entry: the key is in flight", "POST entries", appshared.ErrIdempotencyKeyInFlight, 409, respond.CodeConflict},
		{"entry: not an item of Estoque", "POST entries", inventory.ErrNotStockItem, 400, respond.CodeInvalid},
		{"entry: unknown catalog item", "POST entries", shared.ErrNotFound, 404, respond.CodeNotFound},
		{"movements: unknown stock item", "GET stock/{stockItemId}/movements", inventory.ErrStockItemNotFound, 404, respond.CodeNotFound},
		{"adjust: someone saved first", "POST stock/{stockItemId}/adjustments", shared.ErrVersionConflict, 409, respond.CodeVersionConflict},
		{"adjust: below what is reserved", "POST stock/{stockItemId}/adjustments",
			shared.NewValidationError(shared.FieldError{Field: "onHand", Message: "A quantidade não pode ficar abaixo do reservado (2)."}), 400, respond.CodeInvalid},
		{"minimum: someone saved first", "PUT stock/{stockItemId}/minimum", shared.ErrVersionConflict, 409, respond.CodeVersionConflict},
		{"count: an item moved", "POST counts", &appinventory.StockMoved{IDs: []shared.StockItemID{stStockItem}}, 409, respond.CodeStockMoved},
		{"count: not enough", "POST counts", inventory.ErrNotEnoughStock, 409, respond.CodeNotEnoughStock},
		{"today: the store is down", "GET today", shared.ErrUnavailable, 503, respond.CodeNotReady},
	}
	ops := map[string]stOp{}
	for _, op := range stOps() {
		_, p, _ := strings.Cut(op.pattern, " ")
		p, _, _ = strings.Cut(strings.TrimPrefix(p, "/api/v1/admin/inventory/"), "?")
		ops[op.method()+" "+p] = op
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			op, ok := ops[tt.op]
			if !ok {
				t.Fatalf("no operation %q", tt.op)
			}
			f := newInFixture(t)
			f.uc.err = tt.err
			rec := f.call(t, op.method(), op.path(), op.body)
			if rec.Code != tt.wantStatus || code(t, rec) != tt.wantCode {
				t.Errorf("answer %d %s, want %d %s", rec.Code, rec.Body.String(), tt.wantStatus, tt.wantCode)
			}
		})
	}
}

// A refused Contagem names the items de estoque that moved.
func TestInventory_StockMovedNamesTheItems(t *testing.T) {
	t.Parallel()

	f := newInFixture(t)
	f.uc.err = &appinventory.StockMoved{IDs: []shared.StockItemID{stStockItem, stStock2}}
	rec := f.call(t, "POST", "/api/v1/admin/inventory/counts", stCount)
	var p respond.Problem
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
		t.Fatal(err)
	}
	if rec.Code != 409 || len(p.References) != 2 || p.References[0].ID != stStockItem.String() || p.References[1].ID != stStock2.String() {
		t.Errorf("answer %d %+v, want 409 with the two stock items", rec.Code, p.References)
	}
}

// An entry and a count need an Idempotency-Key: without one the use case
// answers 400 idempotency_key_required, and a key that is not 1 to 128
// printable characters is 400 invalid before any use case runs.
func TestInventory_IdempotencyKey(t *testing.T) {
	t.Parallel()

	for _, op := range []stOp{stOps()[2], stOps()[5]} {
		t.Run(op.pattern, func(t *testing.T) {
			t.Parallel()

			f := newInFixture(t)
			rec := serveWith(t, inventoryRoutes(f.h), puRequest{caller: staffIn(t, shared.RoleOwner), method: op.method(), path: op.path(), body: op.body})
			if rec.Code != 400 || code(t, rec) != respond.CodeIdempotencyKeyMissing || f.uc.calls != 1 {
				t.Errorf("without a key: answer %d %s after %d calls, want 400 idempotency_key_required from the use case", rec.Code, rec.Body.String(), f.uc.calls)
			}

			f = newInFixture(t)
			rec = serveWith(t, inventoryRoutes(f.h), puRequest{
				caller: staffIn(t, shared.RoleOwner), method: op.method(), path: op.path(), body: op.body, headers: map[string]string{"Idempotency-Key": "has space"},
			})
			if rec.Code != 400 || code(t, rec) != respond.CodeInvalid || f.uc.calls != 0 {
				t.Errorf("with a bad key: answer %d %s after %d calls, want 400 invalid and none", rec.Code, rec.Body.String(), f.uc.calls)
			}

			f = newInFixture(t)
			if rec := f.call(t, op.method(), op.path(), op.body); rec.Code != op.status {
				t.Fatalf("with a key: answer %d %s", rec.Code, rec.Body.String())
			}
			var key string
			switch in := f.uc.got.(type) {
			case appinventory.EntryInput:
				key = in.Idempotency.Key
			case appinventory.CountInput:
				key = in.Idempotency.Key
			}
			if key != "key-1" {
				t.Errorf("the use case got key %q, want key-1", key)
			}
		})
	}
}

// The role without inventory:adjust is told 403 before it is told about the
// missing header, so a role that may not call never learns the header.
func TestInventory_MissingKeyAfterThePermission(t *testing.T) {
	t.Parallel()

	f := newInFixture(t)
	rec := serveWith(t, inventoryRoutes(f.h), puRequest{caller: staffIn(t, shared.RoleViewer), method: "POST", path: "/api/v1/admin/inventory/entries", body: stEntry})
	if rec.Code != 403 {
		t.Errorf("answer %d %s, want 403 before the key is checked", rec.Code, rec.Body.String())
	}
}

func TestInventory_RefusesBadBodies(t *testing.T) {
	t.Parallel()

	const base = "/api/v1/admin/inventory"
	item, choice, stock := ctItem.String(), stChoice.String(), stStockItem.String()
	tests := []struct {
		name, method, path, body string
		wantField                string
	}{
		{"entry without an item", "POST", base + "/entries", `{"choiceIds":[],"quantity":1}`, "catalogItemId"},
		{"entry with a bad item id", "POST", base + "/entries", `{"catalogItemId":"x","choiceIds":[],"quantity":1}`, "catalogItemId"},
		{"entry without choiceIds", "POST", base + "/entries", fmt.Sprintf(`{"catalogItemId":%q,"quantity":1}`, item), "choiceIds"},
		{"entry with a bad choice id", "POST", base + "/entries", fmt.Sprintf(`{"catalogItemId":%q,"choiceIds":["x"],"quantity":1}`, item), "choiceIds[0]"},
		{"entry without a quantity", "POST", base + "/entries", fmt.Sprintf(`{"catalogItemId":%q,"choiceIds":[%q]}`, item, choice), "quantity"},
		{"adjustment without a quantity", "POST", base + "/stock/" + stock + "/adjustments", `{"reason":"loss","version":1}`, "onHand"},
		{"adjustment without a reason", "POST", base + "/stock/" + stock + "/adjustments", `{"onHand":1,"version":1}`, "reason"},
		{"adjustment without a version", "POST", base + "/stock/" + stock + "/adjustments", `{"onHand":1,"reason":"loss"}`, "version"},
		{"minimum without the key", "PUT", base + "/stock/" + stock + "/minimum", `{"version":1}`, "minQuantity"},
		{"minimum with version zero", "PUT", base + "/stock/" + stock + "/minimum", `{"minQuantity":1,"version":0}`, "version"},
		{"count without lines", "POST", base + "/counts", `{}`, "lines"},
		{"count row without an item", "POST", base + "/counts", `{"lines":[{"counted":1,"version":1}]}`, "lines[0].stockItemId"},
		{"count row without a quantity", "POST", base + "/counts", fmt.Sprintf(`{"lines":[{"stockItemId":%q,"version":1}]}`, stock), "lines[0].counted"},
		{"count row without a version", "POST", base + "/counts", fmt.Sprintf(`{"lines":[{"stockItemId":%q,"counted":1}]}`, stock), "lines[0].version"},
		{"low is not a flag", "GET", base + "/stock?low=maybe", "", "low"},
		{"search too long", "GET", base + "/stock?q=" + strings.Repeat("a", 101), "", "q"},
		{"limit is not a number", "GET", base + "/stock/" + stock + "/movements?limit=x", "", "limit"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			f := newInFixture(t)
			rec := f.call(t, tt.method, tt.path, tt.body)
			if rec.Code != 400 || code(t, rec) != respond.CodeInvalid || f.uc.calls != 0 {
				t.Fatalf("answer %d %s after %d use-case calls, want 400 invalid and none", rec.Code, rec.Body.String(), f.uc.calls)
			}
			var p respond.Problem
			if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
				t.Fatal(err)
			}
			if len(p.Errors) == 0 || p.Errors[0].Field != tt.wantField {
				t.Errorf("errors = %+v, want the field %q first", p.Errors, tt.wantField)
			}
		})
	}
}

func TestInventory_PassesTheInputsOn(t *testing.T) {
	t.Parallel()

	t.Run("list filter", func(t *testing.T) {
		t.Parallel()
		f := newInFixture(t)
		f.call(t, "GET", "/api/v1/admin/inventory/stock?q=capa&low=true", "")
		if in := f.uc.got.(appinventory.StockFilter); in.Query != "capa" || !in.LowOnly {
			t.Errorf("filter = %+v", in)
		}
	})
	t.Run("entry", func(t *testing.T) {
		t.Parallel()
		f := newInFixture(t)
		f.call(t, "POST", "/api/v1/admin/inventory/entries", stEntry)
		in := f.uc.got.(appinventory.EntryInput)
		if in.Item != ctItem || len(in.Choices) != 1 || in.Choices[0] != stChoice || in.Quantity != 3 || in.Note != "Contagem da loja" {
			t.Errorf("input = %+v", in)
		}
	})
	t.Run("adjustment", func(t *testing.T) {
		t.Parallel()
		f := newInFixture(t)
		op := stOps()[3]
		f.call(t, op.method(), op.path(), op.body)
		in := f.uc.got.(appinventory.AdjustInput)
		if in.ID != stStockItem || in.NewOnHand != 4 || in.Reason != inventory.ReasonLoss || in.Note != "Caiu" || in.Version != 3 {
			t.Errorf("input = %+v", in)
		}
	})
	t.Run("minimum, a value and null", func(t *testing.T) {
		t.Parallel()
		f := newInFixture(t)
		op := stOps()[4]
		f.call(t, op.method(), op.path(), op.body)
		if in := f.uc.got.(appinventory.MinimumInput); in.ID != stStockItem || in.Minimum == nil || *in.Minimum != 2 || in.Version != 3 {
			t.Errorf("input = %+v", in)
		}
		f.call(t, op.method(), op.path(), `{"minQuantity":null,"version":3}`)
		if in := f.uc.got.(appinventory.MinimumInput); in.Minimum != nil {
			t.Errorf("a null minimum became %d", *in.Minimum)
		}
	})
	t.Run("count", func(t *testing.T) {
		t.Parallel()
		f := newInFixture(t)
		f.call(t, "POST", "/api/v1/admin/inventory/counts", stCount)
		in := f.uc.got.(appinventory.CountInput)
		if len(in.Lines) != 1 || in.Lines[0].StockItem != stStockItem || in.Lines[0].Counted != 4 || in.Lines[0].Version != 3 {
			t.Errorf("input = %+v", in)
		}
	})
}

// The answers carry the fields the contract names, and a stock item with no
// minimum writes null, not a missing key.
func TestInventory_AnswersTheContractFields(t *testing.T) {
	t.Parallel()

	f := newInFixture(t)
	rec := f.call(t, "GET", "/api/v1/admin/inventory/stock", "")
	var list struct {
		Items  []map[string]any `json:"items"`
		Review []struct {
			StockItem map[string]any `json:"stockItem"`
			Reason    string         `json:"reason"`
		} `json:"review"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Items) != 1 || list.Items[0]["minQuantity"] != float64(2) || list.Items[0]["available"] != float64(4) {
		t.Errorf("items = %+v", list.Items)
	}
	if len(list.Review) != 1 || list.Review[0].Reason != "archived" {
		t.Errorf("review = %+v", list.Review)
	}
	if v, ok := list.Review[0].StockItem["minQuantity"]; !ok || v != nil {
		t.Errorf("an item with no minimum wrote %v (present %v), want null", v, ok)
	}

	rec = f.call(t, "GET", stPaths.Replace("/api/v1/admin/inventory/stock/{stockItemId}/movements"), "")
	var page struct {
		Items      []map[string]any `json:"items"`
		NextCursor string           `json:"nextCursor"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 2 || page.NextCursor != "next" || page.Items[0]["by"] == nil || page.Items[1]["by"] != nil {
		t.Errorf("page = %+v: the system's movement has no actor", page)
	}
}
