-- 0045: plans and billing (ADR 0049 section 12, PR 3 of
-- docs/plans/plans-and-billing.md). Additive: nothing behaves differently
-- until the app uses the new tables, and while BILLING_ENABLED is off no
-- trial starts, so no fee or status changes (C16).
--
--   - billing_plans is the plan catalogue (C2), global like templates and
--     status_workflows: every store reads the same rows and no role writes
--     them. It is seeded with version 1 of ADR 0049 section 1, which equals
--     testkit.BillingPlanSeed (migration_0045_test.go). A price change is a
--     migration that adds a version; subscriptions and invoices keep
--     pointing to the exact (key, cycle, version) row.
--   - subscriptions: one per store, as billing.Subscription keeps it. Every
--     billing date is a calendar day in Brazil's time (C6), so the trial's
--     end, the period, the pending change's and the cancel's days and the
--     grace's end are dates; only the suspension and the requests are
--     instants. The Dados de cobrança keep the document masked only (C15).
--     The pending change, the cancel, the details and the terms are each
--     all or none, and each state has the shape the domain restores.
--   - billing_invoices: Encomendo's invoices to the store (Faturas). One
--     invoice that is not void per subscription, kind and period start, so
--     a replayed worker step issues nothing twice and a voided invoice can
--     be issued again (C22): a partial unique index, not a constraint. It
--     holds prorations too: a proration starts on the day of its upgrade,
--     and the domain refuses a second upgrade with a proration on the same
--     day (billing.ErrUpgradedToday), so two staff requests racing on one
--     day get one invoice and a unique violation, never two prorations.
--   - billing_payments: each Asaas payment for an invoice, with the
--     "Acréscimo do cartão" (surcharge_cents) of a yearly invoice paid in
--     installments, which never counts towards the invoice.
--   - billing_events is the inbox of the parent account's webhook (written
--     by 0046's asaas_billing_event only); billing_notices the e-mails
--     already sent, once per store, kind and day.
--
-- Row level security: system_or_staff plus the restrictive not_store on all
-- five tenant tables (0029): the store page and client scopes read none.
-- What staff may write is narrowed further:
--
--   - subscriptions: staff insert only the row every store starts with
--     (billing.New: trialing, the trial not started, nothing else set).
--     Column grants keep the ids and created_at; subscriptions_staff_guard
--     keeps the rest of ADR 0049 section 12 outside the system scope (see
--     the function).
--   - billing_invoices: staff insert only an open proration (subscription
--     active) or an open reactivation (subscription cancelled, at most one
--     open, at the plan's current price); every update is the system's.
--   - billing_payments: staff insert only a payment being created ("Pagar")
--     for an open invoice, at its amount; every update is the system's.
--   - billing_events and billing_notices: the system's alone.
--
-- tenants.status widens to 'unpaid' (C4). Only billing_sync_tenant writes it,
-- and the fee (C3, C25): a SECURITY DEFINER trigger owned by encomendo_billing_fn,
-- a NOLOGIN role made outside the migrations like encomendo_store_fn
-- (deploy/postgres/init.sql, init-prod.sh, deploy/README.md "The billing
-- trigger's role"). The migration stops at its first statement until that
-- role exists. encomendo_app still has no write on either column.
--
-- The worker's lists read, as encomendo_platform, a subscription's store,
-- state and next action, and an inbox event's store and progress.
--
-- Audit (ADR 0034): subscriptions (an update that changes only the next
-- action, the version or the update time is no entry) and billing_invoices,
-- in domain/audit's catalogue. The masked document is the only document the
-- log ever sees. billing_payments, billing_events and billing_notices are
-- not audited: the invoice's state says what a payment did.
--
-- Backfill: one subscription per existing store, trialing on Profissional
-- mensal version 1 with no trial end, so the trigger changes nothing (ADR
-- 0049 section 12).

-- +goose Up

-- +goose StatementBegin
DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_catalog.pg_roles WHERE rolname = 'encomendo_billing_fn') THEN
        RAISE EXCEPTION 'role encomendo_billing_fn does not exist: create it first (deploy/README.md, "The billing trigger''s role")';
    END IF;
END
$$;
-- +goose StatementEnd

ALTER TABLE tenants DROP CONSTRAINT tenants_status_check;
ALTER TABLE tenants ADD CONSTRAINT tenants_status_check CHECK (status IN ('active', 'suspended', 'unpaid'));

-- Global, not tenant-scoped: Encomendo's own price list, the same for every
-- store. No RLS; encomendo_app may only read it.
CREATE TABLE billing_plans (
    key              text        NOT NULL CHECK (key IN ('basico', 'profissional', 'avancado')),
    cycle            text        NOT NULL CHECK (cycle IN ('monthly', 'yearly')),
    version          int         NOT NULL CHECK (version >= 1),
    price_cents      bigint      NOT NULL CHECK (price_cents BETWEEN 1 AND 100000000),
    currency         char(3)     NOT NULL DEFAULT 'BRL' CHECK (currency = 'BRL'),
    fee_basis_points smallint    NOT NULL CHECK (fee_basis_points BETWEEN 1 AND 1000),
    rank             smallint    NOT NULL CHECK (rank >= 1),
    features         text[]      NOT NULL DEFAULT '{}' CHECK (features <@ ARRAY['ads', 'leads', 'campaigns']),
    created_at       timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (key, cycle, version)
);

INSERT INTO billing_plans (key, cycle, version, price_cents, fee_basis_points, rank, features) VALUES
    ('basico',       'monthly', 1,   5000, 100, 1, '{}'),
    ('basico',       'yearly',  1,  50000,  85, 1, '{}'),
    ('profissional', 'monthly', 1,  11000,  70, 2, '{ads,leads,campaigns}'),
    ('profissional', 'yearly',  1,  80000,  60, 2, '{ads,leads,campaigns}'),
    ('avancado',     'monthly', 1,  22000,  25, 3, '{ads,leads,campaigns}'),
    ('avancado',     'yearly',  1, 180000,  21, 3, '{ads,leads,campaigns}');

GRANT SELECT ON billing_plans TO encomendo_app;

CREATE TABLE subscriptions (
    tenant_id               uuid        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    id                      uuid        NOT NULL,
    state                   text        NOT NULL
        CHECK (state IN ('trialing', 'active', 'past_due', 'suspended', 'cancelled')),
    plan_key                text        NOT NULL,
    plan_cycle              text        NOT NULL,
    plan_version            int         NOT NULL,
    -- The trial's end, the first period's first day; null until the trial
    -- starts (one per store, C20).
    trial_ends_on           date,
    period_start            date,
    period_end              date,
    -- The pending change (billing.PendingChange); its day is null only for
    -- the plan chosen to reactivate a cancelled subscription.
    pending_plan_key        text,
    pending_plan_cycle      text,
    pending_plan_version    int,
    pending_effective_on    date,
    -- The Dono's cancel (billing.CancelFact): pending while trialing or
    -- active, kept on a cancelled subscription as the day it took effect.
    cancel_effective_on     date,
    cancel_requested_by     uuid,
    cancel_requested_at     timestamptz,
    grace_ends_on           date,
    suspended_at            timestamptz,
    asaas_customer_id       text        UNIQUE CHECK (char_length(asaas_customer_id) BETWEEN 1 AND 100),
    asaas_subscription_id   text        UNIQUE CHECK (char_length(asaas_subscription_id) BETWEEN 1 AND 100),
    -- The Dados de cobrança (C15): the whole CPF or CNPJ goes to Asaas and
    -- is never stored.
    billing_name            text        CHECK (char_length(billing_name) BETWEEN 1 AND 100),
    billing_email           text        CHECK (char_length(billing_email) BETWEEN 3 AND 254),
    billing_document_masked text        CHECK (char_length(billing_document_masked) BETWEEN 1 AND 30),
    terms_version           int         CHECK (terms_version >= 1),
    terms_accepted_by       uuid,
    terms_accepted_at       timestamptz,
    -- When the worker's Advance next has something to do
    -- (Subscription.NextActionAt); null when nothing is dated.
    next_action_at          timestamptz,
    version                 int         NOT NULL DEFAULT 1 CHECK (version >= 1),
    created_at              timestamptz NOT NULL DEFAULT now(),
    updated_at              timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (id),
    UNIQUE (tenant_id),
    UNIQUE (tenant_id, id),
    FOREIGN KEY (plan_key, plan_cycle, plan_version) REFERENCES billing_plans (key, cycle, version),
    FOREIGN KEY (pending_plan_key, pending_plan_cycle, pending_plan_version) REFERENCES billing_plans (key, cycle, version),
    CHECK ((period_start IS NULL) = (period_end IS NULL) AND period_end > period_start),
    CHECK (num_nulls(pending_plan_key, pending_plan_cycle, pending_plan_version) IN (0, 3)),
    CHECK (pending_effective_on IS NULL OR pending_plan_key IS NOT NULL),
    CHECK (num_nulls(cancel_effective_on, cancel_requested_by, cancel_requested_at) IN (0, 3)),
    -- At most one pending fact; a cancelled subscription keeps its cancel
    -- next to the reactivation choice.
    CHECK (pending_plan_key IS NULL OR cancel_effective_on IS NULL OR state = 'cancelled'),
    CHECK (num_nulls(billing_name, billing_email, billing_document_masked) IN (0, 3)),
    CHECK (num_nulls(terms_version, terms_accepted_by, terms_accepted_at) IN (0, 3)),
    -- The shape of each state, as billing.RestoreSubscription accepts it: a
    -- pending change or cancel of the trial falls on its end, one of a
    -- period at its end or later, and the reactivation choice has no day.
    -- Every branch is true or false, never null, so none passes by a null.
    CONSTRAINT subscriptions_state_shape CHECK (CASE state
        WHEN 'trialing' THEN period_start IS NULL AND grace_ends_on IS NULL AND suspended_at IS NULL
            AND (trial_ends_on IS NOT NULL OR (pending_plan_key IS NULL AND cancel_effective_on IS NULL))
            AND (pending_plan_key IS NULL OR pending_effective_on IS NOT DISTINCT FROM trial_ends_on)
            AND (cancel_effective_on IS NULL OR cancel_effective_on IS NOT DISTINCT FROM trial_ends_on)
        WHEN 'active' THEN period_start IS NOT NULL AND grace_ends_on IS NULL AND suspended_at IS NULL
            AND (pending_plan_key IS NULL OR coalesce(pending_effective_on >= period_end, false))
            AND (cancel_effective_on IS NULL OR cancel_effective_on > period_start)
        WHEN 'past_due' THEN period_start IS NOT NULL AND grace_ends_on IS NOT NULL AND suspended_at IS NULL
            AND cancel_effective_on IS NULL
            AND (pending_plan_key IS NULL OR coalesce(pending_effective_on >= period_end, false))
        WHEN 'suspended' THEN period_start IS NOT NULL AND suspended_at IS NOT NULL AND cancel_effective_on IS NULL
            AND (pending_plan_key IS NULL OR coalesce(pending_effective_on >= period_end, false))
        WHEN 'cancelled' THEN cancel_effective_on IS NOT NULL AND grace_ends_on IS NULL AND pending_effective_on IS NULL
    END)
);

CREATE TABLE billing_invoices (
    tenant_id       uuid        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    id              uuid        NOT NULL,
    subscription_id uuid        NOT NULL,
    kind            text        NOT NULL CHECK (kind IN ('first', 'renewal', 'proration', 'reactivation')),
    plan_key        text        NOT NULL,
    plan_cycle      text        NOT NULL,
    plan_version    int         NOT NULL,
    period_start    date        NOT NULL,
    period_end      date        NOT NULL,
    -- From R$ 5,00, Asaas's minimum (billing.MinInvoiceCents), to twice the
    -- largest price a plan may have (a proration with the next period paid).
    amount_cents    bigint      NOT NULL CHECK (amount_cents BETWEEN 500 AND 200000000),
    currency        char(3)     NOT NULL DEFAULT 'BRL' CHECK (currency = 'BRL'),
    due_date        date        NOT NULL,
    state           text        NOT NULL DEFAULT 'open' CHECK (state IN ('open', 'paid', 'void')),
    paid_at         timestamptz,
    void_reason     text        CHECK (void_reason IN ('reissued', 'cancelled', 'superseded')),
    issued_at       timestamptz NOT NULL,
    version         int         NOT NULL DEFAULT 1 CHECK (version >= 1),
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (id),
    UNIQUE (tenant_id, id),
    FOREIGN KEY (tenant_id, subscription_id) REFERENCES subscriptions (tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (plan_key, plan_cycle, plan_version) REFERENCES billing_plans (key, cycle, version),
    CHECK (period_end > period_start),
    CHECK ((state = 'paid') = (paid_at IS NOT NULL)),
    CHECK ((state = 'void') = (void_reason IS NOT NULL))
);
CREATE UNIQUE INDEX billing_invoices_period_key ON billing_invoices (tenant_id, subscription_id, kind, period_start)
    WHERE state <> 'void';
-- At most one open reactivation (ADR 0049 section 12), against two staff
-- requests at once; the policy below says the same for a clear refusal.
CREATE UNIQUE INDEX billing_invoices_one_open_reactivation ON billing_invoices (tenant_id, subscription_id)
    WHERE kind = 'reactivation' AND state = 'open';
CREATE INDEX billing_invoices_tenant_open_idx ON billing_invoices (tenant_id, subscription_id, due_date)
    WHERE state = 'open';

CREATE TABLE billing_payments (
    tenant_id             uuid        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    id                    uuid        NOT NULL, -- Asaas's externalReference
    invoice_id            uuid        NOT NULL,
    source                text        NOT NULL CHECK (source IN ('subscription', 'one_off', 'installments')),
    installments          smallint    NOT NULL DEFAULT 1 CHECK (installments BETWEEN 1 AND 12),
    amount_cents          bigint      NOT NULL CHECK (amount_cents BETWEEN 1 AND 200000000),
    -- The "Acréscimo do cartão" the Dono pays on 12x (Q2); never part of
    -- the invoice.
    surcharge_cents       bigint      NOT NULL DEFAULT 0 CHECK (surcharge_cents BETWEEN 0 AND 200000000),
    currency              char(3)     NOT NULL DEFAULT 'BRL' CHECK (currency = 'BRL'),
    state                 text        NOT NULL DEFAULT 'creating' CHECK (state IN ('creating', 'pending', 'confirmed',
        'refund_due', 'refunded', 'cancelled', 'charged_back')),
    method                text        CHECK (method IN ('pix', 'boleto', 'card')),
    asaas_payment_id      text        CHECK (char_length(asaas_payment_id) BETWEEN 1 AND 100),
    asaas_installment_id  text        CHECK (char_length(asaas_installment_id) BETWEEN 1 AND 100),
    asaas_subscription_id text        CHECK (char_length(asaas_subscription_id) BETWEEN 1 AND 100),
    invoice_url           text        CHECK (char_length(invoice_url) BETWEEN 1 AND 2000),
    confirmed_at          timestamptz,
    version               int         NOT NULL DEFAULT 1 CHECK (version >= 1),
    created_at            timestamptz NOT NULL DEFAULT now(),
    updated_at            timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (id),
    UNIQUE (tenant_id, id),
    -- Asaas's ids are global on Encomendo's parent account, and only the
    -- system writes them.
    UNIQUE (asaas_payment_id),
    UNIQUE (asaas_installment_id),
    FOREIGN KEY (tenant_id, invoice_id) REFERENCES billing_invoices (tenant_id, id) ON DELETE CASCADE,
    CHECK (source = 'installments' OR (installments = 1 AND surcharge_cents = 0)),
    -- Confirmed once: then refund_due, refunded or charged back.
    CHECK ((state IN ('confirmed', 'refund_due', 'refunded', 'charged_back')) = (confirmed_at IS NOT NULL)),
    CHECK ((confirmed_at IS NULL) = (method IS NULL)),
    CHECK (state IN ('creating', 'cancelled') OR asaas_payment_id IS NOT NULL)
);
CREATE INDEX billing_payments_tenant_invoice_idx ON billing_payments (tenant_id, invoice_id);

-- The parent account's webhook inbox, as charge_events (0029).
CREATE TABLE billing_events (
    tenant_id       uuid        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    id              uuid        NOT NULL,
    asaas_event_id  text        NOT NULL CHECK (char_length(asaas_event_id) BETWEEN 1 AND 200),
    event_type      text        NOT NULL CHECK (char_length(event_type) BETWEEN 1 AND 100),
    body            jsonb       CHECK (octet_length(body::text) <= 262144),
    received_at     timestamptz NOT NULL DEFAULT now(),
    processed_at    timestamptz,
    next_attempt_at timestamptz,
    failed_at       timestamptz,
    attempts        int         NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    last_error      text        CHECK (char_length(last_error) <= 500),
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (id),
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, asaas_event_id),
    CHECK (processed_at IS NULL OR failed_at IS NULL),
    CHECK ((processed_at IS NULL AND failed_at IS NULL) = (body IS NOT NULL))
);
CREATE INDEX billing_events_tenant_pending_idx ON billing_events (tenant_id, received_at)
    WHERE processed_at IS NULL AND failed_at IS NULL;

-- The e-mails already sent (Remind), append-only: one per store, kind and
-- the billing day it is about (a trial's end, an invoice's due date), so a
-- replayed round sends nothing twice.
CREATE TABLE billing_notices (
    tenant_id   uuid        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    id          uuid        NOT NULL,
    kind        text        NOT NULL CHECK (kind ~ '^[a-z][a-z0-9_]{1,59}$'),
    notice_date date        NOT NULL,
    created_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (id),
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, kind, notice_date)
);

