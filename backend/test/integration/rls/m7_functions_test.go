//go:build integration

package rls_test

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/test/integration/pgtest"
)

func sha256Of(b []byte) []byte {
	h := sha256.Sum256(b)
	return h[:]
}

// newPhone returns a random WhatsApp phone in the column's form, in a space
// of 1e9 so tests sharing the database never meet.
func newPhone() string {
	n, _ := rand.Int(rand.Reader, big.NewInt(1_000_000_000)) // crypto/rand never fails (Go 1.24+)
	return fmt.Sprintf("5592%09d", n.Int64())
}

// randomNumber is an order number for a row written past the counter, in a
// space of 1e9 like the suite's other seeded orders.
func randomNumber() int {
	n, _ := rand.Int(rand.Reader, big.NewInt(1_000_000_000)) // crypto/rand never fails (Go 1.24+)
	return 1 + int(n.Int64())
}

func slicesIndex(list []string, s string) int {
	for i, v := range list {
		if v == s {
			return i
		}
	}
	return -1
}

func sqlState(err error) string {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.Code
	}
	return ""
}

// TestStoreFunctions_OnlyInTheirScope: each store function answers in a
// store page scope and raises 42501 in every other one; store_tenant only
// in an empty scope, staff_unlink_client only in a staff one.
func TestStoreFunctions_OnlyInTheirScope(t *testing.T) {
	t.Parallel()
	w := seed(t)
	app := env.Open(t, pgtest.App)
	old := oldStoreOrder(t, w.a)
	scopes := map[string]appshared.Scope{
		"store page": storePage(w), "staff": storeA(w), "system": systemScope(w),
		"client": asClient(w.account), "invitation": noUser(w), "empty": {},
	}
	calls := map[string]struct {
		query string
		args  []any
		in    string
	}{
		"store_tenant":          {`SELECT count(*) FROM store_tenant('loja-x')`, nil, "empty"},
		"store_customer":        {`SELECT store_customer($1, 'Maria')::text`, []any{newPhone()}, "store page"},
		"store_stock_available": {`SELECT store_stock_available(gen_random_uuid(), '', 1)::text`, nil, "store page"},
		"store_started_units":   {`SELECT store_started_units(current_date, current_date + 7)::text`, nil, "store page"},
		"store_order_by_token":  {`SELECT coalesce(store_order_by_token($1)::text, '')`, []any{old.token}, "store page"},
		"store_claim_order":     {`SELECT store_claim_order($1, $2)`, []any{old.token, w.account.String()}, "store page"},
		"staff_unlink_client":   {`SELECT staff_unlink_client($1, $2)::text`, []any{old.order, w.account.String()}, "staff"},
	}
	for fn, call := range calls {
		for name, scope := range scopes {
			err := inScope(t, app, scope, func(ctx context.Context, tx *sql.Tx) error {
				var out string
				return tx.QueryRowContext(ctx, call.query, call.args...).Scan(&out)
			})
			switch {
			case name == call.in && err != nil:
				t.Errorf("%s in a %s scope: %v, want an answer", fn, name, err)
			case name != call.in && sqlState(err) != "42501":
				t.Errorf("%s in a %s scope: err = %v, want 42501", fn, name, err)
			}
		}
	}
}

// TestStoreTenant: the exact slug only, its state, nothing for another
// spelling.
func TestStoreTenant(t *testing.T) {
	t.Parallel()
	w := seed(t)
	app := env.Open(t, pgtest.App)
	db := env.Seeder(t).DB()
	var slugA, slugB string
	if err := db.QueryRowContext(t.Context(), `SELECT (SELECT slug FROM tenants WHERE id = $1), (SELECT slug FROM tenants WHERE id = $2)`,
		w.a.String(), w.b.String()).Scan(&slugA, &slugB); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(t.Context(), `UPDATE tenants SET status = 'suspended' WHERE id = $1`, w.b.String()); err != nil {
		t.Fatal(err)
	}
	for slug, want := range map[string]string{
		slugA: w.a.String() + " active", slugB: w.b.String() + " suspended",
		strings.ToUpper(slugA): "", " " + slugA: "", slugA + "%": "", "": "",
	} {
		err := inScope(t, app, appshared.Scope{}, func(ctx context.Context, tx *sql.Tx) error {
			var got string
			err := tx.QueryRowContext(ctx, `SELECT tenant_id || ' ' || status FROM store_tenant($1)`, slug).Scan(&got)
			if errors.Is(err, sql.ErrNoRows) {
				err = nil
			}
			if got != want {
				t.Errorf("store_tenant(%q) = %q, want %q", slug, got, want)
			}
			return err
		})
		if err != nil {
			t.Errorf("store_tenant(%q): %v", slug, err)
		}
	}
}

