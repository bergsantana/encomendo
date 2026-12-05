-- 0039: Campanhas de WhatsApp (ADR 0043, phase 5, which amends rule 8;
-- docs/plans/meta-ads.md steps 19 to 23).
--
-- whatsapp_accounts is the store's WhatsApp Business account from Meta's
-- Embedded Signup: one row per store, its account (waba_id) and number
-- (phone_number_id) unique across stores, so a webhook names one store. The
-- token is sealed (token_ciphertext / token_key_id, META_TOKEN_KEYS) and the
-- row keeps what the worker last read of the number. "Desconectar" deletes
-- the row.
--
-- consents are the aceites de novidades (campaigns.Consent): per store and
-- WhatsApp number, append-only. The given_* columns never change; the close
-- columns are written once (consents_close_once), and a new "yes" after a
-- stop is a new row, so the history is never rewritten. At most one is open
-- per number (consents_one_open). The source decides what the row names:
-- the member (staff), the store page order and its number (finalizar), or
-- the Interessado (lead_form). The aceites of the phase 3 forms whose
-- opt-in was yes are backfilled here: the person saw the same words.
--
-- message_templates are the modelos de mensagem: the store's name, the
-- name Encomendo made for Meta (unique per store), the body, the optional
-- button with its fixed store page address, the WhatsApp account it was made
-- in, and Meta's review. "Excluir" sets deleted_at; sent campaigns keep it.
--
-- campaigns are the Campanhas de WhatsApp: a template, an audience, and
-- once sent the counts and the price per message fixed at the start. At most
-- one campaign is sending per store (campaigns_one_sending).
--
-- campaign_recipients are a started campaign's people, one per number: the
-- worker's queue and the counts' source. The number and first name are
-- erased 30 days after the campaign ends (erased_at, CHECK); the states and
-- the stop mark stay for the counts. Never audited: it would copy the
-- numbers into the log.
--
-- meta_events (0037) also holds the WhatsApp events: message statuses,
-- template reviews, stops and quality changes, ids only, but a stop's
-- sender number, which the worker erases when it applies or fails the event
-- (CHECK). meta_whatsapp_event(), owned by encomendo_meta_fn like
-- meta_webhook_event, stores them for the store whose connected account the
-- change names, once per store, kind and dedupe key.
--
-- Row level security: system_or_staff plus not_store on every new table, as
-- 0037: the store page reads none of them. Its one write is the finalizar
-- aceite of the order it is placing (consents store_place, with
-- store_order_is_new as 0038), and its one read store_asks_whatsapp_news(),
-- a boolean owned by encomendo_store_fn.
--
-- Audit (ADR 0034): whatsapp_accounts (the token columns are left out by
-- name), consents without the phone, message_templates and campaigns. The
-- worker's daily read of the account (checked_at) and a campaign's wait
-- for its next window (next_send_at) are no entry.

-- +goose Up

CREATE TABLE whatsapp_accounts (
    tenant_id        uuid        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    state            text        NOT NULL CHECK (state IN ('connected', 'needs_reconnect')),
    waba_id          text        NOT NULL CHECK (waba_id ~ '^[0-9]{1,30}$'),
    phone_number_id  text        NOT NULL CHECK (phone_number_id ~ '^[0-9]{1,30}$'),
    -- The store's own number, 55 + DDD + number.
    phone            text        NOT NULL CHECK (phone ~ '^55[1-9]{2}[0-9]{8,9}$'),
    display_name     text        NOT NULL DEFAULT '' CHECK (char_length(display_name) <= 200),
    name_status      text        NOT NULL CHECK (name_status IN ('approved', 'pending', 'rejected')),
    quality          text        NOT NULL CHECK (quality IN ('high', 'medium', 'low', 'unknown')),
    -- People per 24 hours; null is no limit.
    messaging_limit  int         CHECK (messaging_limit >= 1),
    -- Null when Meta did not say.
    billing_ready    boolean,
    coexistence      boolean     NOT NULL,
    token_ciphertext bytea       NOT NULL CHECK (octet_length(token_ciphertext) BETWEEN 1 AND 8192),
    token_key_id     text        NOT NULL CHECK (token_key_id ~ '^[A-Za-z0-9._-]{1,32}$'),
    checked_at       timestamptz NOT NULL,
    connected_by     uuid        NOT NULL,
    connected_at     timestamptz NOT NULL,
    version          int         NOT NULL DEFAULT 1 CHECK (version >= 1),
    created_at       timestamptz NOT NULL DEFAULT now(),
    updated_at       timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id),
    -- One store per account and number: a webhook names one store.
    CONSTRAINT whatsapp_accounts_waba_id_key UNIQUE (waba_id),
    CONSTRAINT whatsapp_accounts_phone_number_id_key UNIQUE (phone_number_id)
);

