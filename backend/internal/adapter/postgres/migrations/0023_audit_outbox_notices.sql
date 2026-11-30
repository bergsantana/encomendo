-- Milestone 8 (ADR 0034): the audit log as Atividade da loja reads it, the
-- outbox relay, and the member's store page order email switch.
--
-- - audit_log: xact_id groups the rows of one write; actor_kind says who
--   acted (the worker, the store page, a staff member, a client account, or
--   no one signed in). audit_row() fills both. Rows written before this
--   migration keep a null xact_id (each is its own entry) and are
--   backfilled from what they hold.
-- - New audit triggers on the internal tables: Atividade is read by the Dono
--   and the Admin only (audit:read), and the app layer drops cost columns
--   for anyone but the Dono (ADR 0034), so they need no longer stay out. RLS
--   stays staff_read, as for item_costs itself: RLS knows no roles.
-- - Retention: the worker's system scope deletes rows past 12 months (audit)
--   and relayed events past 30 days (outbox). A DELETE reads its rows first,
--   so each purge has a SELECT policy of its own: staff_read needs a user.
-- - The outbox relay runs as encomendo_app in a store's system scope. The
--   FOR ALL tenant_isolation policy goes: with the new grants it would let
--   any scope with a tenant read, change and delete the store's events.
--   Every event written before now is marked published: none had a
--   consumer, and relaying them would email staff about old orders.
-- - encomendo_platform, read-only, only finds the stores with work.
--
-- The data updates lift FORCE RLS per statement inside goose's transaction,
-- as 0016 and 0017 do: encomendo_owner is NOBYPASSRLS and has no policy.

-- +goose Up
ALTER TABLE audit_log
    ADD COLUMN xact_id    xid8,
    ADD COLUMN actor_kind text NOT NULL DEFAULT 'anonymous'
        CHECK (actor_kind IN ('member', 'system', 'store', 'client', 'anonymous'));
ALTER TABLE audit_log NO FORCE ROW LEVEL SECURITY;
UPDATE audit_log SET actor_kind = CASE
    WHEN actor_user_id IS NOT NULL THEN 'member'
    -- the store page's own writes before 0023: its new orders, the customers
    -- store_customer made, and the claims that linked an order to an account
    WHEN action = 'insert' AND table_name IN ('orders', 'order_lines', 'order_items', 'customers') THEN 'store'
    WHEN action = 'update' AND table_name = 'orders' AND old_row ->> 'client_account_id' IS NULL
        AND new_row ->> 'client_account_id' IS NOT NULL THEN 'store'
    ELSE 'anonymous' END;
ALTER TABLE audit_log FORCE ROW LEVEL SECURITY;
-- A member's row names the member: nothing else may claim to be one.
ALTER TABLE audit_log ADD CONSTRAINT audit_log_member_has_user CHECK (actor_kind <> 'member' OR actor_user_id IS NOT NULL);
-- The store page writes only the audit rows of its own new order (0021), and
-- now also only as 'store': it cannot label them as a member's.
DROP POLICY store_own_order ON audit_log;
CREATE POLICY store_own_order ON audit_log AS RESTRICTIVE FOR INSERT TO encomendo_app
    WITH CHECK (CASE WHEN NOT current_is_store() THEN true
        ELSE action = 'insert' AND old_row IS NULL AND actor_user_id IS NULL AND actor_kind = 'store'
            AND table_name IN ('orders', 'order_lines', 'order_items')
            AND store_order_is_new(CASE WHEN table_name = 'orders' THEN (new_row ->> 'id')::uuid
                ELSE (new_row ->> 'order_id')::uuid END) END);
CREATE INDEX audit_log_tenant_xact_idx ON audit_log (tenant_id, xact_id);

-- audit_row as in 0005, plus the transaction and the kind of actor. Inside
-- a store function the caller is encomendo_store_fn, which inserts the two
-- new columns too (grant below).
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION audit_row() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path = pg_catalog, public, pg_temp
    AS $$
DECLARE
    tenant uuid;
    old_row jsonb;
    new_row jsonb;
    actor_kind text;
BEGIN
    IF TG_OP = 'DELETE' THEN
        tenant := OLD.tenant_id;
        IF NOT EXISTS (SELECT 1 FROM tenants WHERE id = tenant) THEN
            RETURN NULL;
        END IF;
    ELSE
        tenant := NEW.tenant_id;
    END IF;
    IF TG_OP <> 'INSERT' THEN
        SELECT jsonb_object_agg(key, value) INTO old_row
        FROM jsonb_each(to_jsonb(OLD)) WHERE key NOT LIKE '%\_hash';
    END IF;
    IF TG_OP <> 'DELETE' THEN
        SELECT jsonb_object_agg(key, value) INTO new_row
        FROM jsonb_each(to_jsonb(NEW)) WHERE key NOT LIKE '%\_hash';
    END IF;
    actor_kind := CASE
        WHEN current_is_system() THEN 'system'
        WHEN current_is_store() THEN 'store'
        WHEN current_user_id() IS NOT NULL THEN 'member'
        WHEN current_client_account_id() IS NOT NULL THEN 'client'
        ELSE 'anonymous' END;
    INSERT INTO audit_log (tenant_id, table_name, action, actor_user_id, old_row, new_row, xact_id, actor_kind)
    VALUES (tenant, TG_TABLE_NAME, lower(TG_OP), current_user_id(), old_row, new_row, pg_current_xact_id(), actor_kind);
    RETURN NULL;