-- Row level security: system_or_staff and the 0021 fence on all five, as
-- 0029's tables.
-- +goose StatementBegin
DO $$
DECLARE
    t text;
BEGIN
    FOREACH t IN ARRAY ARRAY['subscriptions', 'billing_invoices', 'billing_payments', 'billing_events',
        'billing_notices'] LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
        EXECUTE format('CREATE POLICY system_or_staff ON %I
            USING (tenant_id = current_tenant_id() AND (current_user_id() IS NOT NULL OR current_is_system()))
            WITH CHECK (tenant_id = current_tenant_id() AND (current_user_id() IS NOT NULL OR current_is_system()))', t);
        EXECUTE format('CREATE POLICY not_store ON %I AS RESTRICTIVE FOR ALL TO encomendo_app
            USING (NOT current_is_store()) WITH CHECK (NOT current_is_store())', t);
    END LOOP;
END
$$;
-- +goose StatementEnd

-- Staff insert only the row billing.New makes: trialing on the trial plan,
-- the trial not started, nothing else set. Every other row is the system's.
CREATE POLICY staff_insert_new ON subscriptions AS RESTRICTIVE FOR INSERT TO encomendo_app
    WITH CHECK (current_is_system() OR (state = 'trialing' AND trial_ends_on IS NULL
        AND plan_key = 'profissional' AND plan_cycle = 'monthly' AND next_action_at IS NULL
        AND num_nonnulls(billing_name, terms_version, asaas_customer_id, asaas_subscription_id) = 0));

-- Staff insert an open proration of an active subscription (an upgrade,
-- ADR 0049 section 4), or the one open reactivation of a cancelled one, at
-- the current price of its plan (section 3). Everything else, voiding and
-- re-issuing included, is the worker's (C22).
CREATE POLICY staff_insert_open ON billing_invoices AS RESTRICTIVE FOR INSERT TO encomendo_app
    WITH CHECK (current_is_system() OR (state = 'open' AND paid_at IS NULL AND void_reason IS NULL AND (
        (kind = 'proration' AND EXISTS (SELECT 1 FROM subscriptions s
            WHERE s.tenant_id = billing_invoices.tenant_id AND s.id = billing_invoices.subscription_id
              AND s.state = 'active'))
        OR (kind = 'reactivation'
            AND EXISTS (SELECT 1 FROM subscriptions s
                WHERE s.tenant_id = billing_invoices.tenant_id AND s.id = billing_invoices.subscription_id
                  AND s.state = 'cancelled')
            AND EXISTS (SELECT 1 FROM billing_plans p
                WHERE p.key = billing_invoices.plan_key AND p.cycle = billing_invoices.plan_cycle
                  AND p.version = billing_invoices.plan_version AND p.price_cents = billing_invoices.amount_cents
                  AND NOT EXISTS (SELECT 1 FROM billing_plans q
                      WHERE q.key = p.key AND q.cycle = p.cycle AND q.version > p.version))
            AND NOT EXISTS (SELECT 1 FROM billing_invoices o
                WHERE o.tenant_id = billing_invoices.tenant_id AND o.subscription_id = billing_invoices.subscription_id
                  AND o.kind = 'reactivation' AND o.state = 'open')))));
CREATE POLICY system_update_only ON billing_invoices AS RESTRICTIVE FOR UPDATE TO encomendo_app
    USING (current_is_system()) WITH CHECK (current_is_system());

-- "Pagar" (staff) makes a payment being created, for an open invoice, at
-- its amount; a subscription's payment comes from Asaas, through the
-- worker. Asaas's answer, the confirmation and everything after are the
-- system's.
CREATE POLICY staff_insert_creating ON billing_payments AS RESTRICTIVE FOR INSERT TO encomendo_app
    WITH CHECK (current_is_system() OR (state = 'creating' AND source IN ('one_off', 'installments')
        AND num_nonnulls(method, confirmed_at, asaas_payment_id, asaas_installment_id, asaas_subscription_id,
            invoice_url) = 0
        AND EXISTS (SELECT 1 FROM billing_invoices i
            WHERE i.tenant_id = billing_payments.tenant_id AND i.id = billing_payments.invoice_id AND i.state = 'open'
              AND i.amount_cents = billing_payments.amount_cents
              AND (billing_payments.source = 'one_off' OR i.plan_cycle = 'yearly'))));
CREATE POLICY system_update_only ON billing_payments AS RESTRICTIVE FOR UPDATE TO encomendo_app
    USING (current_is_system()) WITH CHECK (current_is_system());

CREATE POLICY system_only ON billing_events AS RESTRICTIVE FOR ALL TO encomendo_app
    USING (current_is_system()) WITH CHECK (current_is_system());
CREATE POLICY system_only ON billing_notices AS RESTRICTIVE FOR ALL TO encomendo_app
    USING (current_is_system()) WITH CHECK (current_is_system());

-- Grants: nothing is deleted. encomendo_app is the system scope too, so the
-- update grants name every column the system writes; staff are narrowed by
-- subscriptions_staff_guard and the policies above.
GRANT SELECT, INSERT ON subscriptions TO encomendo_app;
GRANT UPDATE (state, plan_key, plan_cycle, plan_version, trial_ends_on, period_start, period_end, pending_plan_key,
    pending_plan_cycle, pending_plan_version, pending_effective_on, cancel_effective_on, cancel_requested_by,
    cancel_requested_at, grace_ends_on, suspended_at, asaas_customer_id, asaas_subscription_id, billing_name,
    billing_email, billing_document_masked, terms_version, terms_accepted_by, terms_accepted_at, next_action_at,
    version, updated_at) ON subscriptions TO encomendo_app;
GRANT SELECT, INSERT ON billing_invoices TO encomendo_app;
GRANT UPDATE (period_start, period_end, due_date, state, paid_at, void_reason, version, updated_at)
    ON billing_invoices TO encomendo_app;
GRANT SELECT, INSERT ON billing_payments TO encomendo_app;
GRANT UPDATE (state, method, asaas_payment_id, asaas_installment_id, asaas_subscription_id, invoice_url,
    confirmed_at, version, updated_at) ON billing_payments TO encomendo_app;
GRANT SELECT ON billing_events TO encomendo_app;
GRANT UPDATE (body, processed_at, next_attempt_at, failed_at, attempts, last_error, updated_at) ON billing_events
    TO encomendo_app;
GRANT SELECT, INSERT ON billing_notices TO encomendo_app;

-- subscriptions_staff_guard keeps what ADR 0049 section 12 gives the system
-- from a staff scope (any scope but the system's), whatever the column
-- grants allow:
--
--   - The trial, the period's start and the suspension never change. The
--     state and the grace change only by the one staff move: active or
--     past_due to cancelled, on a cancel that takes effect at once, dated
--     today, asked by the user in the scope, with the current period
--     unpaid and the grace cleared (C21).
--   - The plan changes only to the current version of a plan, while active,
--     past due or suspended: on a paid period, only up in rank and in the
--     same cycle (an upgrade, at once, section 4); on an unpaid period, to
--     any plan, with the period's end recomputed for its cycle
--     (billing.ChangePreview.Reissues: no paid period is left, so the
--     change applies at once and the worker issues the period's invoice
--     again, section 3). The period's end changes only so: an upgrade on a
--     paid period keeps it.
--   - A cancel is set only by the user in the scope, never moved once set,
--     and only to a day the domain gives (CancelOutcome): the trial's end,
--     the end of the last paid period, or today at once, never before
--     today. It is withdrawn only before its day and never on a cancelled
--     subscription, which keeps it.
--   - Neither a plan change nor a cancel that is not at once is taken while
--     an upgrade's proration is open (billing.ErrProrationOpen): it would
--     make the upgrade free. The subscription is written before the
--     proration it issues.
--   - A pending change is marked only at its plan's current version, so a
--     store cannot keep an old price past a price change (C2).
--   - Terms are accepted by the user in the scope.
--   - The Asaas customer is set once (Subscription.SetAsaasCustomer); the
--     Asaas subscription is the worker's alone (C22).
--   - next_action_at only moves earlier, and never from none: a later one,
--     or one where none was, is kept as it was, so a staff write can never
--     postpone the worker's next step (a past due mark, a suspension) nor
--     take a trial not started off the worker's list; the worker writes the
--     exact one on its round.
--
-- "Unpaid period" is billing's ledger.paid: no invoice paying a period
-- (not a proration), not void, starts on period_start and is paid. "Today"
-- is Brazil's billing day (billing.Today). Refusals are 42501.
-- +goose StatementBegin
CREATE FUNCTION subscriptions_staff_guard() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path = pg_catalog, public, pg_temp
    AS $$
DECLARE
    today date := (now() AT TIME ZONE 'America/Sao_Paulo')::date;
    unpaid boolean;
    proration_open boolean;
    paid_through date;
BEGIN
    IF NEW.trial_ends_on IS DISTINCT FROM OLD.trial_ends_on OR NEW.period_start IS DISTINCT FROM OLD.period_start
        OR NEW.suspended_at IS DISTINCT FROM OLD.suspended_at THEN
        RAISE EXCEPTION 'subscription %: the trial, the period and the suspension are the system''s', OLD.id
            USING ERRCODE = '42501';
    END IF;
    proration_open := EXISTS (SELECT 1 FROM billing_invoices i
        WHERE i.tenant_id = OLD.tenant_id AND i.subscription_id = OLD.id AND i.kind = 'proration' AND i.state = 'open');
    unpaid := OLD.state IN ('past_due', 'suspended') OR (OLD.state = 'active' AND NOT EXISTS (
        SELECT 1 FROM billing_invoices i
        WHERE i.tenant_id = OLD.tenant_id AND i.subscription_id = OLD.id AND i.kind <> 'proration'
          AND i.state = 'paid' AND i.period_start = OLD.period_start));

    IF NEW.state IS DISTINCT FROM OLD.state AND NOT (OLD.state IN ('active', 'past_due') AND NEW.state = 'cancelled'
        AND unpaid AND NEW.cancel_effective_on IS NOT DISTINCT FROM today AND NEW.grace_ends_on IS NULL) THEN
        RAISE EXCEPTION 'subscription %: staff only cancel an unpaid period at once', OLD.id USING ERRCODE = '42501';
    END IF;
    IF NEW.grace_ends_on IS DISTINCT FROM OLD.grace_ends_on AND NEW.state IS NOT DISTINCT FROM OLD.state THEN
        RAISE EXCEPTION 'subscription %: the grace is the system''s', OLD.id USING ERRCODE = '42501';
    END IF;

    IF (NEW.plan_key, NEW.plan_cycle, NEW.plan_version) IS DISTINCT FROM (OLD.plan_key, OLD.plan_cycle, OLD.plan_version) THEN
        IF OLD.state NOT IN ('active', 'past_due', 'suspended') OR NEW.state IS DISTINCT FROM OLD.state OR proration_open
            OR EXISTS (SELECT 1 FROM billing_plans p
                WHERE p.key = NEW.plan_key AND p.cycle = NEW.plan_cycle AND p.version > NEW.plan_version) THEN
            RAISE EXCEPTION 'subscription %: not a plan staff may move to now', OLD.id USING ERRCODE = '42501';
        END IF;
        IF unpaid THEN
            IF NEW.period_end IS DISTINCT FROM (OLD.period_start
                + CASE NEW.plan_cycle WHEN 'yearly' THEN interval '1 year' ELSE interval '1 month' END)::date THEN
                RAISE EXCEPTION 'subscription %: an unpaid period takes the new cycle''s length', OLD.id
                    USING ERRCODE = '42501';
            END IF;
        ELSIF NEW.plan_cycle <> OLD.plan_cycle OR NEW.period_end IS DISTINCT FROM OLD.period_end
            OR (SELECT max(rank) FROM billing_plans WHERE key = NEW.plan_key)
                <= (SELECT max(rank) FROM billing_plans WHERE key = OLD.plan_key) THEN
            RAISE EXCEPTION 'subscription %: on a paid period the plan only goes up in rank', OLD.id
                USING ERRCODE = '42501';
        END IF;
    ELSIF NEW.period_end IS DISTINCT FROM OLD.period_end THEN
        RAISE EXCEPTION 'subscription %: the period is the system''s', OLD.id USING ERRCODE = '42501';
    END IF;

    IF (NEW.cancel_effective_on, NEW.cancel_requested_by, NEW.cancel_requested_at)
        IS DISTINCT FROM (OLD.cancel_effective_on, OLD.cancel_requested_by, OLD.cancel_requested_at) THEN
        IF OLD.state = 'cancelled' THEN
            RAISE EXCEPTION 'subscription %: a cancelled subscription keeps its cancel', OLD.id USING ERRCODE = '42501';
        END IF;
        IF NEW.cancel_effective_on IS NULL THEN
            IF OLD.cancel_effective_on IS NULL OR OLD.cancel_effective_on <= today THEN
                RAISE EXCEPTION 'subscription %: a cancel is withdrawn only before its day', OLD.id
                    USING ERRCODE = '42501';
            END IF;
        ELSE
            SELECT i.period_end INTO paid_through FROM billing_invoices i
            WHERE i.tenant_id = OLD.tenant_id AND i.subscription_id = OLD.id AND i.kind <> 'proration'
              AND i.state = 'paid' AND i.period_start = OLD.period_end
            LIMIT 1;
            IF OLD.cancel_effective_on IS NOT NULL OR NEW.cancel_requested_by IS DISTINCT FROM current_user_id()
                OR NEW.cancel_effective_on < today OR (proration_open AND NEW.state IS DISTINCT FROM 'cancelled')
                OR NOT ((NEW.state = 'cancelled' AND NEW.cancel_effective_on = today)
                    OR (OLD.state = 'trialing' AND NEW.cancel_effective_on = OLD.trial_ends_on)
                    OR (OLD.state = 'active' AND NOT unpaid
                        AND NEW.cancel_effective_on = coalesce(paid_through, OLD.period_end))) THEN
                RAISE EXCEPTION 'subscription %: not a cancel staff may mark', OLD.id USING ERRCODE = '42501';
            END IF;
        END IF;
    END IF;

    IF NEW.pending_plan_key IS NOT NULL
        AND (NEW.pending_plan_key, NEW.pending_plan_cycle, NEW.pending_plan_version)
            IS DISTINCT FROM (OLD.pending_plan_key, OLD.pending_plan_cycle, OLD.pending_plan_version)
        AND EXISTS (SELECT 1 FROM billing_plans p WHERE p.key = NEW.pending_plan_key AND p.cycle = NEW.pending_plan_cycle
            AND p.version > NEW.pending_plan_version) THEN
        RAISE EXCEPTION 'subscription %: a change is marked at the current price', OLD.id USING ERRCODE = '42501';
    END IF;
    IF NEW.terms_version IS NOT NULL AND (NEW.terms_version, NEW.terms_accepted_by, NEW.terms_accepted_at)
            IS DISTINCT FROM (OLD.terms_version, OLD.terms_accepted_by, OLD.terms_accepted_at)
        AND NEW.terms_accepted_by IS DISTINCT FROM current_user_id() THEN
        RAISE EXCEPTION 'subscription %: terms are accepted by the user in the scope', OLD.id USING ERRCODE = '42501';
    END IF;
    IF OLD.asaas_customer_id IS NOT NULL AND NEW.asaas_customer_id IS DISTINCT FROM OLD.asaas_customer_id THEN
        RAISE EXCEPTION 'subscription %: the Asaas customer is set once', OLD.id USING ERRCODE = '42501';
    END IF;
    IF NEW.asaas_subscription_id IS DISTINCT FROM OLD.asaas_subscription_id THEN
        RAISE EXCEPTION 'subscription %: the Asaas subscription is the worker''s', OLD.id USING ERRCODE = '42501';
    END IF;
    IF OLD.next_action_at IS NULL OR NEW.next_action_at IS NULL OR NEW.next_action_at > OLD.next_action_at THEN
        NEW.next_action_at := OLD.next_action_at;
    END IF;
    RETURN NEW;
END
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION subscriptions_staff_guard() FROM PUBLIC;
CREATE TRIGGER subscriptions_staff_guard BEFORE UPDATE ON subscriptions
    FOR EACH ROW WHEN (NOT current_is_system()) EXECUTE FUNCTION subscriptions_staff_guard();

-- billing_sync_tenant writes the store's fee and status from its
-- subscription (C3, C4), after any insert or change of its plan, state,
-- trial or period, and after an invoice of a period changes state or is
-- re-dated (paying an invoice touches no subscription):
--
--   - a trial not started changes nothing, so the per-store fee of ADR 0048
--     stays while billing is off (C16);
--   - a started trial pays Profissional mensal's rate (70 basis points, at
--     its current version), whatever row the subscription points to;
--   - every other state pays its plan row's rate, except that while the
--     current period's invoice is not paid the rate never goes down: it is
--     the higher of the store's rate and the plan's, and falls to the
--     plan's when that invoice is paid (ADR 0049 C25: no lower rate for
--     unpaid days). The period's invoice is one of any kind but a
--     proration, a reissued one included, starting on the period's first
--     day and ending on its last, in the subscription's cycle: the old
--     invoice of a period whose cycle changed while unpaid no longer pays
--     it. A change of plan in the same cycle cannot be told from an upgrade
--     on a paid period (C3, which lowers the rate at once) by the rows, so
--     ApplyPaid refusing such a stale invoice (fitsCurrent) is the guard
--     there. Suspended and cancelled keep the floor too: an unpaid store
--     takes no new payments, and nothing paid lowered its rate (section 7);
--   - suspended and cancelled make the store 'unpaid', every other state
--     'active';
--   - a store the platform suspended (ADR 0022) is never touched: that
--     suspension wins over billing, and lifting it is the platform's.
--
-- It runs as encomendo_billing_fn, whose only rights are reading the
-- catalogue's rates, a subscription's plan, state, trial and period, an
-- invoice's subscription, kind, cycle, state and period, and a store's id,
-- status and fee, and writing (and so locking) the fee and the status. A trigger function cannot
-- be called directly, so its policies need no scope: the row it fires on
-- already passed RLS (or was written by the owner), and it reads and writes
-- only that row's store.
-- +goose StatementBegin
CREATE FUNCTION billing_sync_tenant() RETURNS trigger
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, public, pg_temp
    AS $$
DECLARE
    sub record;
    fee smallint;
    store_fee smallint;
    store_status text;
BEGIN
    -- The store's row first: two transactions syncing one store (an
    -- invoice paid while the plan changes) take turns, and the second
    -- reads, statement by statement, what the first committed. Without it
    -- each would decide on the other's change as not made.
    PERFORM 1 FROM tenants t WHERE t.id = NEW.tenant_id FOR UPDATE;
    IF TG_TABLE_NAME = 'subscriptions' THEN
        SELECT s.tenant_id, s.id, s.state, s.plan_key, s.plan_cycle, s.plan_version, s.trial_ends_on, s.period_start,
            s.period_end
        INTO sub FROM subscriptions s WHERE s.tenant_id = NEW.tenant_id AND s.id = NEW.id;
    ELSE
        SELECT s.tenant_id, s.id, s.state, s.plan_key, s.plan_cycle, s.plan_version, s.trial_ends_on, s.period_start,
            s.period_end
        INTO sub FROM subscriptions s WHERE s.tenant_id = NEW.tenant_id AND s.id = NEW.subscription_id;
    END IF;
    IF NOT FOUND OR (sub.state = 'trialing' AND sub.trial_ends_on IS NULL) THEN
        RETURN NULL;
    END IF;
    IF sub.state = 'trialing' THEN
        SELECT p.fee_basis_points INTO fee FROM billing_plans p
        WHERE p.key = 'profissional' AND p.cycle = 'monthly' ORDER BY p.version DESC LIMIT 1;
    ELSE
        SELECT p.fee_basis_points INTO fee FROM billing_plans p
        WHERE p.key = sub.plan_key AND p.cycle = sub.plan_cycle AND p.version = sub.plan_version;
    END IF;
    IF sub.state <> 'trialing' AND NOT EXISTS (SELECT 1 FROM billing_invoices i
        WHERE i.tenant_id = sub.tenant_id AND i.subscription_id = sub.id AND i.kind <> 'proration'
          AND i.state = 'paid' AND i.period_start = sub.period_start AND i.period_end = sub.period_end
          AND i.plan_cycle = sub.plan_cycle) THEN
        SELECT t.fee_basis_points INTO store_fee FROM tenants t WHERE t.id = sub.tenant_id;
        fee := GREATEST(fee, store_fee);
    END IF;
    store_status := CASE WHEN sub.state IN ('suspended', 'cancelled') THEN 'unpaid' ELSE 'active' END;
    UPDATE tenants t SET fee_basis_points = fee, status = store_status
    WHERE t.id = sub.tenant_id AND t.status <> 'suspended'
      AND (t.fee_basis_points IS DISTINCT FROM fee OR t.status IS DISTINCT FROM store_status);
    RETURN NULL;
