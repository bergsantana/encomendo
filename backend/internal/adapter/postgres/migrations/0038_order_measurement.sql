-- 0038: measuring the store's Meta ads with the Conversions API (ADR 0043,
-- phase 4; docs/plans/meta-ads.md steps 16 and 17).
--
-- order_ad_sources holds, for at most one row per order, what the order
-- keeps of the ad it came from and of the measuring consent:
--   - via store_page: a store page order placed with "Aceitar" on the
--     measuring notice. consent_at is when (the order's placing), ad_id the
--     store's ad its utm_campaign named, if any. fbc (Meta's click id,
--     fb.1.{ms}.{fbclid}) and contact_phone (the WhatsApp typed at
--     Finalizar, digits) are what Meta matches the events by: kept until
--     match_expires_at, at most 7 days after the placing, then erased.
--     contact_phone is here because the worker sends in the store's system
--     scope, which reads no customer (customers is staff_only, 0021). "Parar
--     a medição" sets stopped_at and stopped_by and forgets fbc, the phone
--     and the ad.
--   - via lead_form: an order made with "Criar pedido" from an Interessado
--     of one of the store's form ads; it keeps the ad and nothing else, and
--     nothing of it ever goes to Meta.
-- The raw utm_* values are never stored (data minimisation).
--
-- ad_conversions is the queue of events for Meta, at most one Purchase and
-- one "Pagamento" per order. A Purchase holds the client's user agent and IP
-- of the placing request, and only until it is sent or dropped: a CHECK
-- makes a sent or dropped row hold neither. The worker sends them in the
-- store's own system scope; nothing here is a token or a dataset.
--
-- Row level security: system_or_staff on both, as meta_connections (0034).
-- The store page writes them only while placing its own new order
-- (store_order_is_new, 0021): a store_page source with no stop, and a
-- Purchase not yet sent. It reads, changes and deletes none (restrictive
-- not_store_* policies). Both inserts carry no RETURNING.
--
-- Audit (ADR 0034): order_ad_sources is audited without fbc and
-- contact_phone, so the audit log never keeps a click id or a phone. ad_conversions is not audited: it would copy
-- the user agent and IP into the log.
--
-- Two store functions owned by encomendo_store_fn, as store_privacy (0036),
-- answer the store page: store_measures_ads() (the connection has its
-- dataset and is connected or needs_reconnect; a boolean, never the
-- dataset) and store_ad_exists(id) (an ad of this store, any status).
--
-- order_status_history takes the kind measurement_stopped, by the member.

-- +goose Up

CREATE TABLE order_ad_sources (
    tenant_id      uuid        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    order_id       uuid        NOT NULL,
    via            text        NOT NULL CHECK (via IN ('store_page', 'lead_form')),
    ad_id          uuid,
    consent_at     timestamptz,
    fbc            text        CHECK (char_length(fbc) BETWEEN 1 AND 600),
    contact_phone  text        CHECK (contact_phone ~ '^[0-9]{10,13}$'),
    match_expires_at timestamptz,
    stopped_at     timestamptz,
    stopped_by     uuid,
    created_at     timestamptz NOT NULL DEFAULT now(),
    updated_at     timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, order_id),
    FOREIGN KEY (tenant_id, order_id) REFERENCES orders (tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, ad_id) REFERENCES ads (tenant_id, id) ON DELETE SET NULL (ad_id),
    -- Only a store page order carries a consent, a click id or a stop.
    CONSTRAINT order_ad_sources_consent CHECK ((via = 'store_page') = (consent_at IS NOT NULL)),
    CONSTRAINT order_ad_sources_lead_form CHECK (
        via = 'store_page' OR (fbc IS NULL AND contact_phone IS NULL AND stopped_at IS NULL)),
    CONSTRAINT order_ad_sources_match_expiry CHECK ((fbc IS NULL AND contact_phone IS NULL) = (match_expires_at IS NULL)),
    CONSTRAINT order_ad_sources_match_window CHECK (
        match_expires_at IS NULL OR match_expires_at <= consent_at + interval '7 days'),
    CONSTRAINT order_ad_sources_stop CHECK ((stopped_at IS NULL) = (stopped_by IS NULL)),
    CONSTRAINT order_ad_sources_stopped CHECK (stopped_at IS NULL OR (fbc IS NULL AND contact_phone IS NULL AND ad_id IS NULL))
);

