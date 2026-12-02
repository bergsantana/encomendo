//go:build integration

package rls_test

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"testing"

	"github.com/bergsantana/encomendo/backend/test/integration/pgtest"
)

// storeKeySQL makes a store page idempotency key in SQL as app/order
// storeKey does: "s:" and 32 bytes in unpadded base64url (0022).
const storeKeySQL = `'s:' || rtrim(translate(encode(gen_random_bytes(32), 'base64'), '+/', '-_'), '=')`

// TestStoreScope_TakesTheLinesDays: a store page order stores the days a
// staff order of its lines takes, a kit's own included (0022), within the
// columns' bounds; the deposit percent stays the store's.
func TestStoreScope_TakesTheLinesDays(t *testing.T) {
	t.Parallel()
	w := seed(t)
	app := env.Open(t, pgtest.App)
	kitDays := newStoreOrder()
	kitDays.extra = map[string]string{"assembly_days": "6", "safety_margin_days": "0"}
	err := inScope(t, app, storePage(w), func(ctx context.Context, tx *sql.Tx) error {
		_, err := place(ctx, tx, w.a, kitDays)
		return err
	})
	if err != nil {
		t.Fatalf("a store order with a kit's own days: %v", err)
	}
	for name, cols := range map[string]map[string]string{
		"61 assembly days":  {"assembly_days": "61"},
		"a negative margin": {"safety_margin_days": "-1"},
	} {
		s := newStoreOrder()
		s.extra = cols
		err := inScope(t, app, storePage(w), func(ctx context.Context, tx *sql.Tx) error {
			_, err := place(ctx, tx, w.a, s)
			return err
		})
		if sqlState(err) != "23514" {
			t.Errorf("%s: err = %v, want the column's CHECK (23514)", name, err)
		}
	}
	own := newStoreOrder()
	own.extra = map[string]string{"deposit_percent": "10"}
	err = inScope(t, app, storePage(w), func(ctx context.Context, tx *sql.Tx) error {
		_, err := place(ctx, tx, w.a, own)
		return err
	})
	if !refusedAt(err, "order") {
		t.Errorf("its own deposit: err = %v, want 42501 at the order", err)
	}
}

// keyInsert writes one idempotency key of the scope's store; %s is the key,
// in SQL.
const keyInsert = `INSERT INTO idempotency_keys (tenant_id, key, request_hash, resource_id, expires_at)
	VALUES (current_tenant_id(), %s, gen_random_bytes(32), gen_random_uuid(), now() + interval '1 day')`

// TestStoreScope_OwnKeysOnly: a store page scope reads, writes and deletes
// only store page idempotency keys ("s:" and 43 base64url characters,
// 0022): the staff's keys of its store are out of its sight, and every
// other scope keeps reading and writing any key.
func TestStoreScope_OwnKeysOnly(t *testing.T) {
	t.Parallel()
	w := seed(t)
	app := env.Open(t, pgtest.App)
	db := env.Seeder(t).DB()
	staffKey := "staff-" + pgtest.NewID().String()
	if _, err := db.ExecContext(t.Context(), `INSERT INTO idempotency_keys (tenant_id, key, request_hash, resource_id,
		expires_at, created_at) VALUES ($1, $2, gen_random_bytes(32), gen_random_uuid(), now() - interval '1 hour',
		now() - interval '2 hours')`, w.a.String(), staffKey); err != nil {
		t.Fatal(err)
	}
	err := inScope(t, app, storePage(w), func(ctx context.Context, tx *sql.Tx) error {
		if n, err := count(ctx, tx, `SELECT count(*) FROM idempotency_keys WHERE key = $1`, staffKey); err != nil || n != 0 {
			t.Errorf("the staff's key as a store page: %d rows (err %v), want 0", n, err)
		}
		if n, err := count(ctx, tx, `SELECT count(*) FROM idempotency_keys WHERE key !~ '^s:'`); err != nil || n != 0 {
			t.Errorf("keys outside the store page's namespace: %d rows (err %v), want 0", n, err)
		}
		res, err := tx.ExecContext(ctx, `DELETE FROM idempotency_keys WHERE key = $1`, staffKey)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n != 0 {
			t.Errorf("the store page deleted the staff's expired key")
		}
		_, err = tx.ExecContext(ctx, fmt.Sprintf(keyInsert, storeKeySQL))
		return err
	})
	if err != nil {
		t.Fatalf("a store page key: %v", err)
	}
	for name, key := range map[string]string{
		"a staff key": "'staff-x'", "a short s: key": "'s:abc'", "a long s: key": "'s:' || repeat('a', 44)",
	} {
		err := inScope(t, app, storePage(w), func(ctx context.Context, tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, fmt.Sprintf(keyInsert, key))
			return err
		})
		if !refused(err) {
			t.Errorf("%s as a store page: err = %v, want 42501", name, err)
		}
	}
	err = inScope(t, app, storeA(w), func(ctx context.Context, tx *sql.Tx) error {
		if n, err := count(ctx, tx, `SELECT count(*) FROM idempotency_keys WHERE key = $1`, staffKey); err != nil || n != 1 {
			t.Errorf("the staff's key as staff: %d rows (err %v), want 1", n, err)
		}
		_, err := tx.ExecContext(ctx, fmt.Sprintf(keyInsert, "'s:abc'"))
		return err
	})
	if err != nil {
		t.Errorf("staff keep any key spelling: %v", err)
	}
}