END
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION billing_sync_tenant() FROM PUBLIC;
CREATE TRIGGER billing_sync_tenant
    AFTER INSERT OR UPDATE OF plan_key, plan_cycle, plan_version, state, trial_ends_on, period_start, period_end
    ON subscriptions FOR EACH ROW EXECUTE FUNCTION billing_sync_tenant();
CREATE TRIGGER billing_sync_tenant AFTER INSERT OR UPDATE OF state, period_start, period_end ON billing_invoices
    FOR EACH ROW WHEN (NEW.kind <> 'proration') EXECUTE FUNCTION billing_sync_tenant();

-- What encomendo_billing_fn reads and writes, and nothing else. Grants
-- first: once the role owns the function, encomendo_owner, which does not
-- inherit it, can no longer act on it (0021).
GRANT USAGE ON SCHEMA public TO encomendo_billing_fn;
GRANT SELECT (key, cycle, version, fee_basis_points) ON billing_plans TO encomendo_billing_fn;
GRANT SELECT (tenant_id, id, state, plan_key, plan_cycle, plan_version, trial_ends_on, period_start, period_end)
    ON subscriptions TO encomendo_billing_fn;
GRANT SELECT (tenant_id, subscription_id, kind, plan_cycle, state, period_start, period_end) ON billing_invoices
    TO encomendo_billing_fn;