CREATE TABLE consents (
    tenant_id    uuid        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    id           uuid        NOT NULL,
    phone        text        NOT NULL CHECK (phone ~ '^55[1-9]{2}[0-9]{8,9}$'),
    source       text        NOT NULL CHECK (source IN ('finalizar', 'staff', 'lead_form')),
    given_at     timestamptz NOT NULL,
    given_by     uuid,
    order_id     uuid,
    -- Kept beside the order, so the history names "P-0231" even if the
    -- order is gone.
    order_number int         CHECK (order_number >= 1),
    lead_id      uuid,
    closed_at    timestamptz,
    close_source text        CHECK (close_source IN ('reply_stop', 'staff', 'whatsapp_stop', 'erased')),
    closed_by    uuid,
    created_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (id),
    UNIQUE (tenant_id, id),
    FOREIGN KEY (tenant_id, order_id) REFERENCES orders (tenant_id, id) ON DELETE SET NULL (order_id),
    FOREIGN KEY (tenant_id, lead_id) REFERENCES leads (tenant_id, id) ON DELETE SET NULL (lead_id),
    -- The source names exactly its own giver, order or lead.
    CONSTRAINT consents_given_by CHECK ((source = 'staff') = (given_by IS NOT NULL)),
    CONSTRAINT consents_order CHECK ((source = 'finalizar') = (order_number IS NOT NULL)
        AND (source = 'finalizar' OR order_id IS NULL)),
    CONSTRAINT consents_lead CHECK (source = 'lead_form' OR lead_id IS NULL),
    CONSTRAINT consents_close CHECK ((closed_at IS NULL) = (close_source IS NULL)
        AND (closed_at IS NULL OR closed_at >= given_at)),
    -- A member stops it for staff (required) and may for an erasure; a
    -- person's own stop has none.
    CONSTRAINT consents_closed_by CHECK (
        (close_source IS DISTINCT FROM 'staff' OR closed_by IS NOT NULL)
        AND (close_source NOT IN ('reply_stop', 'whatsapp_stop') OR closed_by IS NULL)
        AND (closed_at IS NOT NULL OR closed_by IS NULL))
);
-- At most one open aceite per number: a unique index sees every row,
-- whatever RLS shows the writer.
CREATE UNIQUE INDEX consents_one_open ON consents (tenant_id, phone) WHERE closed_at IS NULL;
CREATE INDEX consents_phone ON consents (tenant_id, phone, given_at DESC, id DESC);

-- consents_close_once keeps the aceites append-only: the one update allowed
-- writes the end of an open aceite (closed_at, close_source, closed_by),
-- besides the foreign keys' own ON DELETE SET NULL on order_id and lead_id.
-- +goose StatementBegin
CREATE FUNCTION consents_close_once() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path = pg_catalog, public, pg_temp
    AS $$
BEGIN
    IF (OLD.closed_at IS NOT NULL AND (NEW.closed_at, NEW.close_source, NEW.closed_by)
            IS DISTINCT FROM (OLD.closed_at, OLD.close_source, OLD.closed_by))
        OR (NEW.order_id IS NOT NULL AND NEW.order_id IS DISTINCT FROM OLD.order_id)
        OR (NEW.lead_id IS NOT NULL AND NEW.lead_id IS DISTINCT FROM OLD.lead_id)
        OR (to_jsonb(NEW) - '{closed_at,close_source,closed_by,order_id,lead_id}'::text[])
            IS DISTINCT FROM (to_jsonb(OLD) - '{closed_at,close_source,closed_by,order_id,lead_id}'::text[]) THEN
        RAISE EXCEPTION 'consents: an aceite is only ever closed, once' USING ERRCODE = '23514';
    END IF;
    RETURN NEW;
END
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION consents_close_once() FROM PUBLIC;
CREATE TRIGGER consents_close_once BEFORE UPDATE ON consents
    FOR EACH ROW EXECUTE FUNCTION consents_close_once();

-- The backfill: one lead_form aceite per number from the newest form whose
-- opt-in was yes, of an Interessado not erased (ADR 0043, phase 5). It runs
-- before RLS is on for consents; leads and lead_entries are FORCE'd, so the
-- owner reads them with FORCE off for this statement only. The id is a
-- UUIDv7 of the migration's time, as meta_webhook_event makes one.
ALTER TABLE leads NO FORCE ROW LEVEL SECURITY;
ALTER TABLE lead_entries NO FORCE ROW LEVEL SECURITY;
INSERT INTO consents (tenant_id, id, phone, source, given_at, lead_id)
SELECT DISTINCT ON (l.tenant_id, l.phone) l.tenant_id,
    encode(set_bit(set_bit(overlay(uuid_send(gen_random_uuid())
        placing substring(int8send(floor(extract(epoch FROM clock_timestamp()) * 1000)::bigint) FROM 3)
        FROM 1 FOR 6), 52, 1), 53, 1), 'hex')::uuid,
    l.phone, 'lead_form', e.at, l.id
