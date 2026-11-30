package handler_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/handler"
	"github.com/bergsantana/encomendo/backend/internal/adapter/http/handler/dto"
	appaudit "github.com/bergsantana/encomendo/backend/internal/app/audit"
	auditfake "github.com/bergsantana/encomendo/backend/internal/app/audit/fake"
	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	sharedfake "github.com/bergsantana/encomendo/backend/internal/app/shared/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/audit"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/testkit"
)

// The cost amounts the visibility tests seed. Each is distinctive, so any
// place one shows up in an Admin's JSON is found by a plain substring search.
var costAmounts = []int{777123, 888456, 999001, 555777}

const (
	visXact  = 918_273_000
	visRow   = 5_550_100
	visItem  = "0190a7a0-0000-7000-8000-0000000000a1"
	visLine  = "0190a7a0-0000-7000-8000-0000000000b1"
	visOrder = "0190a7a0-0000-7000-8000-000000000001"
)

// auditRig is the real app/audit over fakes, behind the real handler.
type auditRig struct {
	t      *testing.T
	h      *handler.Audit
	rows   *auditfake.Rows
	tenant shared.TenantID
	ana    shared.UserID
	next   int64
}

func newAuditRig(t *testing.T) *auditRig {
	t.Helper()
	rig := &auditRig{
		t: t, rows: auditfake.NewRows(), tenant: shared.TenantID(testkit.NextID()), ana: shared.UserID(testkit.NextID()), next: visRow,
	}
	svc, err := appaudit.NewService(
		rig.rows, auditfake.NewNames(map[shared.UserID]string{rig.ana: "Ana Souza"}), auditfake.NewLabels(nil),
		auditfake.NewZone(time.UTC), sharedfake.NewTxManager(), sharedfake.NewClock(auditAt), bytes.Repeat([]byte{7}, appaudit.MinKeyLength))
	if err != nil {
		t.Fatal(err)
	}
	rig.h = auditHandler(t, svc)
	return rig
}

func rowData(t *testing.T, kv ...any) audit.RowData {
	t.Helper()
	out := audit.RowData{}
	for i := 0; i+1 < len(kv); i += 2 {
		b, err := json.Marshal(kv[i+1])
		if err != nil {
			t.Fatal(err)
		}
		out[kv[i].(string)] = b
	}
	return out
}

// add stores one row of the rig's store, as the member ana unless kind says
// otherwise.
func (g *auditRig) add(xact uint64, minutesAgo int, kind audit.ActorKind, table string, action audit.RowAction, old, new audit.RowData) {
	g.next++
	r := audit.Row{
		Tenant: g.tenant, ID: g.next, Xact: visXact + xact, At: auditAt.Add(-time.Duration(minutesAgo) * time.Minute),
		Table: table, Action: action, ActorKind: kind, Old: old, New: new,
	}
	if kind == audit.ActorMember {
		r.Actor = g.ana
	}
	g.rows.Add(r)
}

// seedCosts adds one transaction per cost table, plus a rename and a
// purchase line change that carry a cost beside what a reader may see.
func (g *auditRig) seedCosts() {
	t := g.t
	g.add(1, 10, audit.ActorMember, "items", audit.RowUpdate,
		rowData(t, "id", visItem, "name", "Banco", "currency", "BRL"), rowData(t, "id", visItem, "name", "Banco de couro", "currency", "BRL"))
	g.add(2, 9, audit.ActorMember, "item_costs", audit.RowUpdate,
		rowData(t, "item_id", visItem, "cost_cents", 1000, "currency", "BRL"),
		rowData(t, "item_id", visItem, "cost_cents", costAmounts[0], "currency", "BRL"))
	g.add(3, 8, audit.ActorMember, "supplier_items", audit.RowUpdate,
		rowData(t, "item_id", visItem, "role", "main", "lead_days", 5, "cost_cents", 1000, "currency", "BRL"),
		rowData(t, "item_id", visItem, "role", "main", "lead_days", 5, "cost_cents", costAmounts[1], "currency", "BRL"))
	g.add(4, 7, audit.ActorMember, "purchase_line_costs", audit.RowUpdate,
		rowData(t, "line_id", visLine, "cost_cents", 1000, "paid_cost_cents", nil, "currency", "BRL"),
		rowData(t, "line_id", visLine, "cost_cents", 1000, "paid_cost_cents", costAmounts[2], "currency", "BRL"))
	// One write that changes a line's status and its price paid together.
	g.add(5, 6, audit.ActorMember, "purchase_lines", audit.RowUpdate,
		rowData(t, "id", visLine, "name", "Banco", "quantity", 2, "status", "to_buy"),
		rowData(t, "id", visLine, "name", "Banco", "quantity", 2, "status", "sent"))
	g.add(5, 6, audit.ActorMember, "purchase_line_costs", audit.RowUpdate,
		rowData(t, "line_id", visLine, "cost_cents", 1000, "paid_cost_cents", costAmounts[2], "currency", "BRL"),
		rowData(t, "line_id", visLine, "cost_cents", costAmounts[3], "paid_cost_cents", costAmounts[3], "currency", "BRL"))
}