CREATE INDEX order_ad_sources_ad ON order_ad_sources (tenant_id, ad_id) WHERE ad_id IS NOT NULL;
CREATE INDEX order_ad_sources_match ON order_ad_sources (tenant_id, match_expires_at) WHERE match_expires_at IS NOT NULL;

CREATE TABLE ad_conversions (
    tenant_id   uuid        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    id          uuid        NOT NULL,
    order_id    uuid        NOT NULL,
    kind        text        NOT NULL CHECK (kind IN ('purchase', 'payment')),
    event_at    timestamptz NOT NULL,
    value_cents bigint      NOT NULL CHECK (value_cents BETWEEN 0 AND 5100000000000),
    currency    char(3)     NOT NULL CHECK (currency = 'BRL'),
    -- The store page's address, sent as event_source_url (Purchase only).
    source_url  text        CHECK (char_length(source_url) BETWEEN 1 AND 300),
    user_agent  text        CHECK (char_length(user_agent) BETWEEN 1 AND 512),
    client_ip   inet,
    sent_at     timestamptz,
    dropped_at  timestamptz,
    created_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (id),
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, order_id, kind),
    FOREIGN KEY (tenant_id, order_id) REFERENCES order_ad_sources (tenant_id, order_id) ON DELETE CASCADE,
    -- A Purchase comes from the client's browser; a Pagamento is the
    -- system's and carries no user agent, IP or address.
    CONSTRAINT ad_conversions_payment CHECK (
        kind = 'purchase' OR (source_url IS NULL AND user_agent IS NULL AND client_ip IS NULL)),
    CONSTRAINT ad_conversions_purchase CHECK (kind = 'payment' OR source_url IS NOT NULL),
    CONSTRAINT ad_conversions_done CHECK (sent_at IS NULL OR dropped_at IS NULL),
    -- Sent or dropped, the user agent and the IP are gone.
    CONSTRAINT ad_conversions_erased CHECK (
        (sent_at IS NULL AND dropped_at IS NULL) OR (user_agent IS NULL AND client_ip IS NULL))
);

