-- Milestone 7: two narrowings of 0021's store page scope, found while
-- building its repositories (step 7.11; ADR 0033; docs/plans/
-- m7-code-design.md section 2.2, Amendments).
--
--   - A store page order takes the days a staff order of the same lines
--     takes: a kit's own assembly days and safety margin when it has them,
--     else the store's (app/order newBaseline). 0021 pinned both to
--     tenant_settings, which refused every store page kit with days of its
--     own; they are now held only by the columns' CHECKs (0 to 60), as for
--     a staff order. The deposit percent, the workflow and the number stay
--     pinned: the client sends no terms.
--   - The store page reads and writes only its own idempotency keys. It
--     namespaces them (app/order storeKey: "s:" and the SHA-256 of the
--     client's key, unpadded base64url), so a store page scope, which
--     anyone on the internet gets for any store, can no longer read the
--     staff's keys of that store (security review of 7.5, hand-off).
--   - client_orders carries the store's PIX key and WhatsApp number, for
--     Minhas encomendas (step 7.9 hand-off).

-- +goose Up
DROP POLICY tenant_insert ON orders;
CREATE POLICY tenant_insert ON orders FOR INSERT
    WITH CHECK (tenant_id = current_tenant_id() AND (current_user_id() IS NOT NULL
        OR (current_is_store() AND origin = 'store' AND created_by IS NULL AND client_account_id IS NULL
            AND release_date IS NULL AND released_by IS NULL AND deposit_confirmed_cents IS NULL
            AND freight_cents = 0 AND discount_cents = 0 AND cancelled_at IS NULL AND handed_over_at IS NULL
            AND NOT promise_changed_by_hand AND version = 1
            AND store_first_deposit_status(workflow_id, workflow_version, status_key)
            -- The client sends no terms: the store's workflow and deposit,
            -- and the number this transaction took from the counter. The
            -- days are the lines' (a kit's own) or the store's, bounded by
            -- the columns' CHECKs.
            AND EXISTS (SELECT 1 FROM tenant_settings s WHERE s.tenant_id = orders.tenant_id
                AND s.status_workflow_id = orders.workflow_id AND s.status_workflow_version = orders.workflow_version
                AND s.deposit_percent = orders.deposit_percent)
            AND number = (SELECT c.last_number FROM order_counters c WHERE c.tenant_id = orders.tenant_id))));

-- CASE, so the pattern is read only in a store page scope; every other
-- scope keeps the keys as 0014 made them.
CREATE POLICY store_own_keys ON idempotency_keys AS RESTRICTIVE FOR ALL TO encomendo_app
    USING (CASE WHEN current_is_store() THEN key ~ '^s:[A-Za-z0-9_-]{43}$' ELSE true END)
    WITH CHECK (CASE WHEN current_is_store() THEN key ~ '^s:[A-Za-z0-9_-]{43}$' ELSE true END);

-- Minhas encomendas answers as the tracking page does (openapi
-- getClientOrder, StoreTracking): the store's PIX key while the sinal is
-- due, and its WhatsApp number for "Falar com a loja". A client scope reads
-- neither table, so client_orders carries them, for the account's own
-- orders only (its row filter is unchanged). This opens nothing new: anyone
-- who places an order is shown the PIX key and its receiver (ADR 0033), and
-- the number is the store's public WhatsApp. encomendo_store_fn, the view's
-- owner, gets the columns and a client-scope read of tenant_settings
-- bounded, as storefronts' is, by an order of the account in the store.
GRANT SELECT (pix_kind, pix_value, pix_receiver) ON storefronts TO encomendo_store_fn;
GRANT SELECT (whatsapp_phone) ON tenant_settings TO encomendo_store_fn;
CREATE POLICY store_fn_client_read ON tenant_settings FOR SELECT TO encomendo_store_fn
    USING (current_tenant_id() IS NULL AND current_client_account_id() IS NOT NULL AND EXISTS (
        SELECT 1 FROM orders o WHERE o.tenant_id = tenant_settings.tenant_id
          AND o.client_account_id = current_client_account_id()));