END
$$;
-- +goose StatementEnd
GRANT INSERT (xact_id, actor_kind) ON audit_log TO encomendo_store_fn;

CREATE TRIGGER item_costs_audit AFTER INSERT OR UPDATE OR DELETE ON item_costs
    FOR EACH ROW EXECUTE FUNCTION audit_row();
CREATE TRIGGER suppliers_audit AFTER INSERT OR UPDATE OR DELETE ON suppliers
    FOR EACH ROW EXECUTE FUNCTION audit_row();
CREATE TRIGGER supplier_items_audit AFTER INSERT OR UPDATE OR DELETE ON supplier_items
    FOR EACH ROW EXECUTE FUNCTION audit_row();
CREATE TRIGGER supplier_orders_audit AFTER INSERT OR UPDATE OR DELETE ON supplier_orders
    FOR EACH ROW EXECUTE FUNCTION audit_row();
CREATE TRIGGER purchase_lines_audit AFTER INSERT OR UPDATE OR DELETE ON purchase_lines
    FOR EACH ROW EXECUTE FUNCTION audit_row();
CREATE TRIGGER purchase_line_costs_audit AFTER INSERT OR UPDATE OR DELETE ON purchase_line_costs
    FOR EACH ROW EXECUTE FUNCTION audit_row();
CREATE TRIGGER stock_items_audit AFTER INSERT OR UPDATE OR DELETE ON stock_items
    FOR EACH ROW EXECUTE FUNCTION audit_row();
CREATE TRIGGER stock_movements_audit AFTER INSERT OR UPDATE OR DELETE ON stock_movements
    FOR EACH ROW EXECUTE FUNCTION audit_row();
CREATE TRIGGER production_jobs_audit AFTER INSERT OR UPDATE OR DELETE ON production_jobs
    FOR EACH ROW EXECUTE FUNCTION audit_row();
CREATE TRIGGER production_stages_audit AFTER INSERT OR UPDATE OR DELETE ON production_stages
    FOR EACH ROW EXECUTE FUNCTION audit_row();

GRANT DELETE ON audit_log TO encomendo_app;
CREATE POLICY audit_purge_read ON audit_log FOR SELECT TO encomendo_app
    USING (tenant_id = current_tenant_id() AND current_is_system() AND at < now() - interval '12 months');
CREATE POLICY audit_purge ON audit_log FOR DELETE TO encomendo_app
    USING (tenant_id = current_tenant_id() AND current_is_system() AND at < now() - interval '12 months');

ALTER TABLE outbox_events
    ADD COLUMN attempts        int  NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    ADD COLUMN next_attempt_at timestamptz,
    ADD COLUMN last_error      text CHECK (char_length(last_error) <= 500),
    ADD COLUMN failed_at       timestamptz;
CREATE INDEX outbox_events_pending_idx ON outbox_events (tenant_id, id)
    WHERE published_at IS NULL AND failed_at IS NULL;
ALTER TABLE outbox_events NO FORCE ROW LEVEL SECURITY;
UPDATE outbox_events SET published_at = now() WHERE published_at IS NULL;
ALTER TABLE outbox_events FORCE ROW LEVEL SECURITY;
DROP POLICY tenant_isolation ON outbox_events;
CREATE POLICY outbox_write ON outbox_events FOR INSERT TO encomendo_app
    WITH CHECK (tenant_id = current_tenant_id());
GRANT SELECT, DELETE, UPDATE (published_at, attempts, next_attempt_at, last_error, failed_at)
    ON outbox_events TO encomendo_app;
CREATE POLICY relay_read ON outbox_events FOR SELECT TO encomendo_app
    USING (tenant_id = current_tenant_id() AND current_is_system());
CREATE POLICY relay_update ON outbox_events FOR UPDATE TO encomendo_app
    USING (tenant_id = current_tenant_id() AND current_is_system())
    WITH CHECK (tenant_id = current_tenant_id() AND current_is_system());
CREATE POLICY relay_purge ON outbox_events FOR DELETE TO encomendo_app
    USING (tenant_id = current_tenant_id() AND current_is_system() AND published_at < now() - interval '30 days');
