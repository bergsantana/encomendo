-- 0033: "Enviado", the shipped phase (ADR 0041).
--
-- A carrier order (a delivery whose frete is a Melhor Envio option) is
-- "Entregue" only once the tracking says delivered; between Pronto and
-- Entregue it is "Enviado", phase shipped. Rules hang on the phase (rule 9):
-- the status word is data.
--   - workflow_statuses.phase takes shipped, ranked between ready and
--     handed_over (domain/workflow). It is optional in a list.
--   - Each launch preset gets version 2, version 1 with "Enviado" (key
--     shipped, phase shipped) right before its handed_over status. A
--     published version never changes (0003): the old rows stay, and every
--     order keeps the version it was made with (ADR 0004). Version 2 of the
--     default preset takes the default flag, as 0003 says it must.
--   - Every store on version 1 of a preset moves to its version 2, so new
--     orders take "Enviado". The move is a platform upgrade, not a store's
--     choice: it bypasses RLS for this one statement (the table's owner,
--     NO FORCE) and leaves no audit entry, so Atividade does not show a
--     change nobody in the store made.
--   - orders.carrier_delivered_at: when the tracking said delivered while
--     the order could not be handed over (usually its balance), for Hoje.
--     Like carrier_posted_at, an update writes it and no insert may.
--   - order_status_history takes the kind carrier_delivered, a system entry.
--     A system move's carrier event (posted or delivered) and a hand-over by
--     hand without tracking ("withoutTracking") are fields of the detail
--     jsonb, as every other field of an entry (0029).
--   - client_orders gains, last, ships_by_carrier, so the client's steps
--     show "Enviado" only for an order that passes through it. Whether the
--     frete is a carrier's is no internal data (the carrier's name is shown
--     already; rule 7).
--
-- No store function or policy lists the phases a shipped order is in:
-- store_first_deposit_status reads awaiting_deposit only, client_order_items
-- draft and awaiting_deposit only, and orders' policies read no phase.

-- +goose Up
ALTER TABLE workflow_statuses DROP CONSTRAINT workflow_statuses_phase_check;
ALTER TABLE workflow_statuses ADD CONSTRAINT workflow_statuses_phase_check CHECK (phase IN
    ('draft', 'awaiting_deposit', 'confirmed', 'sourcing', 'assembling', 'ready', 'shipped', 'handed_over'));

INSERT INTO status_workflows (id, version, key, name, is_default) VALUES
    ('01a20ada-2c00-7000-8000-000000000001', 2, 'encomenda_montagem', 'Encomenda com montagem', false),
    ('01a20ada-2c00-7000-8000-000000000002', 2, 'orcamento_primeiro', 'Orçamento primeiro', false),
    ('01a20ada-2c00-7000-8000-000000000003', 2, 'producao_propria', 'Produção própria', false),
    ('01a20ada-2c00-7000-8000-000000000004', 2, 'pronta_entrega', 'Pronta entrega', false);