GRANT SELECT (id, status, fee_basis_points) ON tenants TO encomendo_billing_fn;
GRANT UPDATE (fee_basis_points, status) ON tenants TO encomendo_billing_fn;
CREATE POLICY billing_fn_read ON subscriptions FOR SELECT TO encomendo_billing_fn USING (true);
CREATE POLICY billing_fn_read ON billing_invoices FOR SELECT TO encomendo_billing_fn USING (true);
CREATE POLICY billing_fn_read ON tenants FOR SELECT TO encomendo_billing_fn USING (true);
CREATE POLICY billing_fn_sync ON tenants FOR UPDATE TO encomendo_billing_fn USING (true) WITH CHECK (true);
GRANT CREATE ON SCHEMA public TO encomendo_billing_fn;
ALTER FUNCTION billing_sync_tenant() OWNER TO encomendo_billing_fn;
REVOKE CREATE ON SCHEMA public FROM encomendo_billing_fn;

-- The worker's store lists (cmd/worker, as encomendo_platform): which
-- stores have a billing step due and which have inbox events due. Never a
-- plan, a date, the details, an Asaas id or an event's type or body.
GRANT SELECT (tenant_id, state, next_action_at) ON subscriptions TO encomendo_platform;
CREATE POLICY platform_list ON subscriptions FOR SELECT TO encomendo_platform USING (true);
GRANT SELECT (tenant_id, processed_at, failed_at, next_attempt_at) ON billing_events TO encomendo_platform;
CREATE POLICY platform_list ON billing_events FOR SELECT TO encomendo_platform USING (true);