// TestClientOrders_StoreReachOfOwnOrdersOnly: through client_orders a client
// reads the PIX key and the WhatsApp number of the stores where it has an
// order, and of no other (0022); it still reads neither table directly.
func TestClientOrders_StoreReachOfOwnOrdersOnly(t *testing.T) {
	t.Parallel()
	c := seedClients(t)
	db := env.Seeder(t).DB()
	for tenant, phone := range map[string]string{c.w.a.String(): "5592988881111", c.w.b.String(): "5592988882222"} {
		if _, err := db.ExecContext(t.Context(), `UPDATE storefronts SET pix_kind = 'email', pix_value = 'loja-' || $2 || '@exemplo.com',
			pix_receiver = 'Loja ' || $2 WHERE tenant_id = $1`, tenant, phone[9:]); err != nil {
			t.Fatal(err)
		}
		if _, err := db.ExecContext(t.Context(), `UPDATE tenant_settings SET whatsapp_phone = $2 WHERE tenant_id = $1`, tenant, phone); err != nil {
			t.Fatal(err)
		}
	}
	app := env.Open(t, pgtest.App)
	err := inScope(t, app, asClient(c.second), func(ctx context.Context, tx *sql.Tx) error {
		got, err := ids(ctx, tx, `SELECT DISTINCT tenant_id::text || ' ' || store_pix_kind || ' ' || store_pix_value || ' ' ||
			store_pix_receiver || ' ' || store_whatsapp_phone FROM client_orders`)
		if err != nil {
			return err
		}
		want := c.w.a.String() + " email loja-1111@exemplo.com Loja 1111 5592988881111"
		if len(got) != 1 || got[0] != want {
			t.Errorf("store reach in the second client's orders = %v, want store A's only (%s)", got, want)
		}
		if n, err := count(ctx, tx, "SELECT count(*) FROM tenant_settings"); err != nil || n != 0 {
			t.Errorf("tenant_settings as a client: %d rows (err %v), want 0", n, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	err = inScope(t, app, asClient(c.first), func(ctx context.Context, tx *sql.Tx) error {
		n, err := count(ctx, tx, `SELECT count(DISTINCT store_whatsapp_phone) FROM client_orders`)
		if err != nil || n != 2 {
			t.Errorf("the first client's stores with a number: %d (err %v), want 2", n, err)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	err = inScope(t, app, storePage(c.w), func(ctx context.Context, tx *sql.Tx) error {
		n, err := count(ctx, tx, `SELECT count(*) FROM client_orders WHERE store_whatsapp_phone = '5592988881111'`)
		if err != nil || n == 0 {
			t.Errorf("store A's page reads its own number in client_orders: %d rows (err %v)", n, err)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

// TestStoreFn_ClientReadsOwnStoresSettingsOnly pins 0022's
// tenant_settings.store_fn_client_read on its own, not through the view: as
// encomendo_store_fn in a client scope, an account reads the settings rows
// of the stores where it has an order and of no other (security review of
// 7.11).
func TestStoreFn_ClientReadsOwnStoresSettingsOnly(t *testing.T) {
	t.Parallel()
	c := seedClients(t)
	db := env.Seeder(t).DB()
	for name, tc := range map[string]struct {
		account string
		want    []string
	}{
		"the first client":       {c.first.String(), sorted(c.w.a, c.w.b)},
		"the second client":      {c.second.String(), sorted(c.w.a)},
		"a client with no order": {env.Seeder(t).ClientAccount().String(), nil},
	} {
		tx, err := db.BeginTx(t.Context(), nil)
		if err != nil {
			t.Fatal(err)
		}
		got, err := storeFnSettings(t.Context(), tx, tc.account)
		_ = tx.Rollback() // read only
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s reads the settings of %v, want %v", name, got, tc.want)
		}
	}
}

// storeFnSettings reads tenant_settings as encomendo_store_fn in account's
// client scope.
func storeFnSettings(ctx context.Context, tx *sql.Tx, account string) ([]string, error) {
	if _, err := tx.ExecContext(ctx, setScopeSQL, "", "", account, "", ""); err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `SET LOCAL ROLE encomendo_store_fn`); err != nil {
		return nil, err
	}
	return ids(ctx, tx, `SELECT tenant_id::text FROM tenant_settings ORDER BY tenant_id`)
}