INSERT INTO workflow_statuses (workflow_id, workflow_version, position, key, label, client_label, phase) VALUES
    ('01a20ada-2c00-7000-8000-000000000001', 2, 1, 'draft', 'Rascunho', 'Pedido recebido', 'draft'),
    ('01a20ada-2c00-7000-8000-000000000001', 2, 2, 'awaiting_deposit', 'Aguardando sinal', 'Aguardando o sinal', 'awaiting_deposit'),
    ('01a20ada-2c00-7000-8000-000000000001', 2, 3, 'purchasing', 'Compras', 'Pedido confirmado', 'sourcing'),
    ('01a20ada-2c00-7000-8000-000000000001', 2, 4, 'items_arriving', 'Itens chegando', 'Itens a caminho', 'sourcing'),
    ('01a20ada-2c00-7000-8000-000000000001', 2, 5, 'assembling', 'Em montagem', 'Em montagem', 'assembling'),
    ('01a20ada-2c00-7000-8000-000000000001', 2, 6, 'ready', 'Pronto', 'Pronto', 'ready'),
    ('01a20ada-2c00-7000-8000-000000000001', 2, 7, 'shipped', 'Enviado', 'Enviado', 'shipped'),
    ('01a20ada-2c00-7000-8000-000000000001', 2, 8, 'delivered', 'Entregue', 'Entregue', 'handed_over'),

    ('01a20ada-2c00-7000-8000-000000000002', 2, 1, 'quote', 'Orçamento', 'Orçamento', 'draft'),
    ('01a20ada-2c00-7000-8000-000000000002', 2, 2, 'awaiting_deposit', 'Aguardando sinal', 'Aguardando o sinal', 'awaiting_deposit'),
    ('01a20ada-2c00-7000-8000-000000000002', 2, 3, 'approved', 'Aprovado', 'Pedido aprovado', 'confirmed'),
    ('01a20ada-2c00-7000-8000-000000000002', 2, 4, 'preparing', 'Em preparação', 'Em preparação', 'sourcing'),
    ('01a20ada-2c00-7000-8000-000000000002', 2, 5, 'ready', 'Pronto', 'Pronto', 'ready'),
    ('01a20ada-2c00-7000-8000-000000000002', 2, 6, 'shipped', 'Enviado', 'Enviado', 'shipped'),
    ('01a20ada-2c00-7000-8000-000000000002', 2, 7, 'delivered', 'Entregue', 'Entregue', 'handed_over'),

    ('01a20ada-2c00-7000-8000-000000000003', 2, 1, 'draft', 'Rascunho', 'Pedido recebido', 'draft'),
    ('01a20ada-2c00-7000-8000-000000000003', 2, 2, 'awaiting_deposit', 'Aguardando sinal', 'Aguardando o sinal', 'awaiting_deposit'),
    ('01a20ada-2c00-7000-8000-000000000003', 2, 3, 'queued', 'Na fila', 'Na fila de produção', 'sourcing'),
    ('01a20ada-2c00-7000-8000-000000000003', 2, 4, 'in_production', 'Em produção', 'Em produção', 'sourcing'),
    ('01a20ada-2c00-7000-8000-000000000003', 2, 5, 'finishing', 'Acabamento', 'Acabamento', 'assembling'),
    ('01a20ada-2c00-7000-8000-000000000003', 2, 6, 'ready', 'Pronto', 'Pronto', 'ready'),
    ('01a20ada-2c00-7000-8000-000000000003', 2, 7, 'shipped', 'Enviado', 'Enviado', 'shipped'),
    ('01a20ada-2c00-7000-8000-000000000003', 2, 8, 'delivered', 'Entregue', 'Entregue', 'handed_over'),

    ('01a20ada-2c00-7000-8000-000000000004', 2, 1, 'draft', 'Rascunho', 'Pedido recebido', 'draft'),
    ('01a20ada-2c00-7000-8000-000000000004', 2, 2, 'awaiting_deposit', 'Aguardando sinal', 'Aguardando o sinal', 'awaiting_deposit'),
    ('01a20ada-2c00-7000-8000-000000000004', 2, 3, 'picking', 'Separando', 'Separando seu pedido', 'sourcing'),
    ('01a20ada-2c00-7000-8000-000000000004', 2, 4, 'ready_for_pickup', 'Pronto para retirada', 'Pronto para retirada', 'ready'),
    ('01a20ada-2c00-7000-8000-000000000004', 2, 5, 'shipped', 'Enviado', 'Enviado', 'shipped'),
    ('01a20ada-2c00-7000-8000-000000000004', 2, 6, 'picked_up', 'Retirado', 'Retirado', 'handed_over');

-- Two statements: the partial unique index allows one default at a time.
UPDATE status_workflows SET is_default = false WHERE id = '01a20ada-2c00-7000-8000-000000000001' AND version = 1;
UPDATE status_workflows SET is_default = true WHERE id = '01a20ada-2c00-7000-8000-000000000001' AND version = 2;

-- Every store on a preset's version 1 takes its version 2.
ALTER TABLE tenant_settings NO FORCE ROW LEVEL SECURITY;
ALTER TABLE tenant_settings DISABLE TRIGGER tenant_settings_audit;
UPDATE tenant_settings SET status_workflow_version = 2
WHERE status_workflow_version = 1 AND status_workflow_id IN ('01a20ada-2c00-7000-8000-000000000001',
    '01a20ada-2c00-7000-8000-000000000002', '01a20ada-2c00-7000-8000-000000000003', '01a20ada-2c00-7000-8000-000000000004');
ALTER TABLE tenant_settings ENABLE TRIGGER tenant_settings_audit;
ALTER TABLE tenant_settings FORCE ROW LEVEL SECURITY;

ALTER TABLE orders ADD COLUMN carrier_delivered_at timestamptz;
GRANT UPDATE (carrier_delivered_at) ON orders TO encomendo_app;

ALTER TABLE order_status_history DROP CONSTRAINT order_status_history_kind_check;
ALTER TABLE order_status_history ADD CONSTRAINT order_status_history_kind_check
    CHECK (kind IN ('created', 'status', 'item', 'backup_supplier', 'payment', 'payment_voided', 'released',
        'date', 'changed', 'tracking_link', 'cancelled', 'promised_date', 'stock_reserved', 'out_of_stock',
        'stock_defect', 'production_stage', 'alert', 'client_linked', 'client_unlinked', 'client_deleted',
        'released_no_deposit', 'payment_refunded', 'tracking_code', 'carrier_posted', 'carrier_delivered'));
ALTER TABLE order_status_history DROP CONSTRAINT order_status_history_system_kinds;
ALTER TABLE order_status_history ADD CONSTRAINT order_status_history_system_kinds
    CHECK (kind NOT IN ('released_no_deposit', 'payment_refunded', 'carrier_posted', 'carrier_delivered') OR by_user IS NULL);