// TestStoreCustomer: one customer per phone in the store; an existing one
// keeps its name; another store's customer with the phone is never used.
func TestStoreCustomer(t *testing.T) {
	t.Parallel()
	w := seed(t)
	app := env.Open(t, pgtest.App)
	db := env.Seeder(t).DB()
	phone, inB := newPhone(), ""
	if err := db.QueryRowContext(t.Context(), `INSERT INTO customers (tenant_id, id, name, whatsapp_phone)
		VALUES ($1, gen_random_uuid(), 'Cliente de B', $2) RETURNING id`, w.b.String(), phone).Scan(&inB); err != nil {
		t.Fatal(err)
	}
	call := func(name string) (string, error) {
		var id string
		err := inScopeCommit(t, app, storePage(w), func(ctx context.Context, tx *sql.Tx) error {
			return tx.QueryRowContext(ctx, `SELECT store_customer($1, $2)`, phone, name).Scan(&id)
		})
		return id, err
	}
	first, err := call("Maria Souza")
	if err != nil {
		t.Fatal(err)
	}
	again, err := call("Outra Pessoa")
	if err != nil {
		t.Fatal(err)
	}
	if first != again || first == inB {
		t.Errorf("store_customer ids: %s then %s (B's %s); want one of A's own", first, again, inB)
	}
	var tenant, name string
	var version int
	if err := db.QueryRowContext(t.Context(), `SELECT tenant_id, name, version FROM customers WHERE id = $1`, first).
		Scan(&tenant, &name, &version); err != nil {
		t.Fatal(err)
	}
	if tenant != w.a.String() || name != "Maria Souza" || version != 1 {
		t.Errorf("customer = %s %q v%d, want A's, named once as Maria Souza", tenant, name, version)
	}
	if id, err := shared.ParseID(first); err != nil || id.Version() != 7 {
		t.Errorf("customer id %s: version %d (err %v), want a UUIDv7", first, id.Version(), err)
	}
	for _, bad := range [][2]string{{"559212345", "Maria"}, {phone, ""}, {phone, " Maria"}, {"", "Maria"}} {
		err := inScope(t, app, storePage(w), func(ctx context.Context, tx *sql.Tx) error {
			var id string
			return tx.QueryRowContext(ctx, `SELECT store_customer(nullif($1, ''), nullif($2, ''))`, bad[0], bad[1]).Scan(&id)
		})
		if sqlState(err) != "22023" {
			t.Errorf("store_customer(%q, %q): err = %v, want 22023", bad[0], bad[1], err)
		}
	}
}

// TestStoreCustomer_ConcurrentFirstOrders: two first orders for one phone,
// at once, get one customer: the second waits for the first's insert and
// then finds its row.
func TestStoreCustomer_ConcurrentFirstOrders(t *testing.T) {
	t.Parallel()
	w := seed(t)
	app := env.Open(t, pgtest.App)
	phone := newPhone()
	ctx := t.Context()
	first, err := app.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = first.Rollback() }() // a no-op after the commit
	if _, err := first.ExecContext(ctx, setScopeSQL, w.a.String(), "", "", "", "on"); err != nil {
		t.Fatal(err)
	}
	var id1 string
	if err := first.QueryRowContext(ctx, `SELECT store_customer($1, 'Primeira')`, phone).Scan(&id1); err != nil {
		t.Fatal(err)
	}
	second := make(chan [2]string, 1)
	go func() {
		var id string
		err := inScopeCommit(t, app, storePage(w), func(ctx context.Context, tx *sql.Tx) error {
			return tx.QueryRowContext(ctx, `SELECT store_customer($1, 'Segunda')`, phone).Scan(&id)
		})
		msg := ""
		if err != nil {
			msg = err.Error()
		}
		second <- [2]string{id, msg}
	}()
	waitForLockWait(t)
	if err := first.Commit(); err != nil {
		t.Fatal(err)
	}
	got := <-second
	if got[1] != "" || got[0] != id1 {
		t.Errorf("the racing call returned %q (err %s), want the first's %s", got[0], got[1], id1)
	}
	var n int
	if err := env.Seeder(t).DB().QueryRowContext(ctx, `SELECT count(*) FROM customers WHERE tenant_id = $1 AND whatsapp_phone = $2`,
		w.a.String(), phone).Scan(&n); err != nil || n != 1 {
		t.Errorf("customers with the phone = %d (err %v), want 1", n, err)
	}
}

