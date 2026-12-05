//go:build integration

package rls_test

import (
	"context"
	"database/sql"
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/test/integration/pgtest"
)

// cteLead is a lead of the store in $1 with a random WhatsApp: the parent of
// a lead_entries row.
const cteLead = `l AS (INSERT INTO leads (tenant_id, id, name, phone, status, source_kind, last_activity_at, created_at)
	VALUES ($1::uuid, gen_random_uuid(), 'Maria Souza', '5592' || lpad((floor(random() * 1e9))::bigint::text, 9, '0'),
	'new', 'meta_form', now(), now()) RETURNING tenant_id, id)`

// leadTables are the tables of 0036_ads_settings_privacy and 0037_leads
// (ADR 0043, phase 3): the store's privacy link, the Meta webhook's inbox,
// the Interessados and their histories, under system_or_staff and fenced off
// from the store page.
var leadTables = []tenantTable{
	{
		name: "ads_settings", column: "tenant_id", grants: "siu", set: "privacy_url = 'https://loja.example.com/p'",
		seeded: true, systemOrStaff: true,
		insert: insertSQL(`INSERT INTO ads_settings (tenant_id, privacy_url) VALUES ($1::uuid, 'https://loja.example.com/privacidade')`),
	},
	{
		// Only meta_webhook_event inserts; the worker marks events.
		name: "meta_events", column: "tenant_id", grants: "su", set: "state = 'failed', done_at = now()",
		seeded: true, systemOrStaff: true,
		insert: insertSQL(`INSERT INTO meta_events (tenant_id, id, kind, leadgen_id)
			VALUES ($1::uuid, gen_random_uuid(), 'leadgen', (floor(random() * 1e12))::bigint::text)`),
	},
	{
		// The erasure keeps the row: never deleted by the app.
		name: "leads", column: "tenant_id", grants: "siu", set: "status = 'lost'", seeded: true, systemOrStaff: true,
		insert: insertSQL(`WITH ` + cteLead + ` SELECT 1`),
	},
	{
		name: "lead_entries", column: "tenant_id", grants: "siu", set: "text = NULL", seeded: true, systemOrStaff: true,
		insert: insertSQL(`WITH ` + cteLead + `
			INSERT INTO lead_entries (tenant_id, id, lead_id, kind, at, text)
			SELECT tenant_id, gen_random_uuid(), id, 'note', now(), 'Ligou' FROM l`),
	},
}

// TestLeadTables_NoScopeWithoutAUserOrTheSystem: the sixth case (ADR 0024)
// and the invitation's scope: a store page scope and a tenant with no user
// read no Interessado, no event and no setting, and write none (rule 7).
func TestLeadTables_NoScopeWithoutAUserOrTheSystem(t *testing.T) {
	t.Parallel()
	w := seed(t)
	app := env.Open(t, pgtest.App)
	for _, tt := range leadTables {
		for name, scope := range map[string]appshared.Scope{"store page": storePage(w), "invitation": noUser(w)} {
			expectShut(t, app, w, tt, name, scope)
		}
	}
}

// connectPage connects tenant's seeded Meta connection to a new Page, as the
// superuser, and returns the Page's id.
func connectPage(t *testing.T, tenant shared.TenantID) string {
	t.Helper()
	page := fmt.Sprint(rand.Int64N(1e15) + 1)
	if _, err := env.Seeder(t).DB().ExecContext(t.Context(), `UPDATE meta_connections SET state = 'connected',
		page_id = $2, page_name = 'Página', ad_account_id = 'act_1', ad_account_name = 'Conta', ad_account_currency = 'BRL',
		dataset_id = '3', dataset_name = 'Dados' WHERE tenant_id = $1`, tenant.String(), page); err != nil {
		t.Fatal(err)
	}
	return page
}

