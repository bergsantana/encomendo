-- Milestone 6: Produção (ADR 0032; docs/plans/m6-code-design.md section 2.2).
--
-- "Na fila" is not stored: it is read from the orders (in-house items
-- planned, of orders whose purchases may start). A production_jobs row is
-- written on a job's first write (start, assign or take), and keeps the
-- board's stage and the responsável; the order item keeps the status.
--
-- A store that never saved a stage list has the default one, "Em produção",
-- whose id (production.DefaultStageID) is never stored: the first save gives
-- every stage a new id and moves the store's jobs to them (security review
-- of 6.1, H1). Stage rows are keyed by store.
--
-- The stage list and the jobs are staff data (an assignee is a team
-- member): staff_only, no client policy, no audit trigger. The weekly
-- capacity is a tenant setting, because the order context reads it to
-- forecast in-house items and never depends on production (ADR 0032).

-- +goose Up

CREATE TABLE production_stage_lists (
    tenant_id  uuid        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    version    int         NOT NULL DEFAULT 1 CHECK (version >= 1),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id)
);

CREATE TABLE production_stages (
    tenant_id  uuid        NOT NULL,
    id         uuid        NOT NULL,
    position   int         NOT NULL CHECK (position BETWEEN 1 AND 10),
    name       text        NOT NULL CHECK (char_length(name) BETWEEN 1 AND 40),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, id),
    CONSTRAINT production_stages_position_key UNIQUE (tenant_id, position) DEFERRABLE INITIALLY DEFERRED,
    FOREIGN KEY (tenant_id) REFERENCES production_stage_lists (tenant_id) ON DELETE CASCADE
);

CREATE TABLE production_jobs (
    tenant_id     uuid        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    id            uuid        NOT NULL,
    order_id      uuid        NOT NULL,
    order_item_id uuid        NOT NULL,
    state         text        NOT NULL CHECK (state IN ('queued', 'in_stage', 'done')),
    stage_id      uuid,       -- no key: the default stage has no row
    assignee      uuid,       -- a member; the app checks it (production.Members)
    version       int         NOT NULL DEFAULT 1 CHECK (version >= 1),
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (id),
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, order_item_id),
    FOREIGN KEY (tenant_id, order_id) REFERENCES orders (tenant_id, id),
    FOREIGN KEY (tenant_id, order_id, order_item_id) REFERENCES order_items (tenant_id, order_id, id) ON DELETE CASCADE,
    CHECK ((state = 'in_stage') = (stage_id IS NOT NULL))
);
CREATE INDEX production_jobs_tenant_stage_idx ON production_jobs (tenant_id, stage_id) WHERE state = 'in_stage';

-- "Capacidade por semana": in-house units started per week; null for no
-- limit (the domain's 0).
ALTER TABLE tenant_settings ADD COLUMN weekly_capacity int CHECK (weekly_capacity BETWEEN 1 AND 100000);
GRANT UPDATE (weekly_capacity) ON tenant_settings TO encomendo_app;

-- The day an in-house item's production started (the capacity plan counts
-- the units started each week): staff and worker data, beside stock_state.
ALTER TABLE order_item_progress ADD COLUMN started_on date;
GRANT UPDATE (started_on) ON order_item_progress TO encomendo_app;

-- History entries of a move between stages.
ALTER TABLE order_status_history DROP CONSTRAINT order_status_history_kind_check;
ALTER TABLE order_status_history ADD CONSTRAINT order_status_history_kind_check
    CHECK (kind IN ('created', 'status', 'item', 'backup_supplier', 'payment', 'payment_voided', 'released',
        'date', 'changed', 'tracking_link', 'cancelled', 'promised_date', 'stock_reserved', 'out_of_stock',
        'stock_defect', 'production_stage'));

ALTER TABLE production_stage_lists ENABLE ROW LEVEL SECURITY;
ALTER TABLE production_stage_lists FORCE ROW LEVEL SECURITY;
CREATE POLICY staff_only ON production_stage_lists
    USING (tenant_id = current_tenant_id() AND current_user_id() IS NOT NULL)
    WITH CHECK (tenant_id = current_tenant_id() AND current_user_id() IS NOT NULL);

ALTER TABLE production_stages ENABLE ROW LEVEL SECURITY;
ALTER TABLE production_stages FORCE ROW LEVEL SECURITY;
CREATE POLICY staff_only ON production_stages
    USING (tenant_id = current_tenant_id() AND current_user_id() IS NOT NULL)
    WITH CHECK (tenant_id = current_tenant_id() AND current_user_id() IS NOT NULL);

ALTER TABLE production_jobs ENABLE ROW LEVEL SECURITY;
ALTER TABLE production_jobs FORCE ROW LEVEL SECURITY;
CREATE POLICY staff_only ON production_jobs
    USING (tenant_id = current_tenant_id() AND current_user_id() IS NOT NULL)
    WITH CHECK (tenant_id = current_tenant_id() AND current_user_id() IS NOT NULL);

GRANT SELECT, INSERT ON production_stage_lists TO encomendo_app;
GRANT UPDATE (version, updated_at) ON production_stage_lists TO encomendo_app;
GRANT SELECT, INSERT, DELETE ON production_stages TO encomendo_app;
GRANT SELECT, INSERT ON production_jobs TO encomendo_app;
GRANT UPDATE (state, stage_id, assignee, version, updated_at) ON production_jobs TO encomendo_app;

-- +goose Down
ALTER TABLE order_status_history NO FORCE ROW LEVEL SECURITY;
DELETE FROM order_status_history WHERE kind = 'production_stage';
ALTER TABLE order_status_history FORCE ROW LEVEL SECURITY;
ALTER TABLE order_status_history DROP CONSTRAINT order_status_history_kind_check;
ALTER TABLE order_status_history ADD CONSTRAINT order_status_history_kind_check
    CHECK (kind IN ('created', 'status', 'item', 'backup_supplier', 'payment', 'payment_voided', 'released',
        'date', 'changed', 'tracking_link', 'cancelled', 'promised_date', 'stock_reserved', 'out_of_stock',
        'stock_defect'));
REVOKE UPDATE (started_on) ON order_item_progress FROM encomendo_app;
ALTER TABLE order_item_progress DROP COLUMN started_on;
REVOKE UPDATE (weekly_capacity) ON tenant_settings FROM encomendo_app;
ALTER TABLE tenant_settings DROP COLUMN weekly_capacity;
DROP TABLE production_jobs;
DROP TABLE production_stages;
DROP TABLE production_stage_lists;
