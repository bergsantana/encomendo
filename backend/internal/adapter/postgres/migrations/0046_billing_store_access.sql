-- 0046: what an unpaid store may still do, the store page's plan and the
-- parent account's webhook inbox (ADR 0049 sections 8, 9, 10 and 12, the
-- ADR 0022 amendment; PR 6 of docs/plans/plans-and-billing.md).
--
--   - store_tenant (0021) already answers every store with its status, so
--     an unpaid one (C4) is found as it is: the store page stays published
--     and browsable (C5). The app refuses only a suspended one.
--   - store_takes_online (0029) now also requires the store to be active,
--     so a store that is unpaid (or suspended) takes no online payment:
--     store_order_checkout_check (0043) refuses a store page order at
--     commit, and client_orders.store_pays_online says no on Minhas
--     encomendas. encomendo_online_fn reads a store's status for it, and
--     nothing else of tenants; in a client's scope, only the status of the
--     stores where that client has an order (Claude's choice C29, the
--     approach of 0021's store_fn_read): store_takes_online is callable
--     by encomendo_app with any store's id, and must not tell a client
--     whether some other store is paying Encomendo.
--   - store_payment_settings (0042) answers approved only while the store is
--     active: the store page shows Finalizar off with ADR 0048's sentence,
--     and the tracking page offers no Pix or card, as for a store without
--     an approved account, so nothing reveals the store's bill.
--   - store_open_charge (0041) and store_add_charge_attempt (0042) answer
--     false for a store that is not active, as for one without an approved
--     account: the app answers online_payment_off and cancels the Asaas
--     payment it made.
--   - store_plan() is the store page's one read of the plan (ADR 0049
--     section 9): the plan's key and the features in effect, never the
--     subscription's state, a price, a date or an Asaas id, so nothing
--     on the store page can tell its bill (section 8); store page scope
--     only.
--   - asaas_billing_event() is the only writer of billing_events (0045), the
--     parent account's webhook inbox. It finds the store by its Asaas
--     customer id, but never trusts that mapping alone: staff set
--     subscriptions.asaas_customer_id once, so the event must also name an
--     object Encomendo made for that store (the subscription's id as
--     externalReference, the store's own billing payment, or the store's
--     Asaas subscription, payment or installment, which only the system
--     writes). Anything else is not stored. Owned by encomendo_webhook_fn,
--     in an empty scope, as asaas_webhook_event (0029).
--   - The 0045 backfill again, idempotently (C26): a store made between the
--     two releases gets its one subscription, trialing with no trial end,
--     so nothing changes while billing is off. Not audited, as in 0045: no
--     one made these rows.
--
-- Down puts the 0029, 0041 and 0042 bodies back and drops the new
-- functions, their policies and grants. The subscriptions the backfill
-- wrote stay: each is valid under 0045, and the worker may have written
-- others since; 0045's own down drops the table.

-- +goose Up

-- store_takes_online: the store's status, besides its account's state.
-- Its policy on payment_accounts (0029) opens a client account's scope to
-- every store and the store page's scope to its own; tenant_isolation
-- (0007) already opens the store page's own row of tenants, so the client
-- scope is the one to add, bounded to the stores of the client's own
-- orders (C29). A policy's subquery reads with the reader's own grants and
-- policies, so encomendo_online_fn also reads the two columns of orders
-- that bound it, through a policy of the client's own orders only (as
-- store_fn_read on orders, 0021).
GRANT SELECT (tenant_id, client_account_id) ON orders TO encomendo_online_fn;
CREATE POLICY online_fn_read ON orders FOR SELECT TO encomendo_online_fn
    USING (current_tenant_id() IS NULL AND client_account_id IS NOT NULL
        AND client_account_id = current_client_account_id());
GRANT SELECT (id, status) ON tenants TO encomendo_online_fn;
CREATE POLICY online_fn_read ON tenants FOR SELECT TO encomendo_online_fn
    USING (current_tenant_id() IS NULL AND current_client_account_id() IS NOT NULL AND EXISTS (
        SELECT 1 FROM orders o WHERE o.tenant_id = tenants.id AND o.client_account_id = current_client_account_id()));

GRANT CREATE ON SCHEMA public TO encomendo_online_fn;
SET LOCAL ROLE encomendo_online_fn;
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION store_takes_online(p_tenant uuid) RETURNS boolean
    LANGUAGE sql STABLE SECURITY DEFINER
    SET search_path = pg_catalog, public, pg_temp
    AS $$
    SELECT EXISTS (SELECT 1 FROM payment_accounts a JOIN tenants t ON t.id = a.tenant_id
        WHERE a.tenant_id = p_tenant AND a.state = 'approved' AND t.status = 'active')
