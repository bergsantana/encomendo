//go:build integration

package postgres_test

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/bergsantana/encomendo/backend/internal/adapter/postgres"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/campaigns"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/test/integration/pgtest"
)

// planAd is a page ad of tenant, sent to Meta (in review) and stored
// through the ads repository as encomendo_app.
func planAd(t *testing.T, w *orderWorld, tenant shared.TenantID, user shared.UserID) *ads.Ad {
	t.Helper()
	area, err := ads.NewArea("2673660", "Campinas", 12, nil)
	if err != nil {
		t.Fatal(err)
	}
	start := shared.DateOf(dbNow(), time.UTC)
	sched, err := ads.NewSchedule(start, start.AddDays(9))
	if err != nil {
		t.Fatal(err)
	}
	daily, _ := shared.NewMoney(2000, ads.Currency)
	floor, _ := shared.NewMoney(600, ads.Currency)
	budget, err := ads.NewBudget(daily, floor)
	if err != nil {
		t.Fatal(err)
	}
	a, err := ads.New(ads.Spec{
		TenantID: tenant, ID: orderedID(), Kind: ads.KindTraffic, Name: "Anúncio", Text: "Texto",
		Target: ads.Target{Kind: ads.TargetPage}, Photo: ads.Photo{Source: ads.PhotoStoreCover}, Budget: budget,
		Area: area, Schedule: sched, CreatedBy: user,
	}, dbNow())
	if err != nil {
		t.Fatal(err)
	}
	refs := ads.MetaRefs{CampaignID: orderedNumber(), AdSetID: orderedNumber(), CreativeID: orderedNumber(), AdID: orderedNumber()}
	if err := a.Submit(ads.Progress{ImageHash: "abc123", Refs: refs}, dbNow()); err != nil {
		t.Fatal(err)
	}
	inScope(t, w, appshared.Scope{TenantID: tenant, UserID: user}, func(ctx context.Context) error {
		return postgres.NewAds().Insert(ctx, a)
	})
	return readAd(t, w, tenant, a.ID())
}

func readAd(t *testing.T, w *orderWorld, tenant shared.TenantID, id shared.ID) *ads.Ad {
	t.Helper()
	var out *ads.Ad
	inScope(t, w, appshared.Scope{TenantID: tenant, System: true}, func(ctx context.Context) error {
		var err error
		out, err = postgres.NewAds().ByID(ctx, id)
		return err
	})
	return out
}

func inScope(t *testing.T, w *orderWorld, scope appshared.Scope, fn func(ctx context.Context) error) {
	t.Helper()
	if err := w.tx.WithinTx(appshared.WithScope(context.Background(), scope), fn); err != nil {
		t.Fatal(err)
	}
}

// wantCheck fails unless err is a check violation (23514) of constraint.
func wantCheck(t *testing.T, what string, err error, constraint string) {
	t.Helper()
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "23514" || pgErr.ConstraintName != constraint {
		t.Errorf("%s: err = %v, want a check violation of %s", what, err, constraint)
	}
}

