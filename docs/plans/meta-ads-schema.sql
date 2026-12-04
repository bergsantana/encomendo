-- DRAFT. NOT A MIGRATION. Do not move this file into
-- backend/internal/adapter/postgres/migrations/ as it is.
--
-- The sketch of the schema for ADR 0043 (docs/plans/meta-ads.md), phases 1 to
-- 5, written in phase 0 so the domain types and the ports have a shape to
-- point at. Each phase turns its tables into a real goose migration with
-- /new-migration (Up and Down, the RLS test cases, the grants, audit
-- triggers), and may change anything below.
--
-- What it follows from the existing schema (0030_shipping.sql):
--
--   - every table has tenant_id, and a UNIQUE (tenant_id, id) wherever
--     another table points at it, so the foreign keys are composite and a
--     row can never point at another store's row;
--   - tokens are sealed by adapter/secretbox (META_TOKEN_KEYS), kept as
--     *_ciphertext with the id of the sealing key in *_key_id, and audit_row()
--     drops both from the audit log;
--   - every table is staff-only (policy system_or_staff, plus the RESTRICTIVE
--     not_store policy): the store page reads none of them (rule 7, ADR
--     0024's sixth RLS case);
--   - money is integer cents with a currency, here always BRL;
--   - the dates of a schedule are civil dates (date), instants are timestamptz.
--
-- Roles and functions that are NOT tables (phase 1, created outside the
-- migrations as encomendo_webhook_fn is):
--
--   - encomendo_meta_fn owns the definer function meta_webhook_event(), which
--     the Meta webhook calls in an empty scope: it finds the store from the
--     page_id (leadgen) or the whatsapp_business_account_id (WhatsApp) in
--     meta_connections or whatsapp_accounts, and inserts a meta_events row.
--     It reads no token.
--   - the worker applies the events in the store's own system scope.

-- ---------------------------------------------------------------------------
-- Phase 1: connecting and ads.

-- The store's Meta link, one per store; disconnecting deletes the row.
CREATE TABLE meta_connections (
    tenant_id             uuid        PRIMARY KEY REFERENCES tenants (id) ON DELETE CASCADE,
    state                 text        NOT NULL CHECK (state IN ('connected', 'needs_reconnect')),
    business_id           text        NOT NULL CHECK (char_length(business_id) BETWEEN 1 AND 40),   -- client_business_id
    -- What the Dono picked; null until they do.
    page_id               text        CHECK (page_id ~ '^[0-9]{1,30}$'),
    page_name             text        CHECK (char_length(page_name) <= 200),
    ad_account_id         text        CHECK (ad_account_id ~ '^act_[0-9]{1,30}$'),
    ad_account_name       text        CHECK (char_length(ad_account_name) <= 200),
    dataset_id            text        CHECK (dataset_id ~ '^[0-9]{1,30}$'),
    page_subscribed       boolean     NOT NULL DEFAULT false,   -- the leadgen subscription was made
    access_token_ciphertext bytea     NOT NULL CHECK (octet_length(access_token_ciphertext) BETWEEN 1 AND 8192),
    token_key_id          text        NOT NULL CHECK (token_key_id ~ '^[A-Za-z0-9._-]{1,32}$'),
    token_expires_at      timestamptz,                          -- null: does not expire
    connected_by          uuid        NOT NULL,
    connected_at          timestamptz NOT NULL,
    version               int         NOT NULL DEFAULT 1 CHECK (version >= 1),
    created_at            timestamptz NOT NULL DEFAULT now(),
    updated_at            timestamptz NOT NULL DEFAULT now(),
    -- A page, an ad account and a dataset are picked together or not at all.
    CHECK (num_nulls(page_id, ad_account_id, dataset_id) IN (0, 3))
);

-- One Encomendo ad (domain/ads.Ad). The four Meta ids are null until Submit.
CREATE TABLE ads (
    tenant_id          uuid        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    id                 uuid        NOT NULL,
    kind               text        NOT NULL CHECK (kind IN ('traffic', 'whatsapp', 'lead_form')),
    name               text        NOT NULL CHECK (char_length(name) BETWEEN 1 AND 100),
    text               text        NOT NULL CHECK (char_length(text) BETWEEN 1 AND 500),
    -- What it advertises (ads.Target): an item or kit, "Monte o seu", or the page.
    target_kind        text        NOT NULL CHECK (target_kind IN ('item', 'kit', 'build', 'page')),
    target_id          uuid,
    photo_id           uuid,
    status             text        NOT NULL
        CHECK (status IN ('draft', 'in_review', 'active', 'paused', 'ended', 'rejected')),
    rejection_reason   text        CHECK (char_length(rejection_reason) <= 1000),
    daily_budget_cents bigint      NOT NULL CHECK (daily_budget_cents > 0),
    currency           char(3)     NOT NULL DEFAULT 'BRL' CHECK (currency = 'BRL'),
    area_city_key      text        NOT NULL CHECK (char_length(area_city_key) BETWEEN 1 AND 64),
    area_city_name     text        NOT NULL CHECK (char_length(area_city_name) BETWEEN 1 AND 120),
    area_radius_km     int         NOT NULL CHECK (area_radius_km BETWEEN 1 AND 80),
    area_lat           double precision CHECK (area_lat BETWEEN -90 AND 90),
    area_lng           double precision CHECK (area_lng BETWEEN -180 AND 180),
    starts_on          date        NOT NULL,
    ends_on            date,
    meta_campaign_id   text,
    meta_adset_id      text,
    meta_creative_id   text,
    meta_ad_id         text,
    lead_form_id       text,                                   -- Meta's id, lead_form ads only
    -- The times of the budget changes made after the ad reached Meta (the
    -- last hour matters: at most 4, ads.MaxBudgetChangesPerHour).
    budget_changes     timestamptz[] NOT NULL DEFAULT '{}' CHECK (cardinality(budget_changes) <= 4),
    created_by         uuid        NOT NULL,
    version            int         NOT NULL DEFAULT 1 CHECK (version >= 1),
    created_at         timestamptz NOT NULL DEFAULT now(),
    updated_at         timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (id),
    UNIQUE (tenant_id, id),
    CHECK ((target_kind IN ('item', 'kit')) = (target_id IS NOT NULL)),
    CHECK ((area_lat IS NULL) = (area_lng IS NULL)),
    CHECK (ends_on IS NULL OR (ends_on > starts_on AND ends_on <= starts_on + 90)),
    -- Past draft, the four ids exist (ads.MetaRefs, set by Submit).
    CHECK (status = 'draft' OR num_nonnulls(meta_campaign_id, meta_adset_id, meta_creative_id, meta_ad_id) = 4),
    CHECK (status <> 'rejected' OR rejection_reason IS NOT NULL),
    -- Composite keys to the catalog: an ad never advertises another store's item.
    FOREIGN KEY (tenant_id, photo_id) REFERENCES photos (tenant_id, id)
);
CREATE INDEX ads_tenant_status ON ads (tenant_id, status);
CREATE UNIQUE INDEX ads_meta_ad ON ads (meta_ad_id) WHERE meta_ad_id IS NOT NULL;
-- target_id points at items or kits depending on target_kind: checked by the
-- app (and a trigger in the real migration), as order lines are today.

-- One row per ad per day, written by the worker from /insights. Replaced by
-- upsert, never by a client.
CREATE TABLE ad_results (
    tenant_id     uuid   NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    ad_id         uuid   NOT NULL,
    day           date   NOT NULL,
    spend_cents   bigint NOT NULL CHECK (spend_cents >= 0),
    currency      char(3) NOT NULL DEFAULT 'BRL' CHECK (currency = 'BRL'),
    reach         bigint NOT NULL DEFAULT 0 CHECK (reach >= 0),
    impressions   bigint NOT NULL DEFAULT 0 CHECK (impressions >= 0),
    clicks        bigint NOT NULL DEFAULT 0 CHECK (clicks >= 0),
    conversations bigint NOT NULL DEFAULT 0 CHECK (conversations >= 0),
    leads         bigint NOT NULL DEFAULT 0 CHECK (leads >= 0),
    fetched_at    timestamptz NOT NULL,
    PRIMARY KEY (tenant_id, ad_id, day),
    FOREIGN KEY (tenant_id, ad_id) REFERENCES ads (tenant_id, id) ON DELETE CASCADE
);

-- The inbox of the Meta webhooks (leadgen, WhatsApp statuses, template
-- statuses, "Parar" replies), filled by meta_webhook_event() and applied by
-- the worker. The payload holds ids and statuses, never a lead's personal data.
CREATE TABLE meta_events (
    tenant_id    uuid        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    id           uuid        NOT NULL,
    kind         text        NOT NULL CHECK (kind IN ('leadgen', 'message_status', 'template_status', 'message_in')),
    -- Meta's own id of the thing (leadgen_id, message id, template id): with
    -- the kind, a retried delivery is stored once.
    external_id  text        NOT NULL CHECK (char_length(external_id) BETWEEN 1 AND 200),
    payload      jsonb       NOT NULL CHECK (pg_column_size(payload) <= 8192),
    received_at  timestamptz NOT NULL DEFAULT now(),
    applied_at   timestamptz,
    PRIMARY KEY (id),
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, kind, external_id)
);
CREATE INDEX meta_events_pending ON meta_events (tenant_id, received_at) WHERE applied_at IS NULL;