FROM lead_entries e
JOIN leads l ON l.tenant_id = e.tenant_id AND l.id = e.lead_id
WHERE e.kind = 'form' AND e.opt_in IS TRUE AND l.anonymized_at IS NULL
ORDER BY l.tenant_id, l.phone, e.at DESC, e.id DESC;
ALTER TABLE leads FORCE ROW LEVEL SECURITY;
ALTER TABLE lead_entries FORCE ROW LEVEL SECURITY;

CREATE TABLE message_templates (
    tenant_id          uuid        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    id                 uuid        NOT NULL,
    name               text        NOT NULL CHECK (char_length(name) BETWEEN 1 AND 60 AND name = btrim(name)),
    meta_name          text        NOT NULL CHECK (char_length(meta_name) <= 512 AND meta_name ~ '^[a-z0-9_]+$'),
    body               text        NOT NULL CHECK (char_length(body) BETWEEN 1 AND 1024),
    button_label       text        CHECK (char_length(button_label) BETWEEN 1 AND 25),
    button_target_kind text        CHECK (button_target_kind IN ('item', 'kit', 'build', 'page')),
    button_target_id   uuid,
    button_url         text        CHECK (char_length(button_url) BETWEEN 1 AND 2000),
    waba_id            text        NOT NULL CHECK (waba_id ~ '^[0-9]{1,30}$'),
    status             text        NOT NULL CHECK (status IN ('pending', 'approved', 'rejected', 'paused', 'disabled')),
    rejection_reason   text        CHECK (char_length(rejection_reason) <= 1000),
    meta_id            text        CHECK (meta_id ~ '^[0-9]{1,30}$'),
    created_by         uuid,
    created_at         timestamptz NOT NULL,
    updated_at         timestamptz NOT NULL,
    deleted_at         timestamptz,
    PRIMARY KEY (id),
    UNIQUE (tenant_id, id),
    CONSTRAINT message_templates_meta_name_key UNIQUE (tenant_id, meta_name),
    -- The button is whole or absent, and names an item or a kit only for
    -- those kinds.
    CONSTRAINT message_templates_button CHECK (
        num_nonnulls(button_label, button_target_kind, button_url) IN (0, 3)
        AND ((button_target_kind IN ('item', 'kit')) = (button_target_id IS NOT NULL)))
);
CREATE UNIQUE INDEX message_templates_meta_id ON message_templates (tenant_id, meta_id) WHERE meta_id IS NOT NULL;
CREATE INDEX message_templates_list ON message_templates (tenant_id, created_at DESC, id DESC) WHERE deleted_at IS NULL;

-- message_templates_target_of_store refuses a button whose item or kit is
-- not the store's, as ads_target_of_store (0035). It runs as the writer,
-- under RLS: another store's id is never found.
-- +goose StatementBegin
CREATE FUNCTION message_templates_target_of_store() RETURNS trigger
    LANGUAGE plpgsql SET search_path = pg_catalog, public, pg_temp AS $$
BEGIN
    IF NEW.button_target_kind = 'item' AND NOT EXISTS (
        SELECT 1 FROM items WHERE tenant_id = NEW.tenant_id AND id = NEW.button_target_id) THEN
        RAISE EXCEPTION 'message_templates: item % is not of the store', NEW.button_target_id USING ERRCODE = '23503';
    END IF;
    IF NEW.button_target_kind = 'kit' AND NOT EXISTS (
        SELECT 1 FROM kits WHERE tenant_id = NEW.tenant_id AND id = NEW.button_target_id) THEN
        RAISE EXCEPTION 'message_templates: kit % is not of the store', NEW.button_target_id USING ERRCODE = '23503';
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION message_templates_target_of_store() FROM PUBLIC;
CREATE TRIGGER message_templates_target_of_store BEFORE INSERT ON message_templates
    FOR EACH ROW EXECUTE FUNCTION message_templates_target_of_store();

