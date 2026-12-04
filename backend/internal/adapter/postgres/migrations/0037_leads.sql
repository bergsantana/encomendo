-- 0037: Interessados and the Meta webhook's inbox (ADR 0043, phase 3, step
-- 13b).
--
-- meta_events is the inbox of Meta's webhook: one row per store and leadgen
-- id, ids only (the leadgen, form and ad ids at Meta), never the person's
-- data, which the worker reads back from Meta (app/leads.ApplyEvents). It
-- is written only by meta_webhook_event(), a definer function owned by
-- encomendo_meta_fn, a NOLOGIN role made outside the migrations like
-- encomendo_webhook_fn (deploy/postgres/init.sql, init-prod.sh,
-- deploy/README.md). The function runs in an empty scope, finds the store
-- whose connected Page the change names (meta_connections.page_id is
-- unique, 0034), and reads nothing else of the connection: never a token.
-- The worker marks an event applied or failed in the store's system scope.
--
-- leads holds one Interessado per WhatsApp number per store among those not
-- erased (a partial unique index): the person's name, phone and e-mail, the
-- status, where it came from (a Meta form, with Encomendo's ad when the ad
-- was made here, or staff), the order "Criar pedido" made with its number,
-- the last activity and when the data were erased. Once erased, the
-- personal columns are null (CHECK), and the same number may come back as
-- a new Interessado.
--
-- lead_entries is each lead's history, append-only: one row per form,
-- creation, status change, note, correction and erasure. A form's leadgen id
-- is unique per store, so a retried event makes one entry. The only update
-- is the erasure, which sets answers, opt_in and text to null, besides the
-- foreign keys' own ON DELETE SET NULL (lead_entries_erase_only).
--
-- Row level security: system_or_staff plus the restrictive not_store on all
-- three, as meta_connections (0034): the store page reads none of it (rule
-- 7, ADR 0024's sixth case). The worker's store list reads, as
-- encomendo_platform, only meta_events' store and state.
--
-- Audit (ADR 0034): audit_row() now leaves out the columns its trigger
-- names, so leads are audited without name, phone and e-mail, and the audit
-- log never keeps what the erasure removes. An update that changes only
-- those, the last activity or the version is no entry. lead_entries and
-- meta_events are not audited.
--
-- memberships.notify_new_leads is "Avisar quando chegar um novo
-- interessado"; existing members start with their store order switch.

-- +goose Up

-- audit_row as in 0030, also leaving out the columns the trigger names
-- (TG_ARGV), for tables that hold a person's data the log must not keep.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION audit_row() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path = pg_catalog, public, pg_temp
    AS $$
DECLARE
    tenant uuid;
    old_row jsonb;
    new_row jsonb;
    actor_kind text;
    dropped text[] := coalesce(TG_ARGV, '{}'::text[]);
BEGIN
    IF TG_OP = 'DELETE' THEN
        tenant := OLD.tenant_id;
        IF NOT EXISTS (SELECT 1 FROM tenants WHERE id = tenant) THEN
            RETURN NULL;
        END IF;
    ELSE
        tenant := NEW.tenant_id;
    END IF;
    IF TG_OP <> 'INSERT' THEN
        SELECT jsonb_object_agg(key, value) INTO old_row
        FROM jsonb_each(to_jsonb(OLD)) WHERE key NOT LIKE '%\_hash' AND key NOT LIKE '%\_ciphertext'
            AND key NOT LIKE '%\_key\_id' AND key <> 'account_ref' AND NOT key = ANY (dropped);
    END IF;
    IF TG_OP <> 'DELETE' THEN
        SELECT jsonb_object_agg(key, value) INTO new_row
        FROM jsonb_each(to_jsonb(NEW)) WHERE key NOT LIKE '%\_hash' AND key NOT LIKE '%\_ciphertext'
            AND key NOT LIKE '%\_key\_id' AND key <> 'account_ref' AND NOT key = ANY (dropped);
    END IF;
    actor_kind := CASE
        WHEN current_is_system() THEN 'system'
        WHEN current_is_store() THEN 'store'
        WHEN current_user_id() IS NOT NULL THEN 'member'
        WHEN current_client_account_id() IS NOT NULL THEN 'client'
        ELSE 'anonymous' END;
    INSERT INTO audit_log (tenant_id, table_name, action, actor_user_id, old_row, new_row, xact_id, actor_kind)
    VALUES (tenant, TG_TABLE_NAME, lower(TG_OP), current_user_id(), old_row, new_row, pg_current_xact_id(), actor_kind);
    RETURN NULL;
END
$$;
-- +goose StatementEnd

CREATE TABLE meta_events (
    tenant_id   uuid        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    id          uuid        NOT NULL,
    kind        text        NOT NULL CHECK (kind = 'leadgen'),
    leadgen_id  text        NOT NULL CHECK (leadgen_id ~ '^[0-9]{1,30}$'),
    form_id     text        CHECK (form_id ~ '^[0-9]{1,30}$'),
    meta_ad_id  text        CHECK (meta_ad_id ~ '^[0-9]{1,30}$'),
    -- When Meta says the person sent the form; informative only.
    occurred_at timestamptz,
    received_at timestamptz NOT NULL DEFAULT now(),
    state       text        NOT NULL DEFAULT 'pending' CHECK (state IN ('pending', 'applied', 'failed')),
    done_at     timestamptz,
    PRIMARY KEY (id),
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, kind, leadgen_id),
    CHECK ((state = 'pending') = (done_at IS NULL))
);
CREATE INDEX meta_events_pending ON meta_events (tenant_id, received_at) WHERE state = 'pending';