$$;
-- +goose StatementEnd
RESET ROLE;
REVOKE CREATE ON SCHEMA public FROM encomendo_online_fn;

-- store_plan reads the subscription's plan and state (to turn features off
-- while unpaid; it never returns the state), and the plan's features, of
-- the store page's own store only.
GRANT SELECT (tenant_id, state, plan_key, plan_cycle, plan_version) ON subscriptions TO encomendo_store_fn;
GRANT SELECT (key, cycle, version, features) ON billing_plans TO encomendo_store_fn;
CREATE POLICY store_fn_read ON subscriptions FOR SELECT TO encomendo_store_fn
    USING (tenant_id = current_tenant_id() AND current_is_store());

GRANT CREATE ON SCHEMA public TO encomendo_store_fn;
SET LOCAL ROLE encomendo_store_fn;

-- store_payment_settings (0042): approved only while the store is active.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION store_payment_settings()
    RETURNS TABLE (installment_cost text, approved boolean, anticipation boolean, anticipation_payer text)
    LANGUAGE plpgsql STABLE SECURITY DEFINER
    SET search_path = pg_catalog, public, pg_temp
    AS $$
BEGIN
    IF NOT current_is_store() THEN
        RAISE EXCEPTION 'store_payment_settings runs only in a store page scope' USING ERRCODE = '42501';
    END IF;
    RETURN QUERY SELECT a.installment_cost,
            a.state = 'approved' AND EXISTS (SELECT 1 FROM tenants t WHERE t.id = a.tenant_id AND t.status = 'active'),
            a.anticipation, a.anticipation_payer
        FROM payment_accounts a
        WHERE a.tenant_id = current_tenant_id();
END
$$;
-- +goose StatementEnd

-- store_open_charge (0041): false for a store that is not active, as for
-- one without an approved account.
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
    IF NOT EXISTS (SELECT 1 FROM tenants t WHERE t.id = current_tenant_id() AND t.status = 'active') THEN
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

-- store_add_charge_attempt (0042): false for a store that is not active,
-- before the rate is checked: an unpaid store's rate is no question.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION store_add_charge_attempt(p_token text, p_charge uuid, p_id uuid, p_provider_payment_id text,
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
    IF NOT EXISTS (SELECT 1 FROM tenants t WHERE t.id = current_tenant_id() AND t.status = 'active') THEN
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

-- store_plan returns the store page's own store's plan key and the
-- features in effect: the plan's (billing_plans.features), none while the
-- subscription is suspended or cancelled (ADR 0049 C13); no row for a
-- store without a subscription. The state itself never leaves the
-- function: a client must not learn of the store's bill (section 8). It
-- runs only in a store page scope. BILLING_ENABLED is the caller's (C16).
-- +goose StatementBegin
CREATE FUNCTION store_plan() RETURNS TABLE (plan_key text, features text[])
    LANGUAGE plpgsql STABLE SECURITY DEFINER
    SET search_path = pg_catalog, public, pg_temp
    AS $$
BEGIN
    IF NOT current_is_store() THEN
        RAISE EXCEPTION 'store_plan runs only in a store page scope' USING ERRCODE = '42501';
    END IF;
    RETURN QUERY SELECT s.plan_key,
            CASE WHEN s.state IN ('suspended', 'cancelled') THEN '{}'::text[] ELSE p.features END
        FROM subscriptions s
        JOIN billing_plans p ON p.key = s.plan_key AND p.cycle = s.plan_cycle AND p.version = s.plan_version
        WHERE s.tenant_id = current_tenant_id();
END
$$;
-- +goose StatementEnd
-- Granted as its owner: encomendo_owner, which does not inherit the role,
-- can't (0021).
REVOKE ALL ON FUNCTION store_plan() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION store_plan() TO encomendo_app;
RESET ROLE;
REVOKE CREATE ON SCHEMA public FROM encomendo_store_fn;

-- asaas_billing_event reads a subscription's customer, its id and its
-- Asaas subscription, and a billing payment's ids, in an empty scope only;
-- it inserts an inbox event and reads nothing of the inbox.
GRANT SELECT (tenant_id, id, asaas_customer_id, asaas_subscription_id) ON subscriptions TO encomendo_webhook_fn;
GRANT SELECT (tenant_id, id, asaas_payment_id, asaas_installment_id) ON billing_payments TO encomendo_webhook_fn;
GRANT INSERT (tenant_id, id, asaas_event_id, event_type, body) ON billing_events TO encomendo_webhook_fn;
CREATE POLICY webhook_fn_read ON subscriptions FOR SELECT TO encomendo_webhook_fn
    USING (current_tenant_id() IS NULL AND current_user_id() IS NULL AND current_client_account_id() IS NULL
        AND NOT current_is_store() AND NOT current_is_system());
