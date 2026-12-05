-- 0040: "Pagar ao fazer o pedido" and the store page's minimum order (ADR
-- 0046).
--
--   - tenant_settings.pays_at_checkout is the store's option, nullable: null
--     means the store never chose (answer 4: nothing changes for an existing
--     store), which is what the suggestion reads.
--   - orders.checkout_state and checkout_expires_at are the term of a store
--     page order placed under the option (order.Checkout): both or neither,
--     store page orders only. expires_at is written once (no UPDATE grant);
--     the state moves only forward (orders_checkout_forward). An expired
--     term belongs to a cancelled order.
--   - orders.checkout_late_payment is what became of a payment Asaas
--     confirmed after the system's cancel (ADR 0046 section 4): refunding,
--     refunded, or to_refund when Asaas refused the automatic refund. It
--     sits on the order, not the attempt, so the client views (client_orders)
--     read it without reading any charge table; decided during the build.
--   - The store page's insert takes the state awaiting only (tenant_insert),
--     and store_order_checkout_check holds the rest at commit, like the
--     sinal's store_order_deposit_check (0029): a store page order may be
--     awaiting only while the store's option is on and its Asaas account
--     approved (store_takes_online), its deadline is its creation + 24 hours,
--     and its items reach the minimum of R$ 5,00 whether or not it is
--     awaiting (answer 6). The other direction, an order placed without the
--     term while the option is active, is the app's to decide: the database
--     cannot see ASAAS_ENABLED, under which the option is paused.
--   - The worker finds the stores with unpaid orders past their deadline as
--     encomendo_platform (the stores' loop, when Asaas is off or the account
--     no longer approved), which reads those columns only. Its partial index
--     starts with the deadline, not the tenant, because that list crosses
--     every store.
--   - charge_log gains the attempt a system refund names (the automatic
--     refund of a late payment): a refund_requested with no author must name
--     its attempt, so the worker asks Asaas once per attempt.
--   - client_orders gains the three checkout columns, last.
--
-- No new table and no new policy for encomendo_app: the system scope
-- already updates orders (0029's system_update).

-- +goose Up

ALTER TABLE tenant_settings ADD COLUMN pays_at_checkout boolean;
GRANT UPDATE (pays_at_checkout) ON tenant_settings TO encomendo_app;

ALTER TABLE orders
    ADD COLUMN checkout_state text CHECK (checkout_state IN ('awaiting', 'paid', 'released', 'expired')),
    ADD COLUMN checkout_expires_at timestamptz,
    ADD COLUMN checkout_late_payment text CHECK (checkout_late_payment IN ('refunding', 'refunded', 'to_refund')),
    ADD CONSTRAINT orders_checkout_whole CHECK ((checkout_state IS NULL) = (checkout_expires_at IS NULL)),
    ADD CONSTRAINT orders_checkout_store CHECK (checkout_state IS NULL OR origin = 'store'),
    ADD CONSTRAINT orders_checkout_expired CHECK (checkout_state IS DISTINCT FROM 'expired' OR cancelled_at IS NOT NULL),
    ADD CONSTRAINT orders_checkout_late CHECK (checkout_late_payment IS NULL OR checkout_state = 'expired'),
    -- Nothing starts before the payment: an order awaiting it is never
    -- released, and "Liberar sem o pagamento" names who released it.
    ADD CONSTRAINT orders_checkout_unreleased CHECK (checkout_state IS DISTINCT FROM 'awaiting' OR release_date IS NULL),
    ADD CONSTRAINT orders_checkout_released_by CHECK (checkout_state IS DISTINCT FROM 'released' OR released_by IS NOT NULL);
GRANT INSERT (checkout_state, checkout_expires_at) ON orders TO encomendo_app;
GRANT UPDATE (checkout_state, checkout_late_payment) ON orders TO encomendo_app;

-- The term moves only forward: awaiting to paid, released or expired, once;
-- a late payment never leaves refunded. expires_at has no UPDATE grant.
-- +goose StatementBegin
CREATE FUNCTION orders_checkout_forward() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path = pg_catalog, public, pg_temp
    AS $$
BEGIN
    IF NEW.checkout_state IS DISTINCT FROM OLD.checkout_state
        AND (OLD.checkout_state IS DISTINCT FROM 'awaiting' OR NEW.checkout_state IS NULL) THEN
        RAISE EXCEPTION 'order %: the checkout term moves only forward', NEW.id USING ERRCODE = '23514';
    END IF;
    IF NEW.checkout_late_payment IS DISTINCT FROM OLD.checkout_late_payment
        AND (OLD.checkout_late_payment = 'refunded' OR NEW.checkout_late_payment IS NULL) THEN
        RAISE EXCEPTION 'order %: a late payment refunded stays refunded', NEW.id USING ERRCODE = '23514';
    END IF;
    RETURN NEW;
END
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION orders_checkout_forward() FROM PUBLIC;
CREATE TRIGGER orders_checkout_forward BEFORE UPDATE OF checkout_state, checkout_late_payment ON orders
    FOR EACH ROW EXECUTE FUNCTION orders_checkout_forward();

-- The worker's list of unpaid orders past their deadline, across stores.
CREATE INDEX orders_checkout_awaiting_idx ON orders (checkout_expires_at)
    WHERE checkout_state = 'awaiting' AND cancelled_at IS NULL;
GRANT SELECT (tenant_id, checkout_state, checkout_expires_at, cancelled_at) ON orders TO encomendo_platform;
CREATE POLICY platform_list ON orders FOR SELECT TO encomendo_platform USING (true);

-- The store page inserts the term only as awaiting. Everything else as in
-- 0030.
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
            AND (checkout_state IS NULL OR checkout_state = 'awaiting')
            AND store_first_deposit_status(workflow_id, workflow_version, status_key)
            AND EXISTS (SELECT 1 FROM tenant_settings s WHERE s.tenant_id = orders.tenant_id
                AND s.status_workflow_id = orders.workflow_id AND s.status_workflow_version = orders.workflow_version
                AND (orders.deposit_percent = 0 OR (s.asks_deposit AND s.deposit_percent = orders.deposit_percent)))
            AND number = (SELECT c.last_number FROM order_counters c WHERE c.tenant_id = orders.tenant_id))));