CREATE TABLE leads (
    tenant_id        uuid        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    id               uuid        NOT NULL,
    name             text        CHECK (char_length(name) BETWEEN 1 AND 120 AND name = btrim(name)),
    -- 55 + DDD + number (shared.ValidWhatsAppPhone), for wa.me.
    phone            text        CHECK (phone ~ '^55[1-9]{2}[0-9]{8,9}$'),
    email            text        CHECK (char_length(email) BETWEEN 3 AND 254 AND email = lower(email)),
    status           text        NOT NULL CHECK (status IN ('new', 'talking', 'converted', 'lost')),
    source_kind      text        NOT NULL CHECK (source_kind IN ('meta_form', 'staff')),
    source_ad_id     uuid,
    order_id         uuid,
    order_number     int         CHECK (order_number >= 1),
    last_activity_at timestamptz NOT NULL,
    anonymized_at    timestamptz,
    -- The staff member who added it; null for a form.
    created_by       uuid,
    version          int         NOT NULL DEFAULT 1 CHECK (version >= 1),
    created_at       timestamptz NOT NULL,
    updated_at       timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (id),
    UNIQUE (tenant_id, id),
    FOREIGN KEY (tenant_id, source_ad_id) REFERENCES ads (tenant_id, id) ON DELETE SET NULL (source_ad_id),
    FOREIGN KEY (tenant_id, order_id) REFERENCES orders (tenant_id, id) ON DELETE SET NULL (order_id),
    -- The person's data exist until the erasure, and none after it.
    CONSTRAINT leads_personal_data CHECK (CASE WHEN anonymized_at IS NULL THEN name IS NOT NULL AND phone IS NOT NULL
        ELSE name IS NULL AND phone IS NULL AND email IS NULL END),
    -- "Criar pedido" keeps the order and its number; a deleted order keeps
    -- the number only.
    CONSTRAINT leads_order CHECK ((order_number IS NULL OR status = 'converted') AND (order_id IS NULL OR order_number IS NOT NULL)),
    CONSTRAINT leads_source CHECK ((source_kind = 'staff') = (created_by IS NOT NULL))
);
-- One Interessado per WhatsApp among those not erased: a unique index sees
-- every row, whatever RLS shows the writer.
CREATE UNIQUE INDEX leads_phone ON leads (tenant_id, phone) WHERE anonymized_at IS NULL;
CREATE INDEX leads_activity ON leads (tenant_id, last_activity_at DESC, id DESC) WHERE anonymized_at IS NULL;
CREATE INDEX leads_new ON leads (tenant_id) WHERE status = 'new' AND anonymized_at IS NULL;

