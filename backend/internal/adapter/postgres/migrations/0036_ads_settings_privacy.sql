-- 0036: the store's own privacy link and the data of the privacy notice
-- Encomendo serves for it (ADR 0043, phase 3, step 13).
--
-- ads_settings holds one row per store, made by the first "Salvar" of
-- Configurações › Anúncios › Privacidade: privacy_url, the store's own
-- privacy policy (https, at most 200 characters), or null to use the notice
-- Encomendo serves at {slug}.encomendo.com.br/privacidade. It lives apart
-- from meta_connections, so connecting and disconnecting never touch it. The
-- link is fixed in a Meta form when the form is made (app/ads).
--
-- Row level security: system_or_staff plus the restrictive not_store, as
-- meta_connections (0034): staff read and save it, the worker may read it,
-- the store page never does (rule 7, ADR 0024's sixth case). No row is ever
-- deleted by the app; the store's deletion cascades.
--
-- store_privacy() is the store page's way to the notice's data
-- (getStorePrivacy), owned by encomendo_store_fn like the other store
-- functions (0021): the store's name, its WhatsApp, the e-mail of Página da
-- loja › Rodapé, and the "Endereço de envio" document only when its kind is
-- CNPJ, each through a column the role may read (origin_cnpj and
-- footer_email are generated here for it). A CPF is a person's document and never leaves the function, nor
-- does anything else of shipping_settings, the Meta connection or an
-- Interessado. It answers for the store page's own store only, published or
-- not.
--
-- Audit (ADR 0034): saving the link is an entry; the version and the times
-- are not.

-- +goose Up
CREATE TABLE ads_settings (
    tenant_id   uuid        PRIMARY KEY REFERENCES tenants (id) ON DELETE CASCADE,
    privacy_url text        CHECK (char_length(privacy_url) <= 200 AND privacy_url ~ '^https://[^/?#@[:space:]]+'),
    version     int         NOT NULL DEFAULT 1 CHECK (version >= 1),
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now()
);

ALTER TABLE ads_settings ENABLE ROW LEVEL SECURITY;
ALTER TABLE ads_settings FORCE ROW LEVEL SECURITY;
CREATE POLICY system_or_staff ON ads_settings
    USING (tenant_id = current_tenant_id() AND (current_user_id() IS NOT NULL OR current_is_system()))
    WITH CHECK (tenant_id = current_tenant_id() AND (current_user_id() IS NOT NULL OR current_is_system()));
CREATE POLICY not_store ON ads_settings AS RESTRICTIVE FOR ALL TO encomendo_app
    USING (NOT current_is_store()) WITH CHECK (NOT current_is_store());

-- The store and the creation time never change.
GRANT SELECT, INSERT ON ads_settings TO encomendo_app;
GRANT UPDATE (privacy_url, version, updated_at) ON ads_settings TO encomendo_app;

CREATE TRIGGER ads_settings_audit_write AFTER INSERT OR DELETE ON ads_settings
    FOR EACH ROW EXECUTE FUNCTION audit_row();
CREATE TRIGGER ads_settings_audit_update AFTER UPDATE ON ads_settings
    FOR EACH ROW
    WHEN (OLD.privacy_url IS DISTINCT FROM NEW.privacy_url)
    EXECUTE FUNCTION audit_row();

-- store_privacy returns, for the store page's own store, its name, the
-- "Endereço de envio" document only when it is a CNPJ, its WhatsApp and the
-- footer's e-mail (null when blank). One row while the store exists.
-- +goose StatementBegin
CREATE FUNCTION store_privacy() RETURNS TABLE (store_name text, cnpj text, whatsapp text, email text)
    LANGUAGE plpgsql STABLE SECURITY DEFINER
    SET search_path = pg_catalog, public, pg_temp
    AS $$
BEGIN
    IF NOT current_is_store() THEN
        RAISE EXCEPTION 'store_privacy runs only in a store page scope' USING ERRCODE = '42501';
    END IF;
    RETURN QUERY SELECT t.name::text,
        (SELECT s.origin_cnpj::text FROM shipping_settings s WHERE s.tenant_id = t.id),
        (SELECT ts.whatsapp_phone::text FROM tenant_settings ts WHERE ts.tenant_id = t.id),
        (SELECT f.footer_email FROM storefronts f WHERE f.tenant_id = t.id)
    FROM tenants t WHERE t.id = current_tenant_id();
END
$$;
-- +goose StatementEnd

-- What encomendo_store_fn reads for store_privacy, under its store_fn_read
-- policies of 0021 and 0030 (the store page's own store): two generated
-- columns, so no store function can ever read a CPF or the rest of the
-- footer. origin_cnpj is the "Endereço de envio" document only when its kind
-- is CNPJ; footer_email is the footer's e-mail, null when blank.
ALTER TABLE shipping_settings ADD COLUMN origin_cnpj text
    GENERATED ALWAYS AS (CASE WHEN origin_document_kind = 'cnpj' THEN origin_document END) STORED;
ALTER TABLE storefronts ADD COLUMN footer_email text
    GENERATED ALWAYS AS (nullif(btrim(footer ->> 'email'), '')) STORED;
GRANT SELECT (footer_email) ON storefronts TO encomendo_store_fn;
GRANT SELECT (origin_cnpj) ON shipping_settings TO encomendo_store_fn;

REVOKE ALL ON FUNCTION store_privacy() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION store_privacy() TO encomendo_app;
GRANT CREATE ON SCHEMA public TO encomendo_store_fn;
ALTER FUNCTION store_privacy() OWNER TO encomendo_store_fn;
REVOKE CREATE ON SCHEMA public FROM encomendo_store_fn;

-- +goose Down
-- encomendo_owner does not inherit encomendo_store_fn, so it drops the
-- function as that role (0030's Down).
GRANT CREATE ON SCHEMA public TO encomendo_store_fn;
SET LOCAL ROLE encomendo_store_fn;
DROP FUNCTION store_privacy();
RESET ROLE;
REVOKE CREATE ON SCHEMA public FROM encomendo_store_fn;
ALTER TABLE storefronts DROP COLUMN footer_email;
ALTER TABLE shipping_settings DROP COLUMN origin_cnpj;
DROP TABLE ads_settings;