// TestMetaWebhookEvent stores a change for the store whose Page it names,
// once, answers unknown for a Page no store connected, refuses a malformed
// id, and runs only in an empty scope (0037).
func TestMetaWebhookEvent(t *testing.T) {
	t.Parallel()
	w := seed(t)
	app := env.Open(t, pgtest.App)
	page := connectPage(t, w.b)
	leadgen := fmt.Sprint(rand.Int64N(1e15) + 1)
	call := func(scope appshared.Scope, page, leadgen string) (string, error) {
		var out string
		err := inScope(t, app, scope, func(ctx context.Context, tx *sql.Tx) error {
			return tx.QueryRowContext(ctx, `SELECT meta_webhook_event($1, $2, '77', '88', now())`, page, leadgen).Scan(&out)
		})
		return out, err
	}
	// The app's own connection, no scope set: each call commits.
	for _, step := range []struct{ page, leadgen, want string }{
		{page, leadgen, "stored"}, {page, leadgen, "duplicate"}, {"999999999999999999", leadgen, "unknown"},
	} {
		var got string
		err := app.QueryRowContext(t.Context(), `SELECT meta_webhook_event($1, $2, '77', '88', now())`, step.page, step.leadgen).Scan(&got)
		if err != nil || got != step.want {
			t.Errorf("meta_webhook_event(%s): %q, %v; want %q", step.page, got, err, step.want)
		}
	}
	if _, err := call(appshared.Scope{}, page, "12a"); sqlState(err) != "22023" {
		t.Errorf("a malformed leadgen id: %v, want 22023", err)
	}
	for name, scope := range map[string]appshared.Scope{
		"staff": storeA(w), "system": systemScope(w), "store page": storePage(w), "client": asClient(w.account),
	} {
		if _, err := call(scope, page, "5"); sqlState(err) != "42501" {
			t.Errorf("meta_webhook_event in a %s scope: %v, want 42501", name, err)
		}
	}
	var stores []string
	rows, err := env.Seeder(t).DB().QueryContext(t.Context(), `SELECT tenant_id::text FROM meta_events WHERE leadgen_id = $1`, leadgen)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatal(err)
		}
		stores = append(stores, s)
	}
	if !slices.Equal(stores, []string{w.b.String()}) {
		t.Errorf("the event is stored for %v, want B's once", stores)
	}
}

// TestMetaFnRole pins encomendo_meta_fn: no login and nothing inherited; it
// owns meta_webhook_event alone and reads only which store connected a Page,
// in an empty scope (0037).
func TestMetaFnRole(t *testing.T) {
	t.Parallel()
	db := env.Seeder(t).DB()
	var login, super, bypass, inherit, ownerInherits bool
	if err := db.QueryRowContext(t.Context(), `SELECT r.rolcanlogin, r.rolsuper, r.rolbypassrls, r.rolinherit,
		m.inherit_option FROM pg_roles r
		JOIN pg_auth_members m ON m.roleid = r.oid AND m.member = 'encomendo_owner'::regrole
		WHERE r.rolname = 'encomendo_meta_fn'`).Scan(&login, &super, &bypass, &inherit, &ownerInherits); err != nil {
		t.Fatal(err)
	}
	if login || super || bypass || inherit || ownerInherits {
		t.Errorf("encomendo_meta_fn login %v super %v bypassrls %v inherit %v, owner inherits it %v; want all false",
			login, super, bypass, inherit, ownerInherits)
	}
	for name, c := range map[string]struct {
		query string
		want  []string
	}{
		"owned": {`SELECT p.proname || ' ' || p.prosecdef FROM pg_proc p WHERE p.proowner = 'encomendo_meta_fn'::regrole
			UNION ALL SELECT c.relname FROM pg_class c WHERE c.relowner = 'encomendo_meta_fn'::regrole`,
			[]string{"meta_webhook_event true", "meta_whatsapp_event true"}},
		"table grants": {`SELECT table_name || ' ' || privilege_type FROM information_schema.role_table_grants
			WHERE grantee = 'encomendo_meta_fn'`, nil},
		"column grants": {`SELECT table_name || '.' || column_name || ' ' || privilege_type FROM information_schema.column_privileges
			WHERE grantee = 'encomendo_meta_fn'`, []string{
			"meta_connections.page_id SELECT", "meta_connections.tenant_id SELECT", "meta_events.dedupe_key INSERT",
			"meta_events.error_code INSERT", "meta_events.form_id INSERT", "meta_events.from_phone INSERT",
			"meta_events.id INSERT", "meta_events.kind INSERT", "meta_events.leadgen_id INSERT", "meta_events.meta_ad_id INSERT",
			"meta_events.occurred_at INSERT", "meta_events.reason INSERT", "meta_events.ref_id INSERT",
			"meta_events.status INSERT", "meta_events.tenant_id INSERT",
			"whatsapp_accounts.tenant_id SELECT", "whatsapp_accounts.waba_id SELECT",
		}},
		"policies": {`SELECT tablename || '.' || policyname || ' ' || cmd || ' ' || coalesce(qual, with_check) FROM pg_policies
			WHERE 'encomendo_meta_fn' = ANY(roles)`, []string{
			"meta_connections.meta_fn_read SELECT " + emptyScopeQual,
			"meta_events.meta_fn_insert INSERT " + emptyScopeQual,
			"whatsapp_accounts.meta_fn_read SELECT " + emptyScopeQual,
		}},
	} {
		if got := tableNames(t, db, c.query); !slices.Equal(got, c.want) {
			t.Errorf("%s = %v, want %v", name, got, c.want)
		}
	}
}

