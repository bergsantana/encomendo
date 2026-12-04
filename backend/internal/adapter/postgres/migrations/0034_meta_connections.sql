-- 0034: the store's Meta connection, "Conectar a Meta" (ADR 0043, phase 1).
--
-- meta_connections holds one row per store, deleted by "Desconectar":
--   - the token of the store's Business Integration System User, kept only
--     as AES-256-GCM ciphertext (adapter/secretbox, META_TOKEN_KEYS, bound to
--     the store) with the id of the key that sealed it, and when it expires
--     (null: Meta issued a token that does not expire);
--   - the store's own Meta business (client_business_id);
--   - what the Dono picked: the Page, the ad account (in BRL only) and the
--     dataset, each with its name, all or none;
--   - state: choosing (after the login, nothing picked yet), connected
--     (picked, the Page subscribed to leadgen), needs_reconnect (Meta refused
--     the token, picks kept for the screen).
--
-- Row level security: system_or_staff, as shipping_connections (0030). Staff
-- connect, pick and disconnect; the worker of later phases reads the token
-- in the store's own system scope to poll ads and fetch leads. The store page
-- never reads it: the restrictive not_store policy fences it off (ADR 0024's
-- sixth case, rule 7), and no store function reads it.
--
-- Audit (ADR 0034): a connection, a pick, a refusal and a disconnection are
-- entries; audit_row drops the ciphertext and the key id, and an update that
-- changes only the token, its key or its expiry is none. The Meta ids (the
-- business, the Page, the ad account, the dataset) stay in the audit rows:
-- they are no credential, and Atividade shows only the state and the names.

-- +goose Up
CREATE TABLE meta_connections (
    tenant_id           uuid        PRIMARY KEY REFERENCES tenants (id) ON DELETE CASCADE,
    state               text        NOT NULL CHECK (state IN ('choosing', 'connected', 'needs_reconnect')),
    business_id         text        NOT NULL CHECK (business_id ~ '^[0-9]{1,30}$'),
    -- adapter/secretbox output, sealed with the key token_key_id names.
    token_ciphertext    bytea       NOT NULL CHECK (octet_length(token_ciphertext) BETWEEN 1 AND 8192),
    token_key_id        text        NOT NULL CHECK (token_key_id ~ '^[A-Za-z0-9._-]{1,32}$'),
    token_expires_at    timestamptz,
    page_id             text        CHECK (page_id ~ '^[0-9]{1,30}$'),
    page_name           text        CHECK (char_length(page_name) BETWEEN 1 AND 200),
    ad_account_id       text        CHECK (ad_account_id ~ '^act_[0-9]{1,30}$'),
    ad_account_name     text        CHECK (char_length(ad_account_name) BETWEEN 1 AND 200),
    ad_account_currency char(3)     CHECK (ad_account_currency = 'BRL'),
    dataset_id          text        CHECK (dataset_id ~ '^[0-9]{1,30}$'),
    dataset_name        text        CHECK (char_length(dataset_name) BETWEEN 1 AND 200),
    connected_by        uuid        NOT NULL,
    connected_at        timestamptz NOT NULL,
    version             int         NOT NULL DEFAULT 1 CHECK (version >= 1),
    created_at          timestamptz NOT NULL DEFAULT now(),
    updated_at          timestamptz NOT NULL DEFAULT now(),
    -- The Page, the ad account and the dataset are picked together or not
    -- at all; choosing has none, connected has all.
    CONSTRAINT meta_connections_choice_whole CHECK (num_nulls(page_id, page_name, ad_account_id, ad_account_name,
        ad_account_currency, dataset_id, dataset_name) IN (0, 7)),
    CONSTRAINT meta_connections_choice_state CHECK (
        (state <> 'choosing' OR page_id IS NULL) AND (state <> 'connected' OR page_id IS NOT NULL))
);

-- A Page belongs to one store: Meta's lead webhook names the Page, and its
-- Interessados must reach that store alone (phase 3 finds the store by it).
-- A unique index sees every store's rows, whatever RLS shows the writer.
CREATE UNIQUE INDEX meta_connections_page ON meta_connections (page_id) WHERE page_id IS NOT NULL;

ALTER TABLE meta_connections ENABLE ROW LEVEL SECURITY;
ALTER TABLE meta_connections FORCE ROW LEVEL SECURITY;
CREATE POLICY system_or_staff ON meta_connections
    USING (tenant_id = current_tenant_id() AND (current_user_id() IS NOT NULL OR current_is_system()))
    WITH CHECK (tenant_id = current_tenant_id() AND (current_user_id() IS NOT NULL OR current_is_system()));
CREATE POLICY not_store ON meta_connections AS RESTRICTIVE FOR ALL TO encomendo_app
    USING (NOT current_is_store()) WITH CHECK (NOT current_is_store());

-- The store and the creation time never change.
GRANT SELECT, INSERT, DELETE ON meta_connections TO encomendo_app;
GRANT UPDATE (state, business_id, token_ciphertext, token_key_id, token_expires_at, page_id, page_name, ad_account_id,
    ad_account_name, ad_account_currency, dataset_id, dataset_name, connected_by, connected_at, version, updated_at)
    ON meta_connections TO encomendo_app;

CREATE TRIGGER meta_connections_audit_write AFTER INSERT OR DELETE ON meta_connections
    FOR EACH ROW EXECUTE FUNCTION audit_row();
CREATE TRIGGER meta_connections_audit_update AFTER UPDATE ON meta_connections
    FOR EACH ROW
    WHEN (to_jsonb(OLD) - '{token_ciphertext,token_key_id,token_expires_at,version,updated_at}'::text[]
        IS DISTINCT FROM
        to_jsonb(NEW) - '{token_ciphertext,token_key_id,token_expires_at,version,updated_at}'::text[])
    EXECUTE FUNCTION audit_row();

-- +goose Down
-- The table goes with its policies, grants and triggers; its audit rows stay
-- in audit_log like any other deleted table's history.
DROP TABLE meta_connections;