// TestMigration0047_AdPausedFor: an ad the system paused keeps its cause
// through the ads repository (0047's grant lets encomendo_app write it), in
// review and paused alike; resuming clears it. The database refuses an
// unknown cause, and a cause on a draft, ended or rejected ad, as
// domain/ads' Restore does.
func TestMigration0047_AdPausedFor(t *testing.T) {
	t.Parallel()
	w := newOrderWorld(t)
	tenant, user := w.store(t)
	system := appshared.Scope{TenantID: tenant, System: true}
	save := func(a *ads.Ad) *ads.Ad {
		t.Helper()
		inScope(t, w, system, func(ctx context.Context) error { return postgres.NewAds().Update(ctx, a) })
		return readAd(t, w, tenant, a.ID())
	}

	review := planAd(t, w, tenant, user)
	if changed, err := review.PauseFor(ads.PauseStoreSuspended, dbNow()); err != nil || !changed {
		t.Fatalf("PauseFor in review = %v, %v", changed, err)
	}
	if got := save(review); got.Status() != ads.StatusInReview || got.PausedFor() != ads.PauseStoreSuspended {
		t.Errorf("in review held = %s, %q; want in_review, store_suspended", got.Status(), got.PausedFor())
	}

	active := planAd(t, w, tenant, user)
	if err := active.Approve(dbNow()); err != nil {
		t.Fatal(err)
	}
	active = save(active)
	if changed, err := active.PauseFor(ads.PausePlan, dbNow()); err != nil || !changed {
		t.Fatalf("PauseFor active = %v, %v", changed, err)
	}
	paused := save(active)
	if paused.Status() != ads.StatusPaused || paused.PausedFor() != ads.PausePlan {
		t.Errorf("paused = %s, %q; want paused, plan", paused.Status(), paused.PausedFor())
	}
	if err := paused.Resume(shared.DateOf(dbNow(), time.UTC), dbNow()); err != nil {
		t.Fatal(err)
	}
	if got := save(paused); got.Status() != ads.StatusActive || got.PausedFor() != ads.PauseNone {
		t.Errorf("resumed = %s, %q; want active, no cause", got.Status(), got.PausedFor())
	}

	db := w.seed.DB()
	_, err := db.ExecContext(t.Context(), `UPDATE ads SET paused_for = 'bogus' WHERE id = $1`, review.ID().String())
	wantCheck(t, "an unknown cause", err, "ads_paused_for_check")
	_, err = db.ExecContext(t.Context(), `UPDATE ads SET status = 'ended', ended_at = now() WHERE id = $1`, review.ID().String())
	wantCheck(t, "a cause on an ended ad", err, "ads_paused_for_status")

	var grant bool
	if err := db.QueryRowContext(t.Context(), `SELECT has_column_privilege('encomendo_app', 'ads', 'paused_for', 'UPDATE')`).
		Scan(&grant); err != nil || !grant {
		t.Errorf("encomendo_app may update ads.paused_for = %v (err %v), want true", grant, err)
	}
}

// TestMigration0047_CampaignCancelledForThePlan: a campaign the system
// cancelled for the plan or a suspension saves through the campaigns
// repository with its reason and no member; an unknown reason is refused.
func TestMigration0047_CampaignCancelledForThePlan(t *testing.T) {
	t.Parallel()
	w := newOrderWorld(t)
	tenant, user := w.store(t)
	staff := appshared.Scope{TenantID: tenant, UserID: user}
	system := appshared.Scope{TenantID: tenant, System: true}
	repo := postgres.NewCampaigns()
	tpl, err := campaigns.NewTemplate(campaigns.TemplateSpec{
		TenantID: tenant, ID: orderedID(), Name: "Natal", Body: "Oi, {{1}}! Chegou o kit de Natal.", WABAID: orderedNumber(),
		CreatedBy: user,
	}, dbNow())
	if err != nil {
		t.Fatal(err)
	}
	inScope(t, w, staff, func(ctx context.Context) error { return postgres.NewMessageTemplates().Insert(ctx, tpl) })

	var last shared.ID
	for _, reason := range []campaigns.CancelReason{campaigns.CancelPlan, campaigns.CancelStoreSuspended} {
		c, err := campaigns.NewCampaign(campaigns.CampaignSpec{
			TenantID: tenant, ID: orderedID(), Name: "Natal", TemplateID: tpl.ID(),
			Audience: campaigns.Audience{Kind: campaigns.AudienceAllConsented}, CreatedBy: user,
		}, dbNow())
		if err != nil {
			t.Fatal(err)
		}
		inScope(t, w, staff, func(ctx context.Context) error { return repo.Insert(ctx, c) })
		var stored *campaigns.Campaign
		readCampaign := func() {
			t.Helper()
			inScope(t, w, system, func(ctx context.Context) error {
				var err error
				stored, err = repo.ByID(ctx, c.ID())
				return err
			})
		}
		readCampaign()
		rate, _ := shared.NewMoney(32, "BRL")
		if err := stored.Start(campaigns.StartSpec{Count: campaigns.Count{InAudience: 2}, Rate: rate, By: user}, dbNow()); err != nil {
			t.Fatal(err)
		}
		inScope(t, w, staff, func(ctx context.Context) error { return repo.Update(ctx, stored) })
		readCampaign()
		if err := stored.Cancel(reason, shared.UserID{}, dbNow()); err != nil {
			t.Fatal(err)
		}
		inScope(t, w, system, func(ctx context.Context) error { return repo.Update(ctx, stored) })
		readCampaign()
		if stored.Status() != campaigns.CampaignCancelled || stored.CancelReason() != reason || !stored.CancelledBy().IsZero() {
			t.Errorf("cancelled for %s = %+v", reason, stored.Record())
		}
		last = c.ID()
	}

	_, err = w.seed.DB().ExecContext(t.Context(), `UPDATE campaigns SET cancel_reason = 'bogus' WHERE id = $1`, last.String())
	wantCheck(t, "an unknown reason", err, "campaigns_cancel_reason_check")
}

