-- 0035: Anúncios, the store's ads at Meta and their results (ADR 0043,
-- phase 2).
--
-- ads holds one row per Encomendo ad (domain/ads.Ad):
--   - what the store wrote: the name, the text, the kind's own texts (the
--     headline of a traffic ad, the welcome message of a WhatsApp ad, the
--     two questions of a lead form ad), what it advertises (an item, a kit,
--     "Monte o seu" or the page) and its photo (a catalog photo of the
--     target, or the store page's cover), the daily budget in centavos of
--     BRL, the region (Meta's city key, its name and state as the picker
--     showed them, a radius) and the dates;
--   - where it is: draft, in_review, active, paused, ended (with when) or
--     rejected (with Meta's reason, as Meta wrote it); why Meta does not
--     deliver an approved ad (issue);
--   - what Meta made: the photo's hash, the lead form, and the ids of the
--     campaign, ad set, creative and ad. A draft holds those a failed send
--     made, PAUSED, so the next send makes only the rest; past draft all
--     four exist. submitting_since is the lease of the send that holds a
--     draft;
--   - the times of the budget changes of the last hour (Meta allows 4), and
--     the whole-life totals the worker last read, with Meta's own reach.
--
-- ad_results holds one row per ad and day of Meta's insights, written by
-- the worker in the store's system scope (upserted: Meta revises the last
-- day). Reach is per day and never summed.
--
-- The target: target_id is an item or a kit depending on target_kind, which
-- a composite foreign key cannot follow, so ads_target_of_store() checks it
-- belongs to the same store on insert (the target never changes; no grant
-- lets it). The photo has no foreign key on purpose: the store may remove
-- it from the catalog later and the ad keeps its id (Meta keeps its own
-- copy); the use case checks it is the target's when the ad is made.
--
-- Row level security, as meta_connections (0034): system_or_staff, plus the
-- restrictive not_store, so the store page reads none of it (rule 7, ADR
-- 0024's sixth case). The worker's store list reads, as encomendo_platform,
-- only the status and end time of ads and the state of the connection.
--
-- Audit (ADR 0034): an ad made, discarded, sent, paused, resumed, ended,
-- rejected or flagged with an issue, and a budget change, are entries. The
-- worker's results, the lease, the change times and Meta's ids are not.
-- ad_results is not audited.

-- +goose Up
CREATE TABLE ads (
    tenant_id             uuid        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    id                    uuid        NOT NULL,
    kind                  text        NOT NULL CHECK (kind IN ('traffic', 'whatsapp', 'lead_form')),
    name                  text        NOT NULL CHECK (char_length(name) BETWEEN 1 AND 100),
    text                  text        NOT NULL CHECK (char_length(text) BETWEEN 1 AND 500),
    headline              text        CHECK (char_length(headline) BETWEEN 1 AND 40),
    welcome_message       text        CHECK (char_length(welcome_message) BETWEEN 1 AND 300),
    lead_form_asks_email  boolean,
    lead_form_asks_opt_in boolean,
    target_kind           text        NOT NULL CHECK (target_kind IN ('item', 'kit', 'build', 'page')),
    target_id             uuid,
    photo_source          text        NOT NULL CHECK (photo_source IN ('catalog', 'store_cover')),
    photo_id              uuid,
    status                text        NOT NULL
        CHECK (status IN ('draft', 'in_review', 'active', 'paused', 'ended', 'rejected')),
    rejection_reason      text        CHECK (char_length(rejection_reason) BETWEEN 1 AND 1000),
    issue                 text        CHECK (issue IN ('billing', 'account_disabled')),
    daily_budget_cents    bigint      NOT NULL CHECK (daily_budget_cents > 0),
    currency              char(3)     NOT NULL DEFAULT 'BRL' CHECK (currency = 'BRL'),
    area_city_key         text        NOT NULL CHECK (char_length(area_city_key) BETWEEN 1 AND 64),
    area_city_name        text        NOT NULL CHECK (char_length(area_city_name) BETWEEN 1 AND 120),
    area_region           text        CHECK (char_length(area_region) BETWEEN 1 AND 80),
    area_radius_km        int         NOT NULL CHECK (area_radius_km BETWEEN 1 AND 80),
    area_lat              double precision CHECK (area_lat BETWEEN -90 AND 90),
    area_lng              double precision CHECK (area_lng BETWEEN -180 AND 180),
    starts_on             date        NOT NULL,
    ends_on               date,
    meta_image_hash       text        CHECK (char_length(meta_image_hash) BETWEEN 1 AND 100),
    meta_lead_form_id     text        CHECK (meta_lead_form_id ~ '^[0-9]{1,30}$'),
    meta_campaign_id      text        CHECK (meta_campaign_id ~ '^[0-9]{1,30}$'),
    meta_adset_id         text        CHECK (meta_adset_id ~ '^[0-9]{1,30}$'),
    meta_creative_id      text        CHECK (meta_creative_id ~ '^[0-9]{1,30}$'),
    meta_ad_id            text        CHECK (meta_ad_id ~ '^[0-9]{1,30}$'),
    submitting_since      timestamptz,
    -- The budget changes after the ad reached Meta, within the last hour
    -- (ads.MaxBudgetChangesPerHour).
    budget_changes        timestamptz[] NOT NULL DEFAULT '{}' CHECK (cardinality(budget_changes) <= 4),
    total_spend_cents     bigint      NOT NULL DEFAULT 0 CHECK (total_spend_cents >= 0),
    total_reach           bigint      CHECK (total_reach >= 0),
    total_impressions     bigint      NOT NULL DEFAULT 0 CHECK (total_impressions >= 0),
    total_clicks          bigint      NOT NULL DEFAULT 0 CHECK (total_clicks >= 0),
    total_conversations   bigint      NOT NULL DEFAULT 0 CHECK (total_conversations >= 0),
    total_leads           bigint      NOT NULL DEFAULT 0 CHECK (total_leads >= 0),
    results_fetched_at    timestamptz,
    ended_at              timestamptz,
    created_by            uuid        NOT NULL,
    version               int         NOT NULL DEFAULT 1 CHECK (version >= 1),
    created_at            timestamptz NOT NULL DEFAULT now(),
    updated_at            timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (id),
    UNIQUE (tenant_id, id),
    CONSTRAINT ads_target_id CHECK ((target_kind IN ('item', 'kit')) = (target_id IS NOT NULL)),
    CONSTRAINT ads_photo CHECK ((photo_source = 'catalog') = (photo_id IS NOT NULL)
        AND (photo_source = 'store_cover' OR target_kind IN ('item', 'kit'))),
    CONSTRAINT ads_kind_fields CHECK ((headline IS NULL OR kind = 'traffic')
        AND ((welcome_message IS NOT NULL) = (kind = 'whatsapp'))
        AND ((lead_form_asks_email IS NOT NULL) = (kind = 'lead_form'))
        AND ((lead_form_asks_opt_in IS NOT NULL) = (kind = 'lead_form'))),
    CONSTRAINT ads_area_point CHECK ((area_lat IS NULL) = (area_lng IS NULL)),
    CONSTRAINT ads_schedule CHECK (ends_on IS NULL OR (ends_on > starts_on AND ends_on <= starts_on + 90)),
    -- Past draft the four objects exist at Meta; only a draft is ever being
    -- sent.
    CONSTRAINT ads_meta_whole CHECK (status = 'draft'
        OR (num_nonnulls(meta_campaign_id, meta_adset_id, meta_creative_id, meta_ad_id) = 4 AND submitting_since IS NULL)),
    CONSTRAINT ads_rejected CHECK ((status = 'rejected') = (rejection_reason IS NOT NULL)),
    CONSTRAINT ads_ended CHECK ((status = 'ended') = (ended_at IS NOT NULL))
);

CREATE INDEX ads_tenant_created ON ads (tenant_id, created_at DESC, id DESC);
CREATE INDEX ads_tenant_status ON ads (tenant_id, status, created_at DESC, id DESC);
-- A Meta ad belongs to one Encomendo ad, in any store: phase 3 finds the ad
-- of a lead from its ad_id.
CREATE UNIQUE INDEX ads_meta_ad ON ads (meta_ad_id) WHERE meta_ad_id IS NOT NULL;

-- ads_target_of_store refuses an ad whose item or kit is not the store's.
-- It runs as the writer, under RLS: a staff scope sees only its store's
-- items and kits, so another store's id is never found.
-- +goose StatementBegin
CREATE FUNCTION ads_target_of_store() RETURNS trigger
    LANGUAGE plpgsql SET search_path = pg_catalog, public, pg_temp AS $$
BEGIN
    IF NEW.target_kind = 'item' AND NOT EXISTS (
        SELECT 1 FROM items WHERE tenant_id = NEW.tenant_id AND id = NEW.target_id) THEN
        RAISE EXCEPTION 'ads: item % is not of the store', NEW.target_id USING ERRCODE = '23503';
    END IF;
    IF NEW.target_kind = 'kit' AND NOT EXISTS (
        SELECT 1 FROM kits WHERE tenant_id = NEW.tenant_id AND id = NEW.target_id) THEN
        RAISE EXCEPTION 'ads: kit % is not of the store', NEW.target_id USING ERRCODE = '23503';
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd
-- A trigger runs its function without the EXECUTE privilege; nobody calls
-- it directly.
REVOKE ALL ON FUNCTION ads_target_of_store() FROM PUBLIC;

CREATE TRIGGER ads_target_of_store BEFORE INSERT ON ads
    FOR EACH ROW EXECUTE FUNCTION ads_target_of_store();

CREATE TABLE ad_results (
    tenant_id     uuid        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    ad_id         uuid        NOT NULL,
    day           date        NOT NULL,
    spend_cents   bigint      NOT NULL CHECK (spend_cents >= 0),
    currency      char(3)     NOT NULL DEFAULT 'BRL' CHECK (currency = 'BRL'),
    reach         bigint      NOT NULL DEFAULT 0 CHECK (reach >= 0),
    impressions   bigint      NOT NULL DEFAULT 0 CHECK (impressions >= 0),
    clicks        bigint      NOT NULL DEFAULT 0 CHECK (clicks >= 0),
    conversations bigint      NOT NULL DEFAULT 0 CHECK (conversations >= 0),
    leads         bigint      NOT NULL DEFAULT 0 CHECK (leads >= 0),
    fetched_at    timestamptz NOT NULL,
    PRIMARY KEY (tenant_id, ad_id, day),
    FOREIGN KEY (tenant_id, ad_id) REFERENCES ads (tenant_id, id) ON DELETE CASCADE
);

ALTER TABLE ads ENABLE ROW LEVEL SECURITY;
ALTER TABLE ads FORCE ROW LEVEL SECURITY;
ALTER TABLE ad_results ENABLE ROW LEVEL SECURITY;
ALTER TABLE ad_results FORCE ROW LEVEL SECURITY;
CREATE POLICY system_or_staff ON ads
    USING (tenant_id = current_tenant_id() AND (current_user_id() IS NOT NULL OR current_is_system()))
    WITH CHECK (tenant_id = current_tenant_id() AND (current_user_id() IS NOT NULL OR current_is_system()));
CREATE POLICY not_store ON ads AS RESTRICTIVE FOR ALL TO encomendo_app
    USING (NOT current_is_store()) WITH CHECK (NOT current_is_store());
-- Only a draft is deleted ("Excluir rascunho"); any other ad is kept.
CREATE POLICY drafts_only ON ads AS RESTRICTIVE FOR DELETE TO encomendo_app
    USING (status = 'draft');
CREATE POLICY system_or_staff ON ad_results
    USING (tenant_id = current_tenant_id() AND (current_user_id() IS NOT NULL OR current_is_system()))
    WITH CHECK (tenant_id = current_tenant_id() AND (current_user_id() IS NOT NULL OR current_is_system()));
CREATE POLICY not_store ON ad_results AS RESTRICTIVE FOR ALL TO encomendo_app
    USING (NOT current_is_store()) WITH CHECK (NOT current_is_store());

-- What an ad is, where it points and who made it never change; a draft is
-- deleted ("Excluir rascunho"), any other ad is kept.
GRANT SELECT, INSERT, DELETE ON ads TO encomendo_app;
GRANT UPDATE (status, rejection_reason, issue, daily_budget_cents, meta_image_hash, meta_lead_form_id, meta_campaign_id,
    meta_adset_id, meta_creative_id, meta_ad_id, submitting_since, budget_changes, total_spend_cents, total_reach,
    total_impressions, total_clicks, total_conversations, total_leads, results_fetched_at, ended_at, version, updated_at)
    ON ads TO encomendo_app;
-- Days go with their ad (ON DELETE CASCADE); none is deleted alone.
GRANT SELECT, INSERT ON ad_results TO encomendo_app;
GRANT UPDATE (spend_cents, reach, impressions, clicks, conversations, leads, fetched_at) ON ad_results TO encomendo_app;

-- The worker's store list (cmd/worker, as encomendo_platform, as 0030's):
-- the stores with a connection and ads to read from Meta. Never a token, a
-- name or a Meta id.
GRANT SELECT (tenant_id, state) ON meta_connections TO encomendo_platform;
GRANT SELECT (tenant_id, status, ended_at) ON ads TO encomendo_platform;
CREATE POLICY platform_list ON meta_connections FOR SELECT TO encomendo_platform USING (true);
CREATE POLICY platform_list ON ads FOR SELECT TO encomendo_platform USING (true);

CREATE TRIGGER ads_audit_write AFTER INSERT OR DELETE ON ads
    FOR EACH ROW EXECUTE FUNCTION audit_row();
CREATE TRIGGER ads_audit_update AFTER UPDATE ON ads
    FOR EACH ROW
    WHEN (to_jsonb(OLD) - '{meta_image_hash,meta_lead_form_id,meta_campaign_id,meta_adset_id,meta_creative_id,meta_ad_id,submitting_since,budget_changes,total_spend_cents,total_reach,total_impressions,total_clicks,total_conversations,total_leads,results_fetched_at,version,updated_at}'::text[]
        IS DISTINCT FROM
        to_jsonb(NEW) - '{meta_image_hash,meta_lead_form_id,meta_campaign_id,meta_adset_id,meta_creative_id,meta_ad_id,submitting_since,budget_changes,total_spend_cents,total_reach,total_impressions,total_clicks,total_conversations,total_leads,results_fetched_at,version,updated_at}'::text[])
    EXECUTE FUNCTION audit_row();

-- +goose Down
-- The worker's list goes first, then the tables with their policies, grants
-- and triggers; their audit rows stay in audit_log like any other deleted
-- table's history.
DROP POLICY platform_list ON meta_connections;
REVOKE SELECT (tenant_id, state) ON meta_connections FROM encomendo_platform;
DROP TABLE ad_results;
DROP TABLE ads;
DROP FUNCTION ads_target_of_store();