-- The backfill: every store already made gets its one subscription, with
-- the trial not started (a UUIDv7, as store_customer makes one, 0021). The
-- owner reads every store and writes every row only with FORCE lifted for
-- the statement (0023, 0033). It runs before the audit triggers: no one
-- made these rows.
ALTER TABLE tenants NO FORCE ROW LEVEL SECURITY;
ALTER TABLE subscriptions NO FORCE ROW LEVEL SECURITY;
INSERT INTO subscriptions (tenant_id, id, state, plan_key, plan_cycle, plan_version)
SELECT t.id,
    encode(set_bit(set_bit(overlay(uuid_send(gen_random_uuid())
        placing substring(int8send(floor(extract(epoch FROM clock_timestamp()) * 1000)::bigint) FROM 3)
        FROM 1 FOR 6), 52, 1), 53, 1), 'hex')::uuid,
    'trialing', 'profissional', 'monthly', 1
FROM tenants t;
ALTER TABLE subscriptions FORCE ROW LEVEL SECURITY;
ALTER TABLE tenants FORCE ROW LEVEL SECURITY;

-- Audit (ADR 0034). The worker's next step alone is not an entry.
CREATE TRIGGER subscriptions_audit_write AFTER INSERT OR DELETE ON subscriptions
    FOR EACH ROW EXECUTE FUNCTION audit_row();
