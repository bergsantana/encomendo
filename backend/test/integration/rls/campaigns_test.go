//go:build integration

package rls_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math/rand/v2"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/test/integration/pgtest"
)

// cteTemplate is a template of the store in $1: the parent of a campaign.
const cteTemplate = `t AS (INSERT INTO message_templates (tenant_id, id, name, meta_name, body, waba_id, status, created_at,
	updated_at) VALUES ($1::uuid, gen_random_uuid(), 'Natal', 'natal_' || substr(md5(random()::text), 1, 8),
	'Oi, {{1}}! Chegou o Natal.', '1234', 'approved', now(), now()) RETURNING tenant_id, id)`

// cteCampaign is a draft of the template of cteTemplate: the parent of a
// recipient.
const cteCampaign = `k AS (INSERT INTO campaigns (tenant_id, id, name, template_id, audience_kind, status, created_at)
	SELECT tenant_id, gen_random_uuid(), 'Natal', id, 'all_consented', 'draft', now() FROM t RETURNING tenant_id, id)`

// randomPhone is a WhatsApp number in SQL, for the seeds.
const randomPhone = `'5519' || lpad((floor(random() * 1e9))::bigint::text, 9, '0')`

// campaignTables are the tables of 0039_whatsapp_campaigns (ADR 0043,
// phase 5), under system_or_staff and fenced off from the store page, which
// only inserts its own new order's aceite
// (TestConsents_StorePagePlacesItsOwnOrdersOnly).
var campaignTables = []tenantTable{
	{
		// "Desconectar" deletes the row.
		name: "whatsapp_accounts", column: "tenant_id", grants: "siud", set: "quality = 'low'", seeded: true,
		systemOrStaff: true,
		insert: insertSQL(`INSERT INTO whatsapp_accounts (tenant_id, state, waba_id, phone_number_id, phone, name_status,
			quality, coexistence, token_ciphertext, token_key_id, checked_at, connected_by, connected_at)
			VALUES ($1::uuid, 'connected', (floor(random() * 1e15))::bigint::text, (floor(random() * 1e15))::bigint::text,
			` + randomPhone + `, 'approved', 'high', false, gen_random_bytes(60), 'k1', now(), gen_random_uuid(), now())`),
	},
	{
		// Append-only: closed once, never deleted.
		name: "consents", column: "tenant_id", grants: "siu",
		set:    "closed_at = given_at, close_source = 'staff', closed_by = gen_random_uuid()",
		seeded: true, systemOrStaff: true,
		insert: insertSQL(`INSERT INTO consents (tenant_id, id, phone, source, given_at, given_by)
			VALUES ($1::uuid, gen_random_uuid(), ` + randomPhone + `, 'staff', now(), gen_random_uuid())`),
	},
	{
		// "Excluir" sets deleted_at.
		name: "message_templates", column: "tenant_id", grants: "siu", set: "status = 'paused'", seeded: true,
		systemOrStaff: true, insert: insertSQL(`WITH ` + cteTemplate + ` SELECT 1`),
	},
	{
		// "Excluir rascunho" deletes a draft.
		name: "campaigns", column: "tenant_id", grants: "siud", set: "name = 'Outra'", seeded: true, systemOrStaff: true,
		insert: insertSQL(`WITH ` + cteTemplate + `, ` + cteCampaign + ` SELECT 1`),
	},
	{
		name: "campaign_recipients", column: "tenant_id", grants: "siu", set: "state = 'not_sent'", seeded: true,
		systemOrStaff: true,
		insert: insertSQL(`WITH ` + cteTemplate + `, ` + cteCampaign + `
			INSERT INTO campaign_recipients (tenant_id, id, campaign_id, phone, first_name, state)
			SELECT tenant_id, gen_random_uuid(), id, ` + randomPhone + `, 'Maria', 'queued' FROM k`),
	},
}

// TestCampaignTables_NoScopeWithoutAUserOrTheSystem: the sixth case (ADR
// 0024) and the invitation's scope: a store page scope and a tenant with no
// user read no account, aceite, template, campaign or recipient, and change
// none (rule 7).
func TestCampaignTables_NoScopeWithoutAUserOrTheSystem(t *testing.T) {
	t.Parallel()
	w := seed(t)
	app := env.Open(t, pgtest.App)
	for _, tt := range campaignTables {
		for name, scope := range map[string]appshared.Scope{"store page": storePage(w), "invitation": noUser(w)} {
			expectShut(t, app, w, tt, name, scope)
		}
	}
}

const storeConsentSQL = `INSERT INTO consents (tenant_id, id, phone, source, given_at, order_id, order_number)
	VALUES ($1, gen_random_uuid(), $3, 'finalizar', now(), $2, 7)`

