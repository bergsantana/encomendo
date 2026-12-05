-- 0043: store page orders are paid only through Asaas (ADR 0048, the switch;
-- section 8 and choices A, B, C and I).
--
--   - payments: the staff INSERT policy (0029) also refuses a row whose
--     order is a store page order, origin 'store' (choice A: no column of its
--     own, so the orders placed before this are covered without a backfill).
--     A staff member records no payment by hand on such an order, even with
--     raw SQL; the app answers 409 online_payment_only before it gets here.
--     The policy's subquery runs as the writer (encomendo_app) under orders'
--     RLS, which lets staff read every order of their store; payments'
--     composite foreign key keeps the order in the same store. The system
--     scope's policy (system_insert, the worker's Asaas payments) and the
--     staff UPDATE policy (the void of an old payment by hand, choice B) are
--     not touched.
--   - store_order_checkout_check (0040, 0041) is replaced: every new store
--     page order must be placed under the checkout term, awaiting, with its
--     deadline 24 hours after its creation, while the store's Asaas account
--     is approved (store_takes_online), read under the account's shared
--     lock (ADR 0047) so an unlink either counts the order or refuses it at
--     commit. "Pagar ao fazer o pedido" is no longer read: it stopped being
--     a setting (ADR 0048 section 2). The minimum of R$ 5,00 stays as it
--     was. A staff insert (the scope is not the store page's) is still not
--     its business.
--   - A void is final (payments_void_final): once voided_at is set, the
--     void columns never change again, so no staff member can un-void an
--     old payment by hand on a store page order and make it count again
--     through the void columns staff may update (0013), which would be the
--     payment by hand the policy above refuses (security review of this
--     migration). Domain rule already: a voided payment is never restored.
--   - encomendo_store_fn no longer reads tenant_settings.pays_at_checkout;
--     the column itself is dropped by 0044.
--
-- No new table, role or permission.

-- +goose Up

-- +goose StatementBegin
CREATE FUNCTION payments_void_final() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path = pg_catalog, public, pg_temp
    AS $$
BEGIN
    IF OLD.voided_at IS NOT NULL AND (NEW.voided_at, NEW.voided_by, NEW.void_reason)
        IS DISTINCT FROM (OLD.voided_at, OLD.voided_by, OLD.void_reason) THEN
        RAISE EXCEPTION 'payment %: a void is final', NEW.id USING ERRCODE = '23514';
    END IF;
    RETURN NEW;
END
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION payments_void_final() FROM PUBLIC;
CREATE TRIGGER payments_void_final BEFORE UPDATE OF voided_at, voided_by, void_reason ON payments
    FOR EACH ROW EXECUTE FUNCTION payments_void_final();

DROP POLICY staff_insert ON payments;
CREATE POLICY staff_insert ON payments FOR INSERT
    WITH CHECK (tenant_id = current_tenant_id() AND current_user_id() IS NOT NULL AND charge_attempt_id IS NULL
        AND NOT EXISTS (SELECT 1 FROM orders o
            WHERE o.tenant_id = payments.tenant_id AND o.id = payments.order_id AND o.origin = 'store'));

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
    SELECT x.subtotal_cents, x.checkout_state, x.checkout_expires_at, x.created_at INTO o
    FROM orders x
    WHERE x.tenant_id = current_tenant_id() AND x.id = NEW.id AND x.origin = 'store';
    IF NOT FOUND THEN
        RETURN NULL;
    END IF;
    IF o.subtotal_cents < 500 THEN
        RAISE EXCEPTION 'store order %: below the minimum order', NEW.id USING ERRCODE = '23514';
    END IF;
    IF o.checkout_state IS DISTINCT FROM 'awaiting' THEN
        RAISE EXCEPTION 'store order %: placed without the checkout term', NEW.id USING ERRCODE = '23514';
    END IF;
    PERFORM pg_advisory_xact_lock_shared(payment_account_lock_key(current_tenant_id()));
    IF NOT store_takes_online(current_tenant_id()) THEN
        RAISE EXCEPTION 'store order %: the store does not take online payments', NEW.id USING ERRCODE = '23514';
    END IF;
    IF o.checkout_expires_at <> o.created_at + interval '24 hours' THEN
        RAISE EXCEPTION 'store order %: a checkout term the store does not offer', NEW.id USING ERRCODE = '23514';
    END IF;
    RETURN NULL;
END
$$;
-- +goose StatementEnd

RESET ROLE;
REVOKE CREATE ON SCHEMA public FROM encomendo_store_fn;
REVOKE SELECT (pays_at_checkout) ON tenant_settings FROM encomendo_store_fn;

-- +goose Down

GRANT SELECT (pays_at_checkout) ON tenant_settings TO encomendo_store_fn;
GRANT CREATE ON SCHEMA public TO encomendo_store_fn;
SET LOCAL ROLE encomendo_store_fn;

-- 0041's body.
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

-- 0029's policy.
DROP POLICY staff_insert ON payments;
CREATE POLICY staff_insert ON payments FOR INSERT
    WITH CHECK (tenant_id = current_tenant_id() AND current_user_id() IS NOT NULL AND charge_attempt_id IS NULL);

DROP TRIGGER payments_void_final ON payments;
DROP FUNCTION payments_void_final();
