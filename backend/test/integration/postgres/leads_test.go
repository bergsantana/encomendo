//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/adapter/postgres"
	"github.com/bergsantana/encomendo/backend/internal/adapter/system"
	appads "github.com/bergsantana/encomendo/backend/internal/app/ads"
	appleads "github.com/bergsantana/encomendo/backend/internal/app/leads"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/test/contract/adsports"
	"github.com/bergsantana/encomendo/backend/test/contract/leadsports"
	"github.com/bergsantana/encomendo/backend/test/integration/pgtest"
)

// seedAd writes, as the superuser, a sent lead form ad of tenant with the
// Meta ad id metaAdID and returns its id.
func seedAd(t *testing.T, w *orderWorld, tenant shared.TenantID, name, metaAdID string) shared.ID {
	t.Helper()
	id := orderedID()
	if _, err := w.seed.DB().ExecContext(t.Context(), `INSERT INTO ads (tenant_id, id, kind, name, text, target_kind,
		photo_source, status, daily_budget_cents, area_city_key, area_city_name, area_radius_km, starts_on, created_by,
		lead_form_asks_email, lead_form_asks_opt_in, meta_campaign_id, meta_adset_id, meta_creative_id, meta_ad_id)
		VALUES ($1, $2, 'lead_form', $3, 'T', 'page', 'store_cover', 'active', 2000, '1', 'Campinas', 10, current_date,
		gen_random_uuid(), false, true, '1', '2', '3', $4)`, tenant.String(), id.String(), name, metaAdID); err != nil {
		t.Fatal(err)
	}
	return id
}

// The leads repository's contract (0037), the same suite the in-memory fake
// passes, as encomendo_app against real rows, RLS, the partial unique
// indexes, the erase-only trigger and the column grants.
func TestLeads_Contract(t *testing.T) {
	w := newOrderWorld(t)
	leadsports.RunRepository(t, func(*testing.T) leadsports.RepositoryHarness {
		return leadsports.RepositoryHarness{
			Leads: postgres.NewLeads(system.NewIDs()), Tx: w.tx, Now: dbNow, NewID: orderedID,
			NewStore: func(t *testing.T) leadsports.Store {
				tenant, user := w.store(t)
				return leadsports.Store{Tenant: tenant, User: user}
			},
			Ad: func(t *testing.T, s leadsports.Store) shared.ID {
				return seedAd(t, w, s.Tenant, "Anúncio", orderedNumber())
			},
		}
	})
}

// connectMeta connects tenant to a new Page as the superuser and returns
// the Page's id.
func connectMeta(t *testing.T, w *orderWorld, tenant shared.TenantID, state string) string {
	t.Helper()
	page := orderedNumber()
	if _, err := w.seed.DB().ExecContext(t.Context(), `INSERT INTO meta_connections (tenant_id, state, business_id,
		token_ciphertext, token_key_id, connected_by, connected_at, page_id, page_name, ad_account_id, ad_account_name,
		ad_account_currency, dataset_id, dataset_name)
		VALUES ($1, $2, '4242', '\x01', 'k1', gen_random_uuid(), now(), $3, 'P', 'act_1', 'C', 'BRL', '9', 'D')`,
		tenant.String(), state, page); err != nil {
		t.Fatal(err)
	}
	return page
}

