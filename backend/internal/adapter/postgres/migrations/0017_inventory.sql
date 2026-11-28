-- Milestone 6: Estoque (ADR 0032; docs/plans/m6-code-design.md section 2.1).
--
-- An item de estoque is a catalog item plus one choice for each of its
-- options marked "Separa o estoque" (choice_key, the domain's
-- inventory.KeyOf). Its quantities are never stored: on hand is the sum of
-- its movements and reserved the sum of its active reservations, read under
-- a row lock on stock_items.
--
-- Every stock table is internal (ADR 0024, ADR 0032): staff_only, so a store
-- page scope reads and writes nothing; no client policy; no audit trigger
-- (movements are their own log). Milestone 7's store page dates need a
-- yes-or-no availability read that never exposes counts (code design,
-- section 7).
--
-- order_item_progress holds the staff and worker data of an order item's
-- progress, kept out of order_items, which has a client read policy (0013;
-- security review of 6.1, M2). It uses system_or_staff: a staff user, or the
-- worker's system scope (app.system), never a store page scope.
--
-- order_item_progress, and 0018's production_jobs and 0019's
-- order_alert_marks, cascade from order_items. A cascade runs as the table
-- owner and bypasses RLS; the order repository refuses any write without a
-- staff scope (0016), and that guard covers these rows too.

-- +goose Up

-- current_is_system reports whether the transaction runs a platform job in
-- one store (cmd/worker's daily check, ADR 0032). The TxManager sets
-- app.system to 'on' only for the system principal, and to '' otherwise.
-- +goose StatementBegin
CREATE FUNCTION current_is_system() RETURNS boolean
    LANGUAGE sql STABLE PARALLEL SAFE
    AS $$ SELECT pg_catalog.current_setting('app.system', true) IS NOT DISTINCT FROM 'on' $$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION current_is_system() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION current_is_system() TO encomendo_app;

CREATE TABLE stock_items (
    tenant_id       uuid        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    id              uuid        NOT NULL,
    catalog_item_id uuid        NOT NULL,
    choice_key      text        NOT NULL CHECK (char_length(choice_key) <= 800),
    choice_ids      uuid[]      NOT NULL DEFAULT '{}' CHECK (cardinality(choice_ids) <= 20),
    min_quantity    int         CHECK (min_quantity BETWEEN 0 AND 1000000),
    version         int         NOT NULL DEFAULT 1 CHECK (version >= 1),
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (id),
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, catalog_item_id, choice_key),
    FOREIGN KEY (tenant_id, catalog_item_id) REFERENCES items (tenant_id, id)
);

-- Append-only by grants. The order and order item a consumption or a
-- write-off names: the order has a foreign key (orders are never deleted),
-- the item none, since a movement outlives an item removed from its order.
CREATE TABLE stock_movements (
    tenant_id     uuid        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    id            uuid        NOT NULL,
    stock_item_id uuid        NOT NULL,
    kind          text        NOT NULL CHECK (kind IN ('entry', 'receipt', 'adjustment', 'consumption', 'write_off')),
    quantity      int         NOT NULL CHECK (quantity <> 0 AND quantity BETWEEN -1000000 AND 1000000),
    reason        text        CHECK (reason IN ('count', 'loss', 'damage', 'correction')),
    note          text        NOT NULL DEFAULT '' CHECK (char_length(note) <= 500),
    ref           text        NOT NULL DEFAULT '' CHECK (char_length(ref) <= 20),
    order_id      uuid,
    order_item_id uuid,
    count_id      uuid,       -- the Contagem that wrote it; its Idempotency-Key's resource
    by_user       uuid,
    at            timestamptz NOT NULL,
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (id),
    UNIQUE (tenant_id, id),
    FOREIGN KEY (tenant_id, stock_item_id) REFERENCES stock_items (tenant_id, id),
    FOREIGN KEY (tenant_id, order_id) REFERENCES orders (tenant_id, id),
    CHECK ((kind = 'adjustment') = (reason IS NOT NULL)),
    CHECK (kind = 'adjustment' OR (kind IN ('entry', 'receipt')) = (quantity > 0)),
    CHECK (kind <> 'write_off' OR quantity = -1),
    CHECK ((kind IN ('consumption', 'write_off')) = (order_id IS NOT NULL)),
    CHECK (count_id IS NULL OR reason = 'count')
);
CREATE INDEX stock_movements_tenant_item_idx ON stock_movements (tenant_id, stock_item_id, at DESC, id DESC);
CREATE INDEX stock_movements_tenant_count_idx ON stock_movements (tenant_id, count_id) WHERE count_id IS NOT NULL;

