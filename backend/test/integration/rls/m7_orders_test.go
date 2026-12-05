//go:build integration

package rls_test

import (
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/test/integration/pgtest"
)

// storeOrder is one store page order as the store page writes it (ADR
// 0033): its counter, the order, a line, an item and the "created" entry.
// Each field is a column value in SQL, so a case can change one.
type storeOrder struct {
	status, origin, contact string
	extra                   map[string]string // more columns of the order insert
	itemStatus, itemExtra   string            // the item's status, and more "col = value" pairs
	snapshot                string            // the item's snapshot, when not the default
	number                  int               // a number other than the counter's, when not 0
}

func newStoreOrder() storeOrder {
	return storeOrder{status: "'awaiting_deposit'", origin: "'store'", contact: `'{"name": "Maria Souza"}'`, itemStatus: "'to_buy'"}
}

// orderSQL is the order insert: $1 the store, $2 the order, $3 its
// customer, $4 its tracking hash, $5 its number.
func (s storeOrder) orderSQL() string {
	// Every new store page order is placed under the checkout term (ADR
	// 0048, 0043): a case sets a column to NULL to place one without it.
	cols := []string{"tenant_id", "id", "number", "customer_id", "workflow_id", "workflow_version", "status_key",
		"delivery_date", "assembly_days", "safety_margin_days", "deposit_percent", "currency", "subtotal_cents",
		"handover", "tracking_token_hash", "origin", "placed_contact", "checkout_state", "checkout_expires_at"}
	vals := []string{"$1", "$2", "$5", "$3", "w.id", "w.version", s.status,
		"current_date + 20", "3", "2", "50", "'BRL'", "100000", "'pickup'", "$4", s.origin, s.contact,
		"'awaiting'", "now() + interval '24 hours'"}
	for c, v := range s.extra {
		if i := slicesIndex(cols, c); i >= 0 {
			vals[i] = v
			continue
		}
		cols, vals = append(cols, c), append(vals, v)
	}
	return "INSERT INTO orders (" + strings.Join(cols, ", ") + ") SELECT " + strings.Join(vals, ", ") +
		" FROM status_workflows w WHERE w.is_default"
}

const (
	// The two statements of Orders.NextNumber.
	storeCounterMake = `INSERT INTO order_counters (tenant_id) VALUES ($1) ON CONFLICT DO NOTHING`
	storeCounterSQL  = `UPDATE order_counters SET last_number = last_number + 1, updated_at = now()
		WHERE tenant_id = $1 RETURNING last_number`
	storeLineSQL = `INSERT INTO order_lines (tenant_id, id, order_id, position, price_cents) VALUES ($1, $3, $2, 1, 100000)`
	storeHistory = `INSERT INTO order_status_history (tenant_id, id, order_id, kind, at, detail)
		VALUES ($1, gen_random_uuid(), $2, 'created', now(), '{"origin": "store"}')`
	storeOutbox = `INSERT INTO outbox_events (tenant_id, name, payload)
		VALUES ($1, 'order.created', jsonb_build_object('order', $2::text))`
)

func (s storeOrder) itemSQL() string {
	cols, vals := "", ""
	if s.itemExtra != "" {
		parts := strings.SplitN(s.itemExtra, "=", 2)
		cols, vals = ", "+strings.TrimSpace(parts[0]), ", "+strings.TrimSpace(parts[1])
	}
	snapshot := `'{"name": "Banco de couro"}'`
	if s.snapshot != "" {
		snapshot = s.snapshot
	}
	return `INSERT INTO order_items (tenant_id, id, order_id, line_id, position, snapshot, sourcing_mode, quantity,
		status, expected_date` + cols + `) VALUES ($1, gen_random_uuid(), $2, $3, 1, ` + snapshot + `,
		'to_order', 1, ` + s.itemStatus + `, current_date + 15` + vals + `)`
}

// placed is a store order's ids and plain tracking token.
type placed struct {
	order, line string
	token       string
	hash        []byte
}

