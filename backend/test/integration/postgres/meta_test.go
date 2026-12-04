//go:build integration

package postgres_test

import (
	"encoding/binary"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/postgres"
	"github.com/bergsantana/encomendo/backend/internal/domain/catalog"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/test/contract/adsports"
	"github.com/bergsantana/encomendo/backend/test/integration/pgtest"
)

// The Meta connection repository's contract, the same suite the in-memory
// fake passes (test/contract/adsports), as encomendo_app against real rows,
// RLS and the column grants of 0034.
func TestMetaConnections_Contract(t *testing.T) {
	w := newOrderWorld(t)
	adsports.RunConnections(t, func(*testing.T) adsports.ConnectionsHarness {
		return adsports.ConnectionsHarness{
			Connections: postgres.NewMetaConnections(), Tx: w.tx, Now: dbNow,
			NewStore: func(t *testing.T) adsports.Store {
				tenant, user := w.store(t)
				return adsports.Store{Tenant: tenant, User: user}
			},
		}
	})
}

// The ads repository's contract (0035), the same suite the in-memory fake
// passes, as encomendo_app against real rows, RLS, the target trigger and
// the column grants.
func TestAds_Contract(t *testing.T) {
	w := newOrderWorld(t)
	adsports.RunAds(t, func(*testing.T) adsports.AdsHarness {
		return adsports.AdsHarness{
			Ads: postgres.NewAds(), Tx: w.tx, Now: dbNow, NewID: orderedID,
			NewStore: func(t *testing.T) adsports.Store {
				tenant, user := w.store(t)
				return adsports.Store{Tenant: tenant, User: user}
			},
			Item: func(t *testing.T, s adsports.Store) shared.ID {
				return shared.ID(seedStockCatalogItem(t, w, s.Tenant))
			},
			Order: func(t *testing.T, s adsports.Store, ad shared.ID, o adsports.OrderOfAd) {
				orderOfAd(t, w, s.Tenant, ad, o)
			},
		}
	})
}

// orderOfAd stores an order of tenant that came from ad's form, with the
// total, day and state o says, past RLS where the app never writes them.
func orderOfAd(t *testing.T, w *orderWorld, tenant shared.TenantID, ad shared.ID, o adsports.OrderOfAd) {
	t.Helper()
	id, _ := w.order(t, tenant, catalog.ModeToOrder, 1)
	db := w.seed.DB()
	if _, err := db.ExecContext(t.Context(), `INSERT INTO order_ad_sources (tenant_id, order_id, via, ad_id)
		VALUES ($1, $2, 'lead_form', $3)`, tenant.String(), id.String(), ad.String()); err != nil {
		t.Fatal(err)
	}
	cancelled := "NULL"
	if o.Cancelled {
		cancelled = "now()"
	}
	reason := "NULL"
	if o.Cancelled {
		reason = "'Desistiu'"
	}
	if _, err := db.ExecContext(t.Context(), `UPDATE orders SET subtotal_cents = $2, discount_cents = 0, freight_cents = 0,
		created_at = $3, cancelled_at = `+cancelled+`, cancel_reason = `+reason+` WHERE id = $1`,
		id.String(), o.TotalCents, o.PlacedAt); err != nil {
		t.Fatal(err)
	}
}

// TestPlatformStores_WithAdsToPoll: the worker's list names the active
// stores with a connected Meta link and an ad to read, and no other.
func TestPlatformStores_WithAdsToPoll(t *testing.T) {
	w := newOrderWorld(t)
	db := w.seed.DB()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.ExecContext(t.Context(), q, args...); err != nil {
			t.Fatal(err)
		}
	}
	connect := func(tenant shared.TenantID, state string) {
		exec(`INSERT INTO meta_connections (tenant_id, state, business_id, token_ciphertext, token_key_id, connected_by,
			connected_at, page_id, page_name, ad_account_id, ad_account_name, ad_account_currency, dataset_id, dataset_name)
			VALUES ($1, $2, '4242', '\x01', 'k1', gen_random_uuid(), now(), $3, 'P', 'act_1', 'C', 'BRL', '9', 'D')`,
			tenant.String(), state, orderedNumber())
	}
	ad := func(tenant shared.TenantID, status string, ended string) {
		exec(`INSERT INTO ads (tenant_id, id, kind, name, text, target_kind, photo_source, status, daily_budget_cents,
			area_city_key, area_city_name, area_radius_km, starts_on, created_by, meta_campaign_id, meta_adset_id,
			meta_creative_id, meta_ad_id, ended_at)
			VALUES ($1, gen_random_uuid(), 'traffic', 'A', 'T', 'page', 'store_cover', $2, 2000, '1', 'Campinas', 10,
			current_date, gen_random_uuid(), '1', '2', '3', $3, `+ended+`)`, tenant.String(), status, orderedNumber())
	}
	active, _ := w.store(t)
	connect(active, "connected")
	ad(active, "active", "NULL")
	reconnect, _ := w.store(t)
	connect(reconnect, "needs_reconnect")
	ad(reconnect, "active", "NULL")
	endedLongAgo, _ := w.store(t)
	connect(endedLongAgo, "connected")
	ad(endedLongAgo, "ended", "now() - interval '8 days'")
	endedLately, _ := w.store(t)
	connect(endedLately, "connected")
	ad(endedLately, "ended", "now() - interval '2 days'")
	got, err := postgres.NewPlatformStores(openPlatform(t)).WithAdsToPoll(t.Context(), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	for tenant, want := range map[shared.TenantID]bool{active: true, reconnect: false, endedLongAgo: false, endedLately: true} {
		if slices.Contains(got, tenant) != want {
			t.Errorf("store %s listed = %v, want %v", tenant, !want, want)
		}
	}
}

