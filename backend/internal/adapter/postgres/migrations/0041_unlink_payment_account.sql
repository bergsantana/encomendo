-- "Desvincular conta do Asaas" (ADR 0047): the owner may make Encomendo
-- forget the store's Asaas account. The account keeps existing at Asaas,
-- with its balance; here its row, and with it the sealed key, the webhook
-- reference and the token hash, is deleted. Every reader that asks for the
-- store's (approved) account then finds none without changing: the store
-- functions, store_takes_online, the webhook functions and the worker's
-- lists. charges, charge_attempts, charge_log and payments never pointed to
-- the account, so they stay as history, and UNIQUE (tenant_id) lets a new
-- account be opened.
--
--   - DELETE on payment_accounts for encomendo_app, and a restrictive policy
--     that lets only a staff scope use it: the worker's system scope never
--     unlinks an account, and the 0021 fence (not_store) already shuts the
--     store page out. The owner-only rule (payment:account) is the app
--     layer's, as for every account write. The audit trigger of 0029 writes
--     the delete, without the key, the token hash or the reference.
--   - payment_account_lock_key: the key of a store's transaction-scoped
--     advisory lock. The unlink takes it exclusively before it counts what
--     is still open; whatever opens a Cobrança, adds an attempt or places an
--     order awaiting its checkout payment takes it shared and then checks
--     that the store still has an approved account, so a charge made in the
--     same instant is either counted by the unlink or refused after it.
--   - The audit triggers of payment_accounts (0029) now also drop its Asaas
--     ids, provider_account_id and wallet_id.
--   - store_open_charge and store_add_charge_attempt (0029) and
--     store_order_checkout_check (0040) are replaced with that lock and
--     check; their bodies are otherwise unchanged.

-- +goose Up

GRANT DELETE ON payment_accounts TO encomendo_app;

-- The account's Asaas ids leave the audit log too, so the delete entry of
-- an unlinked account keeps no handle on it (ADR 0047, choice H). audit_row
-- (0037) drops the columns its trigger names; the key, the token hash and
-- the reference it drops by itself.
DROP TRIGGER payment_accounts_audit_write ON payment_accounts;
DROP TRIGGER payment_accounts_audit_update ON payment_accounts;
CREATE TRIGGER payment_accounts_audit_write AFTER INSERT OR DELETE ON payment_accounts
    FOR EACH ROW EXECUTE FUNCTION audit_row('provider_account_id', 'wallet_id');
CREATE TRIGGER payment_accounts_audit_update AFTER UPDATE ON payment_accounts
    FOR EACH ROW
    WHEN (to_jsonb(OLD) - '{last_refreshed_at,version,updated_at}'::text[]
        IS DISTINCT FROM to_jsonb(NEW) - '{last_refreshed_at,version,updated_at}'::text[])
    EXECUTE FUNCTION audit_row('provider_account_id', 'wallet_id');
CREATE POLICY staff_delete ON payment_accounts AS RESTRICTIVE FOR DELETE TO encomendo_app
    USING (current_user_id() IS NOT NULL AND NOT current_is_system());