-- ---------------------------------------------------------------------------
-- Phase 3: Interessados (domain/leads).

CREATE TABLE leads (
    tenant_id      uuid        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    id             uuid        NOT NULL,
    name           text        NOT NULL CHECK (char_length(name) BETWEEN 1 AND 120 AND name = btrim(name)),
    -- Digits with the country code (shared.ValidWhatsAppPhone), for wa.me.
    phone          text        NOT NULL CHECK (phone ~ '^55[1-9]{2}[0-9]{8,9}$'),
    email          text        CHECK (char_length(email) BETWEEN 3 AND 254 AND email = lower(email)),
    -- Ordered [{"key": "...", "value": "..."}], at most 20 (leads.Answer).
    answers        jsonb       NOT NULL DEFAULT '[]'
        CHECK (jsonb_typeof(answers) = 'array' AND jsonb_array_length(answers) <= 20),
    status         text        NOT NULL DEFAULT 'new' CHECK (status IN ('new', 'talking', 'converted', 'lost')),
    leadgen_id     text        NOT NULL CHECK (char_length(leadgen_id) BETWEEN 1 AND 100),
    meta_form_id   text        CHECK (char_length(meta_form_id) <= 100),
    meta_ad_id     text        CHECK (char_length(meta_ad_id) <= 100),
    ad_id          uuid,
    -- "Criar pedido" marks the lead converted and remembers the order.
    order_id       uuid,
    version        int         NOT NULL DEFAULT 1 CHECK (version >= 1),
    created_at     timestamptz NOT NULL,                       -- when Meta says the person filled the form
    updated_at     timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (id),
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, leadgen_id),                            -- a retried webhook makes one lead
    FOREIGN KEY (tenant_id, ad_id) REFERENCES ads (tenant_id, id) ON DELETE SET NULL (ad_id),
    FOREIGN KEY (tenant_id, order_id) REFERENCES orders (tenant_id, id) ON DELETE SET NULL (order_id),
    CHECK ((status = 'converted') = (order_id IS NOT NULL) OR status <> 'converted')
);
CREATE INDEX leads_tenant_status ON leads (tenant_id, status, created_at DESC);

