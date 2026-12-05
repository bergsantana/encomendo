//go:build integration

package postgres_test

import (
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/test/integration/pgtest"
)

// leadOptInRows writes, as the superuser at version 38, a store with four
// Interessados and their forms: Ana said yes twice, Bruno only no, Carla
// yes then no, and Davi's data were erased.
const leadOptInRows = `
	WITH t AS (INSERT INTO tenants (id, slug, name) VALUES (gen_random_uuid(), 'loja-optin', 'Loja') RETURNING id),
	l AS (INSERT INTO leads (tenant_id, id, name, phone, status, source_kind, last_activity_at, created_at, anonymized_at)
		SELECT t.id, gen_random_uuid(), v.name, v.phone, 'new', 'meta_form', now(), now(), v.erased
		FROM t, (VALUES ('Ana', '5519988880001', NULL::timestamptz), ('Bruno', '5519988880002', NULL),
			('Carla', '5519988880003', NULL), (NULL, NULL, now())) AS v(name, phone, erased)
		RETURNING tenant_id, id, name, phone)
	INSERT INTO lead_entries (tenant_id, id, lead_id, kind, at, leadgen_id, opt_in)
	SELECT l.tenant_id, gen_random_uuid(), l.id, 'form', f.at, (floor(random() * 1e12))::bigint::text, f.opt_in
	FROM l JOIN (VALUES ('Ana', $1::timestamptz, true), ('Ana', $2, true), ('Bruno', $1, false),
		('Carla', $1, true), ('Carla', $2, false), (NULL, $1, NULL)) AS f(name, at, opt_in)
		ON f.name IS NOT DISTINCT FROM l.name`

// TestMigration0039_UpDownUp: 0039 opens one lead_form aceite per number
// from the newest form whose opt-in was yes, of an Interessado not erased,
// with RLS back on after; it goes down with a WhatsApp event in the inbox,
// keeping the leadgen events, and comes up again.
func TestMigration0039_UpDownUp(t *testing.T) {
	fresh := pgtest.StartForTest(t)
	provider := fresh.Provider(t)
	ctx := t.Context()
	if _, err := provider.UpTo(ctx, 38); err != nil {
		t.Fatalf("up to 38: %v", err)
	}
	db := fresh.Open(t, pgtest.Superuser)
	older := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
	newer := older.Add(48 * time.Hour)
	if _, err := db.ExecContext(ctx, leadOptInRows, older, newer); err != nil {
		t.Fatalf("write the forms at 38: %v", err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO meta_events (tenant_id, id, kind, leadgen_id)
		SELECT id, gen_random_uuid(), 'leadgen', '42' FROM tenants WHERE slug = 'loja-optin'`); err != nil {
		t.Fatal(err)
	}
	if _, err := provider.UpTo(ctx, 39); err != nil {
		t.Fatalf("up to 39: %v", err)
	}
	rows, err := db.QueryContext(ctx, `SELECT c.phone, c.given_at, l.name FROM consents c JOIN leads l ON l.id = c.lead_id
		WHERE c.source = 'lead_form' AND c.closed_at IS NULL ORDER BY c.phone`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	type aceite struct {
		phone, name string
		at          time.Time
	}
	var got []aceite
	for rows.Next() {
		var a aceite
		if err := rows.Scan(&a.phone, &a.at, &a.name); err != nil {
			t.Fatal(err)
		}
		got = append(got, a)
	}
	if len(got) != 2 || got[0].name != "Ana" || !got[0].at.Equal(newer) || got[1].name != "Carla" || !got[1].at.Equal(older) {
		t.Errorf("backfilled aceites = %+v; want Ana at the newer yes and Carla at her yes", got)
	}
	var forced bool
	if err := db.QueryRowContext(ctx, `SELECT bool_and(relforcerowsecurity) FROM pg_class
		WHERE relname IN ('leads', 'lead_entries', 'consents')`).Scan(&forced); err != nil || !forced {
		t.Errorf("FORCE row level security after 0039 = %v (%v)", forced, err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO whatsapp_accounts (tenant_id, state, waba_id, phone_number_id, phone,
			name_status, quality, coexistence, token_ciphertext, token_key_id, checked_at, connected_by, connected_at)
		SELECT id, 'connected', '7001', '7002', '5519988880009', 'approved', 'high', false, '\x01', 'k1', now(),
			gen_random_uuid(), now() FROM tenants WHERE slug = 'loja-optin';
		INSERT INTO meta_events (tenant_id, id, kind, ref_id, from_phone, dedupe_key)
		SELECT id, gen_random_uuid(), 'stop', 'wamid.1', '5519988880001', 'wamid.1' FROM tenants WHERE slug = 'loja-optin'`); err != nil {
		t.Fatal(err)
	}
	if _, err := provider.DownTo(ctx, 38); err != nil {
		t.Fatalf("down to 38: %v", err)
	}
	var leadgen int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM meta_events`).Scan(&leadgen); err != nil || leadgen != 1 {
		t.Errorf("events after the down = %d (%v), want the leadgen one", leadgen, err)
	}
	if _, err := provider.UpTo(ctx, 39); err != nil {
		t.Fatalf("up to 39 again: %v", err)
	}
}