// The webhook's inbox stores a change for the store of its Page, once, in
// an empty scope only; the worker reads it pending in the store's system
// scope and marks it; the platform list names the store while it is
// pending and connected.
func TestMetaWebhooks_InboxAndEvents(t *testing.T) {
	w := newOrderWorld(t)
	ctx := context.Background()
	tenant, user := w.store(t)
	page := connectMeta(t, w, tenant, "connected")
	inbox, events := postgres.NewMetaWebhooks(w.tx), postgres.NewLeadEvents()
	change := appleads.Change{PageID: page, LeadgenID: orderedNumber(), FormID: "55", MetaAdID: "66", CreatedAt: dbNow()}
	for _, want := range []appleads.WebhookOutcome{appleads.WebhookStored, appleads.WebhookDuplicate} {
		if got, err := inbox.Store(ctx, change); err != nil || got != want {
			t.Fatalf("store: %s, %v; want %s", got, err, want)
		}
	}
	if got, err := inbox.Store(ctx, appleads.Change{PageID: orderedNumber(), LeadgenID: "1"}); err != nil || got != appleads.WebhookUnknown {
		t.Errorf("another Page: %s, %v", got, err)
	}
	if _, err := inbox.Store(ctx, appleads.Change{PageID: page, LeadgenID: "x1"}); !errors.Is(err, shared.ErrInvalid) {
		t.Errorf("a malformed id: %v", err)
	}
	staff := appshared.WithScope(ctx, appshared.Scope{TenantID: tenant, UserID: user})
	if _, err := inbox.Store(staff, change); err == nil {
		t.Error("the inbox ran in a staff scope")
	}
	listed, err := postgres.NewPlatformStores(openPlatform(t)).WithLeadEventsToApply(ctx)
	if err != nil || !slices.Contains(listed, tenant) {
		t.Errorf("the platform list = %v, %v; want the store", listed, err)
	}
	system := appshared.WithScope(ctx, appshared.Scope{TenantID: tenant, System: true})
	err = w.tx.WithinTx(system, func(ctx context.Context) error {
		pending, err := events.Pending(ctx, 10)
		if err != nil {
			return err
		}
		if len(pending) != 1 || pending[0].LeadgenID != change.LeadgenID || pending[0].FormID != "55" {
			t.Errorf("pending = %+v", pending)
		}
		return events.Done(ctx, pending[0].ID, appleads.EventApplied, dbNow())
	})
	if err != nil {
		t.Fatal(err)
	}
	_ = w.tx.WithinTx(system, func(ctx context.Context) error {
		if pending, err := events.Pending(ctx, 10); err != nil || len(pending) != 0 {
			t.Errorf("after Done: %d pending, %v", len(pending), err)
		}
		return nil
	})
}