-- An order item's hold on a stock item, whole, from release to install.
CREATE TABLE stock_reservations (
    tenant_id     uuid        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    id            uuid        NOT NULL,
    stock_item_id uuid        NOT NULL,
    order_id      uuid        NOT NULL,
    order_item_id uuid        NOT NULL,
    quantity      int         NOT NULL CHECK (quantity BETWEEN 1 AND 99),
    state         text        NOT NULL CHECK (state IN ('active', 'consumed', 'released')),
    closed_at     timestamptz,
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (id),
    UNIQUE (tenant_id, id),
    FOREIGN KEY (tenant_id, stock_item_id) REFERENCES stock_items (tenant_id, id),
    FOREIGN KEY (tenant_id, order_id) REFERENCES orders (tenant_id, id),
    CHECK ((state = 'active') = (closed_at IS NULL))
);
CREATE UNIQUE INDEX stock_reservations_one_active ON stock_reservations (tenant_id, order_item_id)
    WHERE state = 'active';
CREATE INDEX stock_reservations_tenant_item_idx ON stock_reservations (tenant_id, stock_item_id)
    WHERE state = 'active';
CREATE INDEX stock_reservations_tenant_order_idx ON stock_reservations (tenant_id, order_id);

-- "Separa o estoque" (catalog.CustomizationOption.SplitsStock).
ALTER TABLE customization_options ADD COLUMN splits_stock boolean NOT NULL DEFAULT false;
GRANT UPDATE (splits_stock) ON customization_options TO encomendo_app;

-- A stock item the stock held is reserved; it never takes an in-house
-- status, and an in-house item never takes it.
ALTER TABLE order_items DROP CONSTRAINT order_items_status_check;
ALTER TABLE order_items ADD CONSTRAINT order_items_status_check
    CHECK (status IN ('to_buy', 'sent_to_supplier', 'in_transit', 'received', 'reserved',
        'planned', 'in_production', 'ready', 'installed'));
ALTER TABLE order_items DROP CONSTRAINT order_items_check;
ALTER TABLE order_items ADD CONSTRAINT order_items_mode_status_check
    CHECK (CASE
        WHEN sourcing_mode = 'in_house' THEN status IN ('planned', 'in_production', 'ready', 'installed')
        WHEN sourcing_mode = 'stock' THEN status IN ('to_buy', 'sent_to_supplier', 'in_transit', 'received', 'reserved', 'installed')
        ELSE status IN ('to_buy', 'sent_to_supplier', 'in_transit', 'received', 'installed') END);

-- What the stock gave a stock item at release. The domain keeps "reserved
-- only with stock_state reserved": no CHECK spans the two tables.
CREATE TABLE order_item_progress (
    tenant_id     uuid        NOT NULL,
    order_item_id uuid        NOT NULL,
    stock_state   text        CHECK (stock_state IN ('reserved', 'out_of_stock', 'not_used')),
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, order_item_id),
    FOREIGN KEY (tenant_id, order_item_id) REFERENCES order_items (tenant_id, id) ON DELETE CASCADE
);

