-- Milestone 6: the daily Pode atrasar / Atrasada check of cmd/worker (ADR
-- 0032; docs/plans/m6-code-design.md section 2.3).
--
-- The worker lists the stores as encomendo_platform, which reads only each
-- store's id, status, time zone and last check, and writes nothing. It then
-- checks each store as encomendo_app in that store's own scope with the
-- system principal: a tenant, no user and app.system = 'on'. Its tables use
-- system_or_staff, so a store page scope (a tenant, no user, no system)
-- reads and writes none of them (security review of 6.1, M1).
--
-- encomendo_platform is created outside migrations, as the other roles are
-- (deploy/postgres/init.sql for new databases; deploy/README.md for an
-- existing one). This migration fails until it exists, on purpose: the
-- worker cannot run without it.
--
-- order_alert_marks holds "Pode atrasar" state: it never gets a client
-- policy, and no client view reads it (code design, section 7).

-- +goose Up

-- The day the worker last checked each store, in the store's time zone.
CREATE TABLE daily_checks (
    tenant_id  uuid        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    checked_on date        NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id)
);

-- An alert the history already noted and that is still on. A new alert
-- gets a mark and an "alert" history entry; a mark whose alert cleared goes.
CREATE TABLE order_alert_marks (
    tenant_id     uuid        NOT NULL,
    order_item_id uuid        NOT NULL,
    kind          text        NOT NULL CHECK (kind IN ('at_risk', 'late')),
    since         date        NOT NULL,
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, order_item_id, kind),
    FOREIGN KEY (tenant_id, order_item_id) REFERENCES order_items (tenant_id, id) ON DELETE CASCADE
);

-- The daily check's history entries.
ALTER TABLE order_status_history DROP CONSTRAINT order_status_history_kind_check;
ALTER TABLE order_status_history ADD CONSTRAINT order_status_history_kind_check
    CHECK (kind IN ('created', 'status', 'item', 'backup_supplier', 'payment', 'payment_voided', 'released',
        'date', 'changed', 'tracking_link', 'cancelled', 'promised_date', 'stock_reserved', 'out_of_stock',
        'stock_defect', 'production_stage', 'alert'));

ALTER TABLE daily_checks ENABLE ROW LEVEL SECURITY;
ALTER TABLE daily_checks FORCE ROW LEVEL SECURITY;
CREATE POLICY system_or_staff ON daily_checks
    USING (tenant_id = current_tenant_id() AND (current_user_id() IS NOT NULL OR current_is_system()))
    WITH CHECK (tenant_id = current_tenant_id() AND (current_user_id() IS NOT NULL OR current_is_system()));

ALTER TABLE order_alert_marks ENABLE ROW LEVEL SECURITY;
ALTER TABLE order_alert_marks FORCE ROW LEVEL SECURITY;
CREATE POLICY system_or_staff ON order_alert_marks
    USING (tenant_id = current_tenant_id() AND (current_user_id() IS NOT NULL OR current_is_system()))
    WITH CHECK (tenant_id = current_tenant_id() AND (current_user_id() IS NOT NULL OR current_is_system()));

GRANT SELECT, INSERT ON daily_checks TO encomendo_app;
GRANT UPDATE (checked_on, updated_at) ON daily_checks TO encomendo_app;
GRANT SELECT, INSERT, DELETE ON order_alert_marks TO encomendo_app;

-- The platform role lists stores, and nothing else.
GRANT USAGE ON SCHEMA public TO encomendo_platform;
GRANT SELECT (id, status) ON tenants TO encomendo_platform;
GRANT SELECT (tenant_id, time_zone) ON tenant_settings TO encomendo_platform;
GRANT SELECT (tenant_id, checked_on) ON daily_checks TO encomendo_platform;
CREATE POLICY platform_list ON tenants FOR SELECT TO encomendo_platform USING (true);
CREATE POLICY platform_list ON tenant_settings FOR SELECT TO encomendo_platform USING (true);
CREATE POLICY platform_list ON daily_checks FOR SELECT TO encomendo_platform USING (true);

-- A function a later migration creates is no one's to run until it says so
-- (security review of 6.5, N5): every app function so far revokes PUBLIC by
-- hand, and one that forgot would open to encomendo_platform.
ALTER DEFAULT PRIVILEGES FOR ROLE encomendo_owner IN SCHEMA public REVOKE EXECUTE ON FUNCTIONS FROM PUBLIC;

-- +goose Down
ALTER DEFAULT PRIVILEGES FOR ROLE encomendo_owner IN SCHEMA public GRANT EXECUTE ON FUNCTIONS TO PUBLIC;
DROP POLICY platform_list ON daily_checks;
DROP POLICY platform_list ON tenant_settings;
DROP POLICY platform_list ON tenants;
REVOKE SELECT (tenant_id, time_zone) ON tenant_settings FROM encomendo_platform;
REVOKE SELECT (id, status) ON tenants FROM encomendo_platform;
REVOKE USAGE ON SCHEMA public FROM encomendo_platform;
ALTER TABLE order_status_history NO FORCE ROW LEVEL SECURITY;
DELETE FROM order_status_history WHERE kind = 'alert';
ALTER TABLE order_status_history FORCE ROW LEVEL SECURITY;
ALTER TABLE order_status_history DROP CONSTRAINT order_status_history_kind_check;
ALTER TABLE order_status_history ADD CONSTRAINT order_status_history_kind_check
    CHECK (kind IN ('created', 'status', 'item', 'backup_supplier', 'payment', 'payment_voided', 'released',
        'date', 'changed', 'tracking_link', 'cancelled', 'promised_date', 'stock_reserved', 'out_of_stock',
        'stock_defect', 'production_stage'));
DROP TABLE order_alert_marks;
DROP TABLE daily_checks;