CREATE TABLE campaigns (
    tenant_id            uuid        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    id                   uuid        NOT NULL,
    name                 text        NOT NULL CHECK (char_length(name) BETWEEN 1 AND 100 AND name = btrim(name)),
    template_id          uuid        NOT NULL,
    audience_kind        text        NOT NULL CHECK (audience_kind IN ('all_consented', 'recent_customers', 'leads')),
    audience_days        int         CHECK (audience_days BETWEEN 1 AND 365),
    audience_lead_status text        CHECK (audience_lead_status IN ('new', 'talking', 'converted', 'lost')),
    status               text        NOT NULL CHECK (status IN ('draft', 'sending', 'sent', 'cancelled')),
    -- Fixed when it starts (AudiencePreview at that moment).
    in_audience          int         NOT NULL DEFAULT 0 CHECK (in_audience >= 0),
    skipped_recent       int         NOT NULL DEFAULT 0 CHECK (skipped_recent >= 0),
    skipped_no_name      int         NOT NULL DEFAULT 0 CHECK (skipped_no_name >= 0),
    rate_cents           bigint      CHECK (rate_cents BETWEEN 0 AND 100000),
    currency             char(3)     CHECK (currency = 'BRL'),
    issue                text        CHECK (issue IN ('whatsapp_reconnect', 'billing', 'template_paused')),
    next_send_at         timestamptz,
    -- Why it waits for next_send_at: outside 9h to 20h, or Meta's 24-hour
    -- limit.
    wait_reason          text        CHECK (wait_reason IN ('window', 'daily_limit')),
    cancel_reason        text        CHECK (cancel_reason IN ('staff', 'whatsapp_disconnected', 'template_disabled', 'stalled')),
    created_by           uuid,
    started_by           uuid,
    cancelled_by         uuid,
    started_at           timestamptz,
    finished_at          timestamptz,
    version              int         NOT NULL DEFAULT 1 CHECK (version >= 1),
    created_at           timestamptz NOT NULL,
    updated_at           timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (id),
    UNIQUE (tenant_id, id),
    FOREIGN KEY (tenant_id, template_id) REFERENCES message_templates (tenant_id, id),
    CONSTRAINT campaigns_audience CHECK ((audience_kind = 'recent_customers') = (audience_days IS NOT NULL)
        AND (audience_kind = 'leads') = (audience_lead_status IS NOT NULL)),
    -- A draft has no start, price or counts; a started one has them all.
    CONSTRAINT campaigns_started CHECK ((status = 'draft') = (started_at IS NULL)
        AND (status = 'draft') = (rate_cents IS NULL) AND (rate_cents IS NULL) = (currency IS NULL)
        AND (status <> 'draft' OR (in_audience = 0 AND skipped_recent = 0 AND skipped_no_name = 0))
        AND skipped_recent + skipped_no_name <= in_audience),
    CONSTRAINT campaigns_finished CHECK ((status IN ('sent', 'cancelled')) = (finished_at IS NOT NULL)),
    CONSTRAINT campaigns_waiting CHECK ((status = 'sending' OR (issue IS NULL AND next_send_at IS NULL))
        AND (next_send_at IS NULL) = (wait_reason IS NULL)),
    CONSTRAINT campaigns_cancelled CHECK ((status = 'cancelled') = (cancel_reason IS NOT NULL)
        AND (cancel_reason IS DISTINCT FROM 'staff' OR cancelled_by IS NOT NULL)
        AND (cancel_reason = 'staff' OR cancelled_by IS NULL))
);
-- One campaign sending per store: they share Meta's daily limit.
CREATE UNIQUE INDEX campaigns_one_sending ON campaigns (tenant_id) WHERE status = 'sending';
CREATE INDEX campaigns_list ON campaigns (tenant_id, created_at DESC, id DESC);
CREATE INDEX campaigns_template ON campaigns (tenant_id, template_id);

CREATE TABLE campaign_recipients (
    tenant_id    uuid        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    id           uuid        NOT NULL,
    campaign_id  uuid        NOT NULL,
    phone        text        CHECK (phone ~ '^55[1-9]{2}[0-9]{8,9}$'),
    first_name   text        CHECK (char_length(first_name) BETWEEN 1 AND 60),
    state        text        NOT NULL CHECK (state IN ('queued', 'claimed', 'sent', 'delivered', 'read', 'failed', 'not_sent')),
    failure_kind text        CHECK (failure_kind IN ('not_on_whatsapp', 'stopped_offers', 'meta_limit', 'other')),
    claimed_at   timestamptz,
    sent_at      timestamptz,
    message_id   text        CHECK (char_length(message_id) <= 256 AND message_id ~ '^[A-Za-z0-9._:=+/-]+$'),
    -- The person said "Parar" within 7 days after this message: "Pediram
    -- para parar" counts it, also after the erasure.
    stopped_at   timestamptz,
    erased_at    timestamptz,
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (id),
    UNIQUE (tenant_id, id),
    FOREIGN KEY (tenant_id, campaign_id) REFERENCES campaigns (tenant_id, id) ON DELETE CASCADE,
    -- The number and the first name go only with the erasure.
    CONSTRAINT campaign_recipients_erased CHECK ((phone IS NULL) = (erased_at IS NOT NULL)
        AND (erased_at IS NULL OR (first_name IS NULL AND message_id IS NULL))),
    CONSTRAINT campaign_recipients_failure CHECK ((state = 'failed') = (failure_kind IS NOT NULL)),
    CONSTRAINT campaign_recipients_claim CHECK (state <> 'claimed' OR claimed_at IS NOT NULL),
    CONSTRAINT campaign_recipients_sent CHECK (state NOT IN ('sent', 'delivered', 'read') OR sent_at IS NOT NULL),
    CONSTRAINT campaign_recipients_stop CHECK (stopped_at IS NULL OR sent_at IS NOT NULL)
);
CREATE UNIQUE INDEX campaign_recipients_person ON campaign_recipients (tenant_id, campaign_id, phone) WHERE phone IS NOT NULL;
CREATE UNIQUE INDEX campaign_recipients_message ON campaign_recipients (tenant_id, message_id) WHERE message_id IS NOT NULL;
CREATE INDEX campaign_recipients_queue ON campaign_recipients (tenant_id, campaign_id, created_at, id) WHERE state = 'queued';
CREATE INDEX campaign_recipients_claimed ON campaign_recipients (tenant_id, claimed_at) WHERE state = 'claimed';
CREATE INDEX campaign_recipients_sent ON campaign_recipients (tenant_id, sent_at) WHERE sent_at IS NOT NULL;
CREATE INDEX campaign_recipients_phone ON campaign_recipients (tenant_id, phone, sent_at) WHERE phone IS NOT NULL;
CREATE INDEX campaign_recipients_erase ON campaign_recipients (tenant_id, campaign_id) WHERE erased_at IS NULL;