// TestMigration0047_UpDownUp: 0047 goes down with an ad held for the plan
// and a campaign cancelled for it: the column, its checks and grant go, the
// campaign becomes stalled without an audit entry, and the old check is
// back. It comes up again, as CI runs it.
func TestMigration0047_UpDownUp(t *testing.T) {
	fresh := pgtest.StartForTest(t)
	provider := fresh.Provider(t)
	ctx := t.Context()
	if _, err := provider.UpTo(ctx, 47); err != nil {
		t.Fatalf("up to 47: %v", err)
	}
	db := fresh.Open(t, pgtest.Superuser)
	seed0047(t, db)

	if _, err := provider.DownTo(ctx, 46); err != nil {
		t.Fatalf("down to 46: %v", err)
	}
	if n := scalarInt(t, db, `SELECT count(*) FROM information_schema.columns WHERE table_name = 'ads' AND column_name = 'paused_for'`); n != 0 {
		t.Error("ads.paused_for is left after the down")
	}
	if n := scalarInt(t, db, `SELECT count(*) FROM campaigns WHERE cancel_reason = 'stalled'`); n != 2 {
		t.Errorf("%d campaigns stalled after the down, want 2", n)
	}
	if n := scalarInt(t, db, `SELECT count(*) FROM audit_log WHERE table_name = 'campaigns' AND action = 'update'`); n != 0 {
		t.Errorf("the down wrote %d audit entries, want none", n)
	}
	_, err := db.ExecContext(ctx, `UPDATE campaigns SET cancel_reason = 'plan'`)
	wantCheck(t, "plan after the down", err, "campaigns_cancel_reason_check")

	if _, err := provider.Up(ctx); err != nil {
		t.Fatalf("up again: %v", err)
	}
}

// seed0047 writes, as the superuser, a store with an ad held for the plan
// and two campaigns cancelled for the plan and a suspension.
func seed0047(t *testing.T, db *sql.DB) {
	t.Helper()
	execSQL(t, db, `INSERT INTO tenants (id, slug, name) VALUES ('01936d1e-8b5a-7c2e-9f3a-00000000c001', 'loja-plano', 'Loja')`)
	execSQL(t, db, `INSERT INTO ads (tenant_id, id, kind, name, text, target_kind, photo_source, status,
			daily_budget_cents, area_city_key, area_city_name, area_radius_km, starts_on, created_by,
			meta_campaign_id, meta_adset_id, meta_creative_id, meta_ad_id, paused_for)
		VALUES ('01936d1e-8b5a-7c2e-9f3a-00000000c001', gen_random_uuid(), 'traffic', 'A', 'T', 'page', 'store_cover',
			'paused', 2000, '1', 'Campinas', 10, current_date, gen_random_uuid(), '1', '2', '3', '4', 'plan')`)
	execSQL(t, db, `INSERT INTO message_templates (tenant_id, id, name, meta_name, body, waba_id, status, created_by,
			created_at, updated_at)
		VALUES ('01936d1e-8b5a-7c2e-9f3a-00000000c001', '01936d1e-8b5a-7c2e-9f3a-00000000c002', 'Natal', 'natal', 'Oi',
			'42', 'approved', gen_random_uuid(), now(), now())`)
	execSQL(t, db, `INSERT INTO campaigns (tenant_id, id, name, template_id, audience_kind, status, in_audience,
			rate_cents, currency, cancel_reason, started_by, started_at, finished_at, created_at)
		SELECT '01936d1e-8b5a-7c2e-9f3a-00000000c001', gen_random_uuid(), 'Natal', '01936d1e-8b5a-7c2e-9f3a-00000000c002',
			'all_consented', 'cancelled', 2, 32, 'BRL', r, gen_random_uuid(), now(), now(), now()
		FROM unnest(ARRAY['plan', 'store_suspended']) AS r`)
}