CREATE TABLE lead_entries (
    tenant_id    uuid        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    id           uuid        NOT NULL,
    lead_id      uuid        NOT NULL,
    kind         text        NOT NULL CHECK (kind IN ('form', 'created', 'status', 'note', 'edited', 'anonymized')),
    at           timestamptz NOT NULL,
    actor_id     uuid,
    leadgen_id   text        CHECK (leadgen_id ~ '^[0-9]{1,30}$'),
    meta_form_id text        CHECK (meta_form_id ~ '^[0-9]{1,30}$'),
    meta_ad_id   text        CHECK (meta_ad_id ~ '^[0-9]{1,30}$'),
    ad_id        uuid,
    -- [{"key": "...", "value": "..."}] in the form's order (leads.Answer).
    answers      jsonb       CHECK (jsonb_typeof(answers) = 'array' AND jsonb_array_length(answers) <= 20
        AND pg_column_size(answers) <= 65536),
    opt_in       boolean,
    from_status  text        CHECK (from_status IN ('new', 'talking', 'converted', 'lost')),
    to_status    text        CHECK (to_status IN ('new', 'talking', 'converted', 'lost')),
    order_id     uuid,
    order_number int         CHECK (order_number >= 1),
    text         text        CHECK (char_length(text) BETWEEN 1 AND 1000),
    created_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (id),
    UNIQUE (tenant_id, id),
    FOREIGN KEY (tenant_id, lead_id) REFERENCES leads (tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, ad_id) REFERENCES ads (tenant_id, id) ON DELETE SET NULL (ad_id),
    FOREIGN KEY (tenant_id, order_id) REFERENCES orders (tenant_id, id) ON DELETE SET NULL (order_id),
    CHECK (kind <> 'form' OR leadgen_id IS NOT NULL),
    CHECK (kind = 'form' OR (leadgen_id IS NULL AND answers IS NULL AND opt_in IS NULL)),
    CHECK ((kind = 'status') = (to_status IS NOT NULL)),
    CHECK (text IS NULL OR kind = 'note')
);
-- A retried event makes one entry: a leadgen id once per store.
CREATE UNIQUE INDEX lead_entries_leadgen ON lead_entries (tenant_id, leadgen_id) WHERE leadgen_id IS NOT NULL;
CREATE INDEX lead_entries_lead ON lead_entries (tenant_id, lead_id, at DESC, id DESC);
CREATE INDEX lead_entries_ad ON lead_entries (tenant_id, ad_id) WHERE ad_id IS NOT NULL;

-- The history is append-only: the one update allowed is the erasure, which
-- sets the answers, the opt-in and the text to null and changes nothing
-- else.
-- +goose StatementBegin
CREATE FUNCTION lead_entries_erase_only() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path = pg_catalog, public, pg_temp
    AS $$
BEGIN
    -- The erasure sets answers, opt_in and text to null; the foreign keys'
    -- ON DELETE SET NULL set ad_id or order_id to null. Nothing else ever
    -- changes, and nothing becomes non-null.
    IF (NEW.answers IS NOT NULL AND NEW.answers IS DISTINCT FROM OLD.answers)
        OR (NEW.opt_in IS NOT NULL AND NEW.opt_in IS DISTINCT FROM OLD.opt_in)
        OR (NEW.text IS NOT NULL AND NEW.text IS DISTINCT FROM OLD.text)
        OR (NEW.ad_id IS NOT NULL AND NEW.ad_id IS DISTINCT FROM OLD.ad_id)
        OR (NEW.order_id IS NOT NULL AND NEW.order_id IS DISTINCT FROM OLD.order_id)
        OR (to_jsonb(NEW) - '{answers,opt_in,text,ad_id,order_id}'::text[])
            IS DISTINCT FROM (to_jsonb(OLD) - '{answers,opt_in,text,ad_id,order_id}'::text[]) THEN
        RAISE EXCEPTION 'lead_entries: an entry is only ever erased' USING ERRCODE = '23514';
    END IF;
    RETURN NEW;
END
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION lead_entries_erase_only() FROM PUBLIC;
CREATE TRIGGER lead_entries_erase_only BEFORE UPDATE ON lead_entries
    FOR EACH ROW EXECUTE FUNCTION lead_entries_erase_only();

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
    FOREACH t IN ARRAY ARRAY['meta_events', 'leads', 'lead_entries'] LOOP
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

-- The app reads the inbox and marks events; only meta_webhook_event
-- inserts them. Leads are never deleted by the app: the erasure keeps the
-- row. The store, the id, the source and the creation never change.
GRANT SELECT ON meta_events TO encomendo_app;
GRANT UPDATE (state, done_at) ON meta_events TO encomendo_app;
GRANT SELECT, INSERT ON leads TO encomendo_app;
GRANT UPDATE (name, phone, email, status, order_id, order_number, last_activity_at, anonymized_at, version, updated_at)
    ON leads TO encomendo_app;
GRANT SELECT, INSERT ON lead_entries TO encomendo_app;
GRANT UPDATE (answers, opt_in, text) ON lead_entries TO encomendo_app;

-- The worker's store list (cmd/worker, as encomendo_platform, as 0035's):
-- the stores with events to apply. Never an id at Meta.
GRANT SELECT (tenant_id, state) ON meta_events TO encomendo_platform;
CREATE POLICY platform_list ON meta_events FOR SELECT TO encomendo_platform USING (true);