-- The inbox's WhatsApp events (meta_events, 0037).
ALTER TABLE meta_events DROP CONSTRAINT meta_events_kind_check;
ALTER TABLE meta_events ALTER COLUMN leadgen_id DROP NOT NULL;
ALTER TABLE meta_events
    ADD COLUMN ref_id     text CHECK (char_length(ref_id) <= 256 AND ref_id ~ '^[A-Za-z0-9._:=+/-]+$'),
    ADD COLUMN status     text CHECK (char_length(status) BETWEEN 1 AND 40),
    ADD COLUMN error_code int,
    ADD COLUMN reason     text CHECK (char_length(reason) <= 1000),
    ADD COLUMN from_phone text CHECK (from_phone ~ '^[0-9]{10,15}$'),
    ADD COLUMN dedupe_key text CHECK (char_length(dedupe_key) BETWEEN 1 AND 400),
    ADD CONSTRAINT meta_events_kind_check
        CHECK (kind IN ('leadgen', 'message_status', 'template_status', 'stop', 'quality')),
    ADD CONSTRAINT meta_events_leadgen CHECK ((kind = 'leadgen') = (leadgen_id IS NOT NULL)
        AND (kind = 'leadgen') = (ref_id IS NULL) AND (kind = 'leadgen') = (dedupe_key IS NULL)),
    -- A stop holds its sender's number only until it is applied or failed.
    ADD CONSTRAINT meta_events_from CHECK ((from_phone IS NULL OR kind = 'stop')
        AND (state = 'pending' OR from_phone IS NULL));