-- ---------------------------------------------------------------------------
-- Phase 4: measuring orders. Columns on orders, staff-only like the other
-- order-level secrets (the client area view never selects them). Without
-- ads_consent nothing is sent to Meta and fbc and utm_* stay null.
--
--   ALTER TABLE orders
--       ADD COLUMN ads_consent         boolean NOT NULL DEFAULT false,
--       ADD COLUMN ads_fbc             text    CHECK (char_length(ads_fbc) <= 200),
--       ADD COLUMN ads_utm             jsonb   CHECK (pg_column_size(ads_utm) <= 1024),
--       ADD COLUMN ads_client_ip       inet,
--       ADD COLUMN ads_client_agent    text    CHECK (char_length(ads_client_agent) <= 400),
--       CHECK (ads_consent OR (ads_fbc IS NULL AND ads_utm IS NULL AND ads_client_ip IS NULL AND ads_client_agent IS NULL));
--
-- plus the store function that places a store page order carrying them, and
-- the outbox events that feed the Conversions API. The CPF or CNPJ is never
-- copied anywhere for Meta.

-- ---------------------------------------------------------------------------
-- Phase 5: Campanhas de WhatsApp (domain/campaigns).

-- The store's WhatsApp Business account, from Embedded Signup.
CREATE TABLE whatsapp_accounts (
    tenant_id               uuid        PRIMARY KEY REFERENCES tenants (id) ON DELETE CASCADE,
    state                   text        NOT NULL CHECK (state IN ('connected', 'needs_reconnect')),
    waba_id                 text        NOT NULL CHECK (waba_id ~ '^[0-9]{1,30}$'),
    phone_number_id         text        NOT NULL CHECK (phone_number_id ~ '^[0-9]{1,30}$'),
    display_phone           text        CHECK (display_phone ~ '^55[1-9]{2}[0-9]{8,9}$'),
    coexistence             boolean     NOT NULL DEFAULT false,   -- the store keeps the WhatsApp Business app on the number
    token_ciphertext        bytea       NOT NULL CHECK (octet_length(token_ciphertext) BETWEEN 1 AND 8192),
    token_key_id            text        NOT NULL CHECK (token_key_id ~ '^[A-Za-z0-9._-]{1,32}$'),
    connected_by            uuid        NOT NULL,
    connected_at            timestamptz NOT NULL,
    version                 int         NOT NULL DEFAULT 1 CHECK (version >= 1),
    created_at              timestamptz NOT NULL DEFAULT now(),
    updated_at              timestamptz NOT NULL DEFAULT now()
);