-- Which stores have work, and when: never an event's name or payload. The
-- outbox insert uses no RETURNING, so id, name and payload stay ungranted.
GRANT SELECT (tenant_id, published_at, failed_at, next_attempt_at) ON outbox_events TO encomendo_platform;
CREATE POLICY platform_list ON outbox_events FOR SELECT TO encomendo_platform USING (true);

ALTER TABLE memberships ADD COLUMN notify_store_orders boolean NOT NULL DEFAULT false;
ALTER TABLE memberships NO FORCE ROW LEVEL SECURITY;
ALTER TABLE memberships DISABLE TRIGGER memberships_audit;
UPDATE memberships SET notify_store_orders = true WHERE role = 'owner';
ALTER TABLE memberships ENABLE TRIGGER memberships_audit;
ALTER TABLE memberships FORCE ROW LEVEL SECURITY;
GRANT UPDATE (notify_store_orders) ON memberships TO encomendo_app;

-- +goose Down
REVOKE UPDATE (notify_store_orders) ON memberships FROM encomendo_app;
ALTER TABLE memberships DROP COLUMN notify_store_orders;

DROP POLICY platform_list ON outbox_events;
REVOKE SELECT (tenant_id, published_at, failed_at, next_attempt_at) ON outbox_events FROM encomendo_platform;
DROP POLICY relay_purge ON outbox_events;
DROP POLICY relay_update ON outbox_events;
DROP POLICY relay_read ON outbox_events;
REVOKE SELECT, DELETE, UPDATE ON outbox_events FROM encomendo_app;
DROP POLICY outbox_write ON outbox_events;
CREATE POLICY tenant_isolation ON outbox_events
    USING (tenant_id = current_tenant_id())
    WITH CHECK (tenant_id = current_tenant_id());
DROP INDEX outbox_events_pending_idx;
ALTER TABLE outbox_events DROP COLUMN failed_at, DROP COLUMN last_error,
    DROP COLUMN next_attempt_at, DROP COLUMN attempts;

DROP POLICY audit_purge ON audit_log;
DROP POLICY audit_purge_read ON audit_log;
REVOKE DELETE ON audit_log FROM encomendo_app;

DROP TRIGGER production_stages_audit ON production_stages;
DROP TRIGGER production_jobs_audit ON production_jobs;
DROP TRIGGER stock_movements_audit ON stock_movements;
DROP TRIGGER stock_items_audit ON stock_items;
DROP TRIGGER purchase_line_costs_audit ON purchase_line_costs;
DROP TRIGGER purchase_lines_audit ON purchase_lines;
DROP TRIGGER supplier_orders_audit ON supplier_orders;
DROP TRIGGER supplier_items_audit ON supplier_items;
DROP TRIGGER suppliers_audit ON suppliers;
DROP TRIGGER item_costs_audit ON item_costs;

REVOKE INSERT (xact_id, actor_kind) ON audit_log FROM encomendo_store_fn;
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION audit_row() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path = pg_catalog, public, pg_temp
    AS $$
DECLARE
    tenant uuid;
    old_row jsonb;
    new_row jsonb;
BEGIN
    IF TG_OP = 'DELETE' THEN
        tenant := OLD.tenant_id;
        IF NOT EXISTS (SELECT 1 FROM tenants WHERE id = tenant) THEN
            RETURN NULL;
        END IF;
    ELSE
        tenant := NEW.tenant_id;
    END IF;
    IF TG_OP <> 'INSERT' THEN
        SELECT jsonb_object_agg(key, value) INTO old_row
        FROM jsonb_each(to_jsonb(OLD)) WHERE key NOT LIKE '%\_hash';
    END IF;
    IF TG_OP <> 'DELETE' THEN
        SELECT jsonb_object_agg(key, value) INTO new_row
        FROM jsonb_each(to_jsonb(NEW)) WHERE key NOT LIKE '%\_hash';
    END IF;
    INSERT INTO audit_log (tenant_id, table_name, action, actor_user_id, old_row, new_row)
    VALUES (tenant, TG_TABLE_NAME, lower(TG_OP), current_user_id(), old_row, new_row);
    RETURN NULL;
END
$$;
-- +goose StatementEnd
DROP POLICY store_own_order ON audit_log;
CREATE POLICY store_own_order ON audit_log AS RESTRICTIVE FOR INSERT TO encomendo_app
    WITH CHECK (CASE WHEN NOT current_is_store() THEN true
        ELSE action = 'insert' AND old_row IS NULL AND actor_user_id IS NULL
            AND table_name IN ('orders', 'order_lines', 'order_items')
            AND store_order_is_new(CASE WHEN table_name = 'orders' THEN (new_row ->> 'id')::uuid
                ELSE (new_row ->> 'order_id')::uuid END) END);
ALTER TABLE audit_log DROP CONSTRAINT audit_log_member_has_user;
DROP INDEX audit_log_tenant_xact_idx;
ALTER TABLE audit_log DROP COLUMN actor_kind, DROP COLUMN xact_id;
