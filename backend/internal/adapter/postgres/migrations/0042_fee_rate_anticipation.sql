-- 0042: the store's Taxa do Encomendo rate and the card anticipation cost
-- (ADR 0048 choices E to H, section 8). Additive: nothing behaves
-- differently until the app reads and writes the new columns.
--
--   - tenants.fee_basis_points is the store's Taxa do Encomendo, 100 (1%) by
--     default, 1 to 1000. Only the platform sets it, by SQL as
--     encomendo_owner, until plans exist: encomendo_app gets no UPDATE on it
--     (0007 grants UPDATE column by column), and its INSERT on tenants turns
--     column by column too, so a new store always starts at the default.
--     encomendo_app reads it with the rest of the row; encomendo_store_fn
--     reads it for store_add_charge_attempt below (encomendo_platform reads
--     only id and status, 0019).
--   - payment_accounts.anticipation_payer is "Taxa de antecipação: a loja
--     paga / o cliente paga" (charge.AnticipationPayer), 'store' by default,
--     so nothing changes for an existing account. The owner sets it
--     (payment:account is the app layer's; RLS knows no roles). The audit
--     trigger of 0029/0041 records it with the account's other fields.
--   - charge_attempts keeps the rate each attempt was priced at
--     (fee_basis_points: every attempt made so far was 1%, so the backfill
--     is 100, and new rows name it, with no default), and, for a card made
--     while anticipation is on, its estimate (anticipation_cents, above zero
--     as charge.AnticipationEstimate makes it) and where the rates came from
--     (anticipation_source): both or neither, card only. No UPDATE grant: an
--     attempt's price never changes.
--   - store_payment_settings() also returns the account's anticipation and
--     anticipation_payer, which price the store page's card offer.
--   - store_add_charge_attempt takes the attempt's rate and its anticipation
--     estimate and source. The rate must be the store's own
--     (tenants.fee_basis_points), else 22023, so an attempt made through this
--     function never records a rate the store does not have. A staff
--     Cobrança's attempt is written by encomendo_app directly, with the rate
--     the app computed, as its fee_cents already was. It checks the recorded rate only, not
--     fee_cents against it: the app computes the fee (charge.Fee) and no
--     client input reaches either. The lock and the approved account check
--     of 0041 stay; the body is otherwise unchanged.
--
-- The payments policy and store_order_checkout_check (store page orders paid
-- through Asaas only) are 0043's (ADR 0048 section 8). No new table, policy,
-- role or permission.

-- +goose Up

ALTER TABLE tenants
    ADD COLUMN fee_basis_points smallint NOT NULL DEFAULT 100 CHECK (fee_basis_points BETWEEN 1 AND 1000);
-- encomendo_app inserts a store with every column but the rate (0007 granted
-- INSERT on the whole table), and never updates the rate.
REVOKE INSERT ON tenants FROM encomendo_app;
GRANT INSERT (id, slug, name, niche, status, version, created_at, updated_at) ON tenants TO encomendo_app;
GRANT SELECT (fee_basis_points) ON tenants TO encomendo_store_fn;

ALTER TABLE payment_accounts
    ADD COLUMN anticipation_payer text NOT NULL DEFAULT 'store' CHECK (anticipation_payer IN ('store', 'client'));
GRANT UPDATE (anticipation_payer) ON payment_accounts TO encomendo_app;
GRANT SELECT (anticipation, anticipation_payer) ON payment_accounts TO encomendo_store_fn;

-- The backfill is the column's default, dropped at once: from here on every
-- attempt names its own rate.
ALTER TABLE charge_attempts
    ADD COLUMN fee_basis_points smallint NOT NULL DEFAULT 100 CHECK (fee_basis_points BETWEEN 1 AND 1000),
    ADD COLUMN anticipation_cents bigint CHECK (anticipation_cents BETWEEN 1 AND 5000000000000),
    ADD COLUMN anticipation_source text CHECK (anticipation_source IN ('asaas', 'table')),
    ADD CONSTRAINT charge_attempts_anticipation_whole CHECK ((anticipation_cents IS NULL) = (anticipation_source IS NULL)),
    ADD CONSTRAINT charge_attempts_anticipation_card CHECK (anticipation_cents IS NULL OR method = 'card'),
    ADD CONSTRAINT charge_attempts_anticipation_bounded CHECK (anticipation_cents <= amount_cents + card_cost_cents);
ALTER TABLE charge_attempts ALTER COLUMN fee_basis_points DROP DEFAULT;
GRANT INSERT (fee_basis_points, anticipation_cents, anticipation_source) ON charge_attempts TO encomendo_store_fn;

GRANT CREATE ON SCHEMA public TO encomendo_store_fn;
SET LOCAL ROLE encomendo_store_fn;

-- store_payment_settings returns, for the store page's own store, who pays
-- the installment cost, whether its Asaas account is approved, whether
-- automatic anticipation is on and who pays it, or no row when the store
-- has no account (0029; ADR 0048 choice H).
DROP FUNCTION store_payment_settings();
-- +goose StatementBegin
CREATE FUNCTION store_payment_settings()
    RETURNS TABLE (installment_cost text, approved boolean, anticipation boolean, anticipation_payer text)
    LANGUAGE plpgsql STABLE SECURITY DEFINER
    SET search_path = pg_catalog, public, pg_temp
    AS $$
BEGIN
    IF NOT current_is_store() THEN
        RAISE EXCEPTION 'store_payment_settings runs only in a store page scope' USING ERRCODE = '42501';
    END IF;
    RETURN QUERY SELECT a.installment_cost, a.state = 'approved', a.anticipation, a.anticipation_payer
        FROM payment_accounts a
        WHERE a.tenant_id = current_tenant_id();
END
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION store_payment_settings() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION store_payment_settings() TO encomendo_app;

-- store_add_charge_attempt (0029, 0041) records the attempt with the rate it
-- was priced at, which must be the store's own, and its anticipation
-- estimate and source (both null, or both set on a card). A rate that is not
-- the store's is 22023, as a bad attempt (ADR 0048 choice E).
DROP FUNCTION store_add_charge_attempt(text, uuid, uuid, text, text, text, int, bigint, bigint, timestamptz, text,
    text, text);
-- +goose StatementBegin
CREATE FUNCTION store_add_charge_attempt(p_token text, p_charge uuid, p_id uuid, p_provider_payment_id text,
    p_provider_installment_id text, p_method text, p_installments int, p_card_cost_cents bigint, p_fee_cents bigint,
    p_fee_basis_points int, p_anticipation_cents bigint, p_anticipation_source text,
    p_pix_expires_at timestamptz, p_pix_payload text, p_pix_qr_image text, p_invoice_url text) RETURNS boolean
    LANGUAGE plpgsql VOLATILE SECURITY DEFINER
    SET search_path = pg_catalog, public, pg_temp
    AS $$
DECLARE
    c record;
BEGIN
    IF NOT current_is_store() THEN
        RAISE EXCEPTION 'store_add_charge_attempt runs only in a store page scope' USING ERRCODE = '42501';
    END IF;
    IF p_charge IS NULL OR p_id IS NULL OR p_method IS NULL OR p_installments IS NULL OR p_card_cost_cents IS NULL
        OR p_fee_cents IS NULL OR p_fee_basis_points IS NULL THEN
        RAISE EXCEPTION 'store_add_charge_attempt: bad arguments' USING ERRCODE = '22023';
    END IF;
    PERFORM pg_advisory_xact_lock_shared(payment_account_lock_key(current_tenant_id()));
    IF NOT EXISTS (SELECT 1 FROM payment_accounts a WHERE a.tenant_id = current_tenant_id() AND a.state = 'approved') THEN
        RETURN false;
    END IF;
    IF NOT EXISTS (SELECT 1 FROM tenants t WHERE t.id = current_tenant_id() AND t.fee_basis_points = p_fee_basis_points) THEN
        RAISE EXCEPTION 'store_add_charge_attempt: not the store''s fee rate' USING ERRCODE = '22023';
    END IF;
    SELECT ch.id, ch.amount_cents, ch.currency INTO c
    FROM orders o
    JOIN charges ch ON ch.tenant_id = o.tenant_id AND ch.order_id = o.id
    WHERE o.tenant_id = current_tenant_id() AND o.tracking_token_hash = tracking_token_hash(p_token)
      AND o.cancelled_at IS NULL AND ch.id = p_charge AND ch.state = 'open'
      AND (ch.expires_at IS NULL OR ch.expires_at > now())
      AND ch.amount_cents <= order_amount_open(o.tenant_id, o.id);
    IF NOT FOUND THEN
        RETURN false;
    END IF;
    BEGIN
        INSERT INTO charge_attempts (tenant_id, id, charge_id, provider_payment_id, provider_installment_id, method,
            installments, amount_cents, currency, card_cost_cents, fee_cents, fee_basis_points, anticipation_cents,
            anticipation_source, pix_expires_at, pix_payload, pix_qr_image, invoice_url, state)
        VALUES (current_tenant_id(), p_id, c.id, p_provider_payment_id, p_provider_installment_id, p_method,
            p_installments, c.amount_cents, c.currency, p_card_cost_cents, p_fee_cents, p_fee_basis_points,
            p_anticipation_cents, p_anticipation_source, p_pix_expires_at, p_pix_payload, p_pix_qr_image,
            p_invoice_url, 'pending');
    EXCEPTION WHEN check_violation OR not_null_violation THEN
        RAISE EXCEPTION 'store_add_charge_attempt: bad attempt' USING ERRCODE = '22023';
    END;
    RETURN true;
END
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION store_add_charge_attempt(text, uuid, uuid, text, text, text, int, bigint, bigint, int, bigint, text,
    timestamptz, text, text, text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION store_add_charge_attempt(text, uuid, uuid, text, text, text, int, bigint, bigint, int, bigint,
    text, timestamptz, text, text, text) TO encomendo_app;

RESET ROLE;
REVOKE CREATE ON SCHEMA public FROM encomendo_store_fn;

-- +goose Down

GRANT CREATE ON SCHEMA public TO encomendo_store_fn;
SET LOCAL ROLE encomendo_store_fn;

DROP FUNCTION store_add_charge_attempt(text, uuid, uuid, text, text, text, int, bigint, bigint, int, bigint, text,
    timestamptz, text, text, text);
-- +goose StatementBegin
CREATE FUNCTION store_add_charge_attempt(p_token text, p_charge uuid, p_id uuid, p_provider_payment_id text,
    p_provider_installment_id text, p_method text, p_installments int, p_card_cost_cents bigint, p_fee_cents bigint,
    p_pix_expires_at timestamptz, p_pix_payload text, p_pix_qr_image text, p_invoice_url text) RETURNS boolean
    LANGUAGE plpgsql VOLATILE SECURITY DEFINER
    SET search_path = pg_catalog, public, pg_temp
    AS $$
DECLARE
    c record;
BEGIN
    IF NOT current_is_store() THEN
        RAISE EXCEPTION 'store_add_charge_attempt runs only in a store page scope' USING ERRCODE = '42501';
    END IF;
    IF p_charge IS NULL OR p_id IS NULL OR p_method IS NULL OR p_installments IS NULL OR p_card_cost_cents IS NULL
        OR p_fee_cents IS NULL THEN
        RAISE EXCEPTION 'store_add_charge_attempt: bad arguments' USING ERRCODE = '22023';
    END IF;
    PERFORM pg_advisory_xact_lock_shared(payment_account_lock_key(current_tenant_id()));
    IF NOT EXISTS (SELECT 1 FROM payment_accounts a WHERE a.tenant_id = current_tenant_id() AND a.state = 'approved') THEN
        RETURN false;
    END IF;
    SELECT ch.id, ch.amount_cents, ch.currency INTO c
    FROM orders o
    JOIN charges ch ON ch.tenant_id = o.tenant_id AND ch.order_id = o.id
    WHERE o.tenant_id = current_tenant_id() AND o.tracking_token_hash = tracking_token_hash(p_token)
      AND o.cancelled_at IS NULL AND ch.id = p_charge AND ch.state = 'open'
      AND (ch.expires_at IS NULL OR ch.expires_at > now())
      AND ch.amount_cents <= order_amount_open(o.tenant_id, o.id);
    IF NOT FOUND THEN
        RETURN false;
    END IF;
    BEGIN
        INSERT INTO charge_attempts (tenant_id, id, charge_id, provider_payment_id, provider_installment_id, method,
            installments, amount_cents, currency, card_cost_cents, fee_cents, pix_expires_at, pix_payload,
            pix_qr_image, invoice_url, state)
        VALUES (current_tenant_id(), p_id, c.id, p_provider_payment_id, p_provider_installment_id, p_method,
            p_installments, c.amount_cents, c.currency, p_card_cost_cents, p_fee_cents, p_pix_expires_at,
            p_pix_payload, p_pix_qr_image, p_invoice_url, 'pending');
    EXCEPTION WHEN check_violation OR not_null_violation THEN
        RAISE EXCEPTION 'store_add_charge_attempt: bad attempt' USING ERRCODE = '22023';
    END;
    RETURN true;
END
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION store_add_charge_attempt(text, uuid, uuid, text, text, text, int, bigint, bigint, timestamptz, text,
    text, text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION store_add_charge_attempt(text, uuid, uuid, text, text, text, int, bigint, bigint, timestamptz,
    text, text, text) TO encomendo_app;

DROP FUNCTION store_payment_settings();
-- +goose StatementBegin
CREATE FUNCTION store_payment_settings() RETURNS TABLE (installment_cost text, approved boolean)
    LANGUAGE plpgsql STABLE SECURITY DEFINER
    SET search_path = pg_catalog, public, pg_temp
    AS $$
BEGIN
    IF NOT current_is_store() THEN
        RAISE EXCEPTION 'store_payment_settings runs only in a store page scope' USING ERRCODE = '42501';
    END IF;
    RETURN QUERY SELECT a.installment_cost, a.state = 'approved' FROM payment_accounts a
        WHERE a.tenant_id = current_tenant_id();
END
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION store_payment_settings() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION store_payment_settings() TO encomendo_app;

RESET ROLE;
REVOKE CREATE ON SCHEMA public FROM encomendo_store_fn;

-- Dropping a column drops its grants; anticipation stays, so its SELECT for
-- encomendo_store_fn goes by hand.
ALTER TABLE charge_attempts
    DROP CONSTRAINT charge_attempts_anticipation_bounded,
    DROP CONSTRAINT charge_attempts_anticipation_card,
    DROP CONSTRAINT charge_attempts_anticipation_whole,
    DROP COLUMN anticipation_source,
    DROP COLUMN anticipation_cents,
    DROP COLUMN fee_basis_points;

REVOKE SELECT (anticipation) ON payment_accounts FROM encomendo_store_fn;
ALTER TABLE payment_accounts DROP COLUMN anticipation_payer;

-- Revoking INSERT on the table revokes it on every column too.
REVOKE INSERT ON tenants FROM encomendo_app;
GRANT INSERT ON tenants TO encomendo_app;
ALTER TABLE tenants DROP COLUMN fee_basis_points;