-- A person's "yes" to news (campaigns.Consent). Append-only: the given_*
-- columns never change and only the close_* columns are written, once. A new
-- "yes" after a "stop" is a new row, so the history is never rewritten.
CREATE TABLE consents (
    tenant_id    uuid        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    id           uuid        NOT NULL,
    phone        text        NOT NULL CHECK (phone ~ '^55[1-9]{2}[0-9]{8,9}$'),
    source       text        NOT NULL CHECK (source IN ('finalizar', 'staff', 'lead_form')),
    given_at     timestamptz NOT NULL,
    closed_at    timestamptz,
    close_source text        CHECK (close_source IN ('reply_stop', 'staff')),
    PRIMARY KEY (id),
    UNIQUE (tenant_id, id),
    CHECK ((closed_at IS NULL) = (close_source IS NULL)),
    CHECK (closed_at IS NULL OR closed_at >= given_at)
);
-- At most one open consent per store and phone.
CREATE UNIQUE INDEX consents_open ON consents (tenant_id, phone) WHERE closed_at IS NULL;

CREATE TABLE message_templates (
    tenant_id        uuid        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    id               uuid        NOT NULL,
    name             text        NOT NULL CHECK (name ~ '^[a-z0-9_]{1,512}$'),
    body             text        NOT NULL CHECK (char_length(body) BETWEEN 1 AND 1024),
    button_label     text        CHECK (char_length(button_label) BETWEEN 1 AND 25),
    status           text        NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'approved', 'rejected', 'paused')),
    rejection_reason text        CHECK (char_length(rejection_reason) <= 1000),
    meta_id          text,
    created_at       timestamptz NOT NULL DEFAULT now(),
    updated_at       timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (id),
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, name)
);