CREATE TRIGGER subscriptions_audit_update AFTER UPDATE ON subscriptions
    FOR EACH ROW
    WHEN (to_jsonb(OLD) - '{next_action_at,version,updated_at}'::text[]
        IS DISTINCT FROM to_jsonb(NEW) - '{next_action_at,version,updated_at}'::text[])
    EXECUTE FUNCTION audit_row();
CREATE TRIGGER billing_invoices_audit AFTER INSERT OR UPDATE OR DELETE ON billing_invoices
    FOR EACH ROW EXECUTE FUNCTION audit_row();

-- +goose Down

-- The tables go with their triggers, policies and grants; their audit rows
-- stay in audit_log like any other dropped table's history.
DROP TABLE billing_notices;
DROP TABLE billing_events;
DROP TABLE billing_payments;
DROP TABLE billing_invoices;
DROP TABLE subscriptions;

-- encomendo_owner does not inherit encomendo_billing_fn, so it drops the
-- function as that role.
SET LOCAL ROLE encomendo_billing_fn;
DROP FUNCTION billing_sync_tenant();
RESET ROLE;
DROP FUNCTION subscriptions_staff_guard();

DROP POLICY billing_fn_sync ON tenants;
DROP POLICY billing_fn_read ON tenants;
REVOKE UPDATE (fee_basis_points, status) ON tenants FROM encomendo_billing_fn;
REVOKE SELECT (id, status, fee_basis_points) ON tenants FROM encomendo_billing_fn;
REVOKE SELECT (key, cycle, version, fee_basis_points) ON billing_plans FROM encomendo_billing_fn;
REVOKE USAGE ON SCHEMA public FROM encomendo_billing_fn;

DROP TABLE billing_plans;

-- Before 0045 there is no unpaid store: one unpaid by billing goes back to
-- active, as it was before billing existed (FORCE lifted, as for the
-- backfill).
ALTER TABLE tenants NO FORCE ROW LEVEL SECURITY;
UPDATE tenants SET status = 'active' WHERE status = 'unpaid';
ALTER TABLE tenants FORCE ROW LEVEL SECURITY;
ALTER TABLE tenants DROP CONSTRAINT tenants_status_check;
ALTER TABLE tenants ADD CONSTRAINT tenants_status_check CHECK (status IN ('active', 'suspended'));