func newPlaced() placed {
	raw := pgtest.RandomHash() // 32 random bytes: the token itself
	tok := base64.RawURLEncoding.EncodeToString(raw)
	return placed{order: pgtest.NewID().String(), line: pgtest.NewID().String(), token: tok, hash: sha256Of(raw)}
}

// place writes s in tx, a store page scope of tenant, and returns its ids.
// It stops at the first statement refused and returns that error, naming
// the statement.
func place(ctx context.Context, tx *sql.Tx, tenant shared.TenantID, s storeOrder) (placed, error) {
	p := newPlaced()
	var customer string
	if err := tx.QueryRowContext(ctx, `SELECT store_customer($1, 'Maria Souza')`, newPhone()).Scan(&customer); err != nil {
		return p, stmtErr("store_customer", err)
	}
	if _, err := tx.ExecContext(ctx, storeCounterMake, tenant.String()); err != nil {
		return p, stmtErr("counter", err)
	}
	var n int
	if err := tx.QueryRowContext(ctx, storeCounterSQL, tenant.String()).Scan(&n); err != nil {
		return p, stmtErr("counter", err)
	}
	if s.number != 0 {
		n = s.number
	}
	if _, err := tx.ExecContext(ctx, s.orderSQL(), tenant.String(), p.order, customer, p.hash, n); err != nil {
		return p, stmtErr("order", err)
	}
	if _, err := tx.ExecContext(ctx, storeLineSQL, tenant.String(), p.order, p.line); err != nil {
		return p, stmtErr("line", err)
	}
	if _, err := tx.ExecContext(ctx, s.itemSQL(), tenant.String(), p.order, p.line); err != nil {
		return p, stmtErr("item", err)
	}
	if _, err := tx.ExecContext(ctx, storeHistory, tenant.String(), p.order); err != nil {
		return p, stmtErr("history", err)
	}
	if _, err := tx.ExecContext(ctx, storeOutbox, tenant.String(), p.order); err != nil {
		return p, stmtErr("outbox", err)
	}
	return p, nil
}

type statementError struct {
	stmt string
	err  error
}

func (e statementError) Error() string { return e.stmt + ": " + e.err.Error() }
func (e statementError) Unwrap() error { return e.err }

func stmtErr(stmt string, err error) error { return statementError{stmt, err} }

// refusedAt reports whether err is a 42501 from statement stmt of place.
func refusedAt(err error, stmt string) bool {
	var se statementError
	return refused(err) && errors.As(err, &se) && se.stmt == stmt
}

// TestStoreScope_PlacesANewStoreOrder: a store page scope writes a new store
// order, its line, item, "created" entry, counter and event, with no
// RETURNING but the counter's, at the top of its transaction or inside a
// savepoint; the audit trigger records the three rows with no actor. It
// still reads no order table, but sees the order through client_orders.
func TestStoreScope_PlacesANewStoreOrder(t *testing.T) {
	t.Parallel()
	w := seed(t)
	takesOrders(t, w)
	app := env.Open(t, pgtest.App)
	err := inScope(t, app, storePage(w), func(ctx context.Context, tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `SAVEPOINT sp_1`); err != nil {
			return err
		}
		if _, err := place(ctx, tx, w.a, newStoreOrder()); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `RELEASE SAVEPOINT sp_1`)
		return err
	})
	if err != nil {
		t.Fatalf("a store order inside a savepoint: %v", err)
	}

	var p placed
	err = inScopeCommit(t, app, storePage(w), func(ctx context.Context, tx *sql.Tx) error {
		var err error
		if p, err = place(ctx, tx, w.a, newStoreOrder()); err != nil {
			return err
		}
		for _, table := range clientOrderTables {
			if n, err := count(ctx, tx, "SELECT count(*) FROM "+table); err != nil || n != 0 {
				t.Errorf("%s as a store page: %d rows (err %v), want 0", table, n, err)
			}
		}
		if n, err := count(ctx, tx, `SELECT count(*) FROM client_orders WHERE id = $1 AND origin = 'store'`, p.order); err != nil || n != 1 {
			t.Errorf("client_orders as the store page: %d rows of its new order (err %v), want 1", n, err)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("a store order: %v", err)
	}
	db := env.Seeder(t).DB()
	var audited int
	if err := db.QueryRowContext(t.Context(), `SELECT count(*) FROM audit_log WHERE tenant_id = $1 AND action = 'insert'
		AND actor_user_id IS NULL AND table_name IN ('orders', 'order_lines', 'order_items')
		AND coalesce(new_row ->> 'order_id', new_row ->> 'id') = $2`, w.a.String(), p.order).Scan(&audited); err != nil {
		t.Fatal(err)
	}
	if audited != 3 {
		t.Errorf("audit rows of the store order = %d, want 3 (order, line, item)", audited)
	}
}

// inScopeCommit is inScope that commits.
func inScopeCommit(t *testing.T, db *sql.DB, s appshared.Scope, fn func(ctx context.Context, tx *sql.Tx) error) error {
	t.Helper()
	ctx := t.Context()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }() // a no-op after the commit
	if _, err := tx.ExecContext(ctx, setScopeSQL, setting(s.TenantID), setting(s.UserID), setting(s.ClientAccountID),
		flagSetting(s.System), flagSetting(s.Store)); err != nil {
		t.Fatalf("set scope: %v", err)
	}
	if err := fn(ctx, tx); err != nil {
		return err
	}
	return tx.Commit()
}