-- store_order_checkout_check is the database's own check of a store page
-- order's minimum and checkout term, at commit (ADR 0046 sections 2 and
-- 3): the items' total (the store page has no discount, and the frete is
-- left out) reaches 500 cents, order.MinStoreOrderCents; and a term, which
-- the policy above lets in only as awaiting, needs the store's option on and
-- its account approved, with the deadline 24 hours after the order's
-- creation. Staff orders are not its business.
-- +goose StatementBegin
CREATE FUNCTION store_order_checkout_check() RETURNS trigger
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
CREATE CONSTRAINT TRIGGER orders_store_checkout AFTER INSERT ON orders
    DEFERRABLE INITIALLY DEFERRED FOR EACH ROW WHEN (NEW.origin = 'store')
    EXECUTE FUNCTION store_order_checkout_check();

-- What encomendo_store_fn reads for the check and the client view.
GRANT SELECT (checkout_state, checkout_expires_at, checkout_late_payment) ON orders TO encomendo_store_fn;
GRANT SELECT (pays_at_checkout) ON tenant_settings TO encomendo_store_fn;
REVOKE ALL ON FUNCTION store_order_checkout_check() FROM PUBLIC;
GRANT CREATE ON SCHEMA public TO encomendo_store_fn;
ALTER FUNCTION store_order_checkout_check() OWNER TO encomendo_store_fn;
SET LOCAL ROLE encomendo_store_fn;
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
       o.shipping_carrier_name, o.shipping_service_name, o.shipping_days,
       coalesce(o.handover = 'delivery' AND o.shipping_source = 'melhor_envio', false) AS ships_by_carrier,
       o.checkout_state, o.checkout_expires_at, o.checkout_late_payment
FROM orders o
JOIN tenants t ON t.id = o.tenant_id
LEFT JOIN storefronts s ON s.tenant_id = o.tenant_id
LEFT JOIN tenant_settings ts ON ts.tenant_id = o.tenant_id
WHERE (current_is_store() AND o.tenant_id = current_tenant_id())
   OR (current_tenant_id() IS NULL AND current_client_account_id() IS NOT NULL
       AND o.client_account_id = current_client_account_id());
RESET ROLE;
REVOKE CREATE ON SCHEMA public FROM encomendo_store_fn;