CREATE UNIQUE INDEX meta_events_dedupe ON meta_events (tenant_id, kind, dedupe_key) WHERE dedupe_key IS NOT NULL;

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
    FOREACH t IN ARRAY ARRAY['whatsapp_accounts', 'message_templates', 'campaigns', 'campaign_recipients'] LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
        EXECUTE format('CREATE POLICY system_or_staff ON %I
            USING (tenant_id = current_tenant_id() AND (current_user_id() IS NOT NULL OR current_is_system()))
            WITH CHECK (tenant_id = current_tenant_id() AND (current_user_id() IS NOT NULL OR current_is_system()))', t);
        EXECUTE format('CREATE POLICY not_store ON %I AS RESTRICTIVE FOR ALL TO encomendo_app
            USING (NOT current_is_store()) WITH CHECK (NOT current_is_store())', t);
    END LOOP;
END $$;
-- +goose StatementEnd

-- consents: the staff and the system read and write; the store page only
-- inserts the finalizar aceite of the order it is placing, open and with
-- no member or lead, and reads, changes and deletes nothing.
ALTER TABLE consents ENABLE ROW LEVEL SECURITY;
ALTER TABLE consents FORCE ROW LEVEL SECURITY;
CREATE POLICY system_or_staff ON consents
    USING (tenant_id = current_tenant_id() AND (current_user_id() IS NOT NULL OR current_is_system()))
    WITH CHECK (tenant_id = current_tenant_id() AND (current_user_id() IS NOT NULL OR current_is_system()));
CREATE POLICY not_store_select ON consents AS RESTRICTIVE FOR SELECT TO encomendo_app
    USING (NOT current_is_store());
CREATE POLICY not_store_update ON consents AS RESTRICTIVE FOR UPDATE TO encomendo_app
    USING (NOT current_is_store()) WITH CHECK (NOT current_is_store());
CREATE POLICY not_store_delete ON consents AS RESTRICTIVE FOR DELETE TO encomendo_app
    USING (NOT current_is_store());
CREATE POLICY store_place ON consents FOR INSERT TO encomendo_app
    WITH CHECK (tenant_id = current_tenant_id() AND current_is_store() AND store_order_is_new(order_id)
        AND source = 'finalizar' AND given_by IS NULL AND lead_id IS NULL
        AND closed_at IS NULL AND close_source IS NULL AND closed_by IS NULL);

-- Accounts are deleted by "Desconectar", drafts by "Excluir rascunho";
-- aceites, templates and recipients are never deleted by the app.
GRANT SELECT, INSERT, DELETE ON whatsapp_accounts TO encomendo_app;
GRANT UPDATE (state, waba_id, phone_number_id, phone, display_name, name_status, quality, messaging_limit,
    billing_ready, coexistence, token_ciphertext, token_key_id, checked_at, connected_by, connected_at, version,
    updated_at) ON whatsapp_accounts TO encomendo_app;
GRANT SELECT, INSERT ON consents TO encomendo_app;
GRANT UPDATE (closed_at, close_source, closed_by) ON consents TO encomendo_app;
GRANT SELECT, INSERT ON message_templates TO encomendo_app;
GRANT UPDATE (status, rejection_reason, meta_id, updated_at, deleted_at) ON message_templates TO encomendo_app;
GRANT SELECT, INSERT, DELETE ON campaigns TO encomendo_app;
GRANT UPDATE (name, template_id, audience_kind, audience_days, audience_lead_status, status, in_audience,
    skipped_recent, skipped_no_name, rate_cents, currency, issue, next_send_at, wait_reason, cancel_reason, started_by,
    cancelled_by, started_at, finished_at, version, updated_at) ON campaigns TO encomendo_app;
GRANT SELECT, INSERT ON campaign_recipients TO encomendo_app;
GRANT UPDATE (phone, first_name, state, failure_kind, claimed_at, sent_at, message_id, stopped_at, erased_at,
    updated_at) ON campaign_recipients TO encomendo_app;
-- The worker erases a stop's number when it applies the event.
GRANT UPDATE (from_phone) ON meta_events TO encomendo_app;

-- The worker's store lists (cmd/worker, as encomendo_platform): the stores
-- with WhatsApp events to apply, with a campaign to send, with an account
-- to read, with a campaign stalled to cancel, and with recipients to erase. Never a number, an id at Meta or a
-- token.
GRANT SELECT (kind) ON meta_events TO encomendo_platform;
GRANT SELECT (tenant_id) ON whatsapp_accounts TO encomendo_platform;
GRANT SELECT (tenant_id, id, status, next_send_at, started_at, finished_at) ON campaigns TO encomendo_platform;
GRANT SELECT (tenant_id, campaign_id, erased_at) ON campaign_recipients TO encomendo_platform;
CREATE POLICY platform_list ON whatsapp_accounts FOR SELECT TO encomendo_platform USING (true);
CREATE POLICY platform_list ON campaigns FOR SELECT TO encomendo_platform USING (true);
CREATE POLICY platform_list ON campaign_recipients FOR SELECT TO encomendo_platform USING (true);

-- The audit. The token columns are left out by audit_row() by name, the
-- phone of an aceite by the trigger's argument.
CREATE TRIGGER whatsapp_accounts_audit_write AFTER INSERT OR DELETE ON whatsapp_accounts
    FOR EACH ROW EXECUTE FUNCTION audit_row();
CREATE TRIGGER whatsapp_accounts_audit_update AFTER UPDATE ON whatsapp_accounts
    FOR EACH ROW
    WHEN (to_jsonb(OLD) - '{checked_at,version,updated_at}'::text[]
        IS DISTINCT FROM to_jsonb(NEW) - '{checked_at,version,updated_at}'::text[])
    EXECUTE FUNCTION audit_row();
CREATE TRIGGER consents_audit AFTER INSERT OR UPDATE ON consents
    FOR EACH ROW EXECUTE FUNCTION audit_row('phone');
CREATE TRIGGER message_templates_audit AFTER INSERT OR UPDATE ON message_templates
    FOR EACH ROW EXECUTE FUNCTION audit_row();
CREATE TRIGGER campaigns_audit_write AFTER INSERT OR DELETE ON campaigns
    FOR EACH ROW EXECUTE FUNCTION audit_row();
CREATE TRIGGER campaigns_audit_update AFTER UPDATE ON campaigns
    FOR EACH ROW
    WHEN (to_jsonb(OLD) - '{next_send_at,wait_reason,version,updated_at}'::text[]
        IS DISTINCT FROM to_jsonb(NEW) - '{next_send_at,wait_reason,version,updated_at}'::text[])
    EXECUTE FUNCTION audit_row();

-- The store page writes the audit row of its own new order's aceite too
-- (0038's policy, with consents).
DROP POLICY store_own_order ON audit_log;
CREATE POLICY store_own_order ON audit_log AS RESTRICTIVE FOR INSERT TO encomendo_app
    WITH CHECK (CASE WHEN NOT current_is_store() THEN true
        ELSE action = 'insert' AND old_row IS NULL AND actor_user_id IS NULL AND actor_kind = 'store'
            AND table_name IN ('orders', 'order_lines', 'order_items', 'order_ad_sources', 'consents')
            AND store_order_is_new(CASE WHEN table_name = 'orders' THEN (new_row ->> 'id')::uuid
                ELSE (new_row ->> 'order_id')::uuid END) END);

-- store_asks_whatsapp_news says whether the store page's own store has a
-- WhatsApp account connected or needing a reconnect: Finalizar then shows
-- the box. Nothing of the account comes out.
-- +goose StatementBegin
CREATE FUNCTION store_asks_whatsapp_news() RETURNS boolean
    LANGUAGE plpgsql STABLE SECURITY DEFINER
    SET search_path = pg_catalog, public, pg_temp
    AS $$
BEGIN
    IF NOT current_is_store() THEN
        RAISE EXCEPTION 'store_asks_whatsapp_news runs only in a store page scope' USING ERRCODE = '42501';
    END IF;
    RETURN EXISTS (SELECT 1 FROM whatsapp_accounts a WHERE a.tenant_id = current_tenant_id()
        AND a.state IN ('connected', 'needs_reconnect'));
END
$$;
-- +goose StatementEnd

GRANT SELECT (tenant_id, state) ON whatsapp_accounts TO encomendo_store_fn;
CREATE POLICY store_fn_read ON whatsapp_accounts FOR SELECT TO encomendo_store_fn
    USING (tenant_id = current_tenant_id() AND current_is_store());
REVOKE ALL ON FUNCTION store_asks_whatsapp_news() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION store_asks_whatsapp_news() TO encomendo_app;
GRANT CREATE ON SCHEMA public TO encomendo_store_fn;
ALTER FUNCTION store_asks_whatsapp_news() OWNER TO encomendo_store_fn;
REVOKE CREATE ON SCHEMA public FROM encomendo_store_fn;

-- meta_whatsapp_event stores one WhatsApp change for the store whose
-- connected account is p_waba_id, and returns stored, duplicate (the store
-- has this change already) or unknown (no store connected the account).
-- The handler checked X-Hub-Signature-256 first and read only ids, a
-- status, an error code, a template's reason and a stop's sender; an
-- incoming message's text is never passed. Runs only in an empty scope, as
-- meta_webhook_event. Bad arguments are 22023. A change is kept once per
-- store, kind and key: a message's id and status, a stop's message id, a
-- template's id, event and time, a number's quality change and time.
-- +goose StatementBegin
CREATE FUNCTION meta_whatsapp_event(p_waba_id text, p_kind text, p_ref_id text, p_status text, p_error_code int,
    p_reason text, p_from text, p_occurred_at timestamptz) RETURNS text
    LANGUAGE plpgsql VOLATILE SECURITY DEFINER
    SET search_path = pg_catalog, public, pg_temp
    AS $$
DECLARE
    target uuid;
    at_key text := coalesce((floor(extract(epoch FROM p_occurred_at) * 1000000)::bigint)::text, '');
    key text;
BEGIN
    IF current_tenant_id() IS NOT NULL OR current_user_id() IS NOT NULL OR current_client_account_id() IS NOT NULL
        OR current_is_store() OR current_is_system() THEN
        RAISE EXCEPTION 'meta_whatsapp_event runs only in an empty scope' USING ERRCODE = '42501';
    END IF;
    IF p_waba_id IS NULL OR p_waba_id !~ '^[0-9]{1,30}$' OR p_ref_id IS NULL OR char_length(p_ref_id) > 256 OR p_ref_id !~ '^[A-Za-z0-9._:=+/-]+$'
        OR p_kind IS NULL OR p_kind NOT IN ('message_status', 'template_status', 'stop', 'quality')
        OR char_length(p_status) > 40 OR p_status = '' OR char_length(p_reason) > 1000
        OR (p_kind = 'stop') <> (p_from IS NOT NULL) OR p_from !~ '^[0-9]{10,15}$'
        OR p_occurred_at > now() + interval '1 day' THEN
        RAISE EXCEPTION 'meta_whatsapp_event: bad change' USING ERRCODE = '22023';
    END IF;
    SELECT a.tenant_id INTO target FROM whatsapp_accounts a WHERE a.waba_id = p_waba_id;
    IF NOT FOUND THEN
        RETURN 'unknown';
    END IF;
    key := CASE p_kind
        WHEN 'message_status' THEN p_ref_id || ':' || coalesce(p_status, '')
        WHEN 'template_status' THEN p_ref_id || ':' || coalesce(p_status, '') || ':' || at_key
        WHEN 'quality' THEN p_ref_id || ':' || at_key
        ELSE p_ref_id END;
    BEGIN
        INSERT INTO meta_events (tenant_id, id, kind, ref_id, status, error_code, reason, from_phone, dedupe_key,
            occurred_at)
        VALUES (target,
            encode(set_bit(set_bit(overlay(uuid_send(gen_random_uuid())
                placing substring(int8send(floor(extract(epoch FROM clock_timestamp()) * 1000)::bigint) FROM 3)
                FROM 1 FOR 6), 52, 1), 53, 1), 'hex')::uuid,
            p_kind, p_ref_id, p_status, p_error_code, p_reason, p_from, key, p_occurred_at);
    EXCEPTION WHEN unique_violation THEN
        RETURN 'duplicate';
    END;
    RETURN 'stored';
END
$$;
-- +goose StatementEnd

-- What encomendo_meta_fn reads and writes for it, in an empty scope only:
-- which store connected an account, and the event. Never a token.
GRANT SELECT (tenant_id, waba_id) ON whatsapp_accounts TO encomendo_meta_fn;
GRANT INSERT (ref_id, status, error_code, reason, from_phone, dedupe_key) ON meta_events TO encomendo_meta_fn;
CREATE POLICY meta_fn_read ON whatsapp_accounts FOR SELECT TO encomendo_meta_fn
    USING (current_tenant_id() IS NULL AND current_user_id() IS NULL AND current_client_account_id() IS NULL
        AND NOT current_is_store() AND NOT current_is_system());

REVOKE ALL ON FUNCTION meta_whatsapp_event(text, text, text, text, int, text, text, timestamptz) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION meta_whatsapp_event(text, text, text, text, int, text, text, timestamptz) TO encomendo_app;
GRANT CREATE ON SCHEMA public TO encomendo_meta_fn;
ALTER FUNCTION meta_whatsapp_event(text, text, text, text, int, text, text, timestamptz) OWNER TO encomendo_meta_fn;
REVOKE CREATE ON SCHEMA public FROM encomendo_meta_fn;

-- +goose Down

-- encomendo_owner does not inherit the function roles, so it drops their
-- functions as them (0037, 0038).
GRANT CREATE ON SCHEMA public TO encomendo_meta_fn;
SET LOCAL ROLE encomendo_meta_fn;
DROP FUNCTION meta_whatsapp_event(text, text, text, text, int, text, text, timestamptz);
RESET ROLE;
REVOKE CREATE ON SCHEMA public FROM encomendo_meta_fn;
REVOKE INSERT (ref_id, status, error_code, reason, from_phone, dedupe_key) ON meta_events FROM encomendo_meta_fn;

GRANT CREATE ON SCHEMA public TO encomendo_store_fn;
SET LOCAL ROLE encomendo_store_fn;
DROP FUNCTION store_asks_whatsapp_news();
RESET ROLE;
REVOKE CREATE ON SCHEMA public FROM encomendo_store_fn;

DROP POLICY store_own_order ON audit_log;
CREATE POLICY store_own_order ON audit_log AS RESTRICTIVE FOR INSERT TO encomendo_app
    WITH CHECK (CASE WHEN NOT current_is_store() THEN true
        ELSE action = 'insert' AND old_row IS NULL AND actor_user_id IS NULL AND actor_kind = 'store'
            AND table_name IN ('orders', 'order_lines', 'order_items', 'order_ad_sources')
            AND store_order_is_new(CASE WHEN table_name = 'orders' THEN (new_row ->> 'id')::uuid
                ELSE (new_row ->> 'order_id')::uuid END) END);

REVOKE SELECT (kind) ON meta_events FROM encomendo_platform;
REVOKE UPDATE (from_phone) ON meta_events FROM encomendo_app;

-- meta_events goes back to leadgen only: the WhatsApp events go with their
-- columns.
ALTER TABLE meta_events NO FORCE ROW LEVEL SECURITY;
DELETE FROM meta_events WHERE kind <> 'leadgen';
ALTER TABLE meta_events FORCE ROW LEVEL SECURITY;
DROP INDEX meta_events_dedupe;
ALTER TABLE meta_events DROP CONSTRAINT meta_events_from, DROP CONSTRAINT meta_events_leadgen,
    DROP CONSTRAINT meta_events_kind_check;
ALTER TABLE meta_events DROP COLUMN dedupe_key, DROP COLUMN from_phone, DROP COLUMN reason, DROP COLUMN error_code,
    DROP COLUMN status, DROP COLUMN ref_id;
ALTER TABLE meta_events ALTER COLUMN leadgen_id SET NOT NULL;
ALTER TABLE meta_events ADD CONSTRAINT meta_events_kind_check CHECK (kind = 'leadgen');

-- The tables go with their policies, grants and triggers; their audit rows
-- stay in audit_log like any other deleted table's history.
DROP TABLE campaign_recipients;
DROP TABLE campaigns;
DROP TABLE message_templates;
DROP FUNCTION message_templates_target_of_store();
DROP TABLE consents;
DROP FUNCTION consents_close_once();
DROP TABLE whatsapp_accounts;