// TestConsents_StorePagePlacesItsOwnOrdersOnly: the store page keeps the
// finalizar aceite of the order its transaction placed, and its audit row
// is the store's, without the phone; it reads no aceite. It cannot write one
// for an order it did not place now, one closed, or one of another source.
func TestConsents_StorePagePlacesItsOwnOrdersOnly(t *testing.T) {
	t.Parallel()
	w := seed(t)
	takesOrders(t, w)
	app := env.Open(t, pgtest.App)
	phone := newPhone()
	var p placed
	err := inScopeCommit(t, app, storePage(w), func(ctx context.Context, tx *sql.Tx) error {
		var err error
		if p, err = place(ctx, tx, w.a, newStoreOrder()); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, storeConsentSQL, w.a.String(), p.order, phone); err != nil {
			return stmtErr("consent", err)
		}
		n, err := count(ctx, tx, `SELECT count(*) FROM consents`)
		if err == nil && n != 0 {
			t.Errorf("the store page reads %d aceites", n)
		}
		return err
	})
	if err != nil {
		t.Fatalf("the store page's own new order: %v", err)
	}
	var kind string
	var hasPhone bool
	if err := env.Seeder(t).DB().QueryRowContext(t.Context(), `SELECT actor_kind, new_row ? 'phone' FROM audit_log
		WHERE tenant_id = $1 AND table_name = 'consents' AND new_row ->> 'order_id' = $2`, w.a.String(), p.order).
		Scan(&kind, &hasPhone); err != nil {
		t.Fatalf("the aceite's audit row: %v", err)
	}
	if kind != "store" || hasPhone {
		t.Errorf("audit row: actor %q, phone kept %v; want the store's, without it", kind, hasPhone)
	}
	older := orderOf(t, w.a)
	for name, stmt := range map[string]string{
		"an older order's aceite": storeConsentSQL,
		"a closed aceite": `INSERT INTO consents (tenant_id, id, phone, source, given_at, order_id, order_number, closed_at,
			close_source) VALUES ($1, gen_random_uuid(), $3, 'finalizar', now(), $2, 7, now(), 'reply_stop')`,
		"a staff aceite": `INSERT INTO consents (tenant_id, id, phone, source, given_at, given_by)
			SELECT $1, gen_random_uuid(), $3, 'staff', now(), gen_random_uuid() WHERE $2::uuid IS NOT NULL`,
	} {
		err := inScope(t, app, storePage(w), func(ctx context.Context, tx *sql.Tx) error {
			order := older
			if name != "an older order's aceite" {
				np, err := place(ctx, tx, w.a, newStoreOrder())
				if err != nil {
					return err
				}
				order = np.order
			}
			_, err := tx.ExecContext(ctx, stmt, w.a.String(), order, newPhone())
			return err
		})
		if !refused(err) {
			t.Errorf("%s as the store page: err = %v, want 42501", name, err)
		}
	}
}

// TestConsents_AppendOnly: an aceite is closed once, and nothing else of it
// changes; one number has one open aceite.
func TestConsents_AppendOnly(t *testing.T) {
	t.Parallel()
	w := seed(t)
	app := env.Open(t, pgtest.App)
	phone := newPhone()
	err := inScopeCommit(t, app, storeA(w), func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO consents (tenant_id, id, phone, source, given_at, given_by)
			VALUES ($1, gen_random_uuid(), $2, 'staff', now(), $3)`, w.a.String(), phone, w.ownerA.String())
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	expect := func(name, code, stmt string) {
		t.Helper()
		err := inScope(t, app, storeA(w), func(ctx context.Context, tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, stmt, w.a.String(), phone)
			return err
		})
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != code {
			t.Errorf("%s: err = %v, want %s", name, err, code)
		}
	}
	expect("a second open aceite", "23505", `INSERT INTO consents (tenant_id, id, phone, source, given_at, given_by)
		VALUES ($1, gen_random_uuid(), $2, 'staff', now(), gen_random_uuid())`)
	expect("a staff stop with no member", "23514", `UPDATE consents SET closed_at = now(), close_source = 'staff'
		WHERE tenant_id = $1 AND phone = $2`)
	expect("a phone changed", "42501", `UPDATE consents SET phone = '5519999990000' WHERE tenant_id = $1 AND phone = $2`)
	err = inScopeCommit(t, app, storeA(w), func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE consents SET closed_at = now(), close_source = 'reply_stop'
			WHERE tenant_id = $1 AND phone = $2`, w.a.String(), phone)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	expect("a second close", "23514", `UPDATE consents SET closed_at = now(), close_source = 'staff',
		closed_by = gen_random_uuid() WHERE tenant_id = $1 AND phone = $2`)
}