-- The view is encomendo_store_fn's, which encomendo_owner does not inherit:
-- it is replaced as that role, with CREATE on the schema for the statement
-- only (as 0021 handed it over). New columns go last, so the replace keeps
-- every existing one.
GRANT CREATE ON SCHEMA public TO encomendo_store_fn;
SET LOCAL ROLE encomendo_store_fn;
CREATE OR REPLACE VIEW client_orders WITH (security_barrier = true) AS
SELECT o.id, o.tenant_id, o.number, o.origin, o.workflow_id, o.workflow_version, o.status_key,
       o.cancelled_at IS NOT NULL AS cancelled, o.delivery_date, o.handover, o.currency,
       o.subtotal_cents, o.freight_cents, o.discount_cents, o.deposit_percent, o.deposit_confirmed_cents,
       o.client_account_id IS NOT NULL AS linked, o.created_at,
       t.name AS store_name, t.slug AS store_slug, s.logo_key AS store_logo_key,
       s.info ->> 'pickupAddress' AS store_pickup_address,
       s.pix_kind AS store_pix_kind, s.pix_value AS store_pix_value, s.pix_receiver AS store_pix_receiver,
       ts.whatsapp_phone AS store_whatsapp_phone
FROM orders o
JOIN tenants t ON t.id = o.tenant_id
LEFT JOIN storefronts s ON s.tenant_id = o.tenant_id
LEFT JOIN tenant_settings ts ON ts.tenant_id = o.tenant_id
WHERE (current_is_store() AND o.tenant_id = current_tenant_id())
   OR (current_tenant_id() IS NULL AND current_client_account_id() IS NOT NULL
       AND o.client_account_id = current_client_account_id());
RESET ROLE;
REVOKE CREATE ON SCHEMA public FROM encomendo_store_fn;

-- +goose Down
-- A view loses columns only by being made again: as its owner, with the
-- grant 0021 gave encomendo_app.
GRANT CREATE ON SCHEMA public TO encomendo_store_fn;
SET LOCAL ROLE encomendo_store_fn;
DROP VIEW client_orders;
CREATE VIEW client_orders WITH (security_barrier = true) AS
SELECT o.id, o.tenant_id, o.number, o.origin, o.workflow_id, o.workflow_version, o.status_key,
       o.cancelled_at IS NOT NULL AS cancelled, o.delivery_date, o.handover, o.currency,
       o.subtotal_cents, o.freight_cents, o.discount_cents, o.deposit_percent, o.deposit_confirmed_cents,
       o.client_account_id IS NOT NULL AS linked, o.created_at,
       t.name AS store_name, t.slug AS store_slug, s.logo_key AS store_logo_key,
       s.info ->> 'pickupAddress' AS store_pickup_address
FROM orders o
JOIN tenants t ON t.id = o.tenant_id
LEFT JOIN storefronts s ON s.tenant_id = o.tenant_id
WHERE (current_is_store() AND o.tenant_id = current_tenant_id())
   OR (current_tenant_id() IS NULL AND current_client_account_id() IS NOT NULL
       AND o.client_account_id = current_client_account_id());
GRANT SELECT ON client_orders TO encomendo_app;
RESET ROLE;
REVOKE CREATE ON SCHEMA public FROM encomendo_store_fn;
DROP POLICY store_fn_client_read ON tenant_settings;
REVOKE SELECT (whatsapp_phone) ON tenant_settings FROM encomendo_store_fn;
REVOKE SELECT (pix_kind, pix_value, pix_receiver) ON storefronts FROM encomendo_store_fn;

DROP POLICY store_own_keys ON idempotency_keys;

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
                AND s.deposit_percent = orders.deposit_percent AND s.assembly_days = orders.assembly_days
                AND s.safety_margin_days = orders.safety_margin_days)
            AND number = (SELECT c.last_number FROM order_counters c WHERE c.tenant_id = orders.tenant_id))));