// list answers GET /api/v1/admin/audit for a caller of role, checking the
// answer against the contract, and returns the whole body.
func (g *auditRig) list(role shared.Role, query string) string {
	g.t.Helper()
	r := httptest.NewRequest(http.MethodGet, "/api/v1/admin/audit"+query, nil)
	r = r.WithContext(authz.WithPrincipal(r.Context(), testkit.Staff(g.t, g.tenant, role)))
	rec := httptest.NewRecorder()
	g.h.List(rec, r)
	checkContract(g.t, r, rec)
	if rec.Code != http.StatusOK {
		g.t.Fatalf("%s: %d %s", role, rec.Code, rec.Body.String())
	}
	return rec.Body.String()
}

// The Admin's whole JSON is scanned, not only the field names: no seeded
// cost amount appears anywhere, in a part, a label or a from or to. The
// owner's answer has them all (ADR 0025, ADR 0034).
func TestAuditDTO_AdminHasNoCostFields(t *testing.T) {
	t.Parallel()

	rig := newAuditRig(t)
	rig.seedCosts()

	admin := rig.list(shared.RoleAdmin, "")
	for _, amount := range costAmounts {
		if strings.Contains(admin, strconv.Itoa(amount)) {
			t.Errorf("the Admin's JSON holds the cost %d: %s", amount, admin)
		}
	}
	for _, word := range []string{"cost", "Custo", "Preço pago", "paid_cost_cents", "item_costs", "purchase_line_costs"} {
		if strings.Contains(admin, word) {
			t.Errorf("the Admin's JSON holds %q: %s", word, admin)
		}
	}
	// What the Admin may read is still there: the rename, and the status
	// change of the write that also carried a price paid.
	for _, want := range []string{"Banco de couro", `"status"`} {
		if !strings.Contains(admin, want) {
			t.Errorf("the Admin's JSON lacks %q: %s", want, admin)
		}
	}
	var page struct {
		Items []struct {
			Subject struct{ Kind string } `json:"subject"`
		} `json:"items"`
	}
	if err := json.Unmarshal([]byte(admin), &page); err != nil {
		t.Fatal(err)
	}
	// Three entries are left: the rename, and the line's status change. The
	// cost-only writes are not entries at all.
	if len(page.Items) != 2 {
		t.Errorf("the Admin sees %d entries, want 2 (rename, line status): %s", len(page.Items), admin)
	}

	owner := rig.list(shared.RoleOwner, "")
	for _, amount := range costAmounts {
		if !strings.Contains(owner, strconv.Itoa(amount)) {
			t.Errorf("the owner's JSON lacks the cost %d: %s", amount, owner)
		}
	}
	for _, want := range []string{"Custo", "Preço pago"} {
		if !strings.Contains(owner, want) {
			t.Errorf("the owner's JSON lacks the label %q", want)
		}
	}
}