-- A refund the system asks names its attempt; one a person asks has an
-- author (0029's rule, kept for them).
ALTER TABLE charge_log ADD COLUMN attempt_id uuid;
ALTER TABLE charge_log ADD CONSTRAINT charge_log_attempt_fk
    FOREIGN KEY (tenant_id, attempt_id) REFERENCES charge_attempts (tenant_id, id) ON DELETE CASCADE;
ALTER TABLE charge_log DROP CONSTRAINT charge_log_check1;
ALTER TABLE charge_log ADD CONSTRAINT charge_log_author
    CHECK (kind = 'cancelled' OR by_user IS NOT NULL OR attempt_id IS NOT NULL);
ALTER TABLE charge_log ADD CONSTRAINT charge_log_attempt_refund
    CHECK (attempt_id IS NULL OR kind = 'refund_requested');
-- The system asks the refund of a late payment once per attempt.
CREATE UNIQUE INDEX charge_log_one_system_refund_idx ON charge_log (tenant_id, attempt_id)
    WHERE by_user IS NULL AND kind = 'refund_requested';

-- +goose Down
ALTER TABLE charge_log NO FORCE ROW LEVEL SECURITY;
DELETE FROM charge_log WHERE attempt_id IS NOT NULL AND by_user IS NULL;
ALTER TABLE charge_log FORCE ROW LEVEL SECURITY;
DROP INDEX charge_log_one_system_refund_idx;
ALTER TABLE charge_log DROP CONSTRAINT charge_log_attempt_refund;
ALTER TABLE charge_log DROP CONSTRAINT charge_log_author;
ALTER TABLE charge_log ADD CONSTRAINT charge_log_check1 CHECK (kind = 'cancelled' OR by_user IS NOT NULL);
ALTER TABLE charge_log DROP CONSTRAINT charge_log_attempt_fk;
ALTER TABLE charge_log DROP COLUMN attempt_id;

-- A view loses a column only by being made again, as in 0033's Down.
DROP TRIGGER orders_store_checkout ON orders;
GRANT CREATE ON SCHEMA public TO encomendo_store_fn;
SET LOCAL ROLE encomendo_store_fn;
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
       store_takes_online(o.tenant_id) AS store_pays_online,
       o.shipping_carrier_name, o.shipping_service_name, o.shipping_days,
       coalesce(o.handover = 'delivery' AND o.shipping_source = 'melhor_envio', false) AS ships_by_carrier
FROM orders o
JOIN tenants t ON t.id = o.tenant_id
LEFT JOIN storefronts s ON s.tenant_id = o.tenant_id
LEFT JOIN tenant_settings ts ON ts.tenant_id = o.tenant_id
WHERE (current_is_store() AND o.tenant_id = current_tenant_id())
   OR (current_tenant_id() IS NULL AND current_client_account_id() IS NOT NULL
       AND o.client_account_id = current_client_account_id());
GRANT SELECT ON client_orders TO encomendo_app;
DROP FUNCTION store_order_checkout_check();
RESET ROLE;
REVOKE CREATE ON SCHEMA public FROM encomendo_store_fn;
REVOKE SELECT (pays_at_checkout) ON tenant_settings FROM encomendo_store_fn;
REVOKE SELECT (checkout_state, checkout_expires_at, checkout_late_payment) ON orders FROM encomendo_store_fn;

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

DROP POLICY platform_list ON orders;
REVOKE SELECT (tenant_id, checkout_state, checkout_expires_at, cancelled_at) ON orders FROM encomendo_platform;
DROP INDEX orders_checkout_awaiting_idx;
DROP TRIGGER orders_checkout_forward ON orders;
DROP FUNCTION orders_checkout_forward();
REVOKE UPDATE (checkout_state, checkout_late_payment) ON orders FROM encomendo_app;
REVOKE INSERT (checkout_state, checkout_expires_at) ON orders FROM encomendo_app;
ALTER TABLE orders
    DROP CONSTRAINT orders_checkout_released_by,
    DROP CONSTRAINT orders_checkout_unreleased,
    DROP CONSTRAINT orders_checkout_late,
    DROP CONSTRAINT orders_checkout_expired,
    DROP CONSTRAINT orders_checkout_store,
    DROP CONSTRAINT orders_checkout_whole,
    DROP COLUMN checkout_late_payment,
    DROP COLUMN checkout_expires_at,
    DROP COLUMN checkout_state;

REVOKE UPDATE (pays_at_checkout) ON tenant_settings FROM encomendo_app;
ALTER TABLE tenant_settings DROP COLUMN pays_at_checkout;