-- payment_account_lock_key is the advisory lock key of p_tenant's payment
-- account, apart from the other advisory locks by its prefix (photo_repo.go,
-- shipping_shipments.go).
-- +goose StatementBegin
CREATE FUNCTION payment_account_lock_key(p_tenant uuid) RETURNS bigint
    LANGUAGE sql IMMUTABLE PARALLEL SAFE
    SET search_path = pg_catalog, public, pg_temp
    AS $$
    SELECT hashtextextended('payment_account:' || p_tenant::text, 0)
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION payment_account_lock_key(uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION payment_account_lock_key(uuid) TO encomendo_app, encomendo_store_fn;

GRANT CREATE ON SCHEMA public TO encomendo_store_fn;
SET LOCAL ROLE encomendo_store_fn;

-- store_open_charge (0029), now under the store's payment account lock: it
-- returns false when the store has no approved account, as for an order it
-- can't find, and the app answers online_payment_off.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION store_open_charge(p_token text, p_id uuid, p_kind text, p_amount_cents bigint) RETURNS boolean
    LANGUAGE plpgsql VOLATILE SECURITY DEFINER
    SET search_path = pg_catalog, public, pg_temp
    AS $$
DECLARE
    o record;
BEGIN
    IF NOT current_is_store() THEN
        RAISE EXCEPTION 'store_open_charge runs only in a store page scope' USING ERRCODE = '42501';
    END IF;
    IF p_id IS NULL OR p_kind IS NULL OR p_kind NOT IN ('deposit', 'balance') OR p_amount_cents IS NULL
        OR p_amount_cents < 1 THEN
        RAISE EXCEPTION 'store_open_charge: bad arguments' USING ERRCODE = '22023';
    END IF;
    PERFORM pg_advisory_xact_lock_shared(payment_account_lock_key(current_tenant_id()));
    IF NOT EXISTS (SELECT 1 FROM payment_accounts a WHERE a.tenant_id = current_tenant_id() AND a.state = 'approved') THEN
        RETURN false;
    END IF;
    SELECT x.id, x.currency, x.cancelled_at INTO o
    FROM orders x
    WHERE x.tenant_id = current_tenant_id() AND x.tracking_token_hash = tracking_token_hash(p_token);
    IF NOT FOUND THEN
        RETURN false;
    END IF;
    IF o.cancelled_at IS NOT NULL OR p_amount_cents > order_amount_open(current_tenant_id(), o.id) THEN
        RAISE EXCEPTION 'store_open_charge: the order owes no such amount' USING ERRCODE = '22023';
    END IF;
    BEGIN
        INSERT INTO charges (tenant_id, id, order_id, kind, amount_cents, currency, origin, state)
        VALUES (current_tenant_id(), p_id, o.id, p_kind, p_amount_cents, o.currency, 'store_page', 'open');
    EXCEPTION WHEN unique_violation THEN
        RETURN false;
    END;
    RETURN true;
END
$$;
-- +goose StatementEnd

-- store_add_charge_attempt (0029), now under the store's payment account
-- lock: false when the store has no approved account, as for a Cobrança
-- that is no longer open.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION store_add_charge_attempt(p_token text, p_charge uuid, p_id uuid, p_provider_payment_id text,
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

-- store_order_checkout_check (0040), now holding the store's payment account
-- lock before it asks store_takes_online for an order awaiting its checkout
-- payment, so an unlink either counts that order or refuses it at commit.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION store_order_checkout_check() RETURNS trigger
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, public, pg_temp
    AS $$
DECLARE
    o record;
BEGIN
    IF NOT current_is_store() THEN
        RETURN NULL;
    END IF;
    SELECT x.subtotal_cents, x.checkout_state, x.checkout_expires_at, x.created_at, s.pays_at_checkout INTO o
    FROM orders x JOIN tenant_settings s ON s.tenant_id = x.tenant_id
    WHERE x.tenant_id = current_tenant_id() AND x.id = NEW.id AND x.origin = 'store';
    IF NOT FOUND THEN
        RETURN NULL;
    END IF;
    IF o.subtotal_cents < 500 THEN
        RAISE EXCEPTION 'store order %: below the minimum order', NEW.id USING ERRCODE = '23514';
    END IF;
    IF o.checkout_state IS NULL THEN
        RETURN NULL;
    END IF;
    PERFORM pg_advisory_xact_lock_shared(payment_account_lock_key(current_tenant_id()));
    IF NOT coalesce(o.pays_at_checkout, false) OR NOT store_takes_online(current_tenant_id())
        OR o.checkout_expires_at <> o.created_at + interval '24 hours' THEN
        RAISE EXCEPTION 'store order %: a checkout term the store does not offer', NEW.id USING ERRCODE = '23514';
    END IF;
    RETURN NULL;
END
$$;
-- +goose StatementEnd

RESET ROLE;
REVOKE CREATE ON SCHEMA public FROM encomendo_store_fn;

-- +goose Down

GRANT CREATE ON SCHEMA public TO encomendo_store_fn;
SET LOCAL ROLE encomendo_store_fn;

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION store_order_checkout_check() RETURNS trigger
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, public, pg_temp
    AS $$
DECLARE
    o record;
BEGIN
    IF NOT current_is_store() THEN
        RETURN NULL;
    END IF;
    SELECT x.subtotal_cents, x.checkout_state, x.checkout_expires_at, x.created_at, s.pays_at_checkout INTO o
    FROM orders x JOIN tenant_settings s ON s.tenant_id = x.tenant_id
    WHERE x.tenant_id = current_tenant_id() AND x.id = NEW.id AND x.origin = 'store';
    IF NOT FOUND THEN
        RETURN NULL;
    END IF;
    IF o.subtotal_cents < 500 THEN
        RAISE EXCEPTION 'store order %: below the minimum order', NEW.id USING ERRCODE = '23514';
    END IF;
    IF o.checkout_state IS NULL THEN
        RETURN NULL;
    END IF;
    IF NOT coalesce(o.pays_at_checkout, false) OR NOT store_takes_online(current_tenant_id())
        OR o.checkout_expires_at <> o.created_at + interval '24 hours' THEN
        RAISE EXCEPTION 'store order %: a checkout term the store does not offer', NEW.id USING ERRCODE = '23514';
    END IF;
    RETURN NULL;
END
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION store_add_charge_attempt(p_token text, p_charge uuid, p_id uuid, p_provider_payment_id text,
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

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION store_open_charge(p_token text, p_id uuid, p_kind text, p_amount_cents bigint) RETURNS boolean
    LANGUAGE plpgsql VOLATILE SECURITY DEFINER
    SET search_path = pg_catalog, public, pg_temp
    AS $$
DECLARE
    o record;
BEGIN
    IF NOT current_is_store() THEN
        RAISE EXCEPTION 'store_open_charge runs only in a store page scope' USING ERRCODE = '42501';
    END IF;
    IF p_id IS NULL OR p_kind IS NULL OR p_kind NOT IN ('deposit', 'balance') OR p_amount_cents IS NULL
        OR p_amount_cents < 1 THEN
        RAISE EXCEPTION 'store_open_charge: bad arguments' USING ERRCODE = '22023';
    END IF;
    SELECT x.id, x.currency, x.cancelled_at INTO o
    FROM orders x
    WHERE x.tenant_id = current_tenant_id() AND x.tracking_token_hash = tracking_token_hash(p_token);
    IF NOT FOUND THEN
        RETURN false;
    END IF;
    IF o.cancelled_at IS NOT NULL OR p_amount_cents > order_amount_open(current_tenant_id(), o.id) THEN
        RAISE EXCEPTION 'store_open_charge: the order owes no such amount' USING ERRCODE = '22023';
    END IF;
    BEGIN
        INSERT INTO charges (tenant_id, id, order_id, kind, amount_cents, currency, origin, state)
        VALUES (current_tenant_id(), p_id, o.id, p_kind, p_amount_cents, o.currency, 'store_page', 'open');
    EXCEPTION WHEN unique_violation THEN
        RETURN false;
    END;
    RETURN true;
END
$$;
-- +goose StatementEnd

RESET ROLE;
REVOKE CREATE ON SCHEMA public FROM encomendo_store_fn;

DROP FUNCTION payment_account_lock_key(uuid);
DROP TRIGGER payment_accounts_audit_write ON payment_accounts;
DROP TRIGGER payment_accounts_audit_update ON payment_accounts;
CREATE TRIGGER payment_accounts_audit_write AFTER INSERT OR DELETE ON payment_accounts
    FOR EACH ROW EXECUTE FUNCTION audit_row();
CREATE TRIGGER payment_accounts_audit_update AFTER UPDATE ON payment_accounts
    FOR EACH ROW
    WHEN (to_jsonb(OLD) - '{last_refreshed_at,version,updated_at}'::text[]
        IS DISTINCT FROM to_jsonb(NEW) - '{last_refreshed_at,version,updated_at}'::text[])
    EXECUTE FUNCTION audit_row();
DROP POLICY staff_delete ON payment_accounts;
REVOKE DELETE ON payment_accounts FROM encomendo_app;