// TestStoreAsksWhatsAppNews: the store page asks while its store's account
// is connected or needs a reconnect; any other scope is refused.
func TestStoreAsksWhatsAppNews(t *testing.T) {
	t.Parallel()
	w := seed(t)
	app := env.Open(t, pgtest.App)
	db := env.Seeder(t).DB()
	asks := func(tenant shared.TenantID) bool {
		t.Helper()
		var on bool
		if err := inScope(t, app, storeOf(tenant), func(ctx context.Context, tx *sql.Tx) error {
			return tx.QueryRowContext(ctx, `SELECT store_asks_whatsapp_news()`).Scan(&on)
		}); err != nil {
			t.Fatal(err)
		}
		return on
	}
	if !asks(w.a) {
		t.Error("a connected store does not ask")
	}
	if _, err := db.ExecContext(t.Context(), `UPDATE whatsapp_accounts SET state = 'needs_reconnect' WHERE tenant_id = $1`, w.a.String()); err != nil {
		t.Fatal(err)
	}
	if !asks(w.a) {
		t.Error("a store that must reconnect stopped asking")
	}
	if _, err := db.ExecContext(t.Context(), `DELETE FROM whatsapp_accounts WHERE tenant_id = $1`, w.b.String()); err != nil {
		t.Fatal(err)
	}
	if asks(w.b) {
		t.Error("a store with no account asks")
	}
	for name, scope := range map[string]appshared.Scope{"staff": storeA(w), "system": systemScope(w), "invitation": noUser(w)} {
		err := inScope(t, app, scope, func(ctx context.Context, tx *sql.Tx) error {
			var b bool
			return tx.QueryRowContext(ctx, `SELECT store_asks_whatsapp_news()`).Scan(&b)
		})
		if !refused(err) {
			t.Errorf("store_asks_whatsapp_news as %s: err = %v, want 42501", name, err)
		}
	}
}

// TestMetaWhatsAppEvent: the webhook's function stores a change for the
// store of its account, once, in an empty scope only, and refuses a bad one;
// a stop's number is erased once the worker is done with it.
func TestMetaWhatsAppEvent(t *testing.T) {
	t.Parallel()
	w := seed(t)
	app := env.Open(t, pgtest.App)
	waba := fmt.Sprint(rand.Int64N(1e15) + 1)
	if _, err := env.Seeder(t).DB().ExecContext(t.Context(), `UPDATE whatsapp_accounts SET waba_id = $2 WHERE tenant_id = $1`,
		w.a.String(), waba); err != nil {
		t.Fatal(err)
	}
	call := func(scope appshared.Scope, waba, kind, from string) (string, error) {
		var out string
		err := inScopeCommit(t, app, scope, func(ctx context.Context, tx *sql.Tx) error {
			return tx.QueryRowContext(ctx, `SELECT meta_whatsapp_event($1, $2, 'wamid.ABC123', NULL, NULL, NULL,
				NULLIF($3, ''), now())`, waba, kind, from).Scan(&out)
		})
		return out, err
	}
	empty := appshared.Scope{}
	for _, want := range []string{"stored", "duplicate"} {
		if got, err := call(empty, waba, "stop", "5519988887777"); err != nil || got != want {
			t.Fatalf("a stop = %q, %v; want %s", got, err, want)
		}
	}
	if got, err := call(empty, "999", "stop", "5519988887777"); err != nil || got != "unknown" {
		t.Errorf("an account of no store = %q, %v", got, err)
	}
	for name, args := range map[string][3]string{
		"a stop without its sender":   {waba, "stop", ""},
		"a status with a sender":      {waba, "message_status", "5519988887777"},
		"an unknown kind":             {waba, "leadgen", ""},
		"an account that is no digit": {"abc", "quality", ""},
	} {
		var pgErr *pgconn.PgError
		if _, err := call(empty, args[0], args[1], args[2]); !errors.As(err, &pgErr) || pgErr.Code != "22023" {
			t.Errorf("%s: err = %v, want 22023", name, err)
		}
	}
	for name, scope := range map[string]appshared.Scope{"staff": storeA(w), "system": systemScope(w), "store page": storePage(w)} {
		if _, err := call(scope, waba, "stop", "5519988887777"); !refused(err) {
			t.Errorf("meta_whatsapp_event as %s: err = %v, want 42501", name, err)
		}
	}
	err := inScope(t, app, systemScope(w), func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE meta_events SET state = 'applied', done_at = now() WHERE kind = 'stop'`)
		return err
	})
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "23514" {
		t.Errorf("a stop applied with its number kept: err = %v, want 23514", err)
	}
	err = inScope(t, app, systemScope(w), func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE meta_events SET state = 'applied', done_at = now(), from_phone = NULL WHERE kind = 'stop'`)
		return err
	})
	if err != nil {
		t.Errorf("a stop applied with its number erased: %v", err)
	}
}
