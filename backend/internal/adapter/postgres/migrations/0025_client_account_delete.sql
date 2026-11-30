-- "Excluir minha conta" (ADR 0034): a client account can go, and every
-- store keeps its orders.
--
-- An account cannot simply be deleted while orders point at it: the
-- ON DELETE SET NULL of orders.client_account_id is an UPDATE made by the
-- table's owner, which the guard trigger of 0021 refuses, and the orders'
-- audit rows need their store's tenant. So client_unlink_own_orders() unlinks
-- the caller's orders first, store by store, as encomendo_store_fn (the one
-- role the guard lets change that column). The repository then deletes the
-- account itself with encomendo_app's own grants (0002), in the same
-- transaction: its login codes, and the account, whose identities, refresh
-- families and tokens go with it by cascade.
--
-- - It takes no parameter: it acts on current_client_account_id(), and only
--   in a client's own scope (no user, no store page, no system flag), so no
--   one can name another account.
-- - The caller's tenant setting is put back on every exit, so a store's
--   tenant set inside the loop never outlives the call: the client's
--   transaction must never read a store's rows through tenant_read. The
--   loop runs in its own block; if anything in it fails, the block's
--   rollback undoes the set_config calls with the rest of its work, and the
--   error goes on. On success the function restores the value itself. (A
--   SET clause on the function would do this too, but only a superuser may
--   attach a custom setting such as app.tenant_id to a function.)
-- - No lock is taken on the account: a claim that links another order
--   while this runs makes the repository's DELETE of the account cascade
--   into the guard trigger, and the whole transaction fails, safely; the
--   client tries again.
-- - The stores are collected before any setting changes, while the client
--   read policy (store_fn_read, tenant unset) still applies.
-- - Each unlinked order gets "O cliente excluiu a conta" (kind
--   client_deleted, no user, no detail about the account). Its tracking
--   link is not rotated: the client left on their own, and the link in
--   their messages is still theirs.
-- - customers.client_account_id is never written (ADR 0033), so there is
--   nothing to clear there.
-- - History ids: rows written by a store function take gen_random_uuid(),
--   like the rows triggers write (docs/architecture.md section 7); the
--   history is ordered by "at".

-- +goose Up
ALTER TABLE order_status_history DROP CONSTRAINT order_status_history_kind_check;
ALTER TABLE order_status_history ADD CONSTRAINT order_status_history_kind_check
    CHECK (kind IN ('created', 'status', 'item', 'backup_supplier', 'payment', 'payment_voided', 'released',
        'date', 'changed', 'tracking_link', 'cancelled', 'promised_date', 'stock_reserved', 'out_of_stock',
        'stock_defect', 'production_stage', 'alert', 'client_linked', 'client_unlinked', 'client_deleted'));

-- +goose StatementBegin
CREATE FUNCTION client_unlink_own_orders() RETURNS int
    LANGUAGE plpgsql VOLATILE SECURITY DEFINER
    SET search_path = pg_catalog, public, pg_temp
    AS $$
DECLARE
    original text := current_setting('app.tenant_id', true);
    account uuid := current_client_account_id();
    stores uuid[];
    store uuid;
    unlinked int := 0;
    n int;
BEGIN
    IF account IS NULL OR current_user_id() IS NOT NULL OR current_is_store() OR current_is_system() THEN
        RAISE EXCEPTION 'client_unlink_own_orders runs only in a client account''s own scope' USING ERRCODE = '42501';
    END IF;
    SELECT coalesce(array_agg(DISTINCT o.tenant_id), '{}') INTO stores
    FROM orders o WHERE o.client_account_id = account;
    BEGIN
        FOREACH store IN ARRAY stores LOOP
            PERFORM set_config('app.tenant_id', store::text, true);
            WITH gone AS (
                UPDATE orders o SET client_account_id = NULL
                WHERE o.tenant_id = store AND o.client_account_id = account
                RETURNING o.tenant_id, o.id
            )
            INSERT INTO order_status_history (tenant_id, id, order_id, kind, by_user, at, detail)
            SELECT g.tenant_id, gen_random_uuid(), g.id, 'client_deleted', NULL, now(), '{}'::jsonb FROM gone g;
            GET DIAGNOSTICS n = ROW_COUNT;
            unlinked := unlinked + n;
        END LOOP;
    EXCEPTION WHEN OTHERS THEN
        RAISE; -- the block's rollback has already put app.tenant_id back
    END;
    PERFORM set_config('app.tenant_id', coalesce(original, ''), true);
    RETURN unlinked;
END
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION client_unlink_own_orders() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION client_unlink_own_orders() TO encomendo_app;
-- It already holds SELECT and UPDATE (client_account_id) on orders (0021).
GRANT INSERT (tenant_id, id, order_id, kind, by_user, at, detail) ON order_status_history TO encomendo_store_fn;
-- ALTER … OWNER needs the new owner to hold CREATE on the schema, for that
-- statement only (as in 0021).
GRANT CREATE ON SCHEMA public TO encomendo_store_fn;
ALTER FUNCTION client_unlink_own_orders() OWNER TO encomendo_store_fn;
REVOKE CREATE ON SCHEMA public FROM encomendo_store_fn;

-- +goose Down
DROP FUNCTION client_unlink_own_orders();
REVOKE INSERT (tenant_id, id, order_id, kind, by_user, at, detail) ON order_status_history FROM encomendo_store_fn;
ALTER TABLE order_status_history NO FORCE ROW LEVEL SECURITY;
DELETE FROM order_status_history WHERE kind = 'client_deleted';
ALTER TABLE order_status_history FORCE ROW LEVEL SECURITY;
ALTER TABLE order_status_history DROP CONSTRAINT order_status_history_kind_check;
ALTER TABLE order_status_history ADD CONSTRAINT order_status_history_kind_check
    CHECK (kind IN ('created', 'status', 'item', 'backup_supplier', 'payment', 'payment_voided', 'released',
        'date', 'changed', 'tracking_link', 'cancelled', 'promised_date', 'stock_reserved', 'out_of_stock',
        'stock_defect', 'production_stage', 'alert', 'client_linked', 'client_unlinked'));