// LeadRefs finds the store's own ads by Meta id and names them, never
// another store's.
func TestLeadRefs(t *testing.T) {
	w := newOrderWorld(t)
	a, userA := w.store(t)
	b, _ := w.store(t)
	metaAd := orderedNumber()
	adA := seedAd(t, w, a, "Banco de couro", metaAd)
	adB := seedAd(t, w, b, "Outro", orderedNumber())
	refs := postgres.NewLeadRefs()
	err := w.tx.WithinTx(appshared.WithScope(context.Background(), appshared.Scope{TenantID: a, UserID: userA}), func(ctx context.Context) error {
		id, found, err := refs.AdByMetaID(ctx, metaAd)
		if err != nil || !found || id != adA {
			t.Errorf("AdByMetaID = %s %v %v", id, found, err)
		}
		names, err := refs.AdNames(ctx, []shared.ID{adA, adB})
		if err != nil || len(names) != 1 || names[adA] != "Banco de couro" {
			t.Errorf("AdNames = %v, %v; want store A's only", names, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// The ads settings row is inserted at version 0, updated at its version, and
// a stale save is a conflict (0036).
func TestAdsSettings(t *testing.T) {
	w := newOrderWorld(t)
	tenant, user := w.store(t)
	settings := postgres.NewAdsSettings()
	ctx := appshared.WithScope(context.Background(), appshared.Scope{TenantID: tenant, UserID: user})
	run := func(fn func(ctx context.Context) error) error { return w.tx.WithinTx(ctx, fn) }
	read := func() appads.StoredSettings {
		var s appads.StoredSettings
		if err := run(func(ctx context.Context) error { var err error; s, err = settings.Get(ctx); return err }); err != nil {
			t.Fatal(err)
		}
		return s
	}
	if got := read(); got != (appads.StoredSettings{}) {
		t.Errorf("a store that never saved: %+v", got)
	}
	if err := run(func(ctx context.Context) error { return settings.Save(ctx, "https://loja.com/p", 0) }); err != nil {
		t.Fatal(err)
	}
	if err := run(func(ctx context.Context) error { return settings.Save(ctx, "https://x.com", 0) }); !errors.Is(err, shared.ErrVersionConflict) {
		t.Errorf("a second first save: %v", err)
	}
	if err := run(func(ctx context.Context) error { return settings.Save(ctx, "", 1) }); err != nil {
		t.Fatal(err)
	}
	if got := read(); got.PrivacyURL != "" || got.Version != 2 {
		t.Errorf("after removing the link: %+v", got)
	}
	if err := run(func(ctx context.Context) error { return settings.Save(ctx, "http://insecure.com", 2) }); err == nil {
		t.Error("the table took a link that is not https")
	}
}

// StorePrivacy reads the notice's data in a store page scope: the CNPJ only,
// never a CPF (0036).
func TestStorePrivacy(t *testing.T) {
	w := newOrderWorld(t)
	tenant, user := w.store(t)
	db := w.seed.DB()
	if _, err := db.ExecContext(t.Context(), `UPDATE tenant_settings SET whatsapp_phone = '5592991234567' WHERE tenant_id = $1`, tenant.String()); err != nil {
		t.Fatal(err)
	}
	read := func(scope appshared.Scope) (appleads.PrivacyFacts, error) {
		var f appleads.PrivacyFacts
		err := w.tx.WithinTx(appshared.WithScope(context.Background(), scope), func(ctx context.Context) error {
			var err error
			f, err = postgres.NewStorePrivacy().Privacy(ctx)
			return err
		})
		return f, err
	}
	page := appshared.Scope{TenantID: tenant, Store: true}
	f, err := read(page)
	if err != nil || f.StoreName == "" || f.WhatsApp != "5592991234567" || f.CNPJ != "" {
		t.Errorf("privacy = %+v, %v", f, err)
	}
	if _, err := read(appshared.Scope{TenantID: tenant, UserID: user}); err == nil {
		t.Error("a staff scope read the store page's notice")
	}
}

// TestMigration0037_UpDownUp: 0036 and 0037 go down with rows in their
// tables and come up again, as CI runs it.
func TestMigration0037_UpDownUp(t *testing.T) {
	fresh := pgtest.StartForTest(t)
	provider := fresh.Provider(t)
	ctx := t.Context()
	if _, err := provider.UpTo(ctx, 37); err != nil {
		t.Fatalf("up to 37: %v", err)
	}
	db := fresh.Open(t, pgtest.Superuser)
	if _, err := db.ExecContext(ctx, `WITH t AS (INSERT INTO tenants (id, slug, name) VALUES (gen_random_uuid(), 'loja-leads', 'Loja')
		RETURNING id), s AS (INSERT INTO ads_settings (tenant_id) SELECT id FROM t),
		l AS (INSERT INTO leads (tenant_id, id, name, phone, status, source_kind, last_activity_at, created_at)
		SELECT id, gen_random_uuid(), 'Ana', '5592991234567', 'new', 'meta_form', now(), now() FROM t RETURNING tenant_id, id)
		INSERT INTO lead_entries (tenant_id, id, lead_id, kind, at, leadgen_id, answers)
		SELECT tenant_id, gen_random_uuid(), id, 'form', now(), '1', '[]' FROM l`); err != nil {
		t.Fatalf("write a lead at 37: %v", err)
	}
	if _, err := provider.DownTo(ctx, 35); err != nil {
		t.Fatalf("down to 35: %v", err)
	}
	var left int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM information_schema.tables
		WHERE table_name IN ('leads', 'lead_entries', 'meta_events', 'ads_settings')`).Scan(&left); err != nil || left != 0 {
		t.Errorf("phase 3 tables after down = %d (err %v), want gone", left, err)
	}
	if _, err := provider.Up(ctx); err != nil {
		t.Fatalf("up again: %v", err)
	}
}

// The ads settings' and the inbox's contracts, the suites the fakes pass,
// against Postgres (0036, 0037).
func TestAdsSettingsAndInbox_Contract(t *testing.T) {
	w := newOrderWorld(t)
	adsports.RunSettings(t, func(*testing.T) adsports.SettingsHarness {
		return adsports.SettingsHarness{Settings: postgres.NewAdsSettings(), Tx: w.tx, NewStore: func(t *testing.T) adsports.Store {
			tenant, user := w.store(t)
			return adsports.Store{Tenant: tenant, User: user}
		}}
	})
	leadsports.RunEvents(t, func(*testing.T) leadsports.EventsHarness {
		return leadsports.EventsHarness{
			Inbox: postgres.NewMetaWebhooks(w.tx), Events: postgres.NewLeadEvents(), Tx: w.tx, Now: dbNow, NewMetaID: orderedNumber,
			NewStore: func(t *testing.T) leadsports.Store {
				tenant, user := w.store(t)
				return leadsports.Store{Tenant: tenant, User: user}
			},
			Connect: func(t *testing.T, s leadsports.Store) string { return connectMeta(t, w, s.Tenant, "connected") },
		}
	})
}