-- meta_webhook_event stores one leadgen change for the store whose
-- connected Page is p_page_id, and returns stored, duplicate (the store has
-- this leadgen id already) or unknown (no store connected the Page). The
-- handler checked X-Hub-Signature-256 first, and the worker reads the lead
-- back from Meta with the store's own token, so nothing else of the body is
-- trusted. Runs only in an empty scope, as melhor_envio_webhook_event
-- (0030). Bad arguments are 22023: an id that is not 1 to 30 digits, or a
-- time more than a day ahead.
-- +goose StatementBegin
CREATE FUNCTION meta_webhook_event(p_page_id text, p_leadgen_id text, p_form_id text, p_ad_id text,
    p_occurred_at timestamptz) RETURNS text
    LANGUAGE plpgsql VOLATILE SECURITY DEFINER
    SET search_path = pg_catalog, public, pg_temp
    AS $$
DECLARE
    target uuid;
BEGIN
    IF current_tenant_id() IS NOT NULL OR current_user_id() IS NOT NULL OR current_client_account_id() IS NOT NULL
        OR current_is_store() OR current_is_system() THEN
        RAISE EXCEPTION 'meta_webhook_event runs only in an empty scope' USING ERRCODE = '42501';
    END IF;
    IF p_page_id IS NULL OR p_page_id !~ '^[0-9]{1,30}$' OR p_leadgen_id IS NULL OR p_leadgen_id !~ '^[0-9]{1,30}$'
        OR p_form_id !~ '^[0-9]{1,30}$' OR p_ad_id !~ '^[0-9]{1,30}$' OR p_occurred_at > now() + interval '1 day' THEN
        RAISE EXCEPTION 'meta_webhook_event: bad change' USING ERRCODE = '22023';
    END IF;
    SELECT c.tenant_id INTO target FROM meta_connections c WHERE c.page_id = p_page_id;
    IF NOT FOUND THEN
        RETURN 'unknown';
    END IF;
    -- A UUIDv7, as asaas_webhook_event makes one (0029). A repeat meets the
    -- unique (store, kind, leadgen); catching it keeps the role without any
    -- SELECT on the events.
    BEGIN
        INSERT INTO meta_events (tenant_id, id, kind, leadgen_id, form_id, meta_ad_id, occurred_at)
        VALUES (target,
            encode(set_bit(set_bit(overlay(uuid_send(gen_random_uuid())
                placing substring(int8send(floor(extract(epoch FROM clock_timestamp()) * 1000)::bigint) FROM 3)
                FROM 1 FOR 6), 52, 1), 53, 1), 'hex')::uuid,
            'leadgen', p_leadgen_id, p_form_id, p_ad_id, p_occurred_at);
    EXCEPTION WHEN unique_violation THEN
        RETURN 'duplicate';
    END;
    RETURN 'stored';
END
$$;
-- +goose StatementEnd

-- What encomendo_meta_fn reads and writes for meta_webhook_event, in an
-- empty scope only: which store connected a Page, and the event. Never a
-- token or anything else of the connection. The role is made outside the
-- migrations (deploy/postgres/init.sql; deploy/README.md for an existing
-- database): this migration fails until it exists, on purpose.
GRANT USAGE ON SCHEMA public TO encomendo_meta_fn;
GRANT EXECUTE ON FUNCTION current_tenant_id(), current_user_id(), current_client_account_id(), current_is_system(),
    current_is_store() TO encomendo_meta_fn;
GRANT SELECT (tenant_id, page_id) ON meta_connections TO encomendo_meta_fn;
GRANT INSERT (tenant_id, id, kind, leadgen_id, form_id, meta_ad_id, occurred_at) ON meta_events TO encomendo_meta_fn;
CREATE POLICY meta_fn_read ON meta_connections FOR SELECT TO encomendo_meta_fn
    USING (current_tenant_id() IS NULL AND current_user_id() IS NULL AND current_client_account_id() IS NULL
        AND NOT current_is_store() AND NOT current_is_system());
CREATE POLICY meta_fn_insert ON meta_events FOR INSERT TO encomendo_meta_fn
    WITH CHECK (current_tenant_id() IS NULL AND current_user_id() IS NULL AND current_client_account_id() IS NULL
        AND NOT current_is_store() AND NOT current_is_system());