-- Restock lines (ADR 0032): a line is for an order (order_id; its item may
-- be null once removed, ADR 0031) or for the stock (stock_item_id), never
-- both. A restock line waits in "A comprar" as pending, with no pedido de
-- compra, until it is sent or received at the counter.
ALTER TABLE purchase_lines
    ALTER COLUMN order_id DROP NOT NULL,
    ADD COLUMN stock_item_id uuid,
    ADD CONSTRAINT purchase_lines_stock_item_fkey FOREIGN KEY (tenant_id, stock_item_id)
        REFERENCES stock_items (tenant_id, id),
    ADD CONSTRAINT purchase_lines_order_or_stock_check CHECK ((order_id IS NULL) <> (stock_item_id IS NULL)),
    -- A restock line names no order item either (security review of 6.5,
    -- S1): with order_id null the composite key to order_items is skipped.
    ADD CONSTRAINT purchase_lines_restock_item_check CHECK (stock_item_id IS NULL OR order_item_id IS NULL),
    ADD CONSTRAINT purchase_lines_pending_check
        CHECK (status <> 'pending' OR (stock_item_id IS NOT NULL AND supplier_order_id IS NULL));
ALTER TABLE purchase_lines DROP CONSTRAINT purchase_lines_status_check;
ALTER TABLE purchase_lines ADD CONSTRAINT purchase_lines_status_check
    CHECK (status IN ('pending', 'sent', 'in_transit', 'received', 'defective', 'cancelled'));
ALTER TABLE purchase_lines DROP CONSTRAINT purchase_lines_quantity_check;
ALTER TABLE purchase_lines ADD CONSTRAINT purchase_lines_quantity_check
    CHECK (quantity >= 1 AND quantity <= CASE WHEN stock_item_id IS NULL THEN 99 ELSE 9999 END);
ALTER TABLE purchase_lines DROP CONSTRAINT purchase_lines_cancel_reason_check;
ALTER TABLE purchase_lines ADD CONSTRAINT purchase_lines_cancel_reason_check
    CHECK (cancel_reason IN ('undone', 'resolved', 'removed'));
-- A line with no pedido de compra was received at the counter, or is a
-- pending restock line.
ALTER TABLE purchase_lines DROP CONSTRAINT purchase_lines_check1;
ALTER TABLE purchase_lines ADD CONSTRAINT purchase_lines_counter_check
    CHECK (supplier_order_id IS NOT NULL OR status IN ('received', 'defective', 'pending', 'cancelled'));
CREATE UNIQUE INDEX purchase_lines_one_pending_restock ON purchase_lines (tenant_id, stock_item_id)
    WHERE status = 'pending';

-- Only a pending restock line changes its quantity or joins a pedido de
-- compra: what a sent line asked the supplier for never changes (security
-- review of 6.1, L6). The grants below allow the columns; this trigger
-- keeps them to pending lines.
-- +goose StatementBegin
CREATE FUNCTION purchase_lines_pending_only() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path = pg_catalog, public, pg_temp
    AS $$
BEGIN
    IF (NEW.quantity IS DISTINCT FROM OLD.quantity OR NEW.supplier_order_id IS DISTINCT FROM OLD.supplier_order_id
        OR NEW.position IS DISTINCT FROM OLD.position) AND OLD.status <> 'pending' THEN
        RAISE EXCEPTION 'purchase line %: only a pending restock line changes its quantity or pedido de compra', OLD.id
            USING ERRCODE = 'check_violation';
    END IF;
    -- Nothing goes back to pending, so a received or removed line cannot be
    -- reopened to change what it says (security review of 6.5, S2).
    IF NEW.status = 'pending' AND OLD.status <> 'pending' THEN
        RAISE EXCEPTION 'purchase line %: a line never goes back to pending', OLD.id
            USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION purchase_lines_pending_only() FROM PUBLIC;
CREATE TRIGGER purchase_lines_pending_only BEFORE UPDATE ON purchase_lines
    FOR EACH ROW EXECUTE FUNCTION purchase_lines_pending_only();
GRANT UPDATE (quantity, supplier_order_id, position) ON purchase_lines TO encomendo_app;