// setCNPJ gives tenant, as the superuser, a whole "Endereço de envio" whose
// document is a CNPJ.
func setCNPJ(t *testing.T, tenant shared.TenantID) {
	t.Helper()
	setOrigin(t, tenant, "69005000", true)
	if _, err := env.Seeder(t).DB().ExecContext(t.Context(), `UPDATE shipping_settings SET origin_document_kind = 'cnpj',
		origin_document = '11222333000181' WHERE tenant_id = $1`, tenant.String()); err != nil {
		t.Fatal(err)
	}
}

// TestStorePrivacy: the store page reads its own store's name, WhatsApp and
// footer e-mail, and the document only when it is a CNPJ: a CPF never
// leaves the function, and another store's data never come back. Every
// other scope is refused (0036, rule 7).
func TestStorePrivacy(t *testing.T) {
	t.Parallel()
	w := seed(t)
	app := env.Open(t, pgtest.App)
	db := env.Seeder(t).DB()
	setOrigin(t, w.a, "69005000", true) // a CPF
	setCNPJ(t, w.b)
	for _, tenant := range []shared.TenantID{w.a, w.b} {
		if _, err := db.ExecContext(t.Context(), `UPDATE tenant_settings SET whatsapp_phone = '5592991234567' WHERE tenant_id = $1`,
			tenant.String()); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.ExecContext(t.Context(), `INSERT INTO storefronts (tenant_id, footer) VALUES ($1, '{"email": "loja@b.com"}')
		ON CONFLICT (tenant_id) DO UPDATE SET footer = excluded.footer`, w.b.String()); err != nil {
		t.Fatal(err)
	}
	read := func(scope appshared.Scope) (name, cnpj, email string, err error) {
		err = inScope(t, app, scope, func(ctx context.Context, tx *sql.Tx) error {
			var c, e sql.NullString
			err := tx.QueryRowContext(ctx, `SELECT store_name, cnpj, email FROM store_privacy()`).Scan(&name, &c, &e)
			cnpj, email = c.String, e.String
			return err
		})
		return name, cnpj, email, err
	}
	if _, cnpj, _, err := read(storePage(w)); err != nil || cnpj != "" {
		t.Errorf("a store whose document is a CPF answered %q, %v", cnpj, err)
	}
	if _, cnpj, email, err := read(appshared.Scope{TenantID: w.b, Store: true}); err != nil || cnpj != "11222333000181" || email != "loja@b.com" {
		t.Errorf("a CNPJ store answered %q %q, %v", cnpj, email, err)
	}
	for name, scope := range map[string]appshared.Scope{"staff": storeA(w), "system": systemScope(w), "empty": {}, "client": asClient(w.account)} {
		if _, _, _, err := read(scope); sqlState(err) != "42501" {
			t.Errorf("store_privacy in a %s scope: %v, want 42501", name, err)
		}
	}
	var leaked int
	if err := inScope(t, app, storePage(w), func(ctx context.Context, tx *sql.Tx) error {
		return tx.QueryRowContext(ctx, `SELECT count(*) FROM store_privacy() WHERE cnpj = '12345678909'`).Scan(&leaked)
	}); err != nil || leaked != 0 {
		t.Errorf("the CPF came back %d times, %v", leaked, err)
	}
}

// TestLeads_AuditKeepsNoPersonalData: a lead inserted, moved and erased is
// audited without its name, WhatsApp or e-mail; a correction of those alone
// is no entry (0037).
func TestLeads_AuditKeepsNoPersonalData(t *testing.T) {
	t.Parallel()
	w := seed(t)
	app := env.Open(t, pgtest.App)
	err := inScope(t, app, storeA(w), func(ctx context.Context, tx *sql.Tx) error {
		var id string
		if err := tx.QueryRowContext(ctx, `INSERT INTO leads (tenant_id, id, name, phone, email, status, source_kind,
			last_activity_at, created_at, created_by) VALUES ($1, gen_random_uuid(), 'Rita Lima', '5511912345678', 'rita@x.com',
			'new', 'staff', now(), now(), $2) RETURNING id`, w.a.String(), w.ownerA.String()).Scan(&id); err != nil {
			return err
		}
		for _, stmt := range []string{
			`UPDATE leads SET name = 'Rita L.', email = NULL, last_activity_at = now() WHERE id = $1`,
			`UPDATE leads SET status = 'talking' WHERE id = $1`,
			`UPDATE leads SET name = NULL, phone = NULL, email = NULL, anonymized_at = now() WHERE id = $1`,
		} {
			if _, err := tx.ExecContext(ctx, stmt, id); err != nil {
				return err
			}
		}
		var rows, leaked int
		err := tx.QueryRowContext(ctx, `SELECT count(*), count(*) FILTER (WHERE coalesce(old_row, '{}') ?| '{name,phone,email}'
			OR coalesce(new_row, '{}') ?| '{name,phone,email}' OR coalesce(old_row::text, '') || coalesce(new_row::text, '') LIKE '%Rita%')
			FROM audit_log WHERE table_name = 'leads' AND (new_row ->> 'id' = $1 OR old_row ->> 'id' = $1)`, id).Scan(&rows, &leaked)
		if err == nil && (rows != 3 || leaked != 0) {
			t.Errorf("audit rows %d (want 3: insert, move, erasure), with personal data %d", rows, leaked)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

// TestLeadEntries_OnlyErased: an entry's answers, opt-in and text may only
// become null; nothing else of it ever changes (lead_entries_erase_only).
func TestLeadEntries_OnlyErased(t *testing.T) {
	t.Parallel()
	w := seed(t)
	app := env.Open(t, pgtest.App)
	for stmt, ok := range map[string]bool{
		`UPDATE lead_entries SET text = NULL`:    true,
		`UPDATE lead_entries SET text = 'outro'`: false,
		`UPDATE lead_entries SET answers = '[]'`: false,
		`UPDATE lead_entries SET at = now()`:     false,
		`UPDATE lead_entries SET kind = 'note'`:  false,
	} {
		err := inScope(t, app, storeA(w), func(ctx context.Context, tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, stmt)
			return err
		})
		if (err == nil) != ok {
			t.Errorf("%s: err = %v, want allowed %v", stmt, err, ok)
		}
	}
}

// TestLeads_OnePhonePerStoreAmongNotErased: a second lead with a WhatsApp is
// refused while the first is not erased, and allowed once it is; another
// store may hold the same number.
func TestLeads_OnePhonePerStoreAmongNotErased(t *testing.T) {
	t.Parallel()
	w := seed(t)
	app := env.Open(t, pgtest.App)
	phone := fmt.Sprintf("55929%08d", rand.IntN(1e8))
	insert := func(scope appshared.Scope) error {
		return inScope(t, app, scope, func(ctx context.Context, tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, `INSERT INTO leads (tenant_id, id, name, phone, status, source_kind, last_activity_at,
				created_at) VALUES ($1, gen_random_uuid(), 'Ana', $2, 'new', 'meta_form', now(), now())`, scope.TenantID.String(), phone)
			return err
		})
	}
	db := env.Seeder(t).DB()
	if _, err := db.ExecContext(t.Context(), `INSERT INTO leads (tenant_id, id, name, phone, status, source_kind, last_activity_at,
		created_at) VALUES ($1, gen_random_uuid(), 'Ana', $2, 'new', 'meta_form', now(), now())`, w.a.String(), phone); err != nil {
		t.Fatal(err)
	}
	if err := insert(storeA(w)); sqlState(err) != "23505" {
		t.Errorf("a second lead with the WhatsApp: %v, want 23505", err)
	}
	if err := insert(appshared.Scope{TenantID: w.b, UserID: w.ownerB}); err != nil {
		t.Errorf("the same WhatsApp in another store: %v", err)
	}
	if _, err := db.ExecContext(t.Context(), `UPDATE leads SET name = NULL, phone = NULL, email = NULL, anonymized_at = now()
		WHERE tenant_id = $1 AND phone = $2`, w.a.String(), phone); err != nil {
		t.Fatal(err)
	}
	if err := insert(storeA(w)); err != nil {
		t.Errorf("the WhatsApp of an erased lead: %v", err)
	}
	for name, stmt := range map[string]string{
		"an erased lead with a name": `UPDATE leads SET name = 'X' WHERE anonymized_at IS NOT NULL AND tenant_id = $1`,
		"a lead without a phone":     `UPDATE leads SET phone = NULL WHERE anonymized_at IS NULL AND tenant_id = $1`,
	} {
		if _, err := db.ExecContext(t.Context(), stmt, w.a.String()); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

// TestMetaEvents_PlatformReadsStoreAndState: the worker's store list reads
// an event's store, kind and state (0039: leadgen or WhatsApp), never an id
// at Meta or a number.
func TestMetaEvents_PlatformReadsStoreAndState(t *testing.T) {
	t.Parallel()
	db := env.Seeder(t).DB()
	got := tableNames(t, db, `SELECT column_name FROM information_schema.column_privileges
		WHERE table_name = 'meta_events' AND grantee = 'encomendo_platform' AND privilege_type = 'SELECT' ORDER BY 1`)
	if want := []string{"kind", "state", "tenant_id"}; !slices.Equal(got, want) {
		t.Errorf("platform reads %v of meta_events, want %v", got, want)
	}
}

// TestStoreFn_ReadsNoSenderDocumentNorFooter: the store functions' role
// reads the generated origin_cnpj and footer_email for store_privacy, never
// the sender's document (a CPF included), its kind or the whole footer
// (0036).
func TestStoreFn_ReadsNoSenderDocumentNorFooter(t *testing.T) {
	t.Parallel()
	db := env.Seeder(t).DB()
	for table, cols := range map[string][]string{
		"shipping_settings": {"origin_document", "origin_document_kind", "origin_name", "origin_phone", "origin_email"},
		"storefronts":       {"footer"},
	} {
		for _, c := range cols {
			var can bool
			if err := db.QueryRowContext(t.Context(), `SELECT has_column_privilege('encomendo_store_fn', $1, $2, 'SELECT')`,
				table, c).Scan(&can); err != nil {
				t.Fatal(err)
			}
			if can {
				t.Errorf("encomendo_store_fn reads %s.%s", table, c)
			}
		}
	}
}

// TestLeadEntries_FollowADeletedAd: a deleted ad leaves its entries with no
// ad, through the foreign key's SET NULL, which the erase-only trigger lets
// through.
func TestLeadEntries_FollowADeletedAd(t *testing.T) {
	t.Parallel()
	w := seed(t)
	db := env.Seeder(t).DB()
	var ad, entry string
	if err := db.QueryRowContext(t.Context(), `WITH `+cteAd+`, `+cteLead+`
		INSERT INTO lead_entries (tenant_id, id, lead_id, kind, at, leadgen_id, answers, ad_id)
		SELECT l.tenant_id, gen_random_uuid(), l.id, 'form', now(), (floor(random() * 1e12))::bigint::text, '[]', ad.id
		FROM l, ad RETURNING ad_id::text, id::text`, w.a.String()).Scan(&ad, &entry); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(t.Context(), `DELETE FROM ads WHERE id = $1`, ad); err != nil {
		t.Fatalf("delete the ad: %v", err)
	}
	var left sql.NullString
	if err := db.QueryRowContext(t.Context(), `SELECT ad_id::text FROM lead_entries WHERE id = $1`, entry).Scan(&left); err != nil || left.Valid {
		t.Errorf("the entry's ad = %v (%v), want none", left, err)
	}
}