CREATE POLICY webhook_fn_read ON billing_payments FOR SELECT TO encomendo_webhook_fn
    USING (current_tenant_id() IS NULL AND current_user_id() IS NULL AND current_client_account_id() IS NULL
        AND NOT current_is_store() AND NOT current_is_system());
CREATE POLICY webhook_fn_insert ON billing_events FOR INSERT TO encomendo_webhook_fn
    WITH CHECK (current_tenant_id() IS NULL AND current_user_id() IS NULL AND current_client_account_id() IS NULL
        AND NOT current_is_store() AND NOT current_is_system());

GRANT CREATE ON SCHEMA public TO encomendo_webhook_fn;
SET LOCAL ROLE encomendo_webhook_fn;
-- asaas_billing_event stores one event of the parent account's webhook in
-- the inbox of the store whose Asaas customer is p_customer, once per Asaas
-- event id. The handler checked the webhook token first, in constant time,
-- and parsed only the event's id, type and customer (ADR 0049 section 10).
-- It returns stored, duplicate (the store already has that event id) or
-- unknown, and nothing else: the caller learns no store.
--
-- Unknown is an unknown or malformed customer, and also an event that names
-- no object Encomendo made for that store. Staff set asaas_customer_id
-- once, so the mapping alone could carry another store's events; the
-- event's payment (or subscription) must also be the store's: its
-- externalReference is the subscription's id (the customer's own
-- externalReference, which Asaas copies to what the subscription makes)
-- or one of the store's billing payments, or it is the store's Asaas
-- subscription, payment or installment, ids only the system writes. Its
-- customer, when the body names one, must be p_customer. The worker still
-- reads every payment back and never trusts the body.
--
-- Bad arguments, a body over the inbox's 256 KB included, are 22023.
-- +goose StatementBegin
CREATE FUNCTION asaas_billing_event(p_customer text, p_event_id text, p_event_type text, p_body jsonb)
    RETURNS text
    LANGUAGE plpgsql VOLATILE SECURITY DEFINER
    SET search_path = pg_catalog, public, pg_temp
    AS $$
DECLARE
    sub record;
    obj jsonb;
    ref text;
BEGIN
    IF current_tenant_id() IS NOT NULL OR current_user_id() IS NOT NULL OR current_client_account_id() IS NOT NULL
        OR current_is_store() OR current_is_system() THEN
        RAISE EXCEPTION 'asaas_billing_event runs only in an empty scope' USING ERRCODE = '42501';
    END IF;
    IF p_event_id IS NULL OR char_length(p_event_id) NOT BETWEEN 1 AND 200
        OR p_event_type IS NULL OR char_length(p_event_type) NOT BETWEEN 1 AND 100
        OR p_body IS NULL OR jsonb_typeof(p_body) <> 'object' THEN
        RAISE EXCEPTION 'asaas_billing_event: bad event' USING ERRCODE = '22023';
    END IF;
    IF p_customer IS NULL OR p_customer !~ '^[A-Za-z0-9_-]{1,100}$' THEN
        RETURN 'unknown';
    END IF;
    SELECT s.tenant_id, s.id, s.asaas_subscription_id INTO sub FROM subscriptions s WHERE s.asaas_customer_id = p_customer;
    IF NOT FOUND THEN
        RETURN 'unknown';
    END IF;
    obj := CASE WHEN jsonb_typeof(p_body -> 'payment') = 'object' THEN p_body -> 'payment'
        WHEN jsonb_typeof(p_body -> 'subscription') = 'object' THEN p_body -> 'subscription' END;
    IF obj IS NULL OR (obj ? 'customer' AND obj ->> 'customer' IS DISTINCT FROM p_customer) THEN
        RETURN 'unknown';
    END IF;
    ref := obj ->> 'externalReference';
    IF (ref = sub.id::text
        OR sub.asaas_subscription_id IN (obj ->> 'subscription', obj ->> 'id')
        OR EXISTS (SELECT 1 FROM billing_payments p WHERE p.tenant_id = sub.tenant_id
            AND (p.id::text = ref OR p.asaas_payment_id = obj ->> 'id' OR p.asaas_installment_id = obj ->> 'installment')))
        IS NOT TRUE THEN
        RETURN 'unknown';
    END IF;
    -- A UUIDv7, as store_customer makes one (0021). A replay meets the
    -- unique event id; catching it, rather than ON CONFLICT, keeps the role
    -- without any SELECT on the inbox.
    BEGIN
        INSERT INTO billing_events (tenant_id, id, asaas_event_id, event_type, body)
        VALUES (sub.tenant_id,
            encode(set_bit(set_bit(overlay(uuid_send(gen_random_uuid())
                placing substring(int8send(floor(extract(epoch FROM clock_timestamp()) * 1000)::bigint) FROM 3)
                FROM 1 FOR 6), 52, 1), 53, 1), 'hex')::uuid,
            p_event_id, p_event_type, p_body);
    EXCEPTION
        WHEN unique_violation THEN
            RETURN 'duplicate';
        WHEN check_violation THEN
            RAISE EXCEPTION 'asaas_billing_event: the body is too large' USING ERRCODE = '22023';
    END;
    RETURN 'stored';