// orderedNumber is a numeric id no other row of the test database has.
func orderedNumber() string {
	id := orderedID()
	return strconv.FormatUint(binary.BigEndian.Uint64(id[8:])%1_000_000_000_000, 10)
}

// TestMigration0035_UpDownUp: 0035 makes ads and ad_results, goes down with
// rows in them, and comes up again, as CI runs it.
func TestMigration0035_UpDownUp(t *testing.T) {
	fresh := pgtest.StartForTest(t)
	provider := fresh.Provider(t)
	ctx := t.Context()
	if _, err := provider.UpTo(ctx, 35); err != nil {
		t.Fatalf("up to 35: %v", err)
	}
	db := fresh.Open(t, pgtest.Superuser)
	if _, err := db.ExecContext(ctx, `WITH t AS (INSERT INTO tenants (id, slug, name) VALUES (gen_random_uuid(), 'loja-ads', 'Loja')
		RETURNING id), a AS (INSERT INTO ads (tenant_id, id, kind, name, text, target_kind, photo_source, status,
		daily_budget_cents, area_city_key, area_city_name, area_radius_km, starts_on, created_by)
		SELECT id, gen_random_uuid(), 'traffic', 'A', 'T', 'page', 'store_cover', 'draft', 2000, '1', 'Campinas', 10,
		current_date, gen_random_uuid() FROM t RETURNING tenant_id, id)
		INSERT INTO ad_results (tenant_id, ad_id, day, spend_cents, fetched_at) SELECT tenant_id, id, current_date, 1, now() FROM a`); err != nil {
		t.Fatalf("write an ad at 35: %v", err)
	}
	if _, err := provider.DownTo(ctx, 34); err != nil {
		t.Fatalf("down to 34: %v", err)
	}
	var left int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM information_schema.tables WHERE table_name IN ('ads', 'ad_results')`).Scan(&left); err != nil || left != 0 {
		t.Errorf("ads tables after down = %d (err %v), want gone", left, err)
	}
	if _, err := provider.Up(ctx); err != nil {
		t.Fatalf("up again: %v", err)
	}
}

// TestMigration0034_UpDownUp: 0034 makes meta_connections, goes down with a
// row in it, and comes up again, as CI runs it.
func TestMigration0034_UpDownUp(t *testing.T) {
	fresh := pgtest.StartForTest(t)
	provider := fresh.Provider(t)
	ctx := t.Context()
	if _, err := provider.UpTo(ctx, 34); err != nil {
		t.Fatalf("up to 34: %v", err)
	}
	db := fresh.Open(t, pgtest.Superuser)
	if _, err := db.ExecContext(ctx, `WITH t AS (INSERT INTO tenants (id, slug, name) VALUES (gen_random_uuid(), 'loja-meta', 'Loja')
		RETURNING id) INSERT INTO meta_connections (tenant_id, state, business_id, token_ciphertext, token_key_id, connected_by, connected_at)
		SELECT id, 'choosing', '4242', '\x01', 'k1', gen_random_uuid(), now() FROM t`); err != nil {
		t.Fatalf("write a connection at 34: %v", err)
	}
	if _, err := provider.DownTo(ctx, 33); err != nil {
		t.Fatalf("down to 33: %v", err)
	}
	var left int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM information_schema.tables WHERE table_name = 'meta_connections'`).Scan(&left); err != nil || left != 0 {
		t.Errorf("meta_connections after down = %d (err %v), want gone", left, err)
	}
	if _, err := provider.Up(ctx); err != nil {
		t.Fatalf("up again: %v", err)
	}
}