-- History entries of stock (stock_reserved, out_of_stock, stock_defect).
ALTER TABLE order_status_history DROP CONSTRAINT order_status_history_kind_check;
ALTER TABLE order_status_history ADD CONSTRAINT order_status_history_kind_check
    CHECK (kind IN ('created', 'status', 'item', 'backup_supplier', 'payment', 'payment_voided', 'released',
        'date', 'changed', 'tracking_link', 'cancelled', 'promised_date', 'stock_reserved', 'out_of_stock',
        'stock_defect'));

ALTER TABLE stock_items ENABLE ROW LEVEL SECURITY;
ALTER TABLE stock_items FORCE ROW LEVEL SECURITY;
CREATE POLICY staff_only ON stock_items
    USING (tenant_id = current_tenant_id() AND current_user_id() IS NOT NULL)
    WITH CHECK (tenant_id = current_tenant_id() AND current_user_id() IS NOT NULL);

ALTER TABLE stock_movements ENABLE ROW LEVEL SECURITY;
ALTER TABLE stock_movements FORCE ROW LEVEL SECURITY;
CREATE POLICY staff_only ON stock_movements
    USING (tenant_id = current_tenant_id() AND current_user_id() IS NOT NULL)
    WITH CHECK (tenant_id = current_tenant_id() AND current_user_id() IS NOT NULL);

ALTER TABLE stock_reservations ENABLE ROW LEVEL SECURITY;
ALTER TABLE stock_reservations FORCE ROW LEVEL SECURITY;
CREATE POLICY staff_only ON stock_reservations
    USING (tenant_id = current_tenant_id() AND current_user_id() IS NOT NULL)
    WITH CHECK (tenant_id = current_tenant_id() AND current_user_id() IS NOT NULL);

ALTER TABLE order_item_progress ENABLE ROW LEVEL SECURITY;
ALTER TABLE order_item_progress FORCE ROW LEVEL SECURITY;
CREATE POLICY system_or_staff ON order_item_progress
    USING (tenant_id = current_tenant_id() AND (current_user_id() IS NOT NULL OR current_is_system()))
    WITH CHECK (tenant_id = current_tenant_id() AND (current_user_id() IS NOT NULL OR current_is_system()));

GRANT SELECT, INSERT ON stock_items TO encomendo_app;
GRANT UPDATE (min_quantity, version, updated_at) ON stock_items TO encomendo_app;
GRANT SELECT, INSERT ON stock_movements TO encomendo_app;
GRANT SELECT, INSERT ON stock_reservations TO encomendo_app;
GRANT UPDATE (state, closed_at, updated_at) ON stock_reservations TO encomendo_app;
-- No DELETE: an item's progress goes only with its item (the cascade), so
-- its start day keeps counting against its week (security review of 6.5,
-- N1).
GRANT SELECT, INSERT ON order_item_progress TO encomendo_app;
GRANT UPDATE (stock_state, updated_at) ON order_item_progress TO encomendo_app;