// waitForLockWait polls until some backend waits on a lock running
// store_customer, or fails after 10 seconds.
func waitForLockWait(t *testing.T) {
	t.Helper()
	db := env.Seeder(t).DB()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		var n int
		if err := db.QueryRowContext(t.Context(), `SELECT count(*) FROM pg_stat_activity
			WHERE wait_event_type = 'Lock' AND query LIKE '%store_customer%'`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n > 0 {
			return
		}
	}
	t.Fatal("the second store_customer never waited for the first")
}

// stockFixture is store A with Estoque on and a published stock item of 5
// units, 2 of them reserved, under the choice key "".
type stockFixture struct {
	item, unpublished, archived, toOrder, other string
}

func seedStock(t *testing.T, w world) stockFixture {
	t.Helper()
	db := env.Seeder(t).DB()
	ctx := t.Context()
	item := func(tenant shared.TenantID, mode, extra string) string {
		var id string
		if err := db.QueryRowContext(ctx, `INSERT INTO items (tenant_id, id, name, sourcing_mode, price_cents, currency,
			ready_days, published, archived_at) VALUES ($1, gen_random_uuid(), 'Banco ' || gen_random_uuid(), $2, 1000, 'BRL', 3, `+
			extra+`) RETURNING id`, tenant.String(), mode).Scan(&id); err != nil {
			t.Fatal(err)
		}
		if _, err := db.ExecContext(ctx, `WITH si AS (INSERT INTO stock_items (tenant_id, id, catalog_item_id, choice_key)
			VALUES ($1, gen_random_uuid(), $2, '') RETURNING tenant_id, id)
			INSERT INTO stock_movements (tenant_id, id, stock_item_id, kind, quantity, at)
			SELECT tenant_id, gen_random_uuid(), id, 'entry', 5, now() FROM si`, tenant.String(), id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	f := stockFixture{
		item: item(w.a, "stock", "true, NULL"), unpublished: item(w.a, "stock", "false, NULL"),
		archived: item(w.a, "stock", "false, now()"), toOrder: item(w.a, "to_order", "true, NULL"),
		other: item(w.b, "stock", "true, NULL"),
	}
	if _, err := db.ExecContext(ctx, `WITH `+orderItemChain+`
		INSERT INTO stock_reservations (tenant_id, id, stock_item_id, order_id, order_item_id, quantity, state)
		SELECT oi.tenant_id, gen_random_uuid(), si.id, oi.order_id, oi.id, 2, 'active'
		FROM oi, stock_items si WHERE si.tenant_id = $1 AND si.catalog_item_id = $2::uuid`, w.a.String(), f.item); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE tenant_settings SET stock_enabled = true WHERE tenant_id IN ($1, $2)`,
		w.a.String(), w.b.String()); err != nil {
		t.Fatal(err)
	}
	return f
}

// TestStoreStockAvailable: yes or no for 1 to 99 units free now (on hand
// less active reservations), false unless Estoque is on and the item is
// published, unarchived and of origin Estoque, and false for another
// store's item.
func TestStoreStockAvailable(t *testing.T) {
	t.Parallel()
	w := seed(t)
	app := env.Open(t, pgtest.App)
	f := seedStock(t, w)
	ask := func(item, key string, qty int) (bool, error) {
		var ok bool
		err := inScope(t, app, storePage(w), func(ctx context.Context, tx *sql.Tx) error {
			return tx.QueryRowContext(ctx, `SELECT store_stock_available($1, $2, $3)`, item, key, qty).Scan(&ok)
		})
		return ok, err
	}
	for name, c := range map[string]struct {
		item, key string
		qty       int
		want      bool
	}{
		"all that is free":      {f.item, "", 3, true},
		"one more than is free": {f.item, "", 4, false},
		"another choice":        {f.item, "cor:azul", 1, false},
		"an unpublished item":   {f.unpublished, "", 1, false},
		"an archived item":      {f.archived, "", 1, false},
		"an item sold to order": {f.toOrder, "", 1, false},
		"another store's item":  {f.other, "", 1, false},
	} {
		got, err := ask(c.item, c.key, c.qty)
		if err != nil || got != c.want {
			t.Errorf("%s: %v (err %v), want %v", name, got, err, c.want)
		}
	}
	for _, qty := range []int{0, 100, -1} {
		if _, err := ask(f.item, "", qty); sqlState(err) != "22023" {
			t.Errorf("quantity %d: err = %v, want 22023", qty, err)
		}
	}
	if _, err := env.Seeder(t).DB().ExecContext(t.Context(), `UPDATE tenant_settings SET stock_enabled = false WHERE tenant_id = $1`,
		w.a.String()); err != nil {
		t.Fatal(err)
	}
	if got, err := ask(f.item, "", 1); err != nil || got {
		t.Errorf("with Estoque off: %v (err %v), want false", got, err)
	}
}

// TestStoreStartedUnits: the units of in-house items started in [from, to)
// in the store, at most 7 days apart.
func TestStoreStartedUnits(t *testing.T) {
	t.Parallel()
	w := seed(t)
	app := env.Open(t, pgtest.App)
	db := env.Seeder(t).DB()
	for tenant, qty := range map[shared.TenantID]int{w.a: 3, w.b: 5} {
		if _, err := db.ExecContext(t.Context(), `WITH `+cteCustomer+`, `+cteOrder+`, `+cteLine+`,
			oi AS (INSERT INTO order_items (tenant_id, id, order_id, line_id, position, snapshot, sourcing_mode, quantity,
				status, expected_date)
				SELECT tenant_id, gen_random_uuid(), order_id, id, 1, '{}', 'in_house', $2, 'in_production', current_date
				FROM l RETURNING tenant_id, id)
			INSERT INTO order_item_progress (tenant_id, order_item_id, started_on) SELECT tenant_id, id, current_date FROM oi`,
			tenant.String(), qty); err != nil {
			t.Fatal(err)
		}
	}
	for span, want := range map[string]int{
		"current_date, current_date + 7": 3, "current_date - 7, current_date": 0, "current_date, current_date": 0,
	} {
		err := inScope(t, app, storePage(w), func(ctx context.Context, tx *sql.Tx) error {
			var n int
			if err := tx.QueryRowContext(ctx, `SELECT store_started_units(`+span+`)`).Scan(&n); err != nil {
				return err
			}
			if n != want {
				t.Errorf("store_started_units(%s) = %d, want %d", span, n, want)
			}
			return nil
		})
		if err != nil {
			t.Errorf("store_started_units(%s): %v", span, err)
		}
	}
	for _, span := range []string{"current_date, current_date + 8", "current_date, current_date - 1", "NULL, current_date",
		"current_date - 30, current_date - 23"} {
		err := inScope(t, app, storePage(w), func(ctx context.Context, tx *sql.Tx) error {
			var n int
			return tx.QueryRowContext(ctx, `SELECT store_started_units(`+span+`)`).Scan(&n)
		})
		if sqlState(err) != "22023" {
			t.Errorf("store_started_units(%s): err = %v, want 22023", span, err)
		}
	}
}

// TestStoreOrderByToken: the store's order for its plain token; nothing for
// another store's token, and nothing for any other spelling of a token.
func TestStoreOrderByToken(t *testing.T) {
	t.Parallel()
	w := seed(t)
	app := env.Open(t, pgtest.App)
	inA, inB := oldStoreOrder(t, w.a), oldStoreOrder(t, w.b)
	raw, err := base64.RawURLEncoding.DecodeString(inA.token)
	if err != nil {
		t.Fatal(err)
	}
	const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_"
	last := strings.IndexByte(alphabet, inA.token[42])
	nonCanonical := inA.token[:42] + string(alphabet[last|1])
	if nonCanonical == inA.token {
		nonCanonical = inA.token[:42] + string(alphabet[last|2])
	}
	for name, c := range map[string]struct{ token, want string }{
		"its token":                {inA.token, inA.order},
		"another store's token":    {inB.token, ""},
		"padded":                   {inA.token + "=", ""},
		"standard base64":          {base64.StdEncoding.EncodeToString(raw), ""},
		"a non-canonical last bit": {nonCanonical, ""},
		"too short":                {inA.token[:42], ""},
		"empty":                    {"", ""},
		"garbage":                  {strings.Repeat("!", 43), ""},
	} {
		err := inScope(t, app, storePage(w), func(ctx context.Context, tx *sql.Tx) error {
			var got sql.NullString
			if err := tx.QueryRowContext(ctx, `SELECT store_order_by_token($1)::text`, c.token).Scan(&got); err != nil {
				return err
			}
			if got.String != c.want {
				t.Errorf("%s: store_order_by_token = %q, want %q", name, got.String, c.want)
			}
			return nil
		})
		if err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// TestStoreClaimOrder: the first claim wins; the four outcomes; no null
// account.
func TestStoreClaimOrder(t *testing.T) {
	t.Parallel()
	w := seed(t)
	app := env.Open(t, pgtest.App)
	other := env.Seeder(t).ClientAccount()
	order := oldStoreOrder(t, w.a)
	claim := func(scope appshared.Scope, token string, account any) (string, error) {
		var out string
		err := inScopeCommit(t, app, scope, func(ctx context.Context, tx *sql.Tx) error {
			return tx.QueryRowContext(ctx, `SELECT store_claim_order($1, $2)`, token, account).Scan(&out)
		})
		return out, err
	}
	for i, c := range []struct {
		scope   appshared.Scope
		token   string
		account any
		want    string
	}{
		{storeOf(w.b), order.token, w.account.String(), "not_found"},
		{storePage(w), order.token[:40] + "AAA", w.account.String(), "not_found"},
		{storePage(w), order.token, w.account.String(), "claimed"},
		{storePage(w), order.token, w.account.String(), "already_yours"},
		{storePage(w), order.token, other.String(), "other_account"},
	} {
		got, err := claim(c.scope, c.token, c.account)
		if err != nil || got != c.want {
			t.Errorf("claim %d: %q (err %v), want %q", i, got, err, c.want)
		}
	}
	if _, err := claim(storePage(w), order.token, nil); sqlState(err) != "22023" {
		t.Errorf("a claim with no account: err = %v, want 22023", err)
	}
	var holder string
	if err := env.Seeder(t).DB().QueryRowContext(t.Context(), `SELECT client_account_id::text FROM orders WHERE id = $1`,
		order.order).Scan(&holder); err != nil || holder != w.account.String() {
		t.Errorf("holder = %q (err %v), want the first claimant %s", holder, err, w.account)
	}
}

// TestStaffUnlinkClient: it clears the account only when it is the one
// named, and only in the order's own store.
func TestStaffUnlinkClient(t *testing.T) {
	t.Parallel()
	c := seedClients(t)
	app := env.Open(t, pgtest.App)
	own := c.firstOrders[0] // in store A
	unlink := func(scope appshared.Scope, account shared.ClientAccountID) (bool, error) {
		var ok bool
		err := inScopeCommit(t, app, scope, func(ctx context.Context, tx *sql.Tx) error {
			return tx.QueryRowContext(ctx, `SELECT staff_unlink_client($1, $2)`, own, account.String()).Scan(&ok)
		})
		return ok, err
	}
	storeB := appshared.Scope{TenantID: c.w.b, UserID: c.w.ownerB}
	for i, step := range []struct {
		scope   appshared.Scope
		account shared.ClientAccountID
		want    bool
	}{
		{storeA(c.w), c.second, false}, {storeB, c.first, false}, {storeA(c.w), c.first, true}, {storeA(c.w), c.first, false},
	} {
		got, err := unlink(step.scope, step.account)
		if err != nil || got != step.want {
			t.Errorf("unlink %d: %v (err %v), want %v", i, got, err, step.want)
		}
	}
	var holder sql.NullString
	if err := env.Seeder(t).DB().QueryRowContext(t.Context(), `SELECT client_account_id::text FROM orders WHERE id = $1`,
		own).Scan(&holder); err != nil || holder.Valid {
		t.Errorf("holder after the unlink = %v (err %v), want none", holder, err)
	}
}

// TestStoreOrderIsNew_OnlyInAStoreScope: the RLS helper says no outside a
// store page scope, even for a store order a staff transaction just made.
func TestStoreOrderIsNew_OnlyInAStoreScope(t *testing.T) {
	t.Parallel()
	w := seed(t)
	app := env.Open(t, pgtest.App)
	err := inScope(t, app, storeA(w), func(ctx context.Context, tx *sql.Tx) error {
		p := newPlaced()
		var customer string
		if err := tx.QueryRowContext(ctx, `SELECT id FROM customers LIMIT 1`).Scan(&customer); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, newStoreOrder().orderSQL(), w.a.String(), p.order, customer, p.hash, randomNumber()); err != nil {
			return err
		}
		var isNew bool
		if err := tx.QueryRowContext(ctx, `SELECT store_order_is_new($1)`, p.order).Scan(&isNew); err != nil {
			return err
		}
		if isNew {
			t.Error("store_order_is_new in a staff scope = true, want false")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
