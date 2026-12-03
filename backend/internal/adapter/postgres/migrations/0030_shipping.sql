-- Milestone 11: shipping. Quotes, the Tabela de frete, Melhor Envio labels
-- and tracking (ADR 0038; docs/plans/m11-code-design.md section 2, with the
-- security review fixes of section 11).
--
-- Five new tables:
--
--   - shipping_settings: the store's origin (who sends, from where) and
--     "Declarar o valor dos produtos", one row per store, made on the first
--     save. Its version also guards the Tabela de frete's saves.
--   - shipping_connections: the store's Melhor Envio link, one per store.
--     The tokens are kept only as AES-256-GCM ciphertext (adapter/secretbox,
--     SHIPPING_TOKEN_KEYS) with the id of the key that sealed them.
--     Disconnecting deletes the row.
--   - shipping_rules: the Tabela de frete, replaced whole on save (delete,
--     then insert, one transaction), so the app never updates a rule.
--   - shipments: one package of an order on its way: a code staff typed, or
--     a Melhor Envio label (one per volume).
--   - shipment_events: tracking events from the webhook or the worker's poll,
--     applied by the worker.
--
-- Settings, connections, shipments and events are system_or_staff (0019,
-- 0029): staff and the worker's system scope, never the store page, which
-- the 0021 fence shuts out of each a second time. The Tabela de frete is
-- the store page's to read (it quotes the frete from it), so it is split as
-- storefronts is: any scope of the store reads it, only staff write it, and
-- the fence lets the store page read it and nothing more.
--
-- The store page reaches the rest through definer functions owned by
-- encomendo_store_fn, which take no tenant (0021's rule):
--
--   - store_shipping_source hands it the origin CEP, the "Declarar" switch,
--     the connection's state and the sealed ACCESS token, only while the
--     connection is connected and unexpired (section 11, L2). Never the
--     refresh token, the account or the origin's document.
--   - store_shipping_choice_ok is the RLS helper of a store page order's
--     frete: a table choice must be a rule of the store whose region covers
--     the destination CEP and whose price it carries (zero at or above
--     "Grátis acima de"). The region is matched on the UF the CEP belongs to
--     (cep_uf, the Correios ranges of domain/shipping/cep_states.go), never
--     on a typed UF (section 11, H1).
--
-- The webhook stores events through melhor_envio_webhook_event, owned by
-- encomendo_webhook_fn and run in an empty scope, as asaas_webhook_event
-- (0029). The worker's store lists read, as encomendo_platform, which
-- stores have work, never a token, a code or a Melhor Envio id.
--
-- Clients see their shipments through client_order_shipments, owned by
-- encomendo_store_fn, whose column grants on shipments and shipment_events
-- are exactly the view's (section 11, M6): never the label's cost, Melhor
-- Envio's ids, the protocol, the author or the lease.
--
-- Columns on existing tables: the package of items and kits ("Peso e
-- medidas"), the order's frete choice and carrier_posted_at, the tracking
-- code of a pedido de compra, two history kinds and the "shipped" message.
-- A store page order's freight now equals its chosen frete (zero without).
--
-- Audit: settings, connections (a token refresh is no entry), rules and
-- shipments get the trigger; shipment_events stays out, as charge_events
-- does. audit_row now also drops every *_key_id column (section 11, M5), so
-- neither a token nor the id of the key that sealed it reaches the log.

-- +goose Up

-- audit_row as in 0029, leaving *_key_id columns out too.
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

-- One row per store, made lazily on the first save. The store page reads
-- none of it directly: store_shipping_source() hands it the CEP and the switch.
CREATE TABLE shipping_settings (
    tenant_id            uuid        PRIMARY KEY REFERENCES tenants (id) ON DELETE CASCADE,
    origin_name          text        CHECK (char_length(origin_name) BETWEEN 1 AND 100),
    origin_document_kind text        CHECK (origin_document_kind IN ('cpf', 'cnpj')),
    -- A CPF, or a CNPJ, alphanumeric since July 2026 (Receita Federal): twelve
    -- digits or upper-case letters and two check digits (shared.ValidCNPJ).
    origin_document      text        CHECK (origin_document ~ '^([0-9]{11}|[0-9A-Z]{12}[0-9]{2})$'),
    origin_phone         text        CHECK (origin_phone ~ '^[0-9]{10,11}$'),
    origin_email         text        CHECK (char_length(origin_email) BETWEEN 3 AND 254),
    origin_postal_code   char(8)     CHECK (origin_postal_code ~ '^[0-9]{8}$'),
    origin_street        text        CHECK (char_length(origin_street) BETWEEN 1 AND 200),
    origin_number        text        CHECK (char_length(origin_number) BETWEEN 1 AND 20),
    origin_complement    text        CHECK (char_length(origin_complement) <= 100),
    origin_district      text        CHECK (char_length(origin_district) BETWEEN 1 AND 100),
    origin_city          text        CHECK (char_length(origin_city) BETWEEN 1 AND 100),
    origin_state         char(2)     CHECK (origin_state ~ '^[A-Z]{2}$'),
    declare_value        boolean     NOT NULL DEFAULT true,
    version              int         NOT NULL DEFAULT 1 CHECK (version >= 1),
    created_at           timestamptz NOT NULL DEFAULT now(),
    updated_at           timestamptz NOT NULL DEFAULT now(),
    -- The origin is all or nothing (the complement is optional).
    CHECK (num_nulls(origin_name, origin_document_kind, origin_document, origin_phone, origin_email,
        origin_postal_code, origin_street, origin_number, origin_district, origin_city, origin_state) IN (0, 11)),
    CHECK (origin_document IS NULL OR (origin_document_kind = 'cpf') = (char_length(origin_document) = 11))
);

-- The Melhor Envio link, one per store; disconnecting deletes the row.
CREATE TABLE shipping_connections (
    tenant_id                uuid        PRIMARY KEY REFERENCES tenants (id) ON DELETE CASCADE,
    provider                 text        NOT NULL DEFAULT 'melhor_envio' CHECK (provider = 'melhor_envio'),
    state                    text        NOT NULL CHECK (state IN ('connected', 'needs_reconnect')),
    -- adapter/secretbox output; both sealed with the key token_key_id names.
    access_token_ciphertext  bytea       NOT NULL CHECK (octet_length(access_token_ciphertext) BETWEEN 1 AND 8192),
    refresh_token_ciphertext bytea       NOT NULL CHECK (octet_length(refresh_token_ciphertext) BETWEEN 1 AND 8192),
    token_key_id             text        NOT NULL CHECK (token_key_id ~ '^[A-Za-z0-9._-]{1,32}$'),
    access_expires_at        timestamptz NOT NULL,
    refresh_expires_at       timestamptz NOT NULL,
    account_name             text        CHECK (char_length(account_name) <= 200),
    account_email            text        CHECK (char_length(account_email) <= 254),
    connected_by             uuid        NOT NULL,
    connected_at             timestamptz NOT NULL,
    refreshed_at             timestamptz,
    version                  int         NOT NULL DEFAULT 1 CHECK (version >= 1),
    created_at               timestamptz NOT NULL DEFAULT now(),
    updated_at               timestamptz NOT NULL DEFAULT now()
);

-- "Tabela de frete": replaced whole on save (delete, then insert, one
-- transaction). cep_ranges is a JSON array of {"from": "01000000", "to":
-- "01999999"} objects, 8-digit strings, from <= to (domain/shipping
-- CEPRange); store_shipping_choice_ok reads it in that shape.
CREATE TABLE shipping_rules (
    tenant_id        uuid        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    id               uuid        NOT NULL,
    position         int         NOT NULL CHECK (position BETWEEN 0 AND 29),
    label            text        NOT NULL CHECK (char_length(label) BETWEEN 1 AND 40),
    region           text        NOT NULL CHECK (region IN ('all', 'states', 'cep_ranges')),
    states           text[]      NOT NULL DEFAULT '{}' CHECK (cardinality(states) <= 27),
    cep_ranges       jsonb       NOT NULL DEFAULT '[]'
        CHECK (jsonb_typeof(cep_ranges) = 'array' AND jsonb_array_length(cep_ranges) <= 20),
    price_cents      bigint      NOT NULL CHECK (price_cents BETWEEN 0 AND 1000000),
    currency         char(3)     NOT NULL DEFAULT 'BRL' CHECK (currency = 'BRL'),
    days             int         NOT NULL CHECK (days BETWEEN 0 AND 60),
    free_above_cents bigint      CHECK (free_above_cents BETWEEN 1 AND 100000000000),
    created_at       timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (id),
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, position),
    CHECK (region <> 'states' OR cardinality(states) >= 1),
    CHECK (region <> 'cep_ranges' OR jsonb_array_length(cep_ranges) >= 1)
);

-- One package of an order on its way.
CREATE TABLE shipments (
    tenant_id         uuid        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    id                uuid        NOT NULL,
    order_id          uuid        NOT NULL,
    kind              text        NOT NULL CHECK (kind IN ('typed', 'label')),
    state             text        NOT NULL
        CHECK (state IN ('draft', 'cart', 'paid', 'generated', 'posted', 'delivered', 'undelivered', 'cancelled')),
    carrier           text        CHECK (carrier IN ('correios', 'jadlog', 'loggi', 'jet', 'total', 'other')),
    carrier_name      text        CHECK (char_length(carrier_name) BETWEEN 1 AND 60),
    tracking_code     text        CHECK (tracking_code ~ '^[A-Z0-9-]{4,40}$'),
    service_ref       text        CHECK (service_ref ~ '^[0-9]{1,6}$'), -- Melhor Envio's service id
    service_name      text        CHECK (char_length(service_name) BETWEEN 1 AND 80),
    provider_order_id text        CHECK (char_length(provider_order_id) BETWEEN 1 AND 100),
    protocol          text        CHECK (char_length(protocol) BETWEEN 1 AND 100),
    volume            int         NOT NULL DEFAULT 1 CHECK (volume BETWEEN 1 AND 50),
    volumes           int         NOT NULL DEFAULT 1 CHECK (volumes BETWEEN 1 AND 50),
    label_cost_cents  bigint      CHECK (label_cost_cents >= 0), -- owner only
    currency          char(3)     NOT NULL DEFAULT 'BRL' CHECK (currency = 'BRL'),
    lease_until       timestamptz,
    -- The label became posted on an event Melhor Envio did not confirm when
    -- asked; cleared by the next confirmed word (amendment A19).
    post_unconfirmed  boolean     NOT NULL DEFAULT false,
    posted_at         timestamptz,
    delivered_at      timestamptz,
    cancelled_at      timestamptz,
    created_by        uuid        NOT NULL,
    version           int         NOT NULL DEFAULT 1 CHECK (version >= 1),
    created_at        timestamptz NOT NULL DEFAULT now(),
    updated_at        timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (id),
    UNIQUE (tenant_id, id),
    UNIQUE (provider_order_id), -- the webhook finds the store by it, across stores
    FOREIGN KEY (tenant_id, order_id) REFERENCES orders (tenant_id, id) ON DELETE CASCADE,
    CHECK (kind = 'label' OR (state = 'posted' AND carrier IS NOT NULL AND tracking_code IS NOT NULL
        AND provider_order_id IS NULL AND service_ref IS NULL AND label_cost_cents IS NULL)),
    CHECK (kind = 'typed' OR (service_ref IS NOT NULL AND carrier IS NOT NULL)),
    CHECK (state IN ('draft', 'cancelled') OR kind = 'typed' OR provider_order_id IS NOT NULL),
    CHECK (carrier <> 'other' OR carrier_name IS NOT NULL)
);
CREATE INDEX shipments_tenant_order_idx ON shipments (tenant_id, order_id, created_at);
-- One live purchase per order and volume: a second "Comprar etiqueta" meets
-- volume 1.
CREATE UNIQUE INDEX shipments_one_live_label_idx ON shipments (tenant_id, order_id, volume)
    WHERE kind = 'label' AND state <> 'cancelled';
-- The worker's poll of labels without a final event.
CREATE INDEX shipments_tenant_open_idx ON shipments (tenant_id, state)
    WHERE kind = 'label' AND state IN ('generated', 'posted');

-- Tracking events, from the webhook (through melhor_envio_webhook_event) or
-- the poll; applied by the worker.
CREATE TABLE shipment_events (
    tenant_id     uuid        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    id            uuid        NOT NULL,
    shipment_id   uuid        NOT NULL,
    kind          text        NOT NULL CHECK (kind IN ('posted', 'out_for_delivery', 'delivered', 'undelivered', 'cancelled')),
    occurred_at   timestamptz NOT NULL,
    source        text        NOT NULL CHECK (source IN ('webhook', 'poll')),
    tracking_code text        CHECK (tracking_code ~ '^[A-Z0-9-]{4,40}$'),
    received_at   timestamptz NOT NULL DEFAULT now(),
    applied_at    timestamptz,
    PRIMARY KEY (id),
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, shipment_id, kind, occurred_at), -- idempotent per shipment, kind and time
    FOREIGN KEY (tenant_id, shipment_id) REFERENCES shipments (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX shipment_events_tenant_pending_idx ON shipment_events (tenant_id, received_at) WHERE applied_at IS NULL;
CREATE INDEX shipment_events_tenant_shipment_idx ON shipment_events (tenant_id, shipment_id, occurred_at);

-- "Peso e medidas" of items and kits: all four or none (ADR 0038, A15).
ALTER TABLE items
    ADD COLUMN package_weight_g  int CHECK (package_weight_g BETWEEN 1 AND 100000),
    ADD COLUMN package_height_cm int CHECK (package_height_cm BETWEEN 1 AND 200),
    ADD COLUMN package_width_cm  int CHECK (package_width_cm BETWEEN 1 AND 200),
    ADD COLUMN package_length_cm int CHECK (package_length_cm BETWEEN 1 AND 200),
    ADD CONSTRAINT items_package_whole
        CHECK (num_nulls(package_weight_g, package_height_cm, package_width_cm, package_length_cm) IN (0, 4));
ALTER TABLE kits
    ADD COLUMN package_weight_g  int CHECK (package_weight_g BETWEEN 1 AND 100000),
    ADD COLUMN package_height_cm int CHECK (package_height_cm BETWEEN 1 AND 200),
    ADD COLUMN package_width_cm  int CHECK (package_width_cm BETWEEN 1 AND 200),
    ADD COLUMN package_length_cm int CHECK (package_length_cm BETWEEN 1 AND 200),
    ADD CONSTRAINT kits_package_whole
        CHECK (num_nulls(package_weight_g, package_height_cm, package_width_cm, package_length_cm) IN (0, 4));
GRANT UPDATE (package_weight_g, package_height_cm, package_width_cm, package_length_cm) ON items, kits TO encomendo_app;

-- The order's frete: the option it took, snapshotted (domain/shipping
-- Choice), and when the carrier posted an order staff have not handed over.
ALTER TABLE orders
    ADD COLUMN shipping_source       text CHECK (shipping_source IN ('melhor_envio', 'table')),
    ADD COLUMN shipping_service      text CHECK (char_length(shipping_service) BETWEEN 1 AND 60),
    ADD COLUMN shipping_carrier      text CHECK (shipping_carrier IN ('correios', 'jadlog', 'loggi', 'jet', 'total', 'other')),
    ADD COLUMN shipping_carrier_name text CHECK (char_length(shipping_carrier_name) BETWEEN 1 AND 60),
    ADD COLUMN shipping_service_name text CHECK (char_length(shipping_service_name) BETWEEN 1 AND 80),
    ADD COLUMN shipping_price_cents  bigint CHECK (shipping_price_cents >= 0),
    ADD COLUMN shipping_days         int CHECK (shipping_days BETWEEN 0 AND 90),
    ADD COLUMN shipping_postal_code  char(8) CHECK (shipping_postal_code ~ '^[0-9]{8}$'),
    ADD COLUMN shipping_quoted_at    timestamptz,
    ADD COLUMN shipping_lines_key    char(64) CHECK (shipping_lines_key ~ '^[0-9a-f]{64}$'),
    ADD COLUMN carrier_posted_at     timestamptz,
    ADD CONSTRAINT orders_shipping_whole CHECK (num_nulls(shipping_source, shipping_service, shipping_service_name,
        shipping_price_cents, shipping_days, shipping_postal_code, shipping_quoted_at, shipping_lines_key) IN (0, 8)),
    ADD CONSTRAINT orders_shipping_delivery CHECK (shipping_source IS NULL OR handover = 'delivery'),
    ADD CONSTRAINT orders_shipping_carrier CHECK (shipping_source <> 'melhor_envio' OR shipping_carrier IS NOT NULL);
GRANT INSERT (shipping_source, shipping_service, shipping_carrier, shipping_carrier_name, shipping_service_name,
    shipping_price_cents, shipping_days, shipping_postal_code, shipping_quoted_at, shipping_lines_key) ON orders TO encomendo_app;
GRANT UPDATE (shipping_source, shipping_service, shipping_carrier, shipping_carrier_name, shipping_service_name,
    shipping_price_cents, shipping_days, shipping_postal_code, shipping_quoted_at, shipping_lines_key,
    carrier_posted_at) ON orders TO encomendo_app;

-- The tracking code of a pedido de compra (ADR 0038): never the forecast.
ALTER TABLE supplier_orders
    ADD COLUMN carrier       text CHECK (carrier IN ('correios', 'jadlog', 'loggi', 'jet', 'total', 'other')),
    ADD COLUMN carrier_name  text CHECK (char_length(carrier_name) BETWEEN 1 AND 60),
    ADD COLUMN tracking_code text CHECK (tracking_code ~ '^[A-Z0-9-]{4,40}$'),
    ADD CONSTRAINT supplier_orders_tracking_whole CHECK ((carrier IS NULL) = (tracking_code IS NULL)),
    ADD CONSTRAINT supplier_orders_tracking_other CHECK (carrier IS DISTINCT FROM 'other' OR carrier_name IS NOT NULL);
GRANT UPDATE (carrier, carrier_name, tracking_code) ON supplier_orders TO encomendo_app;

-- History: a code staff typed ("Informar código de rastreio"), and the
-- system's note that the carrier posted an order it could not hand over.
ALTER TABLE order_status_history DROP CONSTRAINT order_status_history_kind_check;
ALTER TABLE order_status_history ADD CONSTRAINT order_status_history_kind_check
    CHECK (kind IN ('created', 'status', 'item', 'backup_supplier', 'payment', 'payment_voided', 'released',
        'date', 'changed', 'tracking_link', 'cancelled', 'promised_date', 'stock_reserved', 'out_of_stock',
        'stock_defect', 'production_stage', 'alert', 'client_linked', 'client_unlinked', 'client_deleted',
        'released_no_deposit', 'payment_refunded', 'tracking_code', 'carrier_posted'));
ALTER TABLE order_status_history DROP CONSTRAINT order_status_history_system_kinds;
ALTER TABLE order_status_history ADD CONSTRAINT order_status_history_system_kinds
    CHECK (kind NOT IN ('released_no_deposit', 'payment_refunded', 'carrier_posted') OR by_user IS NULL);

-- "Enviar código pelo WhatsApp" (ADR 0038, A14).
ALTER TABLE order_messages DROP CONSTRAINT order_messages_kind_check;
ALTER TABLE order_messages ADD CONSTRAINT order_messages_kind_check
    CHECK (kind IN ('tracking_link', 'created', 'date_changed', 'changed', 'shipped'));

-- Row level security. Settings, connections, shipments and events:
-- system_or_staff, and the 0021 fence (none of them is on its allow-list).
-- +goose StatementBegin
DO $$
DECLARE
    t text;
BEGIN
    FOREACH t IN ARRAY ARRAY['shipping_settings', 'shipping_connections', 'shipments', 'shipment_events'] LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
        EXECUTE format('CREATE POLICY system_or_staff ON %I
            USING (tenant_id = current_tenant_id() AND (current_user_id() IS NOT NULL OR current_is_system()))
            WITH CHECK (tenant_id = current_tenant_id() AND (current_user_id() IS NOT NULL OR current_is_system()))', t);
        EXECUTE format('CREATE POLICY not_store ON %I AS RESTRICTIVE FOR ALL TO encomendo_app
            USING (NOT current_is_store()) WITH CHECK (NOT current_is_store())', t);
    END LOOP;
END
$$;
-- +goose StatementEnd

-- The Tabela de frete, split as storefronts (0020): any scope of the store
-- reads it (the store page quotes from it), only staff write it. On the
-- fence's allow-list as "r": the restrictive policies below are the ones
-- 0021's generator writes for an "r" table.
ALTER TABLE shipping_rules ENABLE ROW LEVEL SECURITY;
ALTER TABLE shipping_rules FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_read ON shipping_rules FOR SELECT
    USING (tenant_id = current_tenant_id());
CREATE POLICY staff_insert ON shipping_rules FOR INSERT
    WITH CHECK (tenant_id = current_tenant_id() AND current_user_id() IS NOT NULL);
CREATE POLICY staff_delete ON shipping_rules FOR DELETE
    USING (tenant_id = current_tenant_id() AND current_user_id() IS NOT NULL);
CREATE POLICY not_store_insert ON shipping_rules AS RESTRICTIVE FOR INSERT TO encomendo_app
    WITH CHECK (NOT current_is_store());
CREATE POLICY not_store_update ON shipping_rules AS RESTRICTIVE FOR UPDATE TO encomendo_app
    USING (NOT current_is_store()) WITH CHECK (NOT current_is_store());
CREATE POLICY not_store_delete ON shipping_rules AS RESTRICTIVE FOR DELETE TO encomendo_app
    USING (NOT current_is_store());

-- Grants. A rule is never updated (the table is replaced whole); a typed
-- shipment is removed by staff; an event is only applied. The author, the
-- order and the kind of a shipment never change.
GRANT SELECT, INSERT ON shipping_settings TO encomendo_app;
GRANT UPDATE (origin_name, origin_document_kind, origin_document, origin_phone, origin_email, origin_postal_code,
    origin_street, origin_number, origin_complement, origin_district, origin_city, origin_state, declare_value,
    version, updated_at) ON shipping_settings TO encomendo_app;
GRANT SELECT, INSERT, DELETE ON shipping_connections TO encomendo_app;
GRANT UPDATE (state, access_token_ciphertext, refresh_token_ciphertext, token_key_id, access_expires_at,
    refresh_expires_at, account_name, account_email, connected_by, connected_at, refreshed_at, version, updated_at)
    ON shipping_connections TO encomendo_app;
GRANT SELECT, INSERT, DELETE ON shipping_rules TO encomendo_app;
GRANT SELECT, INSERT, DELETE ON shipments TO encomendo_app;
GRANT UPDATE (state, carrier, carrier_name, tracking_code, service_name, provider_order_id, protocol,
    label_cost_cents, lease_until, post_unconfirmed, posted_at, delivered_at, cancelled_at, version, updated_at)
    ON shipments TO encomendo_app;
GRANT SELECT, INSERT ON shipment_events TO encomendo_app;
GRANT UPDATE (applied_at) ON shipment_events TO encomendo_app;
GRANT DELETE ON shipment_events TO encomendo_app;
-- A tracking event is the worker's to record and apply (its poll, after it
-- confirms a webhook's with Melhor Envio; section 11, M4), never staff's:
-- a staff scope reads the events but writes none, so no client sees an
-- event no one confirmed. The webhook's own role is not encomendo_app.
CREATE POLICY system_insert_only ON shipment_events AS RESTRICTIVE FOR INSERT TO encomendo_app
    WITH CHECK (current_is_system());
CREATE POLICY system_update_only ON shipment_events AS RESTRICTIVE FOR UPDATE TO encomendo_app
    USING (current_is_system()) WITH CHECK (current_is_system());
-- The worker drops a pending event that Melhor Envio contradicted (Events.Drop),
-- so a false "Entregue" never reaches a shipment's history; an applied event
-- is history a client may have read, and is never deleted.
CREATE POLICY system_delete_pending_only ON shipment_events AS RESTRICTIVE FOR DELETE TO encomendo_app
    USING (current_is_system() AND applied_at IS NULL);

-- The carrier's hand-over (ADR 0038 answer 13): the worker hands over, in
-- the store's system scope, an order Melhor Envio confirmed posted, and an
-- order handed over consumes every stock item it still holds (ADR 0032).
-- 0029 gave that scope the hold path (reading the stock, the lock, and the
-- reservations, closing one included); consuming adds two writes, each for
-- the system scope of the row's own store and nothing more:
--
--   - stock_movements: INSERT of a consumption written by no one. Never an
--     entry, a receipt, an adjustment or a write-off: those stay staff's.
--   - stock_items: UPDATE that only raises the version (and updated_at), as
--     every movement does, so a Contagem open on the item sees it moved.
--     stock_item_raised says the stored row keeps its Estoque mínimo and had
--     a lower version; the column grants of 0017 allow nothing else. 0029's
--     system_lock stays: its false WITH CHECK is ORed with this one.
--
-- stock_item_raised is plpgsql, so the planner never inlines it into the
-- policy of the table it reads, and runs as the caller, under its RLS
-- (0029's system_read on stock_items): it reads the row as it was before
-- the UPDATE, as 0029's order_line_stored does.
-- +goose StatementBegin
CREATE FUNCTION stock_item_raised(p_tenant uuid, p_id uuid, p_min int, p_version int) RETURNS boolean
    LANGUAGE plpgsql STABLE
    SET search_path = pg_catalog, public, pg_temp
    AS $$
BEGIN
    RETURN EXISTS (SELECT 1 FROM stock_items s WHERE s.tenant_id = p_tenant AND s.id = p_id
        AND s.min_quantity IS NOT DISTINCT FROM p_min AND s.version < p_version);
END
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION stock_item_raised(uuid, uuid, int, int) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION stock_item_raised(uuid, uuid, int, int) TO encomendo_app;

CREATE POLICY system_consume ON stock_movements FOR INSERT
    WITH CHECK (tenant_id = current_tenant_id() AND current_is_system()
        AND kind = 'consumption' AND by_user IS NULL);
CREATE POLICY system_raise_version ON stock_items FOR UPDATE
    USING (tenant_id = current_tenant_id() AND current_is_system())
    WITH CHECK (tenant_id = current_tenant_id() AND current_is_system()
        AND stock_item_raised(tenant_id, id, min_quantity, version));

-- The worker's store lists (cmd/worker, as encomendo_platform, as 0029):
-- which stores have a connection to refresh, labels to poll or events to
-- apply. Never a token, a key id, a code, the account or a Melhor Envio id.
GRANT SELECT (tenant_id, state, access_expires_at) ON shipping_connections TO encomendo_platform;
GRANT SELECT (tenant_id, kind, state) ON shipments TO encomendo_platform;
GRANT SELECT (tenant_id, applied_at) ON shipment_events TO encomendo_platform;
CREATE POLICY platform_list ON shipping_connections FOR SELECT TO encomendo_platform USING (true);
CREATE POLICY platform_list ON shipments FOR SELECT TO encomendo_platform USING (true);
CREATE POLICY platform_list ON shipment_events FOR SELECT TO encomendo_platform USING (true);

-- Audit (ADR 0034). A token refresh is no entry: an update that changes only
-- the tokens, their key, their expiry or the refresh time is not recorded;
-- a reconnect (state, account, author) is. The ciphertexts and the key id
-- never reach the log anyway (audit_row). A shipment's lease is no entry.
CREATE TRIGGER shipping_settings_audit_write AFTER INSERT OR DELETE ON shipping_settings
    FOR EACH ROW EXECUTE FUNCTION audit_row();
CREATE TRIGGER shipping_settings_audit_update AFTER UPDATE ON shipping_settings
    FOR EACH ROW
    WHEN (to_jsonb(OLD) - '{version,updated_at}'::text[] IS DISTINCT FROM to_jsonb(NEW) - '{version,updated_at}'::text[])
    EXECUTE FUNCTION audit_row();
CREATE TRIGGER shipping_connections_audit_write AFTER INSERT OR DELETE ON shipping_connections
    FOR EACH ROW EXECUTE FUNCTION audit_row();
CREATE TRIGGER shipping_connections_audit_update AFTER UPDATE ON shipping_connections
    FOR EACH ROW
    WHEN (to_jsonb(OLD) - '{refreshed_at,access_expires_at,refresh_expires_at,token_key_id,access_token_ciphertext,refresh_token_ciphertext,version,updated_at}'::text[]
        IS DISTINCT FROM
        to_jsonb(NEW) - '{refreshed_at,access_expires_at,refresh_expires_at,token_key_id,access_token_ciphertext,refresh_token_ciphertext,version,updated_at}'::text[])
    EXECUTE FUNCTION audit_row();
CREATE TRIGGER shipping_rules_audit AFTER INSERT OR UPDATE OR DELETE ON shipping_rules
    FOR EACH ROW EXECUTE FUNCTION audit_row();
CREATE TRIGGER shipments_audit_write AFTER INSERT OR DELETE ON shipments
    FOR EACH ROW EXECUTE FUNCTION audit_row();
CREATE TRIGGER shipments_audit_update AFTER UPDATE ON shipments
    FOR EACH ROW
    WHEN (to_jsonb(OLD) - '{lease_until,post_unconfirmed,version,updated_at}'::text[]
        IS DISTINCT FROM to_jsonb(NEW) - '{lease_until,post_unconfirmed,version,updated_at}'::text[])
    EXECUTE FUNCTION audit_row();

-- cep_uf returns the UF an 8-digit CEP belongs to, or null for a malformed
-- CEP or one in a block no state owns: the Correios ranges of
-- domain/shipping/cep_states.go, row for row (TestCEPStates_MatchesSQL keeps
-- the two equal). A Tabela de frete rule by UF matches on it, never on a
-- typed UF (section 11, H1).
-- +goose StatementBegin
CREATE FUNCTION cep_uf(p_cep char(8)) RETURNS text
    LANGUAGE sql IMMUTABLE PARALLEL SAFE
    SET search_path = pg_catalog, public, pg_temp
    AS $$
SELECT r.uf FROM (VALUES
    ('SP', '01000000', '19999999'), ('RJ', '20000000', '28999999'), ('ES', '29000000', '29999999'),
    ('MG', '30000000', '39999999'), ('BA', '40000000', '48999999'), ('SE', '49000000', '49999999'),
    ('PE', '50000000', '56999999'), ('AL', '57000000', '57999999'), ('PB', '58000000', '58999999'),
    ('RN', '59000000', '59999999'), ('CE', '60000000', '63999999'), ('PI', '64000000', '64999999'),
    ('MA', '65000000', '65999999'), ('PA', '66000000', '68899999'), ('AP', '68900000', '68999999'),
    ('AM', '69000000', '69299999'), ('RR', '69300000', '69399999'), ('AM', '69400000', '69899999'),
    ('AC', '69900000', '69999999'), ('DF', '70000000', '72799999'), ('GO', '72800000', '72999999'),
    ('DF', '73000000', '73699999'), ('GO', '73700000', '76799999'), ('RO', '76800000', '76999999'),
    ('TO', '77000000', '77995999'), ('MT', '78000000', '78899999'), ('RO', '78900000', '78999999'),
    ('MS', '79000000', '79999999'), ('PR', '80000000', '87999999'), ('SC', '88000000', '89999999'),
    ('RS', '90000000', '99999999')) AS r (uf, from_cep, to_cep)
WHERE p_cep ~ '^[0-9]{8}$'
  AND p_cep::text COLLATE "C" >= r.from_cep AND p_cep::text COLLATE "C" <= r.to_cep
$$;
-- +goose StatementEnd

-- store_shipping_source returns, for the store page's own store, what a
-- quote needs and nothing else: the origin CEP, "Declarar o valor dos
-- produtos" (true when the store saved no settings, its default), the
-- connection's state and its access token's expiry, and the sealed ACCESS
-- token with its key id only while the connection is connected and
-- unexpired (section 11, L2). Never the refresh token, the account or the
-- origin's document. No row when the store has neither settings nor a
-- connection. Only the server can open the ciphertext (SHIPPING_TOKEN_KEYS).
-- +goose StatementBegin
CREATE FUNCTION store_shipping_source()
    RETURNS TABLE (origin_postal_code char(8), declare_value boolean, connection_state text,
        access_token_ciphertext bytea, token_key_id text, access_expires_at timestamptz)
    LANGUAGE plpgsql STABLE SECURITY DEFINER
    SET search_path = pg_catalog, public, pg_temp
    AS $$
BEGIN
    IF NOT current_is_store() THEN
        RAISE EXCEPTION 'store_shipping_source runs only in a store page scope' USING ERRCODE = '42501';
    END IF;
    RETURN QUERY SELECT s.origin_postal_code, coalesce(s.declare_value, true), c.state,
            CASE WHEN c.state = 'connected' AND c.access_expires_at > now() THEN c.access_token_ciphertext END,
            CASE WHEN c.state = 'connected' AND c.access_expires_at > now() THEN c.token_key_id END,
            c.access_expires_at
        FROM (SELECT current_tenant_id() AS store) t
        LEFT JOIN shipping_settings s ON s.tenant_id = t.store
        LEFT JOIN shipping_connections c ON c.tenant_id = t.store
        WHERE s.tenant_id IS NOT NULL OR c.tenant_id IS NOT NULL;
END
$$;
-- +goose StatementEnd

-- store_shipping_choice_ok is the RLS helper of a store page order's frete
-- (tenant_insert on orders, below). False outside a store page scope. A
-- Melhor Envio choice passes with a well-formed service id while the store
-- is connected: its price came from the provider through the server, which
-- RLS cannot check (code design section 9). A table choice must name a
-- rule of the current store whose region covers p_cep (a UF rule through
-- cep_uf, never a typed UF; section 11, H1), carry its days, and carry its
-- price, or zero when p_subtotal, the items' total, is at or above its
-- "Grátis acima de" (domain/shipping TableOptions).
-- +goose StatementBegin
CREATE FUNCTION store_shipping_choice_ok(p_source text, p_service text, p_price bigint, p_subtotal bigint, p_cep char(8),
    p_days int) RETURNS boolean
    LANGUAGE sql STABLE SECURITY DEFINER
    SET search_path = pg_catalog, public, pg_temp
    AS $$
SELECT current_is_store() AND coalesce(CASE p_source
    WHEN 'melhor_envio' THEN p_service ~ '^[0-9]{1,6}$' AND EXISTS (SELECT 1 FROM shipping_connections c
        WHERE c.tenant_id = current_tenant_id() AND c.state = 'connected')
    WHEN 'table' THEN EXISTS (SELECT 1 FROM shipping_rules r
        WHERE r.tenant_id = current_tenant_id() AND r.id::text = p_service AND p_days = r.days
          AND p_price = CASE WHEN r.free_above_cents IS NOT NULL AND p_subtotal >= r.free_above_cents THEN 0
              ELSE r.price_cents END
          AND CASE r.region
              WHEN 'all' THEN p_cep ~ '^[0-9]{8}$'
              WHEN 'states' THEN cep_uf(p_cep) = ANY (r.states)
              ELSE EXISTS (SELECT 1 FROM jsonb_array_elements(r.cep_ranges) g (bounds)
                  WHERE p_cep ~ '^[0-9]{8}$' AND p_cep::text COLLATE "C" >= g.bounds ->> 'from'
                      AND p_cep::text COLLATE "C" <= g.bounds ->> 'to') END)
    ELSE false END, false)
$$;
-- +goose StatementEnd

-- melhor_envio_webhook_event stores one tracking event for the label whose
-- Melhor Envio order id is p_provider_order_id, in that label's store, and
-- returns stored, duplicate (same shipment, kind and time) or unknown (no
-- label of ours: Melhor Envio sends events only for labels our app made, so
-- this is a stale or forged id; a typed shipment has no such id). The
-- handler verified X-ME-Signature first, and the worker confirms an event
-- with Melhor Envio before it acts on it (section 11, M4). Runs only in an
-- empty scope, as asaas_webhook_event. Bad arguments are 22023: an id not
-- 1 to 100 characters, an unknown kind, no time or one more than a day
-- ahead, a malformed code.
-- +goose StatementBegin
CREATE FUNCTION melhor_envio_webhook_event(p_provider_order_id text, p_kind text, p_occurred_at timestamptz,
    p_tracking_code text) RETURNS text
    LANGUAGE plpgsql VOLATILE SECURITY DEFINER
    SET search_path = pg_catalog, public, pg_temp
    AS $$
DECLARE
    target record;
BEGIN
    IF current_tenant_id() IS NOT NULL OR current_user_id() IS NOT NULL OR current_client_account_id() IS NOT NULL
        OR current_is_store() OR current_is_system() THEN
        RAISE EXCEPTION 'melhor_envio_webhook_event runs only in an empty scope' USING ERRCODE = '42501';
    END IF;
    IF p_provider_order_id IS NULL OR char_length(p_provider_order_id) NOT BETWEEN 1 AND 100
        OR p_kind IS NULL OR p_kind NOT IN ('posted', 'out_for_delivery', 'delivered', 'undelivered', 'cancelled')
        OR p_occurred_at IS NULL OR p_occurred_at > now() + interval '1 day'
        OR (p_tracking_code IS NOT NULL AND p_tracking_code !~ '^[A-Z0-9-]{4,40}$') THEN
        RAISE EXCEPTION 'melhor_envio_webhook_event: bad event' USING ERRCODE = '22023';
    END IF;
    SELECT s.tenant_id, s.id INTO target FROM shipments s
    WHERE s.provider_order_id = p_provider_order_id AND s.kind = 'label';
    IF NOT FOUND THEN
        RETURN 'unknown';
    END IF;
    -- A UUIDv7, as asaas_webhook_event makes one (0029). A replay meets the
    -- unique (shipment, kind, time); catching it keeps the role without any
    -- SELECT on the events.
    BEGIN
        INSERT INTO shipment_events (tenant_id, id, shipment_id, kind, occurred_at, source, tracking_code)
        VALUES (target.tenant_id,
            encode(set_bit(set_bit(overlay(uuid_send(gen_random_uuid())
                placing substring(int8send(floor(extract(epoch FROM clock_timestamp()) * 1000)::bigint) FROM 3)
                FROM 1 FOR 6), 52, 1), 53, 1), 'hex')::uuid,
            target.id, p_kind, p_occurred_at, 'webhook', p_tracking_code);
    EXCEPTION WHEN unique_violation THEN
        RETURN 'duplicate';
    END;
    RETURN 'stored';
END
$$;
-- +goose StatementEnd

-- What encomendo_store_fn reads, column by column, under its own policies.
-- For store_shipping_source and store_shipping_choice_ok, bounded by the
-- store page's own store; for client_order_shipments (section 11, M6),
-- exactly the view's columns, bounded by the store page's own store or the
-- client account's own orders, as payments in 0021. Never a shipment's cost,
-- Melhor Envio ids, protocol, author or lease, nor the refresh token.
GRANT SELECT (tenant_id, origin_postal_code, declare_value) ON shipping_settings TO encomendo_store_fn;
GRANT SELECT (tenant_id, state, access_token_ciphertext, token_key_id, access_expires_at)
    ON shipping_connections TO encomendo_store_fn;
GRANT SELECT (tenant_id, id, price_cents, free_above_cents, region, states, cep_ranges, days)
    ON shipping_rules TO encomendo_store_fn;
GRANT SELECT (tenant_id, id, order_id, carrier, carrier_name, tracking_code, service_name, state, posted_at,
    delivered_at, created_at) ON shipments TO encomendo_store_fn;
GRANT SELECT (tenant_id, shipment_id, kind, occurred_at, applied_at) ON shipment_events TO encomendo_store_fn;
GRANT SELECT (shipping_carrier_name, shipping_service_name, shipping_days) ON orders TO encomendo_store_fn;
CREATE POLICY store_fn_read ON shipping_settings FOR SELECT TO encomendo_store_fn
    USING (tenant_id = current_tenant_id() AND current_is_store());
CREATE POLICY store_fn_read ON shipping_connections FOR SELECT TO encomendo_store_fn
    USING (tenant_id = current_tenant_id() AND current_is_store());
CREATE POLICY store_fn_read ON shipping_rules FOR SELECT TO encomendo_store_fn
    USING (tenant_id = current_tenant_id() AND current_is_store());
CREATE POLICY store_fn_read ON shipments FOR SELECT TO encomendo_store_fn
    USING ((tenant_id = current_tenant_id() AND current_is_store())
        OR (current_tenant_id() IS NULL AND current_client_account_id() IS NOT NULL AND EXISTS (
            SELECT 1 FROM orders o WHERE o.tenant_id = shipments.tenant_id AND o.id = shipments.order_id
              AND o.client_account_id = current_client_account_id())));
CREATE POLICY store_fn_read ON shipment_events FOR SELECT TO encomendo_store_fn
    USING ((tenant_id = current_tenant_id() AND current_is_store())
        OR (current_tenant_id() IS NULL AND current_client_account_id() IS NOT NULL AND EXISTS (
            SELECT 1 FROM shipments s JOIN orders o ON o.tenant_id = s.tenant_id AND o.id = s.order_id
            WHERE s.tenant_id = shipment_events.tenant_id AND s.id = shipment_events.shipment_id
              AND o.client_account_id = current_client_account_id())));

-- What encomendo_webhook_fn reads and writes for melhor_envio_webhook_event,
-- in an empty scope only: which label a Melhor Envio id names, and the event.
GRANT SELECT (tenant_id, id, provider_order_id, kind) ON shipments TO encomendo_webhook_fn;
GRANT INSERT (tenant_id, id, shipment_id, kind, occurred_at, source, tracking_code) ON shipment_events
    TO encomendo_webhook_fn;
CREATE POLICY webhook_fn_read ON shipments FOR SELECT TO encomendo_webhook_fn
    USING (current_tenant_id() IS NULL AND current_user_id() IS NULL AND current_client_account_id() IS NULL
        AND NOT current_is_store() AND NOT current_is_system());
CREATE POLICY webhook_fn_insert ON shipment_events FOR INSERT TO encomendo_webhook_fn
    WITH CHECK (current_tenant_id() IS NULL AND current_user_id() IS NULL AND current_client_account_id() IS NULL
        AND NOT current_is_store() AND NOT current_is_system());

-- Grants first: once encomendo_store_fn and encomendo_webhook_fn own them,
-- encomendo_owner, which inherits neither, can no longer grant on them
-- (0021). cep_uf stays the owner's: it reads no table, and only
-- store_shipping_choice_ok (as encomendo_store_fn) calls it.
REVOKE ALL ON FUNCTION cep_uf(char), store_shipping_source(),
    store_shipping_choice_ok(text, text, bigint, bigint, char, int), melhor_envio_webhook_event(text, text, timestamptz, text)
    FROM PUBLIC;
GRANT EXECUTE ON FUNCTION cep_uf(char) TO encomendo_store_fn;
-- A policy's functions run as whoever writes the row: the API's role.
GRANT EXECUTE ON FUNCTION store_shipping_source(), store_shipping_choice_ok(text, text, bigint, bigint, char, int),
    melhor_envio_webhook_event(text, text, timestamptz, text) TO encomendo_app;

GRANT CREATE ON SCHEMA public TO encomendo_webhook_fn;
ALTER FUNCTION melhor_envio_webhook_event(text, text, timestamptz, text) OWNER TO encomendo_webhook_fn;
REVOKE CREATE ON SCHEMA public FROM encomendo_webhook_fn;
GRANT CREATE ON SCHEMA public TO encomendo_store_fn;
ALTER FUNCTION store_shipping_source() OWNER TO encomendo_store_fn;
ALTER FUNCTION store_shipping_choice_ok(text, text, bigint, bigint, char, int) OWNER TO encomendo_store_fn;
SET LOCAL ROLE encomendo_store_fn;
-- What the client sees of their order's shipments: carrier, code, service,
-- state, the dates, and the events a client may see. Never the label cost,
-- Melhor Envio's ids, the protocol, the author, the lease, a label still in
-- the cart or unpaid, or a cancelled one. A generated label is shown as
-- "prepared" by app/order ("A loja já preparou o envio…"). Owned by
-- encomendo_store_fn and security_barrier, as the other client views
-- (0021): it filters its rows itself, the store's in a store page scope, the
-- account's own in a client scope, none in any other.
CREATE VIEW client_order_shipments WITH (security_barrier = true) AS
SELECT s.tenant_id, s.order_id, s.id, s.carrier, s.carrier_name, s.tracking_code, s.service_name,
       s.state, s.posted_at, s.delivered_at, s.created_at,
       coalesce((SELECT jsonb_agg(jsonb_build_object('kind', e.kind, 'at', e.occurred_at) ORDER BY e.occurred_at)
                 FROM shipment_events e
                 WHERE e.tenant_id = s.tenant_id AND e.shipment_id = s.id AND e.applied_at IS NOT NULL
                   AND e.kind IN ('posted', 'out_for_delivery', 'delivered', 'undelivered')), '[]'::jsonb) AS events
FROM shipments s
JOIN orders o ON o.tenant_id = s.tenant_id AND o.id = s.order_id
WHERE s.state NOT IN ('draft', 'cart', 'paid', 'cancelled')
  AND ((current_is_store() AND o.tenant_id = current_tenant_id())
    OR (current_tenant_id() IS NULL AND current_client_account_id() IS NOT NULL
        AND o.client_account_id = current_client_account_id()));
GRANT SELECT ON client_order_shipments TO encomendo_app;
-- client_orders gains, last, the frete's carrier and service and its days
-- (the frete itself is freight_cents): what the client was quoted.
CREATE OR REPLACE VIEW client_orders WITH (security_barrier = true) AS
SELECT o.id, o.tenant_id, o.number, o.origin, o.workflow_id, o.workflow_version, o.status_key,
       o.cancelled_at IS NOT NULL AS cancelled, o.delivery_date, o.handover, o.currency,
       o.subtotal_cents, o.freight_cents, o.discount_cents, o.deposit_percent, o.deposit_confirmed_cents,
       o.client_account_id IS NOT NULL AS linked, o.created_at,
       t.name AS store_name, t.slug AS store_slug, s.logo_key AS store_logo_key,
       s.info ->> 'pickupAddress' AS store_pickup_address,
       s.pix_kind AS store_pix_kind, s.pix_value AS store_pix_value, s.pix_receiver AS store_pix_receiver,
       ts.whatsapp_phone AS store_whatsapp_phone,
       store_takes_online(o.tenant_id) AS store_pays_online,
       o.shipping_carrier_name, o.shipping_service_name, o.shipping_days
FROM orders o
JOIN tenants t ON t.id = o.tenant_id
LEFT JOIN storefronts s ON s.tenant_id = o.tenant_id
LEFT JOIN tenant_settings ts ON ts.tenant_id = o.tenant_id
WHERE (current_is_store() AND o.tenant_id = current_tenant_id())
   OR (current_tenant_id() IS NULL AND current_client_account_id() IS NOT NULL
       AND o.client_account_id = current_client_account_id());
RESET ROLE;
REVOKE CREATE ON SCHEMA public FROM encomendo_store_fn;

-- A store page order's freight is its chosen frete, zero without one: a
-- table choice is checked against the store's own rule
-- (store_shipping_choice_ok) at the CEP it was quoted for, which must be the
-- delivery address's own (section 11, H1); the frete's CHECKs keep a choice
-- whole and on a delivery. carrier_posted_at is the worker's alone. Everything else as
-- in 0029.
DROP POLICY tenant_insert ON orders;
CREATE POLICY tenant_insert ON orders FOR INSERT
    WITH CHECK (tenant_id = current_tenant_id() AND (current_user_id() IS NOT NULL
        OR (current_is_store() AND origin = 'store' AND created_by IS NULL AND client_account_id IS NULL
            AND release_date IS NULL AND released_by IS NULL AND deposit_confirmed_cents IS NULL
            AND freight_cents = coalesce(shipping_price_cents, 0)
            AND (shipping_source IS NULL OR store_shipping_choice_ok(shipping_source, shipping_service,
                shipping_price_cents, subtotal_cents, shipping_postal_code, shipping_days))
            AND (shipping_source IS NULL
                OR shipping_postal_code = regexp_replace(delivery_address ->> 'cep', '[^0-9]', '', 'g'))
            AND carrier_posted_at IS NULL
            AND discount_cents = 0 AND cancelled_at IS NULL AND handed_over_at IS NULL
            AND NOT promise_changed_by_hand AND version = 1
            AND store_first_deposit_status(workflow_id, workflow_version, status_key)
            AND EXISTS (SELECT 1 FROM tenant_settings s WHERE s.tenant_id = orders.tenant_id
                AND s.status_workflow_id = orders.workflow_id AND s.status_workflow_version = orders.workflow_version
                AND (orders.deposit_percent = 0 OR (s.asks_deposit AND s.deposit_percent = orders.deposit_percent)))
            AND number = (SELECT c.last_number FROM order_counters c WHERE c.tenant_id = orders.tenant_id))));

-- +goose Down
DROP POLICY system_raise_version ON stock_items;
DROP POLICY system_consume ON stock_movements;
DROP FUNCTION stock_item_raised(uuid, uuid, int, int);

DROP POLICY tenant_insert ON orders;
CREATE POLICY tenant_insert ON orders FOR INSERT
    WITH CHECK (tenant_id = current_tenant_id() AND (current_user_id() IS NOT NULL
        OR (current_is_store() AND origin = 'store' AND created_by IS NULL AND client_account_id IS NULL
            AND release_date IS NULL AND released_by IS NULL AND deposit_confirmed_cents IS NULL
            AND freight_cents = 0 AND discount_cents = 0 AND cancelled_at IS NULL AND handed_over_at IS NULL
            AND NOT promise_changed_by_hand AND version = 1
            AND store_first_deposit_status(workflow_id, workflow_version, status_key)
            AND EXISTS (SELECT 1 FROM tenant_settings s WHERE s.tenant_id = orders.tenant_id
                AND s.status_workflow_id = orders.workflow_id AND s.status_workflow_version = orders.workflow_version
                AND (orders.deposit_percent = 0 OR (s.asks_deposit AND s.deposit_percent = orders.deposit_percent)))
            AND number = (SELECT c.last_number FROM order_counters c WHERE c.tenant_id = orders.tenant_id))));

-- encomendo_owner does not inherit encomendo_store_fn or
-- encomendo_webhook_fn, so it puts the view back and drops their views and
-- functions as them.
GRANT CREATE ON SCHEMA public TO encomendo_store_fn;
SET LOCAL ROLE encomendo_store_fn;
DROP VIEW client_order_shipments;
-- A view loses a column only by being made again, as in 0029's Down.
DROP VIEW client_orders;
CREATE VIEW client_orders WITH (security_barrier = true) AS
SELECT o.id, o.tenant_id, o.number, o.origin, o.workflow_id, o.workflow_version, o.status_key,
       o.cancelled_at IS NOT NULL AS cancelled, o.delivery_date, o.handover, o.currency,
       o.subtotal_cents, o.freight_cents, o.discount_cents, o.deposit_percent, o.deposit_confirmed_cents,
       o.client_account_id IS NOT NULL AS linked, o.created_at,
       t.name AS store_name, t.slug AS store_slug, s.logo_key AS store_logo_key,
       s.info ->> 'pickupAddress' AS store_pickup_address,
       s.pix_kind AS store_pix_kind, s.pix_value AS store_pix_value, s.pix_receiver AS store_pix_receiver,
       ts.whatsapp_phone AS store_whatsapp_phone,
       store_takes_online(o.tenant_id) AS store_pays_online
FROM orders o
JOIN tenants t ON t.id = o.tenant_id
LEFT JOIN storefronts s ON s.tenant_id = o.tenant_id
LEFT JOIN tenant_settings ts ON ts.tenant_id = o.tenant_id
WHERE (current_is_store() AND o.tenant_id = current_tenant_id())
   OR (current_tenant_id() IS NULL AND current_client_account_id() IS NOT NULL
       AND o.client_account_id = current_client_account_id());
GRANT SELECT ON client_orders TO encomendo_app;
DROP FUNCTION store_shipping_choice_ok(text, text, bigint, bigint, char, int);
DROP FUNCTION store_shipping_source();
RESET ROLE;
REVOKE CREATE ON SCHEMA public FROM encomendo_store_fn;
SET LOCAL ROLE encomendo_webhook_fn;
DROP FUNCTION melhor_envio_webhook_event(text, text, timestamptz, text);
RESET ROLE;
DROP FUNCTION cep_uf(char);
REVOKE SELECT (shipping_carrier_name, shipping_service_name, shipping_days) ON orders FROM encomendo_store_fn;

-- The tables go with their policies, grants and triggers.
DROP TABLE shipment_events;
DROP TABLE shipments;
DROP TABLE shipping_rules;
DROP TABLE shipping_connections;
DROP TABLE shipping_settings;

-- Rows of the new kinds go first, past RLS, so the old checks hold again.
ALTER TABLE order_messages NO FORCE ROW LEVEL SECURITY;
DELETE FROM order_messages WHERE kind = 'shipped';
ALTER TABLE order_messages FORCE ROW LEVEL SECURITY;
ALTER TABLE order_messages DROP CONSTRAINT order_messages_kind_check;
ALTER TABLE order_messages ADD CONSTRAINT order_messages_kind_check
    CHECK (kind IN ('tracking_link', 'created', 'date_changed', 'changed'));

ALTER TABLE order_status_history NO FORCE ROW LEVEL SECURITY;
DELETE FROM order_status_history WHERE kind IN ('tracking_code', 'carrier_posted');
ALTER TABLE order_status_history FORCE ROW LEVEL SECURITY;
ALTER TABLE order_status_history DROP CONSTRAINT order_status_history_system_kinds;
ALTER TABLE order_status_history ADD CONSTRAINT order_status_history_system_kinds
    CHECK (kind NOT IN ('released_no_deposit', 'payment_refunded') OR by_user IS NULL);
ALTER TABLE order_status_history DROP CONSTRAINT order_status_history_kind_check;
ALTER TABLE order_status_history ADD CONSTRAINT order_status_history_kind_check
    CHECK (kind IN ('created', 'status', 'item', 'backup_supplier', 'payment', 'payment_voided', 'released',
        'date', 'changed', 'tracking_link', 'cancelled', 'promised_date', 'stock_reserved', 'out_of_stock',
        'stock_defect', 'production_stage', 'alert', 'client_linked', 'client_unlinked', 'client_deleted',
        'released_no_deposit', 'payment_refunded'));

REVOKE UPDATE (carrier, carrier_name, tracking_code) ON supplier_orders FROM encomendo_app;
ALTER TABLE supplier_orders
    DROP CONSTRAINT supplier_orders_tracking_other,
    DROP CONSTRAINT supplier_orders_tracking_whole,
    DROP COLUMN tracking_code,
    DROP COLUMN carrier_name,
    DROP COLUMN carrier;

REVOKE INSERT (shipping_source, shipping_service, shipping_carrier, shipping_carrier_name, shipping_service_name,
    shipping_price_cents, shipping_days, shipping_postal_code, shipping_quoted_at, shipping_lines_key) ON orders FROM encomendo_app;
REVOKE UPDATE (shipping_source, shipping_service, shipping_carrier, shipping_carrier_name, shipping_service_name,
    shipping_price_cents, shipping_days, shipping_postal_code, shipping_quoted_at, shipping_lines_key,
    carrier_posted_at) ON orders FROM encomendo_app;
ALTER TABLE orders
    DROP CONSTRAINT orders_shipping_carrier,
    DROP CONSTRAINT orders_shipping_delivery,
    DROP CONSTRAINT orders_shipping_whole,
    DROP COLUMN carrier_posted_at,
    DROP COLUMN shipping_lines_key,
    DROP COLUMN shipping_quoted_at,
    DROP COLUMN shipping_postal_code,
    DROP COLUMN shipping_days,
    DROP COLUMN shipping_price_cents,
    DROP COLUMN shipping_service_name,
    DROP COLUMN shipping_carrier_name,
    DROP COLUMN shipping_carrier,
    DROP COLUMN shipping_service,
    DROP COLUMN shipping_source;

REVOKE UPDATE (package_weight_g, package_height_cm, package_width_cm, package_length_cm) ON items, kits FROM encomendo_app;
ALTER TABLE kits
    DROP CONSTRAINT kits_package_whole,
    DROP COLUMN package_length_cm,
    DROP COLUMN package_width_cm,
    DROP COLUMN package_height_cm,
    DROP COLUMN package_weight_g;
ALTER TABLE items
    DROP CONSTRAINT items_package_whole,
    DROP COLUMN package_length_cm,
    DROP COLUMN package_width_cm,
    DROP COLUMN package_height_cm,
    DROP COLUMN package_weight_g;

-- audit_row as in 0029.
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
            AND key <> 'account_ref';
    END IF;
    IF TG_OP <> 'DELETE' THEN
        SELECT jsonb_object_agg(key, value) INTO new_row
        FROM jsonb_each(to_jsonb(NEW)) WHERE key NOT LIKE '%\_hash' AND key NOT LIKE '%\_ciphertext'
            AND key <> 'account_ref';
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