CREATE INDEX ad_conversions_pending ON ad_conversions (tenant_id, event_at)
    WHERE sent_at IS NULL AND dropped_at IS NULL;

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
    FOREACH t IN ARRAY ARRAY['order_ad_sources', 'ad_conversions'] LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
        EXECUTE format('CREATE POLICY system_or_staff ON %I
            USING (tenant_id = current_tenant_id() AND (current_user_id() IS NOT NULL OR current_is_system()))
            WITH CHECK (tenant_id = current_tenant_id() AND (current_user_id() IS NOT NULL OR current_is_system()))', t);
        EXECUTE format('CREATE POLICY not_store_select ON %I AS RESTRICTIVE FOR SELECT TO encomendo_app
            USING (NOT current_is_store())', t);
        EXECUTE format('CREATE POLICY not_store_update ON %I AS RESTRICTIVE FOR UPDATE TO encomendo_app
            USING (NOT current_is_store()) WITH CHECK (NOT current_is_store())', t);
        EXECUTE format('CREATE POLICY not_store_delete ON %I AS RESTRICTIVE FOR DELETE TO encomendo_app
            USING (NOT current_is_store())', t);
    END LOOP;
END $$;
-- +goose StatementEnd

-- The store page's inserts, while placing its own new order only: a
-- consent with no stop, and a Purchase still to send.
CREATE POLICY store_place ON order_ad_sources FOR INSERT TO encomendo_app
    WITH CHECK (tenant_id = current_tenant_id() AND current_is_store() AND store_order_is_new(order_id)
        AND via = 'store_page' AND stopped_at IS NULL AND stopped_by IS NULL);
CREATE POLICY store_place ON ad_conversions FOR INSERT TO encomendo_app
    WITH CHECK (tenant_id = current_tenant_id() AND current_is_store() AND store_order_is_new(order_id)
        AND kind = 'purchase' AND sent_at IS NULL AND dropped_at IS NULL);

-- Sources are kept for the order's life; only the order's own deletion
-- removes them. A conversion is never deleted by the app: sent or dropped,
-- it keeps the order's id, kind and time, so a Pagamento is sent once.
GRANT SELECT, INSERT ON order_ad_sources TO encomendo_app;
GRANT UPDATE (ad_id, fbc, contact_phone, match_expires_at, stopped_at, stopped_by, updated_at) ON order_ad_sources TO encomendo_app;
GRANT SELECT, INSERT ON ad_conversions TO encomendo_app;
GRANT UPDATE (user_agent, client_ip, sent_at, dropped_at) ON ad_conversions TO encomendo_app;

-- The worker's store lists (cmd/worker, as encomendo_platform): the stores
-- with conversions to send or a click id to clear. Never a value.
GRANT SELECT (tenant_id, sent_at, dropped_at) ON ad_conversions TO encomendo_platform;
GRANT SELECT (tenant_id, match_expires_at) ON order_ad_sources TO encomendo_platform;
CREATE POLICY platform_list ON ad_conversions FOR SELECT TO encomendo_platform USING (true);
CREATE POLICY platform_list ON order_ad_sources FOR SELECT TO encomendo_platform USING (true);

CREATE TRIGGER order_ad_sources_audit AFTER INSERT OR UPDATE OR DELETE ON order_ad_sources
    FOR EACH ROW EXECUTE FUNCTION audit_row('fbc', 'contact_phone');

-- The store page writes the audit rows of its own new order's source too
-- (0023's policy, with order_ad_sources).
DROP POLICY store_own_order ON audit_log;
CREATE POLICY store_own_order ON audit_log AS RESTRICTIVE FOR INSERT TO encomendo_app
    WITH CHECK (CASE WHEN NOT current_is_store() THEN true
        ELSE action = 'insert' AND old_row IS NULL AND actor_user_id IS NULL AND actor_kind = 'store'
            AND table_name IN ('orders', 'order_lines', 'order_items', 'order_ad_sources')
            AND store_order_is_new(CASE WHEN table_name = 'orders' THEN (new_row ->> 'id')::uuid
                ELSE (new_row ->> 'order_id')::uuid END) END);

-- store_measures_ads says whether the store page's own store measures its
-- Meta ads: its connection has the Page, the ad account and the dataset,
-- and is connected or needs_reconnect. Nothing of the connection comes out.
-- +goose StatementBegin
CREATE FUNCTION store_measures_ads() RETURNS boolean
    LANGUAGE plpgsql STABLE SECURITY DEFINER
    SET search_path = pg_catalog, public, pg_temp
    AS $$
BEGIN
    IF NOT current_is_store() THEN
        RAISE EXCEPTION 'store_measures_ads runs only in a store page scope' USING ERRCODE = '42501';
    END IF;
    RETURN EXISTS (SELECT 1 FROM meta_connections c WHERE c.tenant_id = current_tenant_id()
        AND c.state IN ('connected', 'needs_reconnect') AND c.dataset_id IS NOT NULL);
END
$$;
-- +goose StatementEnd

-- store_ad_exists says whether p_ad is one of the store page's own store's
-- ads, in any status (an utm_campaign the page kept).
-- +goose StatementBegin
CREATE FUNCTION store_ad_exists(p_ad uuid) RETURNS boolean
    LANGUAGE plpgsql STABLE SECURITY DEFINER
    SET search_path = pg_catalog, public, pg_temp
    AS $$
BEGIN
    IF NOT current_is_store() THEN
        RAISE EXCEPTION 'store_ad_exists runs only in a store page scope' USING ERRCODE = '42501';
    END IF;
    RETURN EXISTS (SELECT 1 FROM ads a WHERE a.tenant_id = current_tenant_id() AND a.id = p_ad);
END
$$;
-- +goose StatementEnd

-- What encomendo_store_fn reads for them, of the store page's own store
-- only: the connection's state and whether it has a dataset, and the ads'
-- ids.
GRANT SELECT (tenant_id, state, dataset_id) ON meta_connections TO encomendo_store_fn;
GRANT SELECT (tenant_id, id) ON ads TO encomendo_store_fn;
CREATE POLICY store_fn_read ON meta_connections FOR SELECT TO encomendo_store_fn
    USING (tenant_id = current_tenant_id() AND current_is_store());
CREATE POLICY store_fn_read ON ads FOR SELECT TO encomendo_store_fn
    USING (tenant_id = current_tenant_id() AND current_is_store());

REVOKE ALL ON FUNCTION store_measures_ads(), store_ad_exists(uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION store_measures_ads(), store_ad_exists(uuid) TO encomendo_app;
GRANT CREATE ON SCHEMA public TO encomendo_store_fn;
ALTER FUNCTION store_measures_ads() OWNER TO encomendo_store_fn;
ALTER FUNCTION store_ad_exists(uuid) OWNER TO encomendo_store_fn;
REVOKE CREATE ON SCHEMA public FROM encomendo_store_fn;

ALTER TABLE order_status_history DROP CONSTRAINT order_status_history_kind_check;
ALTER TABLE order_status_history ADD CONSTRAINT order_status_history_kind_check
    CHECK (kind IN ('created', 'status', 'item', 'backup_supplier', 'payment', 'payment_voided', 'released',
        'date', 'changed', 'tracking_link', 'cancelled', 'promised_date', 'stock_reserved', 'out_of_stock',
        'stock_defect', 'production_stage', 'alert', 'client_linked', 'client_unlinked', 'client_deleted',
        'released_no_deposit', 'payment_refunded', 'tracking_code', 'carrier_posted', 'carrier_delivered',
        'measurement_stopped'));
ALTER TABLE order_status_history ADD CONSTRAINT order_status_history_measurement_by
    CHECK (kind <> 'measurement_stopped' OR by_user IS NOT NULL);

-- +goose Down
ALTER TABLE order_status_history DROP CONSTRAINT order_status_history_measurement_by;
ALTER TABLE order_status_history NO FORCE ROW LEVEL SECURITY;
DELETE FROM order_status_history WHERE kind = 'measurement_stopped';
ALTER TABLE order_status_history FORCE ROW LEVEL SECURITY;
ALTER TABLE order_status_history DROP CONSTRAINT order_status_history_kind_check;
ALTER TABLE order_status_history ADD CONSTRAINT order_status_history_kind_check
    CHECK (kind IN ('created', 'status', 'item', 'backup_supplier', 'payment', 'payment_voided', 'released',
        'date', 'changed', 'tracking_link', 'cancelled', 'promised_date', 'stock_reserved', 'out_of_stock',
        'stock_defect', 'production_stage', 'alert', 'client_linked', 'client_unlinked', 'client_deleted',
        'released_no_deposit', 'payment_refunded', 'tracking_code', 'carrier_posted', 'carrier_delivered'));

DROP POLICY store_fn_read ON ads;
DROP POLICY store_fn_read ON meta_connections;
REVOKE SELECT (tenant_id, id) ON ads FROM encomendo_store_fn;
REVOKE SELECT (tenant_id, state, dataset_id) ON meta_connections FROM encomendo_store_fn;

-- encomendo_owner does not inherit encomendo_store_fn, so it drops the
-- functions as that role (0036's Down).
GRANT CREATE ON SCHEMA public TO encomendo_store_fn;
SET LOCAL ROLE encomendo_store_fn;
DROP FUNCTION store_ad_exists(uuid);
DROP FUNCTION store_measures_ads();
RESET ROLE;
REVOKE CREATE ON SCHEMA public FROM encomendo_store_fn;

DROP POLICY store_own_order ON audit_log;
CREATE POLICY store_own_order ON audit_log AS RESTRICTIVE FOR INSERT TO encomendo_app
    WITH CHECK (CASE WHEN NOT current_is_store() THEN true
        ELSE action = 'insert' AND old_row IS NULL AND actor_user_id IS NULL AND actor_kind = 'store'
            AND table_name IN ('orders', 'order_lines', 'order_items')
            AND store_order_is_new(CASE WHEN table_name = 'orders' THEN (new_row ->> 'id')::uuid
                ELSE (new_row ->> 'order_id')::uuid END) END);

-- The tables go with their policies, grants and triggers; their audit rows
-- stay in audit_log like any other deleted table's history.
DROP TABLE ad_conversions;
DROP TABLE order_ad_sources;