-- +goose Down
REVOKE UPDATE (quantity, supplier_order_id, position) ON purchase_lines FROM encomendo_app;
DROP TRIGGER purchase_lines_pending_only ON purchase_lines;
DROP FUNCTION purchase_lines_pending_only();
-- Rows the older checks cannot hold go first. The owner is bound by FORCE
-- RLS and these tables have no policy for it, so lift it per statement
-- (inside goose's transaction), as 0016's Down does.
ALTER TABLE purchase_lines NO FORCE ROW LEVEL SECURITY;
ALTER TABLE purchase_line_costs NO FORCE ROW LEVEL SECURITY;
ALTER TABLE receipt_lines NO FORCE ROW LEVEL SECURITY;
ALTER TABLE receipt_photos NO FORCE ROW LEVEL SECURITY;
DELETE FROM purchase_line_costs c USING purchase_lines l
    WHERE c.tenant_id = l.tenant_id AND c.line_id = l.id AND l.stock_item_id IS NOT NULL;
DELETE FROM receipt_lines r USING purchase_lines l
    WHERE r.tenant_id = l.tenant_id AND r.line_id = l.id AND l.stock_item_id IS NOT NULL;
DELETE FROM purchase_lines WHERE stock_item_id IS NOT NULL;
UPDATE purchase_lines SET cancel_reason = 'resolved' WHERE cancel_reason = 'removed';
ALTER TABLE receipt_photos FORCE ROW LEVEL SECURITY;
ALTER TABLE receipt_lines FORCE ROW LEVEL SECURITY;
ALTER TABLE purchase_line_costs FORCE ROW LEVEL SECURITY;
ALTER TABLE purchase_lines FORCE ROW LEVEL SECURITY;
DROP INDEX purchase_lines_one_pending_restock;
ALTER TABLE purchase_lines DROP CONSTRAINT purchase_lines_counter_check;
ALTER TABLE purchase_lines ADD CONSTRAINT purchase_lines_check1
    CHECK (supplier_order_id IS NOT NULL OR status IN ('received', 'defective'));
ALTER TABLE purchase_lines DROP CONSTRAINT purchase_lines_cancel_reason_check;
ALTER TABLE purchase_lines ADD CONSTRAINT purchase_lines_cancel_reason_check CHECK (cancel_reason IN ('undone', 'resolved'));
ALTER TABLE purchase_lines DROP CONSTRAINT purchase_lines_quantity_check;
ALTER TABLE purchase_lines ADD CONSTRAINT purchase_lines_quantity_check CHECK (quantity BETWEEN 1 AND 99);
ALTER TABLE purchase_lines DROP CONSTRAINT purchase_lines_status_check;
ALTER TABLE purchase_lines ADD CONSTRAINT purchase_lines_status_check
    CHECK (status IN ('sent', 'in_transit', 'received', 'defective', 'cancelled'));
ALTER TABLE purchase_lines
    DROP CONSTRAINT purchase_lines_pending_check,
    DROP CONSTRAINT purchase_lines_restock_item_check,
    DROP CONSTRAINT purchase_lines_order_or_stock_check,
    DROP CONSTRAINT purchase_lines_stock_item_fkey,
    DROP COLUMN stock_item_id,
    ALTER COLUMN order_id SET NOT NULL;

DROP TABLE order_item_progress;
ALTER TABLE order_items NO FORCE ROW LEVEL SECURITY;
UPDATE order_items SET status = 'to_buy' WHERE status = 'reserved';
ALTER TABLE order_items FORCE ROW LEVEL SECURITY;
ALTER TABLE order_items DROP CONSTRAINT order_items_mode_status_check;
ALTER TABLE order_items ADD CONSTRAINT order_items_check
    CHECK (CASE WHEN sourcing_mode = 'in_house'
        THEN status IN ('planned', 'in_production', 'ready', 'installed')
        ELSE status IN ('to_buy', 'sent_to_supplier', 'in_transit', 'received', 'installed') END);
ALTER TABLE order_items DROP CONSTRAINT order_items_status_check;
ALTER TABLE order_items ADD CONSTRAINT order_items_status_check
    CHECK (status IN ('to_buy', 'sent_to_supplier', 'in_transit', 'received',
        'planned', 'in_production', 'ready', 'installed'));

ALTER TABLE order_status_history NO FORCE ROW LEVEL SECURITY;
DELETE FROM order_status_history WHERE kind IN ('stock_reserved', 'out_of_stock', 'stock_defect');
ALTER TABLE order_status_history FORCE ROW LEVEL SECURITY;
ALTER TABLE order_status_history DROP CONSTRAINT order_status_history_kind_check;
ALTER TABLE order_status_history ADD CONSTRAINT order_status_history_kind_check
    CHECK (kind IN ('created', 'status', 'item', 'backup_supplier', 'payment', 'payment_voided', 'released',
        'date', 'changed', 'tracking_link', 'cancelled', 'promised_date'));

REVOKE UPDATE (splits_stock) ON customization_options FROM encomendo_app;
ALTER TABLE customization_options DROP COLUMN splits_stock;

DROP TABLE stock_reservations;
DROP TABLE stock_movements;
DROP TABLE stock_items;
DROP FUNCTION current_is_system();