-- Grants first: once encomendo_meta_fn owns it, encomendo_owner, which does
-- not inherit it, can no longer grant on it (0021).
REVOKE ALL ON FUNCTION meta_webhook_event(text, text, text, text, timestamptz) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION meta_webhook_event(text, text, text, text, timestamptz) TO encomendo_app;
GRANT CREATE ON SCHEMA public TO encomendo_meta_fn;
ALTER FUNCTION meta_webhook_event(text, text, text, text, timestamptz) OWNER TO encomendo_meta_fn;
REVOKE CREATE ON SCHEMA public FROM encomendo_meta_fn;

CREATE TRIGGER leads_audit_write AFTER INSERT OR DELETE ON leads
    FOR EACH ROW EXECUTE FUNCTION audit_row('name', 'phone', 'email');
CREATE TRIGGER leads_audit_update AFTER UPDATE ON leads
    FOR EACH ROW
    WHEN (to_jsonb(OLD) - '{name,phone,email,last_activity_at,version,updated_at}'::text[]
        IS DISTINCT FROM
        to_jsonb(NEW) - '{name,phone,email,last_activity_at,version,updated_at}'::text[])
    EXECUTE FUNCTION audit_row('name', 'phone', 'email');

ALTER TABLE memberships ADD COLUMN notify_new_leads boolean NOT NULL DEFAULT false;
UPDATE memberships SET notify_new_leads = notify_store_orders;
GRANT UPDATE (notify_new_leads) ON memberships TO encomendo_app;

-- +goose Down
REVOKE UPDATE (notify_new_leads) ON memberships FROM encomendo_app;
ALTER TABLE memberships DROP COLUMN notify_new_leads;

-- encomendo_owner does not inherit encomendo_meta_fn, so it drops the
-- function as that role.
SET LOCAL ROLE encomendo_meta_fn;
DROP FUNCTION meta_webhook_event(text, text, text, text, timestamptz);
RESET ROLE;
DROP POLICY meta_fn_read ON meta_connections;
REVOKE SELECT (tenant_id, page_id) ON meta_connections FROM encomendo_meta_fn;
REVOKE EXECUTE ON FUNCTION current_tenant_id(), current_user_id(), current_client_account_id(), current_is_system(),
    current_is_store() FROM encomendo_meta_fn;
REVOKE USAGE ON SCHEMA public FROM encomendo_meta_fn;

-- The tables go with their policies, grants and triggers; their audit rows
-- stay in audit_log like any other deleted table's history.
DROP TABLE lead_entries;
DROP FUNCTION lead_entries_erase_only();
DROP TABLE leads;
DROP TABLE meta_events;

-- audit_row as 0030 left it.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION audit_row() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path = pg_catalog, public, pg_temp
    AS $$
DECLARE
    tenant uuid;
    old_row jsonb;
    new_row jsonb;
    actor_kind text;
BEGIN
    IF TG_OP = 'DELETE' THEN
        tenant := OLD.tenant_id;
        IF NOT EXISTS (SELECT 1 FROM tenants WHERE id = tenant) THEN
            RETURN NULL;
        END IF;
    ELSE
        tenant := NEW.tenant_id;
    END IF;
    IF TG_OP <> 'INSERT' THEN
        SELECT jsonb_object_agg(key, value) INTO old_row
        FROM jsonb_each(to_jsonb(OLD)) WHERE key NOT LIKE '%\_hash' AND key NOT LIKE '%\_ciphertext'
            AND key NOT LIKE '%\_key\_id' AND key <> 'account_ref';
    END IF;
    IF TG_OP <> 'DELETE' THEN
        SELECT jsonb_object_agg(key, value) INTO new_row
        FROM jsonb_each(to_jsonb(NEW)) WHERE key NOT LIKE '%\_hash' AND key NOT LIKE '%\_ciphertext'
            AND key NOT LIKE '%\_key\_id' AND key <> 'account_ref';
    END IF;
    actor_kind := CASE
        WHEN current_is_system() THEN 'system'
        WHEN current_is_store() THEN 'store'
        WHEN current_user_id() IS NOT NULL THEN 'member'
        WHEN current_client_account_id() IS NOT NULL THEN 'client'
        ELSE 'anonymous' END;
    INSERT INTO audit_log (tenant_id, table_name, action, actor_user_id, old_row, new_row, xact_id, actor_kind)
    VALUES (tenant, TG_TABLE_NAME, lower(TG_OP), current_user_id(), old_row, new_row, pg_current_xact_id(), actor_kind);
    RETURN NULL;
END
$$;
-- +goose StatementEnd
