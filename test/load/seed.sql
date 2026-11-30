-- Load-test data for test/load (docs/operations/load-test.md).
--
-- LOCAL THROWAWAY STACK ONLY. Run it as the `postgres` superuser, which
-- bypasses row level security, so no tenant is set. run.sh does it through
-- the compose project's own postgres container and sets the guard below;
-- never point it at a shared or production database.
--
-- It makes:
--   * 50 stores, carga-001 .. carga-050, each with 5 categories, 40
--     published items (one photo each), 6 published kits (one photo each)
--     and a published storefront, on the four seeded templates in turn;
--   * the store carga-compras, built the same way, plus 10 suppliers, 50
--     customers, 500 active orders spread across the purchasing states
--     ("A comprar", sent, in transit, received) and its owner,
--     carga@encomendo.localhost, password carga-local-senha-1.
--
-- Rows are given fixed ids from uid(), so store-reads.js derives the kit ids
-- it asks for without reading the database. A rerun first removes its own
-- stores and its user by those ids, and touches nothing else.

\set ON_ERROR_STOP on

DO $guard$
BEGIN
    IF current_setting('encomendo.local_throwaway', true) IS DISTINCT FROM 'on' THEN
        RAISE EXCEPTION 'seed.sql refuses to run: set encomendo.local_throwaway=on (run.sh does), and only on a local throwaway stack';
    END IF;
    IF current_setting('is_superuser') <> 'on' THEN
        RAISE EXCEPTION 'seed.sql must run as the postgres superuser';
    END IF;
    -- The production image archives WAL for the backups (ADR 0034); the local
    -- one never does. run.sh sets the setting above itself, so this is the
    -- check it cannot set.
    IF current_setting('archive_mode') <> 'off' THEN
        RAISE EXCEPTION 'seed.sql refuses to run: this server archives WAL, so it is not a local throwaway stack';
    END IF;
END
$guard$;

BEGIN;

-- uid(kind, a, b): the id of the b-th row of a kind in store a. The same
-- formula is in store-reads.js (kitId).
CREATE FUNCTION pg_temp.uid(kind int, a int, b int) RETURNS uuid
    LANGUAGE sql IMMUTABLE
    AS $$ SELECT format('01a20ada-%s-7000-8000-%s%s',
        lpad(to_hex(kind), 4, '0'), lpad(to_hex(a), 6, '0'), lpad(to_hex(b), 6, '0'))::uuid $$;

-- Kinds: 1 store, 2 category, 3 item, 4 kit, 5 item photo, 6 kit photo,
-- 7 customer, 8 supplier, 9 order, 10 order line, 11 order item,
-- 12 payment, 13 supplier order, 14 purchase line, 15 user.

-- By the seed's own fixed ids, never by slug or email: a real store named
-- carga-something is not the seed's to delete.
DELETE FROM tenants WHERE id IN (SELECT pg_temp.uid(1, s, 0) FROM generate_series(0, 50) AS s);
DELETE FROM users WHERE id = pg_temp.uid(15, 0, 1);

-- Store 0 is carga-compras; 1..50 are carga-001 .. carga-050.
INSERT INTO tenants (id, slug, name, niche)
SELECT pg_temp.uid(1, s, 0),
       CASE WHEN s = 0 THEN 'carga-compras' ELSE 'carga-' || lpad(s::text, 3, '0') END,
       CASE WHEN s = 0 THEN 'Loja de carga (Compras)' ELSE 'Loja de carga ' || s END,
       (ARRAY['generico', 'motos', 'solar', 'moveis'])[1 + s % 4]
FROM generate_series(0, 50) AS s;

INSERT INTO tenant_settings (tenant_id, status_workflow_id, status_workflow_version, whatsapp_phone)
SELECT pg_temp.uid(1, s, 0), '01a20ada-2c00-7000-8000-000000000001', 1, '5511999990000'
FROM generate_series(0, 50) AS s;

INSERT INTO storefronts (tenant_id, published_at)
SELECT pg_temp.uid(1, s, 0), now() FROM generate_series(0, 50) AS s;

INSERT INTO categories (tenant_id, id, name, position)
SELECT pg_temp.uid(1, s, 0), pg_temp.uid(2, s, c), 'Categoria ' || c, c
FROM generate_series(0, 50) AS s, generate_series(1, 5) AS c;

-- Every 8th item is stock, the next one is in-house, the rest are bought.
INSERT INTO items (tenant_id, id, name, description, category_id, sourcing_mode, price_cents, currency,
                   production_days, ready_days, published)
SELECT pg_temp.uid(1, s, 0), pg_temp.uid(3, s, n), 'Peça ' || n,
       'Descrição da peça ' || n || ' da loja de carga, com texto de tamanho parecido ao de uma loja de verdade.',
       pg_temp.uid(2, s, 1 + n % 5),
       CASE n % 8 WHEN 0 THEN 'stock' WHEN 1 THEN 'in_house' ELSE 'to_order' END,
       1000 + n * 137, 'BRL',
       CASE n % 8 WHEN 1 THEN 5 END,
       CASE n % 8 WHEN 0 THEN 0 ELSE 5 END,
       true