// Nothing of the store's plumbing reaches the page: no hash, store id,
// version or row id in a change, and no transaction or row number in clear
// in an entry id or the cursor (ADR 0034).
func TestAuditDTO_NeverShowsHashesOrIds(t *testing.T) {
	t.Parallel()

	rig := newAuditRig(t)
	for i := uint64(1); i <= 3; i++ {
		rig.add(i, int(i), audit.ActorMember, "items", audit.RowUpdate,
			rowData(t, "id", visItem, "name", "Banco", "version", 424242, "tenant_id", "tenant-secret-xyz", "tracking_token_hash", "hash-secret-abc", "currency", "BRL"),
			rowData(t, "id", visItem, "name", "Banco "+strconv.Itoa(int(i)), "version", 424243, "tenant_id", "tenant-secret-xyz", "tracking_token_hash", "hash-secret-def", "currency", "BRL"))
	}

	first := rig.list(shared.RoleOwner, "?limit=1")
	var page struct {
		Items []struct {
			ID string `json:"id"`
		} `json:"items"`
		NextCursor string `json:"nextCursor"`
	}
	if err := json.Unmarshal([]byte(first), &page); err != nil {
		t.Fatal(err)
	}
	if page.NextCursor == "" || len(page.Items) == 0 {
		t.Fatalf("page = %s, want entries and a cursor", first)
	}
	whole := first + rig.list(shared.RoleOwner, "?limit=1&cursor="+page.NextCursor)
	for _, leak := range []string{
		"_hash", "hash-secret", "tenant_id", "tenant-secret", `"version"`, "424242", "424243",
		"918273", strconv.Itoa(visRow + 1), strconv.Itoa(visRow + 2), "xact", `"row":` + strconv.Itoa(visRow),
	} {
		if strings.Contains(whole, leak) {
			t.Errorf("the page holds %q: %s", leak, whole)
		}
	}
	for _, opaque := range []string{page.NextCursor, page.Items[0].ID} {
		for _, num := range []string{"918273", "55501"} {
			if strings.Contains(opaque, num) {
				t.Errorf("%q holds the number %s in clear", opaque, num)
			}
		}
	}
}

// Only a staff member carries an id and a name. A client, store, system or
// anonymous actor is its kind alone, so a client account id, which spans
// stores, never reaches a store.
func TestAuditDTO_NonMemberActorsCarryTheirKindAlone(t *testing.T) {
	t.Parallel()

	rig := newAuditRig(t)
	kinds := []audit.ActorKind{audit.ActorClient, audit.ActorStore, audit.ActorSystem, audit.ActorAnonymous, audit.ActorMember}
	for i, k := range kinds {
		rig.add(uint64(i+1), i+1, k, "items", audit.RowUpdate,
			rowData(t, "id", visItem, "name", "Banco", "currency", "BRL"), rowData(t, "id", visItem, "name", "Banco "+string(k), "currency", "BRL"))
	}
	var page struct {
		Items []struct {
			Actor map[string]any `json:"actor"`
		} `json:"items"`
	}
	if err := json.Unmarshal([]byte(rig.list(shared.RoleOwner, "")), &page); err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, it := range page.Items {
		kind, _ := it.Actor["kind"].(string)
		seen[kind] = true
		if kind == "member" {
			if it.Actor["userId"] == nil || it.Actor["name"] != "Ana Souza" {
				t.Errorf("member actor = %v", it.Actor)
			}
			continue
		}
		if len(it.Actor) != 1 {
			t.Errorf("%s actor = %v, want its kind alone", kind, it.Actor)
		}
	}
	if len(seen) != len(kinds) {
		t.Errorf("actors seen = %v, want every kind", seen)
	}
}

// A member row whose user is gone is "Ex-membro" with a name and no id, and
// the page still validates against the contract.
func TestAuditDTO_FormerMemberHasANameAndNoID(t *testing.T) {
	t.Parallel()

	rig := newAuditRig(t)
	rig.rows.Add(audit.Row{
		Tenant: rig.tenant, ID: visRow + 1, Xact: visXact + 1, At: auditAt, Table: "items", Action: audit.RowUpdate, ActorKind: audit.ActorMember,
		Old: rowData(t, "id", visItem, "name", "Banco", "currency", "BRL"), New: rowData(t, "id", visItem, "name", "Banco 2", "currency", "BRL"),
	})
	var page struct {
		Items []struct {
			Actor map[string]any `json:"actor"`
		} `json:"items"`
	}
	if err := json.Unmarshal([]byte(rig.list(shared.RoleOwner, "")), &page); err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 1 || len(page.Items[0].Actor) != 2 || page.Items[0].Actor["name"] != "Ex-membro" {
		t.Errorf("actor = %v, want kind member and name Ex-membro only", page.Items)
	}
}

// A client_deleted history entry of an order carries its kind, its time and
// a null by, and nothing of the account (ADR 0034).
func TestHistoryEntry_ClientDeletedCarriesNothingOfTheAccount(t *testing.T) {
	t.Parallel()

	b, err := json.Marshal(dto.NewHistoryEntry(apporder.HistoryView{Kind: order.HistoryKind("client_deleted"), At: auditAt}))
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got["kind"] != "client_deleted" || got["at"] != "2026-12-01T15:00:00Z" || got["by"] != nil {
		t.Errorf("entry = %s, want only kind, at and by null", b)
	}
	if _, has := got["by"]; !has {
		t.Errorf("entry = %s, want by present and null", b)
	}
}