// TestStoreScope_RefusesAnyOtherOrder: the store page inserts only a
// brand-new store order at the first awaiting_deposit status, with no
// release, deposit, freight, discount, account, author or cancellation, and
// items that start where new items start.
func TestStoreScope_RefusesAnyOtherOrder(t *testing.T) {
	t.Parallel()
	w := seed(t)
	app := env.Open(t, pgtest.App)
	order := func(change func(*storeOrder)) storeOrder {
		s := newStoreOrder()
		s.extra = map[string]string{}
		change(&s)
		return s
	}
	cases := map[string]struct {
		s    storeOrder
		stmt string
	}{
		"an admin order":       {order(func(s *storeOrder) { s.origin, s.contact = "'admin'", "NULL" }), "order"},
		"a draft":              {order(func(s *storeOrder) { s.status = "'draft'" }), "order"},
		"past the deposit":     {order(func(s *storeOrder) { s.status = "'purchasing'" }), "order"},
		"with a release":       {order(func(s *storeOrder) { s.extra["release_date"] = "current_date" }), "order"},
		"with a deposit":       {order(func(s *storeOrder) { s.extra["deposit_confirmed_cents"] = "100" }), "order"},
		"with a freight":       {order(func(s *storeOrder) { s.extra["freight_cents"] = "100" }), "order"},
		"with a discount":      {order(func(s *storeOrder) { s.extra["discount_cents"] = "100" }), "order"},
		"with an author":       {order(func(s *storeOrder) { s.extra["created_by"] = "gen_random_uuid()" }), "order"},
		"with an account":      {order(func(s *storeOrder) { s.extra["client_account_id"] = "'" + w.account.String() + "'" }), "order"},
		"cancelled":            {order(func(s *storeOrder) { s.extra["cancelled_at"], s.extra["cancel_reason"] = "now()", "'x'" }), "order"},
		"a promise by hand":    {order(func(s *storeOrder) { s.extra["promise_changed_by_hand"] = "true" }), "order"},
		"another number":       {order(func(s *storeOrder) { s.number = 999_999_999 }), "order"},
		"its own deposit":      {order(func(s *storeOrder) { s.extra["deposit_percent"] = "10" }), "order"},
		"an item sent":         {order(func(s *storeOrder) { s.itemStatus = "'sent_to_supplier'" }), "item"},
		"an item received":     {order(func(s *storeOrder) { s.itemStatus = "'received'" }), "item"},
		"an item with a check": {order(func(s *storeOrder) { s.itemExtra = "check_result = 'ok'" }), "item"},
		"an item arrived":      {order(func(s *storeOrder) { s.itemExtra = "arrived_on = current_date" }), "item"},
	}
	for name, c := range cases {
		err := inScope(t, app, storePage(w), func(ctx context.Context, tx *sql.Tx) error {
			_, err := place(ctx, tx, w.a, c.s)
			return err
		})
		if !refusedAt(err, c.stmt) {
			t.Errorf("%s: err = %v, want 42501 at the %s", name, err, c.stmt)
		}
	}
}