FROM generate_series(0, 50) AS s, generate_series(1, 40) AS n;

INSERT INTO photos (tenant_id, id, item_id, object_key, content_type, size_bytes, position)
SELECT pg_temp.uid(1, s, 0), pg_temp.uid(5, s, n), pg_temp.uid(3, s, n),
       't/' || pg_temp.uid(1, s, 0) || '/items/' || pg_temp.uid(3, s, n) || '/' || pg_temp.uid(5, s, n),
       'image/jpeg', 120000, 0
FROM generate_series(0, 50) AS s, generate_series(1, 40) AS n;

INSERT INTO kits (tenant_id, id, name, description, price_cents, currency, published)
SELECT pg_temp.uid(1, s, 0), pg_temp.uid(4, s, k), 'Kit ' || k,
       'Descrição do kit ' || k || ' da loja de carga.', 25000 + k * 1000, 'BRL', true
FROM generate_series(0, 50) AS s, generate_series(1, 6) AS k;

-- Three items each, the first one swappable for the next one of the store.
INSERT INTO kit_items (tenant_id, kit_id, item_id, quantity, swappable, position)
SELECT pg_temp.uid(1, s, 0), pg_temp.uid(4, s, k), pg_temp.uid(3, s, (k - 1) * 3 + m), 1, m = 1, m
FROM generate_series(0, 50) AS s, generate_series(1, 6) AS k, generate_series(1, 3) AS m;

INSERT INTO kit_item_alternatives (tenant_id, kit_id, item_id, alternative_item_id)
SELECT pg_temp.uid(1, s, 0), pg_temp.uid(4, s, k), pg_temp.uid(3, s, (k - 1) * 3 + 1), pg_temp.uid(3, s, 20 + k)
FROM generate_series(0, 50) AS s, generate_series(1, 6) AS k;

INSERT INTO photos (tenant_id, id, kit_id, object_key, content_type, size_bytes, position)
SELECT pg_temp.uid(1, s, 0), pg_temp.uid(6, s, k), pg_temp.uid(4, s, k),
       't/' || pg_temp.uid(1, s, 0) || '/kits/' || pg_temp.uid(4, s, k) || '/' || pg_temp.uid(6, s, k),
       'image/jpeg', 120000, 0
FROM generate_series(0, 50) AS s, generate_series(1, 6) AS k;

-- The owner of carga-compras. The hash is argon2id with the API's costs.
INSERT INTO users (id, email, name, password_hash)
VALUES (pg_temp.uid(15, 0, 1), 'carga@encomendo.localhost', 'Dona da carga',
        '$argon2id$v=19$m=65536,t=3,p=4$t+TKyjjJ0wL+XGLJ7ZO+pw$mbivoPWL/0CvCCYjbkbawR9/gBh4LN7XLtSWBRT8AzU');
INSERT INTO memberships (tenant_id, user_id, role)
VALUES (pg_temp.uid(1, 0, 0), pg_temp.uid(15, 0, 1), 'owner');

-- Compras: suppliers, customers, 500 orders.
INSERT INTO suppliers (tenant_id, id, name, whatsapp_phone)
SELECT pg_temp.uid(1, 0, 0), pg_temp.uid(8, 0, f), 'Fornecedor ' || f, '5511988880' || lpad(f::text, 3, '0')
FROM generate_series(1, 10) AS f;

INSERT INTO supplier_items (tenant_id, item_id, supplier_id, role, lead_days, cost_cents, currency)
SELECT pg_temp.uid(1, 0, 0), pg_temp.uid(3, 0, n), pg_temp.uid(8, 0, 1 + n % 10), 'main', 5, 600 + n * 90, 'BRL'
FROM generate_series(1, 40) AS n WHERE n % 8 NOT IN (0, 1);

INSERT INTO customers (tenant_id, id, name, whatsapp_phone)
SELECT pg_temp.uid(1, 0, 0), pg_temp.uid(7, 0, c), 'Cliente ' || c, '55119' || lpad(c::text, 8, '0')
FROM generate_series(1, 50) AS c;

INSERT INTO order_counters (tenant_id, last_number) VALUES (pg_temp.uid(1, 0, 0), 500);
INSERT INTO purchase_counters (tenant_id, last_number) VALUES (pg_temp.uid(1, 0, 0), 20);

-- Order i: released (deposit paid, 3 days ago), in a sourcing status, with
-- two loose bought items. i % 5 decides the purchasing state:
--   0, 1: both items in "A comprar"
--   2:    item 1 sent to the supplier, item 2 in "A comprar"
--   3:    both in transit
--   4:    item 1 received, item 2 in transit
INSERT INTO orders (tenant_id, id, number, customer_id, workflow_id, workflow_version, status_key,
                    release_date, deposit_confirmed_cents, delivery_date, assembly_days, safety_margin_days,
                    deposit_percent, currency, subtotal_cents, handover, tracking_token_hash, created_at)