-- The view is encomendo_store_fn's (0021); its owner reads the column it
-- adds, as for the frete's own columns (0030).
GRANT SELECT (shipping_source) ON orders TO encomendo_store_fn;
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
RESET ROLE;
REVOKE CREATE ON SCHEMA public FROM encomendo_store_fn;

-- +goose Down
-- A view loses a column only by being made again, as in 0030's Down.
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
       o.shipping_carrier_name, o.shipping_service_name, o.shipping_days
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
REVOKE SELECT (shipping_source) ON orders FROM encomendo_store_fn;

-- The entries and orders of the shipped phase go back to what version 1
-- and 0032 can hold: a carrier_delivered note is dropped, an order in
-- Enviado is back in its version's last ready status, a cancelled one too.
-- Status entries keep their jsonb detail; a "shipped" phase in it would
-- not restore, but no order is left on a version that has one.
ALTER TABLE order_status_history NO FORCE ROW LEVEL SECURITY;
DELETE FROM order_status_history WHERE kind = 'carrier_delivered';
ALTER TABLE order_status_history FORCE ROW LEVEL SECURITY;
ALTER TABLE order_status_history DROP CONSTRAINT order_status_history_system_kinds;
ALTER TABLE order_status_history ADD CONSTRAINT order_status_history_system_kinds
    CHECK (kind NOT IN ('released_no_deposit', 'payment_refunded', 'carrier_posted') OR by_user IS NULL);
ALTER TABLE order_status_history DROP CONSTRAINT order_status_history_kind_check;
ALTER TABLE order_status_history ADD CONSTRAINT order_status_history_kind_check
    CHECK (kind IN ('created', 'status', 'item', 'backup_supplier', 'payment', 'payment_voided', 'released',
        'date', 'changed', 'tracking_link', 'cancelled', 'promised_date', 'stock_reserved', 'out_of_stock',
        'stock_defect', 'production_stage', 'alert', 'client_linked', 'client_unlinked', 'client_deleted',
        'released_no_deposit', 'payment_refunded', 'tracking_code', 'carrier_posted'));

REVOKE UPDATE (carrier_delivered_at) ON orders FROM encomendo_app;
ALTER TABLE orders DROP COLUMN carrier_delivered_at;

-- Orders made on a version 2 go back to its version 1, an order in Enviado
-- to the last ready status of the list (every key but shipped is in both).
ALTER TABLE orders NO FORCE ROW LEVEL SECURITY;
ALTER TABLE orders DISABLE TRIGGER USER;
UPDATE orders o SET workflow_version = 1,
    status_key = CASE WHEN o.status_key = 'shipped' THEN (SELECT s.key FROM workflow_statuses s
        WHERE s.workflow_id = o.workflow_id AND s.workflow_version = 1 AND s.phase = 'ready'
        ORDER BY s.position DESC LIMIT 1) ELSE o.status_key END
WHERE o.workflow_version = 2 AND o.workflow_id IN ('01a20ada-2c00-7000-8000-000000000001',
    '01a20ada-2c00-7000-8000-000000000002', '01a20ada-2c00-7000-8000-000000000003', '01a20ada-2c00-7000-8000-000000000004');
ALTER TABLE orders ENABLE TRIGGER USER;
ALTER TABLE orders FORCE ROW LEVEL SECURITY;

ALTER TABLE tenant_settings NO FORCE ROW LEVEL SECURITY;
ALTER TABLE tenant_settings DISABLE TRIGGER tenant_settings_audit;
UPDATE tenant_settings SET status_workflow_version = 1
WHERE status_workflow_version = 2 AND status_workflow_id IN ('01a20ada-2c00-7000-8000-000000000001',
    '01a20ada-2c00-7000-8000-000000000002', '01a20ada-2c00-7000-8000-000000000003', '01a20ada-2c00-7000-8000-000000000004');
ALTER TABLE tenant_settings ENABLE TRIGGER tenant_settings_audit;
ALTER TABLE tenant_settings FORCE ROW LEVEL SECURITY;

UPDATE status_workflows SET is_default = false WHERE id = '01a20ada-2c00-7000-8000-000000000001' AND version = 2;
UPDATE status_workflows SET is_default = true WHERE id = '01a20ada-2c00-7000-8000-000000000001' AND version = 1;
-- The statuses go with their version (ON DELETE CASCADE).
DELETE FROM status_workflows WHERE version = 2 AND id IN ('01a20ada-2c00-7000-8000-000000000001',
    '01a20ada-2c00-7000-8000-000000000002', '01a20ada-2c00-7000-8000-000000000003', '01a20ada-2c00-7000-8000-000000000004');

ALTER TABLE workflow_statuses DROP CONSTRAINT workflow_statuses_phase_check;
ALTER TABLE workflow_statuses ADD CONSTRAINT workflow_statuses_phase_check CHECK (phase IN
    ('draft', 'awaiting_deposit', 'confirmed', 'sourcing', 'assembling', 'ready', 'handed_over'));
