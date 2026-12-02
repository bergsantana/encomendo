package audit_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	appaudit "github.com/bergsantana/encomendo/backend/internal/app/audit"
	"github.com/bergsantana/encomendo/backend/internal/app/audit/fake"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	sharedfake "github.com/bergsantana/encomendo/backend/internal/app/shared/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/audit"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/testkit"
)

// Distinctive counters, so a test can tell one that leaked into a view.
const (
	xactBase = 918_273_000
	rowBase  = 5_550_100
)

var (
	now = time.Date(2026, 12, 1, 15, 0, 0, 0, time.UTC)
	key = bytes.Repeat([]byte{7}, appaudit.MinKeyLength)
)

type harness struct {
	svc        *appaudit.Service
	rows       *fake.Rows
	names      *fake.Names
	labels     *fake.Labels
	tx         *sharedfake.TxManager
	clock      *sharedfake.Clock
	tenant     shared.TenantID
	other      shared.TenantID
	ana, bruno shared.UserID
	nextRow    int64
	itemID     string
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	return newHarnessIn(t, "America/Sao_Paulo", key)
}

func newHarnessIn(t *testing.T, zone string, key []byte) *harness {
	t.Helper()
	loc, err := time.LoadLocation(zone)
	if err != nil {
		t.Fatal(err)
	}
	h := &harness{
		rows:    fake.NewRows(),
		tx:      sharedfake.NewTxManager(),
		clock:   sharedfake.NewClock(now),
		tenant:  shared.TenantID(testkit.NextID()),
		other:   shared.TenantID(testkit.NextID()),
		ana:     shared.UserID(testkit.NextID()),
		bruno:   shared.UserID(testkit.NextID()),
		nextRow: rowBase,
		itemID:  "0190a7a0-0000-7000-8000-0000000000a1",
	}
	h.names = fake.NewNames(map[shared.UserID]string{h.ana: "Ana Souza"})
	h.labels = fake.NewLabels(nil)
	h.svc, err = appaudit.NewService(h.rows, h.names, h.labels, fake.NewZone(loc), h.tx, h.clock, key)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func (h *harness) as(t *testing.T, role shared.Role) context.Context {
	t.Helper()
	return h.asIn(t, h.tenant, role)
}

func (h *harness) asIn(t *testing.T, tenant shared.TenantID, role shared.Role) context.Context {
	t.Helper()
	return authz.WithPrincipal(context.Background(), testkit.Staff(t, tenant, role))
}

func (h *harness) system(t *testing.T, tenant shared.TenantID) context.Context {
	t.Helper()
	p, err := shared.NewSystemPrincipal(tenant)
	if err != nil {
		t.Fatal(err)
	}
	return authz.WithPrincipal(context.Background(), p)
}

func data(t *testing.T, kv ...any) audit.RowData {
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

// row adds a member row of the harness's store, with the next row id.
func (h *harness) row(xact uint64, at time.Time, table string, action audit.RowAction, old, new audit.RowData) *audit.Row {
	h.nextRow++
	r := audit.Row{
		Tenant: h.tenant, ID: h.nextRow, Xact: xactBase + xact, At: at, Table: table, Action: action,
		Actor: h.ana, ActorKind: audit.ActorMember, Old: old, New: new,
	}
	h.rows.Add(r)
	return &r
}

// itemRename adds a one-row transaction that renames an item.
func (h *harness) itemRename(t *testing.T, xact uint64, at time.Time, name string) {
	t.Helper()
	h.row(xact, at, "items", audit.RowUpdate,
		data(t, "id", h.itemID, "name", "Banco", "currency", "BRL"),
		data(t, "id", h.itemID, "name", name, "currency", "BRL"))
}

// itemCost adds a row of item_costs, a table that holds only a cost.
func (h *harness) itemCost(t *testing.T, xact uint64, at time.Time, cents int) {
	t.Helper()
	h.row(xact, at, "item_costs", audit.RowUpdate,
		data(t, "item_id", h.itemID, "cost_cents", 1000, "currency", "BRL"),
		data(t, "item_id", h.itemID, "cost_cents", cents, "currency", "BRL"))
}

// supplierItemCost adds a supplier_items edit that changes only the cost:
// the table has a field a reader may see, so only Explain drops it.
func (h *harness) supplierItemCost(t *testing.T, xact uint64, at time.Time, cents int) {
	t.Helper()
	h.row(xact, at, "supplier_items", audit.RowUpdate,
		data(t, "item_id", h.itemID, "role", "main", "lead_days", 5, "cost_cents", 1000, "currency", "BRL"),
		data(t, "item_id", h.itemID, "role", "main", "lead_days", 5, "cost_cents", cents, "currency", "BRL"))
}

func (h *harness) freight(t *testing.T, xact uint64, at time.Time) {
	t.Helper()
	order := "0190a7a0-0000-7000-8000-000000000001"
	h.row(xact, at, "orders", audit.RowUpdate,
		data(t, "id", order, "number", 231, "freight_cents", 0, "currency", "BRL"),
		data(t, "id", order, "number", 231, "freight_cents", 2500, "currency", "BRL"))
}

func page(t *testing.T, cursor string, limit int) shared.PageRequest {
	t.Helper()
	p, err := shared.NewPageRequest(cursor, limit)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func at(minutesAgo int) time.Time { return now.Add(-time.Duration(minutesAgo) * time.Minute) }

func ptr[T any](v T) *T { return &v }

func mustList(ctx context.Context, t *testing.T, h *harness, f appaudit.Filter, p shared.PageRequest) shared.Page[appaudit.EntryView] {
	t.Helper()
	got, err := h.svc.List(ctx, f, p)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	return got
}

func jsonOf(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestNewService_NamesTheMissingPort(t *testing.T) {
	t.Parallel()
	rows, names, labels := fake.NewRows(), fake.NewNames(nil), fake.NewLabels(nil)
	zone, tx, clock := fake.NewZone(time.UTC), sharedfake.NewTxManager(), sharedfake.NewClock(now)
	for want, build := range map[string]func() error{
		"Rows":      func() error { _, err := appaudit.NewService(nil, names, labels, zone, tx, clock, key); return err },
		"Names":     func() error { _, err := appaudit.NewService(rows, nil, labels, zone, tx, clock, key); return err },
		"Labels":    func() error { _, err := appaudit.NewService(rows, names, nil, zone, tx, clock, key); return err },
		"StoreZone": func() error { _, err := appaudit.NewService(rows, names, labels, nil, tx, clock, key); return err },
		"Tx":        func() error { _, err := appaudit.NewService(rows, names, labels, zone, nil, clock, key); return err },
		"Clock":     func() error { _, err := appaudit.NewService(rows, names, labels, zone, tx, nil, key); return err },
		"key": func() error {
			_, err := appaudit.NewService(rows, names, labels, zone, tx, clock, key[:31])
			return err
		},
	} {
		if err := build(); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("missing %s: err = %v", want, err)
		}
	}
}

func TestDeriveKey_IsStableAndSeparatedFromTheSource(t *testing.T) {
	t.Parallel()
	a, err := appaudit.DeriveKey(key)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := appaudit.DeriveKey(key)
	if !bytes.Equal(a, b) || len(a) < appaudit.MinKeyLength || bytes.Equal(a, key) {
		t.Errorf("DeriveKey = %x from %x", a, key)
	}
	other, err := appaudit.DeriveKey(bytes.Repeat([]byte{8}, 32))
	if err != nil || bytes.Equal(a, other) {
		t.Errorf("two source keys derived the same audit key (%v)", err)
	}
}

func TestDeriveKey_RefusesAShortResetCodeKey(t *testing.T) {
	t.Parallel()
	for _, short := range [][]byte{nil, {}, bytes.Repeat([]byte{1}, appaudit.MinResetCodeKeyLength-1)} {
		if got, err := appaudit.DeriveKey(short); err == nil || got != nil {
			t.Errorf("DeriveKey(%d bytes) = %x, %v; want an error", len(short), got, err)
		}
	}
	if _, err := appaudit.DeriveKey(bytes.Repeat([]byte{1}, appaudit.MinResetCodeKeyLength)); err != nil {
		t.Errorf("a key of the minimum length: %v", err)
	}
}

func TestList_AMemberRowWithNoUserIsAFormerMemberWithoutAnID(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.rows.Add(audit.Row{
		Tenant: h.tenant, ID: 1, Xact: xactBase + 1, At: at(1), Table: "items", Action: audit.RowUpdate, ActorKind: audit.ActorMember,
		Old: data(t, "id", h.itemID, "name", "Banco", "currency", "BRL"),
		New: data(t, "id", h.itemID, "name", "Banco 2", "currency", "BRL"),
	})
	got := mustList(h.as(t, shared.RoleOwner), t, h, appaudit.Filter{}, page(t, "", 0))
	if len(got.Items) != 1 {
		t.Fatalf("page = %s", jsonOf(t, got))
	}
	if a := got.Items[0].Actor; a.UserID != nil || a.Name != appaudit.FormerMemberName || a.Kind != audit.ActorMember {
		t.Errorf("actor = %+v", a)
	}
	if strings.Contains(jsonOf(t, got), "userId") || strings.Contains(jsonOf(t, got), "0000-0000-0000") {
		t.Errorf("an all-zero id reached the page: %s", jsonOf(t, got))
	}
}

func TestList_RefusesWhoLacksAuditRead(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.itemRename(t, 1, at(1), "Banco de couro")
	for _, role := range []shared.Role{shared.RoleStaff, shared.RoleViewer} {
		if _, err := h.svc.List(h.as(t, role), appaudit.Filter{}, page(t, "", 0)); !errors.Is(err, shared.ErrForbidden) {
			t.Errorf("%s: err = %v, want forbidden", role, err)
		}
	}
	client, err := shared.NewClientPrincipal(shared.ClientAccountID(testkit.NextID()))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.svc.List(authz.WithPrincipal(context.Background(), client), appaudit.Filter{}, page(t, "", 0)); !errors.Is(err, shared.ErrForbidden) {
		t.Errorf("client: err = %v, want forbidden", err)
	}
	if _, err := h.svc.List(context.Background(), appaudit.Filter{}, page(t, "", 0)); !errors.Is(err, shared.ErrUnauthenticated) {
		t.Errorf("no caller: err = %v, want unauthenticated", err)
	}
	if got := len(h.rows.Filters()); got != 0 {
		t.Errorf("refused calls read the log %d times", got)
	}
	for _, role := range []shared.Role{shared.RoleOwner, shared.RoleAdmin} {
		if got := mustList(h.as(t, role), t, h, appaudit.Filter{}, page(t, "", 0)); len(got.Items) != 1 {
			t.Errorf("%s: %d entries, want 1", role, len(got.Items))
		}
	}
}

func TestList_CostsReachOnlyTheOwner(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	// One write renames the item and changes its cost; one changes costs only.
	h.itemRename(t, 1, at(3), "Banco de couro")
	h.itemCost(t, 1, at(3), 1500)
	h.itemCost(t, 2, at(2), 1800)
	h.supplierItemCost(t, 3, at(1), 1700)

	owner := mustList(h.as(t, shared.RoleOwner), t, h, appaudit.Filter{}, page(t, "", 0))
	if len(owner.Items) != 3 {
		t.Fatalf("owner entries = %d, want 3: %s", len(owner.Items), jsonOf(t, owner))
	}
	for _, want := range []string{"Custo de produção", "Custo"} {
		if !strings.Contains(jsonOf(t, owner), want) {
			t.Errorf("owner's page lacks %q", want)
		}
	}

	admin := mustList(h.as(t, shared.RoleAdmin), t, h, appaudit.Filter{}, page(t, "", 0))
	if len(admin.Items) != 1 {
		t.Fatalf("admin entries = %d, want only the rename: %s", len(admin.Items), jsonOf(t, admin))
	}
	// Opaque ids are random hex, so a cost such as "1800" may appear inside one
	// by chance; the scan reads the page with every id blanked out.
	adminPage := withoutIDs(jsonOf(t, admin))
	for _, f := range []string{"cost", "Custo", "1500", "1800", "1700"} {
		if strings.Contains(adminPage, f) {
			t.Errorf("admin's page holds %q: %s", f, adminPage)
		}
	}
	// The query itself leaves the cost-only tables out for the admin, so a
	// cost-only write neither fills the page nor shows the owner edited one.
	last := h.rows.Filters()[len(h.rows.Filters())-1]
	for _, table := range []string{"item_costs", "purchase_line_costs"} {
		if !contains(last.SkipTables, table) {
			t.Errorf("admin's filter does not skip %s: %v", table, last.SkipTables)
		}
	}
	if first := h.rows.Filters()[0]; len(first.SkipTables) != 0 {
		t.Errorf("owner's filter skips %v", first.SkipTables)
	}
}

// idValues matches every JSON "id" or "...Id" member with its string value.
var idValues = regexp.MustCompile(`"(id|[a-zA-Z]+Id)":"[^"]*"`)

// withoutIDs blanks the values of the id members of a JSON page, so a scan for
// a cost or a word cannot match a random id.
func withoutIDs(page string) string {
	return idValues.ReplaceAllString(page, `"$1":""`)
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

func TestList_OnlyTheCallersStoreAppears(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.itemRename(t, 1, at(1), "Banco de couro")
	h.rows.Add(audit.Row{
		Tenant: h.other, ID: 1, Xact: xactBase + 9, At: at(1), Table: "items", Action: audit.RowUpdate,
		Actor: h.ana, ActorKind: audit.ActorMember,
		Old: data(t, "id", "x", "name", "Segredo", "currency", "BRL"),
		New: data(t, "id", "x", "name", "Outro segredo", "currency", "BRL"),
	})
	got := mustList(h.as(t, shared.RoleOwner), t, h, appaudit.Filter{}, page(t, "", 0))
	if len(got.Items) != 1 || strings.Contains(jsonOf(t, got), "segredo") {
		t.Errorf("page = %s", jsonOf(t, got))
	}
	if f := h.rows.Filters()[0]; f.Tenant != h.tenant {
		t.Errorf("rows filtered on store %s, want %s", f.Tenant, h.tenant)
	}
}

func TestList_FiltersByAreaActorAndMember(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.itemRename(t, 1, at(5), "Banco de couro")
	h.freight(t, 2, at(4))
	h.rows.Add(audit.Row{
		Tenant: h.tenant, ID: 1, Xact: xactBase + 3, At: at(3), Table: "orders", Action: audit.RowUpdate, ActorKind: audit.ActorStore,
		Old: data(t, "id", "o1", "number", 7, "freight_cents", 0, "currency", "BRL"),
		New: data(t, "id", "o1", "number", 7, "freight_cents", 100, "currency", "BRL"),
	})
	h.rows.Add(audit.Row{
		Tenant: h.tenant, ID: 2, Xact: xactBase + 4, At: at(2), Table: "orders", Action: audit.RowUpdate, ActorKind: audit.ActorAnonymous,
		Old: data(t, "id", "o2", "number", 8, "freight_cents", 0, "currency", "BRL"),
		New: data(t, "id", "o2", "number", 8, "freight_cents", 200, "currency", "BRL"),
	})
	h.rows.Add(audit.Row{
		Tenant: h.tenant, ID: 3, Xact: xactBase + 5, At: at(1), Table: "items", Action: audit.RowUpdate,
		Actor: h.bruno, ActorKind: audit.ActorMember,
		Old: data(t, "id", h.itemID, "name", "Banco", "currency", "BRL"),
		New: data(t, "id", h.itemID, "name", "Banco 2", "currency", "BRL"),
	})
	owner := h.as(t, shared.RoleOwner)
	count := func(f appaudit.Filter) int { return len(mustList(owner, t, h, f, page(t, "", 0)).Items) }

	for name, tc := range map[string]struct {
		filter appaudit.Filter
		want   int
	}{
		"none lists everyone, anonymous too": {appaudit.Filter{}, 5},
		"area orders":                        {appaudit.Filter{Area: ptr(audit.AreaOrders)}, 3},
		"area catalogo":                      {appaudit.Filter{Area: ptr(audit.AreaCatalog)}, 2},
		"area with no entries":               {appaudit.Filter{Area: ptr(audit.AreaStock)}, 0},
		"kind member":                        {appaudit.Filter{ActorKind: ptr(audit.ActorMember)}, 3},
		"kind store":                         {appaudit.Filter{ActorKind: ptr(audit.ActorStore)}, 1},
		"one member":                         {appaudit.Filter{Member: &h.ana}, 2},
		"member implies kind member":         {appaudit.Filter{Member: &h.bruno}, 1},
		"member and kind member":             {appaudit.Filter{Member: &h.ana, ActorKind: ptr(audit.ActorMember)}, 2},
		"area and member":                    {appaudit.Filter{Area: ptr(audit.AreaOrders), Member: &h.ana}, 1},
	} {
		if got := count(tc.filter); got != tc.want {
			t.Errorf("%s: %d entries, want %d", name, got, tc.want)
		}
	}

	for name, f := range map[string]appaudit.Filter{
		"unknown area":             {Area: ptr(audit.Area("nada"))},
		"unknown kind":             {ActorKind: ptr(audit.ActorKind("robo"))},
		"anonymous is not a query": {ActorKind: ptr(audit.ActorAnonymous)},
		"member with other kind":   {Member: &h.ana, ActorKind: ptr(audit.ActorClient)},
		"to before from":           {From: ptr(testkit.Date(t, "2026-12-02")), To: ptr(testkit.Date(t, "2026-12-01"))},
	} {
		if _, err := h.svc.List(owner, f, page(t, "", 0)); !errors.Is(err, shared.ErrInvalid) {
			t.Errorf("%s: err = %v, want invalid", name, err)
		}
	}
}

// 02:00 UTC on the 2nd is 23:00 on the 1st in São Paulo (UTC-3) and in Manaus
// (UTC-4) it is 22:00 on the 1st.
func TestList_DatesAreCivilDatesInTheStoresZone(t *testing.T) {
	t.Parallel()
	late := time.Date(2026, 12, 2, 2, 0, 0, 0, time.UTC)
	for zone, tc := range map[string]struct {
		from, to string
		want     int
	}{
		"America/Sao_Paulo": {"2026-12-02", "", 0},
		"America/Manaus":    {"", "2026-12-01", 1},
	} {
		h := newHarnessIn(t, zone, key)
		h.itemRename(t, 1, late, "Banco de couro")
		f := appaudit.Filter{}
		if tc.from != "" {
			f.From = ptr(testkit.Date(t, tc.from))
		}
		if tc.to != "" {
			f.To = ptr(testkit.Date(t, tc.to))
		}
		if got := mustList(h.as(t, shared.RoleOwner), t, h, f, page(t, "", 0)); len(got.Items) != tc.want {
			t.Errorf("%s %+v: %d entries, want %d", zone, tc, len(got.Items), tc.want)
		}
	}

	h := newHarness(t)
	h.itemRename(t, 1, late, "Banco de couro")           // 1 Dec 23:00 in São Paulo
	h.itemRename(t, 2, late.Add(2*time.Hour), "Banco 2") // 2 Dec 01:00
	owner := h.as(t, shared.RoleOwner)
	day := func(s string) *shared.CivilDate { return ptr(testkit.Date(t, s)) }
	for name, tc := range map[string]struct {
		f    appaudit.Filter
		want int
	}{
		"to is included":      {appaudit.Filter{To: day("2026-12-01")}, 1},
		"from is included":    {appaudit.Filter{From: day("2026-12-02")}, 1},
		"one day":             {appaudit.Filter{From: day("2026-12-01"), To: day("2026-12-01")}, 1},
		"both days":           {appaudit.Filter{From: day("2026-12-01"), To: day("2026-12-02")}, 2},
		"before everything":   {appaudit.Filter{To: day("2026-11-30")}, 0},
		"from after the last": {appaudit.Filter{From: day("2026-12-03")}, 0},
	} {
		if got := mustList(owner, t, h, tc.f, page(t, "", 0)); len(got.Items) != tc.want {
			t.Errorf("%s: %d entries, want %d", name, len(got.Items), tc.want)
		}
	}
}

func TestList_PagesHoldWholeTransactionsAndTheCursorIsStable(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	// Five transactions, newest first x5..x1. Each rename writes two rows
	// (the item and a cost edit the owner sees) so a cut would show.
	for i := uint64(1); i <= 5; i++ {
		h.itemRename(t, i, at(int(10-i)), fmt.Sprintf("Banco %d", i))
		h.itemCost(t, i, at(int(10-i)), 1000+int(i))
	}
	owner := h.as(t, shared.RoleOwner)

	var ids []string
	cursor, pages := "", 0
	for {
		got := mustList(owner, t, h, appaudit.Filter{}, page(t, cursor, 2))
		pages++
		for _, e := range got.Items {
			if len(e.Changes) != 2 {
				t.Errorf("entry %s has %d changes, want the whole transaction (2)", e.ID, len(e.Changes))
			}
			ids = append(ids, e.ID)
		}
		if got.NextCursor == "" {
			break
		}
		cursor = got.NextCursor
		if pages > 5 {
			t.Fatal("pages never end")
		}
	}
	if pages != 3 || len(ids) != 5 {
		t.Fatalf("pages = %d, entries = %d, want 3 and 5", pages, len(ids))
	}
	seen := map[string]bool{}
	for _, id := range ids {
		if seen[id] || len(id) != 32 {
			t.Errorf("id %q repeats or is not 32 characters", id)
		}
		seen[id] = true
	}

	// One page of everything shows the same ids in the same order.
	all := mustList(owner, t, h, appaudit.Filter{}, page(t, "", 100))
	for i, e := range all.Items {
		if e.ID != ids[i] {
			t.Errorf("entry %d: id %s on one page, %s across pages", i, e.ID, ids[i])
		}
	}
	if all.NextCursor != "" {
		t.Errorf("the last page has cursor %q", all.NextCursor)
	}
	if again := mustList(owner, t, h, appaudit.Filter{}, page(t, "", 2)); again.NextCursor == "" ||
		again.NextCursor != mustList(owner, t, h, appaudit.Filter{}, page(t, "", 2)).NextCursor {
		t.Error("one position gave two cursors")
	}
}

func TestList_ATransactionOfTwoSubjectsIsNeverCut(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.itemRename(t, 1, at(1), "Banco de couro")
	h.freight(t, 1, at(1)) // the same write also touched an order
	h.itemRename(t, 2, at(2), "Banco 2")
	got := mustList(h.as(t, shared.RoleOwner), t, h, appaudit.Filter{}, page(t, "", 1))
	if len(got.Items) != 2 || got.NextCursor == "" {
		t.Fatalf("first page = %d entries, cursor %q; want both subjects of the newest write", len(got.Items), got.NextCursor)
	}
	rest := mustList(h.as(t, shared.RoleOwner), t, h, appaudit.Filter{}, page(t, got.NextCursor, 1))
	if len(rest.Items) != 1 || rest.NextCursor != "" {
		t.Errorf("second page = %d entries, cursor %q", len(rest.Items), rest.NextCursor)
	}
}

func TestList_APageSkipsWritesAReaderCannotSeeInsteadOfComingBackEmpty(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.itemRename(t, 1, at(60), "Banco de couro")
	for i := uint64(2); i <= 4; i++ { // three newer writes that change only a cost
		h.supplierItemCost(t, i, at(int(10-i)), 1000+int(i))
	}
	got := mustList(h.as(t, shared.RoleAdmin), t, h, appaudit.Filter{}, page(t, "", 1))
	if len(got.Items) != 1 || got.NextCursor != "" {
		t.Errorf("page = %s, cursor %q; want the rename in one call", jsonOf(t, got), got.NextCursor)
	}
}

func TestList_ALongRunOfInvisibleWritesIsBoundedAndResumes(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.itemRename(t, 1, at(500), "Banco de couro")
	for i := uint64(2); i <= 30; i++ {
		h.supplierItemCost(t, i, at(int(100-i)), 1000+int(i))
	}
	admin := h.as(t, shared.RoleAdmin)
	cursor := ""
	for calls := 0; calls < 5; calls++ {
		got := mustList(admin, t, h, appaudit.Filter{}, page(t, cursor, 1))
		if len(got.Items) == 1 {
			return
		}
		if got.NextCursor == "" {
			t.Fatal("the page was empty and gave no cursor, yet the rename was never reached")
		}
		cursor = got.NextCursor
	}
	t.Error("the rename was never reached")
}

func TestList_RefusesATamperedOrForeignCursor(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	for i := uint64(1); i <= 3; i++ {
		h.itemRename(t, i, at(int(10-i)), fmt.Sprintf("Banco %d", i))
	}
	owner := h.as(t, shared.RoleOwner)
	cursor := mustList(owner, t, h, appaudit.Filter{}, page(t, "", 1)).NextCursor
	if cursor == "" {
		t.Fatal("no cursor")
	}
	if _, err := h.svc.List(owner, appaudit.Filter{}, page(t, cursor, 1)); err != nil {
		t.Fatalf("the cursor itself: %v", err)
	}

	flipped := []byte(cursor)
	flipped[len(flipped)/2] ^= 1
	truncated := cursor[:len(cursor)-4]
	for name, bad := range map[string]string{
		"flipped bit": string(flipped),
		"truncated":   truncated,
		"not base64":  "!!!",
		"tiny":        "AAAA",
		"a number":    strconv.Itoa(xactBase + 2),
	} {
		if _, err := h.svc.List(owner, appaudit.Filter{}, page(t, bad, 1)); !errors.Is(err, shared.ErrInvalid) {
			t.Errorf("%s: err = %v, want invalid", name, err)
		}
	}

	// Another store's reader cannot use this store's cursor.
	otherOwner := h.asIn(t, h.other, shared.RoleOwner)
	if _, err := h.svc.List(otherOwner, appaudit.Filter{}, page(t, cursor, 1)); !errors.Is(err, shared.ErrInvalid) {
		t.Errorf("foreign store's cursor: err = %v, want invalid", err)
	}
	// Nor can a service with another key.
	elsewhere, err := appaudit.NewService(h.rows, h.names, h.labels, fake.NewZone(time.UTC), h.tx, h.clock, bytes.Repeat([]byte{9}, 32))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := elsewhere.List(owner, appaudit.Filter{}, page(t, cursor, 1)); !errors.Is(err, shared.ErrInvalid) {
		t.Errorf("another key's cursor: err = %v, want invalid", err)
	}
	// And entry ids differ between keys and between stores.
	a := mustList(owner, t, h, appaudit.Filter{}, page(t, "", 1)).Items[0].ID
	b, err := elsewhere.List(owner, appaudit.Filter{}, page(t, "", 1))
	if err != nil || b.Items[0].ID == a {
		t.Errorf("entry id %s under another key = %v (%v)", a, b.Items, err)
	}
}

func TestList_MemberNamesComeFromThePortAndFormerMembersAreNamed(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.itemRename(t, 1, at(2), "Banco de couro") // Ana
	h.rows.Add(audit.Row{
		Tenant: h.tenant, ID: 1, Xact: xactBase + 2, At: at(1), Table: "items", Action: audit.RowUpdate,
		Actor: h.bruno, ActorKind: audit.ActorMember,
		Old: data(t, "id", h.itemID, "name", "Banco", "currency", "BRL"),
		New: data(t, "id", h.itemID, "name", "Banco 2", "currency", "BRL"),
	})
	got := mustList(h.as(t, shared.RoleAdmin), t, h, appaudit.Filter{}, page(t, "", 0))
	byUser := map[shared.UserID]string{}
	for _, e := range got.Items {
		if e.Actor.Kind != audit.ActorMember || e.Actor.UserID == nil {
			t.Fatalf("actor = %+v", e.Actor)
		}
		byUser[*e.Actor.UserID] = e.Actor.Name
	}
	if byUser[h.ana] != "Ana Souza" || byUser[h.bruno] != "Ex-membro" {
		t.Errorf("names = %v", byUser)
	}
	if h.names.Calls() != 1 {
		t.Errorf("Names called %d times, want one batch", h.names.Calls())
	}
	// Members are read inside the reader's transaction.
	for _, s := range h.tx.Scopes() {
		if s.TenantID != h.tenant || s.UserID.IsZero() || s.System {
			t.Errorf("scope = %+v, want the reader's own staff scope", s)
		}
	}
}

func TestList_OnlyAMemberActorCarriesAnIDAndAName(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	stray := shared.UserID(testkit.NextID()) // a row of another kind must never leak an id
	for i, kind := range []audit.ActorKind{audit.ActorSystem, audit.ActorStore, audit.ActorClient, audit.ActorAnonymous} {
		h.rows.Add(audit.Row{
			Tenant: h.tenant, ID: int64(i + 1), Xact: xactBase + uint64(i) + 1, At: at(i + 1), Table: "items", Action: audit.RowUpdate,
			Actor: stray, ActorKind: kind,
			Old: data(t, "id", h.itemID, "name", "Banco", "currency", "BRL"),
			New: data(t, "id", h.itemID, "name", "Banco 2", "currency", "BRL"),
		})
	}
	got := mustList(h.as(t, shared.RoleOwner), t, h, appaudit.Filter{}, page(t, "", 0))
	if len(got.Items) != 4 {
		t.Fatalf("entries = %d, want 4", len(got.Items))
	}
	var generic []map[string]any
	if err := json.Unmarshal([]byte(jsonOf(t, got.Items)), &generic); err != nil {
		t.Fatal(err)
	}
	for _, e := range generic {
		actor := e["actor"].(map[string]any)
		if len(actor) != 1 || actor["kind"] == "member" || actor["kind"] == "" {
			t.Errorf("actor = %v, want its kind alone", actor)
		}
	}
	if strings.Contains(jsonOf(t, got), stray.String()) {
		t.Error("a user id of a non-member row reached the page")
	}
	if h.names.Calls() != 0 {
		t.Errorf("Names called %d times for a page with no member", h.names.Calls())
	}
}

func TestList_LabelsAreLookedUpForSubjectsWithoutOne(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	stockA, stockB := "0190a7a0-0000-7000-8000-0000000000b1", "0190a7a0-0000-7000-8000-0000000000b2"
	for i, id := range []string{stockA, stockB} {
		h.row(uint64(i)+1, at(10-i), "stock_items", audit.RowUpdate,
			data(t, "id", id, "min_quantity", 1),
			data(t, "id", id, "min_quantity", 4))
	}
	h.itemRename(t, 3, at(5), "Banco de couro") // its row carries the label
	h.row(4, at(4), "tenant_settings", audit.RowUpdate, data(t, "deposit_percent", 30), data(t, "deposit_percent", 40))
	h.labels = fake.NewLabels(map[audit.Subject]string{{Kind: audit.SubjectStockItem, ID: stockA}: "Banco de couro (Preto)"})
	svc, err := appaudit.NewService(h.rows, h.names, h.labels, fake.NewZone(time.UTC), h.tx, h.clock, key)
	if err != nil {
		t.Fatal(err)
	}
	got, err := svc.List(h.as(t, shared.RoleAdmin), appaudit.Filter{}, page(t, "", 0))
	if err != nil {
		t.Fatal(err)
	}
	labels := map[string]string{}
	for _, e := range got.Items {
		labels[e.Subject.ID] = e.Subject.Label
	}
	if labels[stockA] != "Banco de couro (Preto)" {
		t.Errorf("looked-up label = %q", labels[stockA])
	}
	if labels[stockB] != "" {
		t.Errorf("a subject the reader may not read has label %q, want none", labels[stockB])
	}
	if labels[h.itemID] != "Banco 2" && labels[h.itemID] != "Banco de couro" {
		t.Errorf("a label from the row = %q", labels[h.itemID])
	}
	asked := h.labels.Asked()
	if len(asked) != 1 || len(asked[0]) != 2 {
		t.Fatalf("Labels asked %v, want one call for the two stock items only", asked)
	}
	for _, s := range asked[0] {
		if s.Label != "" || s.Kind != audit.SubjectStockItem {
			t.Errorf("asked for %+v", s)
		}
	}
}

func TestList_NoViewLeaksTheClustersCounters(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.itemRename(t, 1, at(2), "Banco de couro")
	h.itemCost(t, 1, at(2), 1500)
	h.freight(t, 2, at(1))
	got := mustList(h.as(t, shared.RoleOwner), t, h, appaudit.Filter{}, page(t, "", 0))
	if got.NextCursor != "" || len(got.Items) != 2 {
		t.Fatalf("page = %s", jsonOf(t, got))
	}
	var generic []any
	if err := json.Unmarshal([]byte(jsonOf(t, got.Items)), &generic); err != nil {
		t.Fatal(err)
	}
	forbidden := map[string]bool{}
	for i := int64(0); i < 40; i++ {
		forbidden[strconv.FormatInt(xactBase+i, 10)] = true
		forbidden[strconv.FormatInt(rowBase+i, 10)] = true
	}
	var walk func(path string, v any)
	walk = func(path string, v any) {
		switch v := v.(type) {
		case map[string]any:
			for k, child := range v {
				switch strings.ToLower(k) {
				case "xact", "firstrow", "table", "tenant", "rowid":
					t.Errorf("%s has the key %q", path, k)
				}
				walk(path+"."+k, child)
			}
		case []any:
			for i, child := range v {
				walk(fmt.Sprintf("%s[%d]", path, i), child)
			}
		case float64:
			if forbidden[strconv.FormatFloat(v, 'f', -1, 64)] {
				t.Errorf("%s = %v is a transaction or row id", path, v)
			}
		case string:
			if forbidden[v] {
				t.Errorf("%s = %q is a transaction or row id", path, v)
			}
		}
	}
	walk("$", generic)
	for _, e := range got.Items {
		if len(e.ID) != 32 {
			t.Errorf("entry id %q is not 32 characters", e.ID)
		}
		if e.At != at(1) && e.At != at(2) {
			t.Errorf("entry time %s", e.At)
		}
	}
}

func TestList_ChangesKeepTheirShape(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.row(1, at(1), "orders", audit.RowInsert, nil,
		data(t, "id", "0190a7a0-0000-7000-8000-000000000001", "number", 231, "freight_cents", 2500, "currency", "BRL"))
	got := mustList(h.as(t, shared.RoleAdmin), t, h, appaudit.Filter{}, page(t, "", 0))
	if len(got.Items) != 1 {
		t.Fatalf("page = %s", jsonOf(t, got))
	}
	e := got.Items[0]
	if e.Action != audit.ActionCreated || e.Area != audit.AreaOrders || e.Subject.Label != "P-0231" || e.Subject.Kind != audit.SubjectOrder {
		t.Errorf("entry = %+v", e)
	}
	c := e.Changes[0]
	if c.Row != audit.RowInsert || c.From != nil || string(c.To) != "2500" || c.Currency != "BRL" || c.Kind != audit.KindMoney {
		t.Errorf("change = %+v", c)
	}
	if strings.Contains(jsonOf(t, c), `"from"`) {
		t.Errorf("an insert's change has a from: %s", jsonOf(t, c))
	}
}

func TestPurge_NeedsASystemScopeAndPassesTheTwelveMonthCutoff(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.itemRename(t, 1, now.AddDate(0, -13, 0), "velho")
	h.itemRename(t, 2, now.AddDate(0, -12, 1), "quase")
	h.itemRename(t, 3, at(1), "novo")
	h.rows.Add(audit.Row{Tenant: h.other, ID: 1, Xact: xactBase + 9, At: now.AddDate(-2, 0, 0), Table: "items", Action: audit.RowUpdate, ActorKind: audit.ActorSystem})

	for name, ctx := range map[string]context.Context{
		"owner":     h.as(t, shared.RoleOwner),
		"admin":     h.as(t, shared.RoleAdmin),
		"no caller": context.Background(),
	} {
		if _, err := h.svc.Purge(ctx); err == nil {
			t.Errorf("%s: Purge succeeded", name)
		}
	}
	client, err := shared.NewClientPrincipal(shared.ClientAccountID(testkit.NextID()))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.svc.Purge(authz.WithPrincipal(context.Background(), client)); !errors.Is(err, shared.ErrForbidden) {
		t.Errorf("client: err = %v, want forbidden", err)
	}
	if _, err := h.svc.Purge(h.as(t, shared.RoleOwner)); !errors.Is(err, authz.ErrNotSystem) {
		t.Errorf("owner: err = %v, want ErrNotSystem", err)
	}
	if got := len(h.rows.PurgeCutoffs()); got != 0 {
		t.Fatalf("refused calls purged %d times", got)
	}

	n, err := h.svc.Purge(h.system(t, h.tenant))
	if err != nil || n != 1 {
		t.Fatalf("Purge = %d, %v; want 1", n, err)
	}
	if cutoffs := h.rows.PurgeCutoffs(); len(cutoffs) != 1 || !cutoffs[0].Equal(now.AddDate(0, -12, 0)) {
		t.Errorf("cutoffs = %v, want %s", cutoffs, now.AddDate(0, -12, 0))
	}
	if h.rows.Len() != 3 { // two of this store, one of the other, which stays
		t.Errorf("%d rows left, want 3", h.rows.Len())
	}
	if scopes := h.tx.Scopes(); !scopes[len(scopes)-1].System || scopes[len(scopes)-1].TenantID != h.tenant {
		t.Errorf("purge scope = %+v", scopes[len(scopes)-1])
	}
	if n, err := h.svc.Purge(h.system(t, h.tenant)); err != nil || n != 0 {
		t.Errorf("second Purge = %d, %v; want 0", n, err)
	}
}

func TestPurge_AClockMovingForwardPurgesMore(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.itemRename(t, 1, at(1), "novo")
	h.clock.Set(now.AddDate(1, 0, 0))
	if n, err := h.svc.Purge(h.system(t, h.tenant)); err != nil || n != 1 {
		t.Errorf("Purge a year on = %d, %v; want 1", n, err)
	}
}

func TestPurger_TheWorkersPurgeNeedsNoKey(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.itemRename(t, 1, now.AddDate(0, -13, 0), "velho")
	h.itemRename(t, 2, at(1), "novo")
	if _, err := appaudit.NewPurger(nil, h.tx, h.clock); err == nil {
		t.Error("a purger without rows was built")
	}
	p, err := appaudit.NewPurger(h.rows, h.tx, h.clock)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Purge(h.as(t, shared.RoleOwner)); !errors.Is(err, authz.ErrNotSystem) {
		t.Errorf("an owner purging: %v, want ErrNotSystem", err)
	}
	n, err := p.Purge(h.system(t, h.tenant))
	if err != nil || n != 1 {
		t.Errorf("purged %d (err %v), want the one row past 12 months", n, err)
	}
}