// TestStoreScope_CannotTouchAnOrderAfterwards: once written, the store
// page's order is out of its reach: no update, no delete, no payment, and
// a claim at checkout closes it to more lines.
func TestStoreScope_CannotTouchAnOrderAfterwards(t *testing.T) {
	t.Parallel()
	w := seed(t)
	app := env.Open(t, pgtest.App)
	for name, after := range map[string]string{
		"update": `UPDATE orders SET deposit_percent = 10 WHERE id = $1`,
		"delete": `DELETE FROM orders WHERE id = $1`,
		"line":   `UPDATE order_lines SET position = 2 WHERE order_id = $1`,
		"item":   `DELETE FROM order_items WHERE order_id = $1`,
		"payment": `INSERT INTO payments (tenant_id, id, order_id, kind, amount_cents, currency, method, recorded_at)
			SELECT tenant_id, gen_random_uuid(), $1::uuid, 'deposit', 100, 'BRL', 'pix', now() FROM tenant_settings`,
	} {
		err := inScope(t, app, storePage(w), func(ctx context.Context, tx *sql.Tx) error {
			p, err := place(ctx, tx, w.a, newStoreOrder())
			if err != nil {
				return err
			}
			res, err := tx.ExecContext(ctx, after, p.order)
			if err != nil {
				return err
			}
			if n, _ := res.RowsAffected(); n != 0 {
				t.Errorf("%s of its own new order as a store page changed %d rows", name, n)
			}
			return nil
		})
		if err != nil && !refused(err) {
			t.Errorf("%s as a store page: %v", name, err)
		}
		if name == "payment" && !refused(err) {
			t.Errorf("a payment as a store page: err = %v, want 42501", err)
		}
	}
	err := inScope(t, app, storePage(w), func(ctx context.Context, tx *sql.Tx) error {
		p, err := place(ctx, tx, w.a, newStoreOrder())
		if err != nil {
			return err
		}
		var outcome string
		if err := tx.QueryRowContext(ctx, `SELECT store_claim_order($1, $2)`, p.token, w.account.String()).Scan(&outcome); err != nil {
			return err
		}
		if outcome != "claimed" {
			t.Errorf("claim at checkout = %q, want claimed", outcome)
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO order_lines (tenant_id, id, order_id, position, price_cents)
			VALUES ($1, gen_random_uuid(), $2, 2, 100)`, w.a.String(), p.order)
		return err
	})
	if !refused(err) {
		t.Errorf("a line after the claim: err = %v, want 42501", err)
	}
}

// oldStoreOrder writes, as the superuser, a store order of tenant made in
// another transaction, with its line, and returns the order and line ids
// and its plain tracking token.
func oldStoreOrder(t *testing.T, tenant shared.TenantID) placed {
	t.Helper()
	db := env.Seeder(t).DB()
	p := newPlaced()
	var customer string
	if err := db.QueryRowContext(t.Context(), `INSERT INTO customers (tenant_id, id, name, whatsapp_phone)
		VALUES ($1, gen_random_uuid(), 'Ana', $2) RETURNING id`, tenant.String(), newPhone()).Scan(&customer); err != nil {
		t.Fatal(err)
	}
	// Placed before ADR 0048: no checkout term (0043 holds the store page's
	// own inserts only).
	s := newStoreOrder()
	s.extra = map[string]string{"checkout_state": "NULL", "checkout_expires_at": "NULL"}
	if _, err := db.ExecContext(t.Context(), s.orderSQL(), tenant.String(), p.order, customer, p.hash,
		randomNumber()); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(t.Context(), storeLineSQL, tenant.String(), p.order, p.line); err != nil {
		t.Fatal(err)
	}
	return p
}

// TestStoreScope_CannotAddToAnOrderOfAnotherTransaction: lines, items and a
// "created" entry go only onto a store order this very transaction made,
// so the store page cannot add to another client's order.
func TestStoreScope_CannotAddToAnOrderOfAnotherTransaction(t *testing.T) {
	t.Parallel()
	w := seed(t)
	app := env.Open(t, pgtest.App)
	old := oldStoreOrder(t, w.a)
	s := newStoreOrder()
	for name, query := range map[string]string{
		"line":    `INSERT INTO order_lines (tenant_id, id, order_id, position, price_cents) VALUES ($1, gen_random_uuid(), $2, 2, 100)`,
		"item":    s.itemSQL(),
		"history": storeHistory,
	} {
		err := inScope(t, app, storePage(w), func(ctx context.Context, tx *sql.Tx) error {
			args := []any{w.a.String(), old.order}
			if name == "item" {
				args = append(args, old.line)
			}
			_, err := tx.ExecContext(ctx, query, args...)
			return err
		})
		if !refused(err) {
			t.Errorf("a %s on a store order of another transaction: err = %v, want 42501", name, err)
		}
	}
}

// TestStoreScope_HistoryOnlyOnItsNewOrder: in a store page scope, history
// takes a "created" entry on its own new order and a "client_linked" one,
// both with no author, and nothing else; it reads no entry.
func TestStoreScope_HistoryOnlyOnItsNewOrder(t *testing.T) {
	t.Parallel()
	w := seed(t)
	app := env.Open(t, pgtest.App)
	old := oldStoreOrder(t, w.a)
	entry := func(kind, byUser string) string {
		return `INSERT INTO order_status_history (tenant_id, id, order_id, kind, by_user, at, detail)
			VALUES ($1, gen_random_uuid(), $2, '` + kind + `', ` + byUser + `, now(), '{}')`
	}
	for name, c := range map[string]struct {
		query string
		onOld bool
		ok    bool
	}{
		"created on its new order":     {entry("created", "NULL"), false, true},
		"client_linked with no claim":  {entry("client_linked", "NULL"), true, false},
		"created on an older order":    {entry("created", "NULL"), true, false},
		"a status entry":               {entry("status", "NULL"), false, false},
		"client_unlinked":              {entry("client_unlinked", "NULL"), false, false},
		"created with an author":       {entry("created", "'"+w.ownerA.String()+"'"), false, false},
		"client_linked with an author": {entry("client_linked", "'"+w.ownerA.String()+"'"), true, false},
	} {
		err := inScope(t, app, storePage(w), func(ctx context.Context, tx *sql.Tx) error {
			p, err := place(ctx, tx, w.a, newStoreOrder())
			if err != nil {
				return err
			}
			target := p.order
			if c.onOld {
				target = old.order
			}
			if _, err := tx.ExecContext(ctx, c.query, w.a.String(), target); err != nil {
				return err
			}
			if n, err := count(ctx, tx, `SELECT count(*) FROM order_status_history`); err != nil || n != 0 {
				t.Errorf("order_status_history as a store page: %d rows (err %v), want 0", n, err)
			}
			return nil
		})
		switch {
		case c.ok && err != nil:
			t.Errorf("%s: %v, want it written", name, err)
		case !c.ok && !refused(err):
			t.Errorf("%s: err = %v, want 42501", name, err)
		}
	}
}

// TestAuditLog_StorePageWritesOnlyItsOrdersRows: the store page cannot
// write an audit row of anything but its own new order's insert.
func TestAuditLog_StorePageWritesOnlyItsOrdersRows(t *testing.T) {
	t.Parallel()
	w := seed(t)
	app := env.Open(t, pgtest.App)
	old := oldStoreOrder(t, w.a)
	row := func(table, action, id string) string {
		return `INSERT INTO audit_log (tenant_id, table_name, action, new_row)
			VALUES ($1, '` + table + `', '` + action + `', jsonb_build_object('id', ` + id + `::text, 'order_id', ` + id + `::text))`
	}
	for name, query := range map[string]string{
		"an item of the catalog": row("items", "insert", "$2"),
		"an older order":         row("orders", "insert", "CASE WHEN $2::uuid IS NOT NULL THEN '"+old.order+"' END"),
		"an update of its order": row("orders", "update", "$2"),
		"a membership":           row("memberships", "insert", "$2"),
	} {
		err := inScope(t, app, storePage(w), func(ctx context.Context, tx *sql.Tx) error {
			p, err := place(ctx, tx, w.a, newStoreOrder())
			if err != nil {
				return err
			}
			_, err = tx.ExecContext(ctx, query, w.a.String(), p.order)
			return err
		})
		if !refused(err) {
			t.Errorf("an audit row of %s as a store page: err = %v, want 42501", name, err)
		}
	}
	err := inScope(t, app, storePage(w), func(ctx context.Context, tx *sql.Tx) error {
		if n, err := count(ctx, tx, `SELECT count(*) FROM audit_log`); err != nil || n != 0 {
			t.Errorf("audit_log as a store page: %d rows (err %v), want 0", n, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// TestClientAccountGuard: no role but encomendo_store_fn changes
// orders.client_account_id: the app has no grant on it, not even to clear
// it, and the trigger stops even the superuser.
func TestClientAccountGuard(t *testing.T) {
	t.Parallel()
	c := seedClients(t)
	app := env.Open(t, pgtest.App)
	own := c.firstOrders[0]
	for _, set := range []string{"NULL", "'" + c.second.String() + "'"} {
		err := inScope(t, app, storeA(c.w), func(ctx context.Context, tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, `UPDATE orders SET client_account_id = `+set+` WHERE id = $1`, own)
			return err
		})
		if !refused(err) {
			t.Errorf("the app setting client_account_id to %s: err = %v, want 42501", set, err)
		}
	}
	_, err := env.Seeder(t).DB().ExecContext(t.Context(), `UPDATE orders SET client_account_id = NULL WHERE id = $1`, own)
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "42501" || !strings.Contains(pgErr.Message, "store_claim_order") {
		t.Errorf("the superuser clearing client_account_id: err = %v, want the trigger's 42501", err)
	}
	if _, err := env.Seeder(t).DB().ExecContext(t.Context(),
		`UPDATE orders SET client_account_id = client_account_id, deposit_percent = 40 WHERE id = $1`, own); err != nil {
		t.Errorf("an update that keeps the account: %v, want it allowed", err)
	}
}

// TestClientAccountGuard_StaffSaveKeepsAClaim: a staff save of the order
// after a claim leaves the claim in place, since no staff write names the
// column.
func TestClientAccountGuard_StaffSaveKeepsAClaim(t *testing.T) {
	t.Parallel()
	w := seed(t)
	app := env.Open(t, pgtest.App)
	old := oldStoreOrder(t, w.a)
	if err := inScopeCommit(t, app, storePage(w), func(ctx context.Context, tx *sql.Tx) error {
		var outcome string
		if err := tx.QueryRowContext(ctx, `SELECT store_claim_order($1, $2)`, old.token, w.account.String()).Scan(&outcome); err != nil {
			return err
		}
		if outcome != "claimed" {
			t.Errorf("claim = %q, want claimed", outcome)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := inScopeCommit(t, app, storeA(w), func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE orders SET deposit_percent = 30, version = version + 1 WHERE id = $1`, old.order)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	var holder sql.NullString
	if err := env.Seeder(t).DB().QueryRowContext(t.Context(), `SELECT client_account_id::text FROM orders WHERE id = $1`,
		old.order).Scan(&holder); err != nil {
		t.Fatal(err)
	}
	if holder.String != w.account.String() {
		t.Errorf("account after a staff save = %q, want the claim's %s", holder.String, w.account)
	}
}

// TestStoreScope_ClientLinkedOnlyAfterItsClaim: the store page writes a
// "client_linked" entry, and an "order.created" event, for an order it
// claimed in this very transaction, and for no other.
func TestStoreScope_ClientLinkedOnlyAfterItsClaim(t *testing.T) {
	t.Parallel()
	w := seed(t)
	app := env.Open(t, pgtest.App)
	old, other := oldStoreOrder(t, w.a), oldStoreOrder(t, w.a)
	err := inScope(t, app, storePage(w), func(ctx context.Context, tx *sql.Tx) error {
		var outcome string
		if err := tx.QueryRowContext(ctx, `SELECT store_claim_order($1, $2)`, old.token, w.account.String()).Scan(&outcome); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO order_status_history (tenant_id, id, order_id, kind, at, detail)
			VALUES ($1, gen_random_uuid(), $2, 'client_linked', now(), '{}')`, w.a.String(), old.order); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, storeOutbox, w.a.String(), old.order)
		return err
	})
	if err != nil {
		t.Errorf("client_linked and its event after the claim: %v", err)
	}
	err = inScope(t, app, storePage(w), func(ctx context.Context, tx *sql.Tx) error {
		var outcome string
		if err := tx.QueryRowContext(ctx, `SELECT store_claim_order($1, $2)`, old.token, w.account.String()).Scan(&outcome); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO order_status_history (tenant_id, id, order_id, kind, at, detail)
			VALUES ($1, gen_random_uuid(), $2, 'client_linked', now(), '{}')`, w.a.String(), other.order)
		return err
	})
	if !refused(err) {
		t.Errorf("client_linked on an order the transaction did not claim: err = %v, want 42501", err)
	}
}

// TestStoreScope_PublishesOnlyItsOrderCreated: the only event the store
// page may publish is order.created, for its own new order.
func TestStoreScope_PublishesOnlyItsOrderCreated(t *testing.T) {
	t.Parallel()
	w := seed(t)
	app := env.Open(t, pgtest.App)
	old := oldStoreOrder(t, w.a)
	for name, c := range map[string]struct{ event, order string }{
		"another event":                   {"order.cancelled", ""},
		"order.created of an older order": {"order.created", old.order},
		"a payload that is no order":      {"order.created", "nada"},
	} {
		err := inScope(t, app, storePage(w), func(ctx context.Context, tx *sql.Tx) error {
			p, err := place(ctx, tx, w.a, newStoreOrder())
			if err != nil {
				return err
			}
			target := c.order
			if target == "" {
				target = p.order
			}
			_, err = tx.ExecContext(ctx, `INSERT INTO outbox_events (tenant_id, name, payload)
				VALUES ($1, $2, jsonb_build_object('order', $3::text))`, w.a.String(), c.event, target)
			return err
		})
		if refused(err) || sqlState(err) == "22P02" {
			continue // a refusal, or the cast refusing a payload that names no order
		}
		t.Errorf("%s as a store page: err = %v, want it refused", name, err)
	}
}

// TestStoreScope_OnlyTakesTheNextNumber: the store page makes its store's
// counter at 0 and moves it by one; it can never rewind it, jump it or
// write a number of its own.
func TestStoreScope_OnlyTakesTheNextNumber(t *testing.T) {
	t.Parallel()
	w := seed(t)
	app := env.Open(t, pgtest.App)
	fresh := shared.TenantID(pgtest.NewID())
	for name, c := range map[string]struct {
		scope appshared.Scope
		query string
	}{
		"a rewind":        {storePage(w), `UPDATE order_counters SET last_number = 0 WHERE tenant_id = $1`},
		"a jump":          {storePage(w), `UPDATE order_counters SET last_number = 2147483647 WHERE tenant_id = $1`},
		"a counter at 5":  {storeOf(fresh), `INSERT INTO order_counters (tenant_id, last_number) VALUES ($1, 5)`},
		"a counter moved": {storePage(w), `UPDATE order_counters SET last_number = last_number + 2 WHERE tenant_id = $1`},
	} {
		err := inScope(t, app, c.scope, func(ctx context.Context, tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, c.query, c.scope.TenantID.String())
			return err
		})
		if !refused(err) {
			t.Errorf("%s as a store page: err = %v, want 42501", name, err)
		}
	}
	err := inScope(t, app, storeA(w), func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE order_counters SET last_number = last_number + 2 WHERE tenant_id = $1`, w.a.String())
		return err
	})
	if err != nil {
		t.Errorf("staff moving the counter: %v, want the store page rule only", err)
	}
}
