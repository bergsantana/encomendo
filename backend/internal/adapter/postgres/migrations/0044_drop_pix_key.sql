-- 0044: the manual PIX key and "Pagar ao fazer o pedido" are removed (ADR
-- 0048, choice L and section 8; the removal PR of docs/plans/asaas-only.md).
--
--   - client_orders is made again without store_pix_kind, store_pix_value
--     and store_pix_receiver. A view loses a column only by being made
--     again (as in 0040's Down): it stays encomendo_store_fn's, with the same
--     security barrier, the same row filter (the store page's own store, or
--     the client account's own orders) and the same SELECT grant to
--     encomendo_app. Nothing else depends on the view.
--   - storefronts.pix_kind, pix_value and pix_receiver are revoked
--     (encomendo_app's UPDATE, encomendo_store_fn's SELECT of 0022) and
--     dropped with their CHECKs. Nothing reads them since the web and the
--     API stopped (PR 8 and PR 9).
--   - tenant_settings.pays_at_checkout is revoked (encomendo_app's UPDATE;
--     encomendo_store_fn's SELECT went with 0043) and dropped: every store
--     page order is placed under the checkout term (0043), so it stopped
--     being a setting.
--   - audit_log keeps the old entries that name these columns (it is
--     append-only); domain/audit's catalogue keeps their labels to explain
--     them.
--
-- Down adds the columns back empty, nullable, with their CHECKs and grants,
-- and the view as 0040 made it: the key and the choice themselves are not
-- restored. The columns come back before anything grants on them, because
-- 0043's Down grants SELECT (pays_at_checkout) to encomendo_store_fn next.
--
-- No new table, role or permission.

-- +goose Up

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
GRANT SELECT ON client_orders TO encomendo_app;
RESET ROLE;
REVOKE CREATE ON SCHEMA public FROM encomendo_store_fn;

REVOKE SELECT (pix_kind, pix_value, pix_receiver) ON storefronts FROM encomendo_store_fn;
REVOKE UPDATE (pix_kind, pix_value, pix_receiver) ON storefronts FROM encomendo_app;
ALTER TABLE storefronts
    DROP COLUMN pix_receiver,
    DROP COLUMN pix_value,
    DROP COLUMN pix_kind;

REVOKE UPDATE (pays_at_checkout) ON tenant_settings FROM encomendo_app;
ALTER TABLE tenant_settings DROP COLUMN pays_at_checkout;

-- +goose Down

-- The columns first, empty: 0043's Down grants on pays_at_checkout.
ALTER TABLE tenant_settings ADD COLUMN pays_at_checkout boolean;
GRANT UPDATE (pays_at_checkout) ON tenant_settings TO encomendo_app;

-- 0020's columns and CHECKs, under the names Postgres gave them there.
ALTER TABLE storefronts
    ADD COLUMN pix_kind text
        CONSTRAINT storefronts_pix_kind_check CHECK (pix_kind IN ('cpf', 'cnpj', 'email', 'phone', 'random')),
    ADD COLUMN pix_value text
        CONSTRAINT storefronts_pix_value_check CHECK (char_length(pix_value) BETWEEN 1 AND 77),
    ADD COLUMN pix_receiver text
        CONSTRAINT storefronts_pix_receiver_check CHECK (char_length(pix_receiver) BETWEEN 1 AND 60),
    ADD CONSTRAINT storefronts_check2 CHECK ((pix_kind IS NULL) = (pix_value IS NULL)),
    ADD CONSTRAINT storefronts_check3 CHECK (pix_receiver IS NULL OR pix_kind IS NOT NULL);
GRANT UPDATE (pix_kind, pix_value, pix_receiver) ON storefronts TO encomendo_app;
GRANT SELECT (pix_kind, pix_value, pix_receiver) ON storefronts TO encomendo_store_fn;

-- 0040's view.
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
       coalesce(o.handover = 'delivery' AND o.shipping_source = 'melhor_envio', false) AS ships_by_carrier,
       o.checkout_state, o.checkout_expires_at, o.checkout_late_payment
FROM orders o
JOIN tenants t ON t.id = o.tenant_id
LEFT JOIN storefronts s ON s.tenant_id = o.tenant_id
LEFT JOIN tenant_settings ts ON ts.tenant_id = o.tenant_id
WHERE (current_is_store() AND o.tenant_id = current_tenant_id())
   OR (current_tenant_id() IS NULL AND current_client_account_id() IS NOT NULL
       AND o.client_account_id = current_client_account_id());
GRANT SELECT ON client_orders TO encomendo_app;
RESET ROLE;
REVOKE CREATE ON SCHEMA public FROM encomendo_store_fn;
