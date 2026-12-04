-- "Remuneração por postagem" (ADR 0040): a store's pay for posting a
-- package, a percent of the Melhor Envio price plus a fixed amount, added by
-- the server to every Melhor Envio option a quote shows and never to a
-- Tabela de frete option.
--
--   - shipping_settings keeps the store's fee; the store page reads it only
--     through store_shipping_source(), which now returns it.
--   - orders keeps the fee inside the chosen option's price,
--     shipping_fee_cents: internal, the owner's only (rule 7), so no view a
--     client reads has it (client_orders and client_order_shipments are
--     unchanged) and the audit catalogue flags it as a cost.
--   - store_shipping_choice_ok is unchanged: it already trusts a Melhor
--     Envio price, which the server computes (0030), and the fee is part of
--     that price; the CHECKs below keep a fee off a table choice.

-- +goose Up
ALTER TABLE shipping_settings
    ADD COLUMN posting_fee_basis_points int NOT NULL DEFAULT 0
        CHECK (posting_fee_basis_points BETWEEN 0 AND 10000),
    ADD COLUMN posting_fee_fixed_cents bigint NOT NULL DEFAULT 0
        CHECK (posting_fee_fixed_cents BETWEEN 0 AND 10000);
-- The table-wide INSERT grant of 0030 covers the new columns; updates are
-- granted column by column.
GRANT UPDATE (posting_fee_basis_points, posting_fee_fixed_cents) ON shipping_settings TO encomendo_app;

-- Null without a choice. A choice made before this migration keeps a null
-- fee, read as zero; a new choice always writes it, zero for a table option.
-- The fee is part of the price, and only a Melhor Envio option has one.
ALTER TABLE orders
    ADD COLUMN shipping_fee_cents bigint CHECK (shipping_fee_cents >= 0),
    ADD CONSTRAINT orders_shipping_fee_choice CHECK (shipping_fee_cents IS NULL OR shipping_source IS NOT NULL),
    ADD CONSTRAINT orders_shipping_fee_price CHECK (shipping_fee_cents <= shipping_price_cents),
    ADD CONSTRAINT orders_shipping_fee_source
        CHECK (coalesce(shipping_fee_cents, 0) = 0 OR shipping_source = 'melhor_envio');
GRANT INSERT (shipping_fee_cents), UPDATE (shipping_fee_cents) ON orders TO encomendo_app;

-- What store_shipping_source() reads, as its owner.
GRANT SELECT (posting_fee_basis_points, posting_fee_fixed_cents) ON shipping_settings TO encomendo_store_fn;

-- store_shipping_source returns, for the store page's own store, what a
-- quote needs and nothing else: as in 0030, plus the store's posting fee
-- (zero when the store saved no settings). A new result column needs DROP and
-- CREATE; the function is encomendo_store_fn's, which encomendo_owner does
-- not inherit, so it is made again as that role, with CREATE on the schema
-- for the statement only, and the same grants as 0030.
GRANT CREATE ON SCHEMA public TO encomendo_store_fn;
SET LOCAL ROLE encomendo_store_fn;
DROP FUNCTION store_shipping_source();
-- +goose StatementBegin
CREATE FUNCTION store_shipping_source()
    RETURNS TABLE (origin_postal_code char(8), declare_value boolean, posting_fee_basis_points int,
        posting_fee_fixed_cents bigint, connection_state text, access_token_ciphertext bytea, token_key_id text,
        access_expires_at timestamptz)
    LANGUAGE plpgsql STABLE SECURITY DEFINER
    SET search_path = pg_catalog, public, pg_temp
    AS $$
BEGIN
    IF NOT current_is_store() THEN
        RAISE EXCEPTION 'store_shipping_source runs only in a store page scope' USING ERRCODE = '42501';
    END IF;
    RETURN QUERY SELECT s.origin_postal_code, coalesce(s.declare_value, true),
            coalesce(s.posting_fee_basis_points, 0), coalesce(s.posting_fee_fixed_cents, 0::bigint), c.state,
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
REVOKE ALL ON FUNCTION store_shipping_source() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION store_shipping_source() TO encomendo_app;
RESET ROLE;
REVOKE CREATE ON SCHEMA public FROM encomendo_store_fn;

-- +goose Down
-- store_shipping_source as in 0030, made again as its owner.
GRANT CREATE ON SCHEMA public TO encomendo_store_fn;
SET LOCAL ROLE encomendo_store_fn;
DROP FUNCTION store_shipping_source();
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
REVOKE ALL ON FUNCTION store_shipping_source() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION store_shipping_source() TO encomendo_app;
RESET ROLE;
REVOKE CREATE ON SCHEMA public FROM encomendo_store_fn;
REVOKE SELECT (posting_fee_basis_points, posting_fee_fixed_cents) ON shipping_settings FROM encomendo_store_fn;

REVOKE INSERT (shipping_fee_cents), UPDATE (shipping_fee_cents) ON orders FROM encomendo_app;
ALTER TABLE orders
    DROP CONSTRAINT orders_shipping_fee_source,
    DROP CONSTRAINT orders_shipping_fee_price,
    DROP CONSTRAINT orders_shipping_fee_choice,
    DROP COLUMN shipping_fee_cents;

REVOKE UPDATE (posting_fee_basis_points, posting_fee_fixed_cents) ON shipping_settings FROM encomendo_app;
ALTER TABLE shipping_settings
    DROP COLUMN posting_fee_fixed_cents,
    DROP COLUMN posting_fee_basis_points;