CREATE TABLE campaigns (
    tenant_id         uuid        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    id                uuid        NOT NULL,
    name              text        NOT NULL CHECK (char_length(name) BETWEEN 1 AND 100),
    template_id       uuid        NOT NULL,
    audience_kind     text        NOT NULL CHECK (audience_kind IN ('all_consented', 'recent_customers', 'leads')),
    audience_days     int         CHECK (audience_days BETWEEN 1 AND 365),
    audience_lead_status text     CHECK (audience_lead_status IN ('new', 'talking', 'converted', 'lost')),
    status            text        NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'sending', 'sent', 'cancelled')),
    recipients        int         NOT NULL DEFAULT 0 CHECK (recipients >= 0),
    started_at        timestamptz,
    finished_at       timestamptz,
    created_by        uuid        NOT NULL,
    version           int         NOT NULL DEFAULT 1 CHECK (version >= 1),
    created_at        timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (id),
    UNIQUE (tenant_id, id),
    FOREIGN KEY (tenant_id, template_id) REFERENCES message_templates (tenant_id, id),
    CHECK ((audience_kind = 'recent_customers') = (audience_days IS NOT NULL)),
    CHECK ((audience_kind = 'leads') = (audience_lead_status IS NOT NULL))
);

-- One row per person per campaign, made when the campaign starts (the
-- consent is checked again when the worker sends). The unique key is what
-- makes a retried send a no-op.
CREATE TABLE campaign_recipients (
    tenant_id     uuid        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    campaign_id   uuid        NOT NULL,
    phone         text        NOT NULL CHECK (phone ~ '^55[1-9]{2}[0-9]{8,9}$'),
    first_name    text        CHECK (char_length(first_name) <= 60),
    state         text        NOT NULL DEFAULT 'queued'
        CHECK (state IN ('queued', 'sent', 'delivered', 'read', 'failed', 'skipped')),
    message_id    text,                                         -- Meta's id, for the status webhook
    failure       text        CHECK (char_length(failure) <= 500),
    updated_at    timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, campaign_id, phone),
    FOREIGN KEY (tenant_id, campaign_id) REFERENCES campaigns (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX campaign_recipients_message ON campaign_recipients (tenant_id, message_id) WHERE message_id IS NOT NULL;

-- ---------------------------------------------------------------------------
-- Row level security, every table above (the pattern of 0030_shipping.sql):
-- the store's staff and the worker's system scope, never the store page.
--
--   DO $$
--   DECLARE t text;
--   BEGIN
--       FOREACH t IN ARRAY ARRAY['meta_connections', 'ads', 'ad_results', 'meta_events', 'leads',
--                                'whatsapp_accounts', 'consents', 'message_templates', 'campaigns',
--                                'campaign_recipients'] LOOP
--           EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
--           EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
--           EXECUTE format('CREATE POLICY system_or_staff ON %I
--               USING (tenant_id = current_tenant_id() AND (current_user_id() IS NOT NULL OR current_is_system()))
--               WITH CHECK (tenant_id = current_tenant_id() AND (current_user_id() IS NOT NULL OR current_is_system()))', t);
--           EXECUTE format('CREATE POLICY not_store ON %I AS RESTRICTIVE FOR ALL TO encomendo_app
--               USING (NOT current_is_store()) WITH CHECK (NOT current_is_store())', t);
--       END LOOP;
--   END $$;
--
-- Grants (sketch): encomendo_app gets column-level UPDATE only on the columns
-- the app changes (never Select("*")); consents accept UPDATE (closed_at,
-- close_source) only; meta_events accepts INSERT from the definer function and
-- UPDATE (applied_at) from the system scope; audit_row() triggers go on every
-- table except ad_results, meta_events and campaign_recipients (high volume).
-- The five RLS cases (select, insert with the other tenant's id, update,
-- delete, no tenant set) plus the store page case run on each table.