SELECT pg_temp.uid(1, 0, 0), pg_temp.uid(9, 0, i), i, pg_temp.uid(7, 0, 1 + i % 50),
       '01a20ada-2c00-7000-8000-000000000001', 1,
       CASE WHEN i % 5 IN (0, 1, 2) THEN 'purchasing' ELSE 'items_arriving' END,
       current_date - 3, 10000, current_date + 10 + i % 20, 3, 2, 50, 'BRL', 20000, 'pickup',
       digest('carga-tracking-' || i, 'sha256'), now() - interval '4 days'
FROM generate_series(1, 500) AS i;

INSERT INTO order_lines (tenant_id, id, order_id, position, price_cents)
SELECT pg_temp.uid(1, 0, 0), pg_temp.uid(10, i, j), pg_temp.uid(9, 0, i), j, CASE j WHEN 1 THEN 5000 ELSE 15000 END
FROM generate_series(1, 500) AS i, generate_series(1, 2) AS j;

CREATE TEMP TABLE load_items AS
SELECT i, j,
       CASE WHEN i % 5 IN (0, 1) THEN 'to_buy'
            WHEN i % 5 = 2 THEN CASE j WHEN 1 THEN 'sent_to_supplier' ELSE 'to_buy' END
            WHEN i % 5 = 3 THEN 'in_transit'
            ELSE CASE j WHEN 1 THEN 'received' ELSE 'in_transit' END END AS status,
       2 + (i + j) % 30 AS catalog_n,   -- a bought catalog item: n % 8 is never 0 or 1 below
       1 + (i + j) % 10 AS supplier_n
FROM generate_series(1, 500) AS i, generate_series(1, 2) AS j;
UPDATE load_items SET catalog_n = catalog_n + CASE WHEN catalog_n % 8 = 0 THEN 2 WHEN catalog_n % 8 = 1 THEN 1 ELSE 0 END;

INSERT INTO order_items (tenant_id, id, order_id, line_id, position, snapshot, sourcing_mode, quantity, status,
                         check_result, expected_date, arrived_on)
SELECT pg_temp.uid(1, 0, 0), pg_temp.uid(11, i, j), pg_temp.uid(9, 0, i), pg_temp.uid(10, i, j), j,
       jsonb_build_object('catalogItem', pg_temp.uid(3, 0, catalog_n), 'name', 'Peça ' || catalog_n,
                          'sourcingMode', 'to_order', 'unitPriceCents', 5000 + (j - 1) * 2500,
                          'quantity', j, 'leadDays', 5),
       'to_order', j, status,
       CASE WHEN status = 'received' THEN 'ok' END,
       current_date + 5 + i % 10,
       CASE WHEN status = 'received' THEN current_date - 1 END
FROM load_items;

INSERT INTO order_item_sourcing (tenant_id, order_item_id, supplier_id, supplier_name, cost_cents)
SELECT pg_temp.uid(1, 0, 0), pg_temp.uid(11, i, j), pg_temp.uid(8, 0, supplier_n), 'Fornecedor ' || supplier_n,
       600 + catalog_n * 90
FROM load_items;

INSERT INTO payments (tenant_id, id, order_id, kind, amount_cents, currency, method, recorded_by, recorded_at)
SELECT pg_temp.uid(1, 0, 0), pg_temp.uid(12, i, 1), pg_temp.uid(9, 0, i), 'deposit', 10000, 'BRL', 'pix',
       pg_temp.uid(15, 0, 1), now() - interval '3 days'
FROM generate_series(1, 500) AS i;

-- One pedido de compra per supplier and state: 2f-1 sent, 2f in transit.
INSERT INTO supplier_orders (tenant_id, id, number, supplier_id, supplier_name, supplier_phone, sent_at, sent_by,
                             in_transit_at, message_text, message_url)
SELECT pg_temp.uid(1, 0, 0), pg_temp.uid(13, f, t), 2 * (f - 1) + t + 1, pg_temp.uid(8, 0, f), 'Fornecedor ' || f,
       '5511988880' || lpad(f::text, 3, '0'), now() - interval '2 days', pg_temp.uid(15, 0, 1),
       CASE t WHEN 1 THEN now() - interval '1 day' END,
       'Pedido de carga', 'https://wa.me/5511988880' || lpad(f::text, 3, '0') || '?text=carga'
FROM generate_series(1, 10) AS f, generate_series(0, 1) AS t;

INSERT INTO purchase_lines (tenant_id, id, supplier_order_id, supplier_id, order_id, order_item_id, catalog_item_id,
                            name, quantity, status, received_on, position)
SELECT pg_temp.uid(1, 0, 0), pg_temp.uid(14, i, j),
       pg_temp.uid(13, supplier_n, CASE status WHEN 'sent_to_supplier' THEN 0 ELSE 1 END),
       pg_temp.uid(8, 0, supplier_n), pg_temp.uid(9, 0, i), pg_temp.uid(11, i, j), pg_temp.uid(3, 0, catalog_n),
       'Peça ' || catalog_n, j,
       CASE status WHEN 'sent_to_supplier' THEN 'sent' WHEN 'in_transit' THEN 'in_transit' ELSE 'received' END,
       CASE WHEN status = 'received' THEN current_date - 1 END,
       j - 1
FROM load_items WHERE status <> 'to_buy';

COMMIT;

ANALYZE;