END
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION asaas_billing_event(text, text, text, jsonb) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION asaas_billing_event(text, text, text, jsonb) TO encomendo_app;
RESET ROLE;
REVOKE CREATE ON SCHEMA public FROM encomendo_webhook_fn;

-- The 0045 backfill once more, for the stores made since (C26): only those
-- without a subscription, so a replay or a store the worker already gave
-- one changes nothing. FORCE is lifted for the statement, as in 0045, and
-- the audit trigger is off for it: no one made these rows.
ALTER TABLE tenants NO FORCE ROW LEVEL SECURITY;
ALTER TABLE subscriptions NO FORCE ROW LEVEL SECURITY;
ALTER TABLE subscriptions DISABLE TRIGGER subscriptions_audit_write;
INSERT INTO subscriptions (tenant_id, id, state, plan_key, plan_cycle, plan_version)
SELECT t.id,
    encode(set_bit(set_bit(overlay(uuid_send(gen_random_uuid())
        placing substring(int8send(floor(extract(epoch FROM clock_timestamp()) * 1000)::bigint) FROM 3)
        FROM 1 FOR 6), 52, 1), 53, 1), 'hex')::uuid,
    'trialing', 'profissional', 'monthly', 1
FROM tenants t
WHERE NOT EXISTS (SELECT 1 FROM subscriptions s WHERE s.tenant_id = t.id);
ALTER TABLE subscriptions ENABLE TRIGGER subscriptions_audit_write;
ALTER TABLE subscriptions FORCE ROW LEVEL SECURITY;
ALTER TABLE tenants FORCE ROW LEVEL SECURITY;

-- +goose Down

-- encomendo_owner inherits none of the function roles, so each function
-- goes as its owner.
SET LOCAL ROLE encomendo_webhook_fn;
DROP FUNCTION asaas_billing_event(text, text, text, jsonb);
RESET ROLE;
DROP POLICY webhook_fn_insert ON billing_events;
DROP POLICY webhook_fn_read ON billing_payments;
DROP POLICY webhook_fn_read ON subscriptions;
REVOKE INSERT (tenant_id, id, asaas_event_id, event_type, body) ON billing_events FROM encomendo_webhook_fn;
REVOKE SELECT (tenant_id, id, asaas_payment_id, asaas_installment_id) ON billing_payments FROM encomendo_webhook_fn;
REVOKE SELECT (tenant_id, id, asaas_customer_id, asaas_subscription_id) ON subscriptions FROM encomendo_webhook_fn;

GRANT CREATE ON SCHEMA public TO encomendo_store_fn;
SET LOCAL ROLE encomendo_store_fn;
DROP FUNCTION store_plan();

-- 0042's body.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION store_payment_settings()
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

-- 0041's body.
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

-- 0042's body.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION store_add_charge_attempt(p_token text, p_charge uuid, p_id uuid, p_provider_payment_id text,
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
RESET ROLE;
REVOKE CREATE ON SCHEMA public FROM encomendo_store_fn;
DROP POLICY store_fn_read ON subscriptions;
REVOKE SELECT (key, cycle, version, features) ON billing_plans FROM encomendo_store_fn;
REVOKE SELECT (tenant_id, state, plan_key, plan_cycle, plan_version) ON subscriptions FROM encomendo_store_fn;

-- 0029's body.
GRANT CREATE ON SCHEMA public TO encomendo_online_fn;
SET LOCAL ROLE encomendo_online_fn;
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION store_takes_online(p_tenant uuid) RETURNS boolean
    LANGUAGE sql STABLE SECURITY DEFINER
    SET search_path = pg_catalog, public, pg_temp
    AS $$
    SELECT EXISTS (SELECT 1 FROM payment_accounts a WHERE a.tenant_id = p_tenant AND a.state = 'approved')
$$;
-- +goose StatementEnd
RESET ROLE;
REVOKE CREATE ON SCHEMA public FROM encomendo_online_fn;
DROP POLICY online_fn_read ON tenants;
REVOKE SELECT (id, status) ON tenants FROM encomendo_online_fn;
DROP POLICY online_fn_read ON orders;
REVOKE SELECT (tenant_id, client_account_id) ON orders FROM encomendo_online_fn;
