-- Milestone 10: online payments through Asaas, the Taxa do Encomendo and the
-- optional sinal (ADR 0039; docs/plans/m10-online-payments.md, Schema).
--
-- Five new tables, all under system_or_staff (0017, 0019): staff read and
-- write them, and so does the worker's system scope, which processes the
-- webhook inbox, reads payments back from Asaas with the store's own key,
-- refreshes the account every day and cancels open charges. A store page
-- scope (a tenant, no user, no system) reads and writes none of them, and
-- the 0021 fence shuts it out of each a second time.
--
--   - payment_accounts: the store's Asaas subaccount, one per store. The
--     key is kept only as AES-256-GCM ciphertext (adapter/secretbox) and the
--     webhook token only as its SHA-256. The owner-only rule (payment:account)
--     is the app layer's: RLS knows no roles.
--   - charges: a Cobrança, one requested amount of an order. charge_log keeps
--     what happened to it afterwards: a cancellation, a refund asked.
--   - charge_attempts: each Asaas payment made for a Cobrança (a Pix code or
--     a card try), with its Asaas ids, the Taxa do Encomendo (fee_cents,
--     owner only) and the order payment it produced.
--   - charge_events: the webhook inbox, keyed by Asaas's event id per store.
--     The body is dropped once processed or given up on.
--
-- The worker finds the stores with work as encomendo_platform, which reads
-- only which stores have events due and which have an (approved) account.
--
-- The public sides go through SECURITY DEFINER functions, as 0021's store
-- functions do:
--
--   - The webhook runs before any store is known, in an empty scope, through
--     two functions owned by their own NOLOGIN role, encomendo_webhook_fn,
--     which reads an account's reference and token hash and nothing else:
--     asaas_webhook_account maps the opaque reference of the URL to the store
--     and its token hash, and asaas_webhook_event stores the event only when
--     the token's hash matches again, so the handler never needs a tenant
--     scope at all (ADR 0039, Decided during the build).
--   - The store page, through functions owned by encomendo_store_fn, reaches
--     its order's charges only by the plain tracking token, which each
--     function hashes itself: store_order_charges reads them,
--     store_open_charge and store_add_charge_attempt write them (a
--     cancelled order, or one that owes less, stops being payable at once),
--     store_payment_settings says whether the store takes online payments,
--     and store_payment_key hands the app the approved account's encrypted
--     key only for an order that still owes money. The store page scope gets
--     no policy on the new tables.
--
-- payments gains the attempt that produced it, the card cost the client paid
-- on top (never counted towards the order) and the amount refunded. An
-- online payment is the worker's system scope's alone, for an attempt of a
-- Cobrança of the same order; a payment by hand is always a staff member's,
-- and staff never touch an online one. client_order_payments counts a
-- payment less what was refunded of it.
--
-- The optional sinal: tenant_settings.asks_deposit ("Pedir sinal") and
-- items.asks_deposit ("Pede sinal"), both true, so nothing changes for an
-- existing store. A kit has no column of its own: it asks when any of its
-- items does (ADR 0039, choice B). A store page order's percent is checked
-- at commit against its items and the store (store_order_deposit_check).
--
-- Audit: payment_accounts (never its key, token or webhook reference:
-- audit_row now also drops every *_ciphertext column, as it drops *_hash, and
-- account_ref) and charges get the trigger, with their lines in
-- domain/audit's catalogue. charge_attempts
-- stays out (the fee is the owner's, and the Pix code and QR image would
-- only bloat the log; the payment it produces and its charge's state are
-- audited), and so does charge_events (the raw inbox).
--
-- The outbox needs nothing: outbox_events.name has no list of names.

-- +goose Up

-- audit_row as in 0023, leaving *_ciphertext columns out as well as *_hash,
-- and account_ref, the webhook reference: with it in the log, anyone who
-- reads the store's Atividade could post to its webhook URL.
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
        FROM jsonb_each(to_jsonb(OLD)) WHERE key NOT LIKE '%\_hash' AND key NOT LIKE '%\_ciphertext'
            AND key <> 'account_ref';
    END IF;
    IF TG_OP <> 'DELETE' THEN
        SELECT jsonb_object_agg(key, value) INTO new_row
        FROM jsonb_each(to_jsonb(NEW)) WHERE key NOT LIKE '%\_hash' AND key NOT LIKE '%\_ciphertext'
            AND key <> 'account_ref';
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

-- The optional sinal (ADR 0039, section 9).
ALTER TABLE tenant_settings ADD COLUMN asks_deposit boolean NOT NULL DEFAULT true;
ALTER TABLE items ADD COLUMN asks_deposit boolean NOT NULL DEFAULT true;
GRANT UPDATE (asks_deposit) ON tenant_settings TO encomendo_app;
GRANT UPDATE (asks_deposit) ON items TO encomendo_app;

-- The store's Asaas subaccount ("Conta de recebimento"). The Asaas ids and
-- the key arrive together when Asaas answers the creation, so a row may be
-- written first, with the terms accepted and the reference and webhook
-- token made, and filled in once Asaas answers.
CREATE TABLE payment_accounts (
    tenant_id           uuid        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    id                  uuid        NOT NULL,
    provider            text        NOT NULL DEFAULT 'asaas' CHECK (provider = 'asaas'),
    provider_account_id text        CHECK (char_length(provider_account_id) BETWEEN 1 AND 100),
    wallet_id           text        CHECK (char_length(wallet_id) BETWEEN 1 AND 100),
    -- adapter/secretbox's AES-256-GCM output and the id of the key that made it.
    api_key_ciphertext  bytea       CHECK (octet_length(api_key_ciphertext) BETWEEN 1 AND 4096),
    api_key_key_id      text        CHECK (api_key_key_id ~ '^[A-Za-z0-9_.-]{1,64}$'),
    webhook_token_hash  bytea       NOT NULL CHECK (octet_length(webhook_token_hash) = 32),
    -- The opaque reference in the webhook URL: random, never the tenant id
    -- or the slug, unique across stores so it names one store.
    account_ref         text        NOT NULL CHECK (account_ref ~ '^[A-Za-z0-9_-]{22,64}$'),
    state               text        NOT NULL DEFAULT 'awaiting_documents'
        CHECK (state IN ('awaiting_documents', 'under_review', 'approved', 'rejected')),
    state_reason        text        CHECK (char_length(state_reason) BETWEEN 1 AND 500),
    anticipation        boolean     NOT NULL DEFAULT false,
    installment_cost    text        NOT NULL CHECK (installment_cost IN ('store', 'client')),
    terms_version       text        NOT NULL CHECK (char_length(terms_version) BETWEEN 1 AND 40),
    terms_accepted_by   uuid        NOT NULL,
    terms_accepted_at   timestamptz NOT NULL,
    last_refreshed_at   timestamptz,
    version             int         NOT NULL DEFAULT 1 CHECK (version >= 1),
    created_at          timestamptz NOT NULL DEFAULT now(),
    updated_at          timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (id),
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id),
    UNIQUE (account_ref),
    CHECK (num_nulls(provider_account_id, wallet_id, api_key_ciphertext, api_key_key_id) IN (0, 4)),
    -- Only an account Asaas made can be approved.
    CHECK (state <> 'approved' OR api_key_ciphertext IS NOT NULL)
);

-- A Cobrança: one online request for an amount of an order (ADR 0039,
-- section 2). amount_cents is what counts towards the order; the card cost
-- and the fee are on each attempt.
CREATE TABLE charges (
    tenant_id    uuid        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    id           uuid        NOT NULL,
    order_id     uuid        NOT NULL,
    kind         text        NOT NULL CHECK (kind IN ('deposit', 'balance')),
    amount_cents bigint      NOT NULL CHECK (amount_cents BETWEEN 1 AND 5000000000000),
    currency     char(3)     NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
    origin       text        NOT NULL CHECK (origin IN ('store_page', 'staff')),
    expires_at   timestamptz, -- a staff Cobrança's 3 days; null for the store page's
    state        text        NOT NULL DEFAULT 'open'
        CHECK (state IN ('open', 'paid', 'expired', 'cancelled', 'refunded', 'contested', 'to_refund')),
    created_by   uuid,        -- null for the store page
    version      int         NOT NULL DEFAULT 1 CHECK (version >= 1),
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (id),
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, id, currency), -- so an attempt is in its charge's currency
    FOREIGN KEY (tenant_id, order_id) REFERENCES orders (tenant_id, id) ON DELETE CASCADE,
    CHECK ((origin = 'staff') = (created_by IS NOT NULL)),
    CHECK (origin = 'store_page' OR expires_at IS NOT NULL)
);
CREATE INDEX charges_tenant_order_idx ON charges (tenant_id, order_id, created_at DESC);
-- One open store page Cobrança per order and kind: tapping "Pagar" again
-- reuses it (store_open_charge), so the store page cannot pile them up.
CREATE UNIQUE INDEX charges_store_page_open_idx ON charges (tenant_id, order_id, kind)
    WHERE origin = 'store_page' AND state = 'open';
-- Hoje's needs ("A devolver", "Contestada") and the worker's open charges.
CREATE INDEX charges_tenant_attention_idx ON charges (tenant_id, state, created_at)
    WHERE state IN ('open', 'to_refund', 'contested');

-- One Asaas payment made for a Cobrança. Asaas ids are opaque text.
CREATE TABLE charge_attempts (
    tenant_id               uuid        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    id                      uuid        NOT NULL,
    charge_id               uuid        NOT NULL,
    provider_payment_id     text        NOT NULL CHECK (char_length(provider_payment_id) BETWEEN 1 AND 100),
    provider_installment_id text        CHECK (char_length(provider_installment_id) BETWEEN 1 AND 100),
    method                  text        NOT NULL CHECK (method IN ('pix', 'card')),
    installments            int         NOT NULL DEFAULT 1 CHECK (installments BETWEEN 1 AND 12),
    -- What counts towards the order (the charge's amount), the card cost the
    -- client pays on top, and the Taxa do Encomendo split off what the
    -- client paid (owner only).
    amount_cents            bigint      NOT NULL CHECK (amount_cents BETWEEN 1 AND 5000000000000),
    currency                char(3)     NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
    card_cost_cents         bigint      NOT NULL DEFAULT 0 CHECK (card_cost_cents BETWEEN 0 AND 5000000000000),
    fee_cents               bigint      NOT NULL CHECK (fee_cents >= 0),
    fee_refunded_cents      bigint      NOT NULL DEFAULT 0 CHECK (fee_refunded_cents >= 0),
    pix_expires_at          timestamptz,
    pix_payload             text        CHECK (char_length(pix_payload) BETWEEN 1 AND 2000),  -- "copia e cola"
    pix_qr_image            text        CHECK (char_length(pix_qr_image) BETWEEN 1 AND 200000), -- Asaas's base64 PNG
    invoice_url             text        CHECK (char_length(invoice_url) <= 500 AND invoice_url LIKE 'https://%'),
    state                   text        NOT NULL DEFAULT 'pending'
        CHECK (state IN ('pending', 'confirmed', 'received', 'cancelled', 'refunded', 'partially_refunded',
            'contested', 'to_refund')),
    -- Of what the client paid on Asaas: the amount and the card cost.
    refunded_cents          bigint      NOT NULL DEFAULT 0 CHECK (refunded_cents >= 0),
    payment_id              uuid,       -- the order payment it produced
    created_at              timestamptz NOT NULL DEFAULT now(),
    updated_at              timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (id),
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, provider_payment_id),
    UNIQUE (tenant_id, payment_id),
    FOREIGN KEY (tenant_id, charge_id, currency) REFERENCES charges (tenant_id, id, currency) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, payment_id) REFERENCES payments (tenant_id, id),
    CHECK (method = 'card' OR (installments = 1 AND card_cost_cents = 0 AND provider_installment_id IS NULL)),
    CHECK (method = 'pix' OR (pix_expires_at IS NULL AND pix_payload IS NULL AND pix_qr_image IS NULL)),
    CHECK (fee_cents <= amount_cents + card_cost_cents),
    CHECK (fee_refunded_cents <= fee_cents),
    CHECK (refunded_cents <= amount_cents + card_cost_cents)
);
CREATE INDEX charge_attempts_tenant_charge_idx ON charge_attempts (tenant_id, charge_id, created_at DESC);
-- The worker's re-read of attempts still pending (ADR 0039, section 13, check 2).
CREATE INDEX charge_attempts_tenant_pending_idx ON charge_attempts (tenant_id, created_at) WHERE state = 'pending';
-- At most one attempt of a Cobrança produces an order payment: a second one
-- paid becomes "A devolver" (ADR 0039, section 6).
CREATE UNIQUE INDEX charge_attempts_one_paid_idx ON charge_attempts (tenant_id, charge_id) WHERE payment_id IS NOT NULL;

-- What happened to a Cobrança after it was made, for the order screen
-- ("Ana cancelou a cobrança", "O sistema cancelou a cobrança de R$ 100,00
-- (o pedido mudou)", "Ana pediu a devolução de R$ 50,00"): a staff
-- cancellation, one the system made because the order changed, and a refund
-- asked of Asaas. Append-only; who created a Cobrança is charges.created_by.
CREATE TABLE charge_log (
    tenant_id    uuid        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    id           uuid        NOT NULL,
    charge_id    uuid        NOT NULL,
    kind         text        NOT NULL CHECK (kind IN ('cancelled', 'refund_requested')),
    by_user      uuid,        -- null for the system
    amount_cents bigint      CHECK (amount_cents BETWEEN 1 AND 5000000000000), -- a refund's, towards the order
    currency     char(3)     NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
    at           timestamptz NOT NULL,
    PRIMARY KEY (id),
    UNIQUE (tenant_id, id),
    FOREIGN KEY (tenant_id, charge_id) REFERENCES charges (tenant_id, id) ON DELETE CASCADE,
    -- A refund is asked by a person and has an amount; a cancellation has none.
    CHECK ((kind = 'refund_requested') = (amount_cents IS NOT NULL)),
    CHECK (kind = 'cancelled' OR by_user IS NOT NULL)
);
CREATE INDEX charge_log_tenant_charge_idx ON charge_log (tenant_id, charge_id, at);

-- The webhook inbox. Asaas's event ids are opaque and contain '&'. The body
-- is kept only until the worker has processed the event.
CREATE TABLE charge_events (
    tenant_id         uuid        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    id                uuid        NOT NULL,
    provider_event_id text        NOT NULL CHECK (char_length(provider_event_id) BETWEEN 1 AND 200),
    event_type        text        NOT NULL CHECK (char_length(event_type) BETWEEN 1 AND 100),
    body              jsonb       CHECK (octet_length(body::text) <= 262144),
    received_at       timestamptz NOT NULL DEFAULT now(),
    processed_at      timestamptz,
    -- The worker's retries: a failed try waits until next_attempt_at, with
    -- backoff; an event it gave up on (failed_at) is closed like a
    -- processed one, its body dropped and its last error kept.
    next_attempt_at   timestamptz,
    failed_at         timestamptz,
    attempts          int         NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    last_error        text        CHECK (char_length(last_error) <= 500),
    created_at        timestamptz NOT NULL DEFAULT now(),
    updated_at        timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (id),
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, provider_event_id),
    CHECK (processed_at IS NULL OR failed_at IS NULL),
    CHECK ((processed_at IS NULL AND failed_at IS NULL) = (body IS NOT NULL))
);
CREATE INDEX charge_events_tenant_pending_idx ON charge_events (tenant_id, received_at)
    WHERE processed_at IS NULL AND failed_at IS NULL;

-- A payment and the attempt that produced it (null for one recorded by
-- hand). Only an online payment carries a card cost or a refund, both made
-- through Asaas, and only by Pix or credit card.
ALTER TABLE payments
    ADD COLUMN charge_attempt_id uuid,
    ADD COLUMN card_cost_cents   bigint NOT NULL DEFAULT 0 CHECK (card_cost_cents >= 0),
    ADD COLUMN refunded_cents    bigint NOT NULL DEFAULT 0 CHECK (refunded_cents >= 0 AND refunded_cents <= amount_cents),
    ADD CONSTRAINT payments_charge_attempt_fk FOREIGN KEY (tenant_id, charge_attempt_id)
        REFERENCES charge_attempts (tenant_id, id),
    ADD CONSTRAINT payments_online_only CHECK (charge_attempt_id IS NOT NULL
        OR (card_cost_cents = 0 AND refunded_cents = 0)),
    ADD CONSTRAINT payments_online_method CHECK (charge_attempt_id IS NULL OR method IN ('pix', 'cartao_credito'));
CREATE UNIQUE INDEX payments_tenant_charge_attempt_idx ON payments (tenant_id, charge_attempt_id)
    WHERE charge_attempt_id IS NOT NULL;
GRANT UPDATE (refunded_cents) ON payments TO encomendo_app;

-- The worker records an Asaas payment, and later its refund or void, as
-- the system (ADR 0039, section 3): only a payment that carries an attempt,
-- and with no author. A payment by hand stays a staff member's.
CREATE POLICY system_insert ON payments FOR INSERT
    WITH CHECK (tenant_id = current_tenant_id() AND current_is_system() AND charge_attempt_id IS NOT NULL
        AND recorded_by IS NULL);
CREATE POLICY system_update ON payments FOR UPDATE
    USING (tenant_id = current_tenant_id() AND current_is_system() AND charge_attempt_id IS NOT NULL)
    WITH CHECK (tenant_id = current_tenant_id() AND current_is_system() AND charge_attempt_id IS NOT NULL);

-- And an online payment is the system's alone: staff insert and change only
-- payments by hand (0021's staff policies, narrowed), so no staff member
-- can claim an attempt, void an Asaas payment or write its refund or card
-- cost (payments_online_only keeps both at zero on a payment by hand). The
-- column grants are the role's, so the policies carry the rule.
DROP POLICY staff_insert ON payments;
CREATE POLICY staff_insert ON payments FOR INSERT
    WITH CHECK (tenant_id = current_tenant_id() AND current_user_id() IS NOT NULL AND charge_attempt_id IS NULL);
DROP POLICY staff_update ON payments;
CREATE POLICY staff_update ON payments FOR UPDATE
    USING (tenant_id = current_tenant_id() AND current_user_id() IS NOT NULL AND charge_attempt_id IS NULL)
    WITH CHECK (tenant_id = current_tenant_id() AND current_user_id() IS NOT NULL AND charge_attempt_id IS NULL);

-- payments_same_order: an online payment's attempt is one made for a
-- Cobrança of the payment's own order. It runs as the caller, so an
-- attempt the caller cannot see fails too.
-- +goose StatementBegin
CREATE FUNCTION payments_same_order() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path = pg_catalog, public, pg_temp
    AS $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM charge_attempts a
            JOIN charges c ON c.tenant_id = a.tenant_id AND c.id = a.charge_id
            WHERE a.tenant_id = NEW.tenant_id AND a.id = NEW.charge_attempt_id AND c.order_id = NEW.order_id) THEN
        RAISE EXCEPTION 'payment %: its attempt is not one of its order''s Cobranças', NEW.id USING ERRCODE = '23503';
    END IF;
    RETURN NEW;
END
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION payments_same_order() FROM PUBLIC;
CREATE TRIGGER payments_same_order BEFORE INSERT OR UPDATE OF charge_attempt_id, order_id ON payments
    FOR EACH ROW WHEN (NEW.charge_attempt_id IS NOT NULL) EXECUTE FUNCTION payments_same_order();

-- The history of the system's own moves (ADR 0039): "Pedido sem sinal:
-- liberado pelo sistema" and a refund through Asaas, both with no author.
-- An Asaas payment reuses the payment kind with no author (by_user is
-- nullable since 0013); its online flag and installments live in detail,
-- the entry's jsonb, like every other field of an entry.
ALTER TABLE order_status_history DROP CONSTRAINT order_status_history_kind_check;
ALTER TABLE order_status_history ADD CONSTRAINT order_status_history_kind_check
    CHECK (kind IN ('created', 'status', 'item', 'backup_supplier', 'payment', 'payment_voided', 'released',
        'date', 'changed', 'tracking_link', 'cancelled', 'promised_date', 'stock_reserved', 'out_of_stock',
        'stock_defect', 'production_stage', 'alert', 'client_linked', 'client_unlinked', 'client_deleted',
        'released_no_deposit', 'payment_refunded'));
ALTER TABLE order_status_history ADD CONSTRAINT order_status_history_system_kinds
    CHECK (kind NOT IN ('released_no_deposit', 'payment_refunded') OR by_user IS NULL);

-- Releases by the system (ADR 0039, Decided during the build): the worker,
-- in a store's system scope, records an Asaas payment (which may release
-- the order and move it on) and releases a store page order placed with no
-- sinal due. Both run app/order's save: the order, its lines and items
-- (upserted in place), the items' sourcing (filled from the catalog for a
-- store page order), progress (already system_or_staff), payments, history,
-- the outbox and the stock holds. Each policy below is one command the path
-- needs, for the system scope of the row's own store, and nothing more:
--
--   - orders: UPDATE. order_lines, order_items: UPDATE, and an INSERT
--     that only passes for a row already stored with the same order or line
--     (order_line_stored, order_item_stored): the repository upserts them, and Postgres checks
--     an upsert's row against the INSERT policy even when it conflicts. No
--     DELETE: the system never adds, moves or removes a line or an item.
--   - order_item_sourcing: SELECT, so the system's record is the stored one
--     (without it a save would overwrite the sourcing with empty rows), and
--     INSERT and UPDATE for the fill and the upsert.
--   - item_costs, supplier_items, suppliers: SELECT, the catalog's sourcing
--     a store page order is filled from.
--   - stock_items: SELECT, and an UPDATE policy whose WITH CHECK is false,
--     only so the hold can lock the row (SELECT … FOR UPDATE checks UPDATE's
--     USING); any real update is refused. stock_movements: SELECT (the
--     levels). stock_reservations: SELECT, INSERT and UPDATE (hold, and
--     release a stale hold).
--
-- The store page scope and the invitation's scope match none of them
-- (current_is_system() is off), and the 0021 fence still applies.
-- order_line_stored and order_item_stored say whether the row is already
-- stored, with the same order (a line) or line (an item). plpgsql, so the
-- planner never inlines them into the policy of the table they read, and
-- run as the caller, under its RLS.
-- +goose StatementBegin
CREATE FUNCTION order_line_stored(p_tenant uuid, p_id uuid, p_order uuid) RETURNS boolean
    LANGUAGE plpgsql STABLE
    SET search_path = pg_catalog, public, pg_temp
    AS $$
BEGIN
    RETURN EXISTS (SELECT 1 FROM order_lines l WHERE l.tenant_id = p_tenant AND l.id = p_id AND l.order_id = p_order);
END
$$;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE FUNCTION order_item_stored(p_tenant uuid, p_id uuid, p_line uuid) RETURNS boolean
    LANGUAGE plpgsql STABLE
    SET search_path = pg_catalog, public, pg_temp
    AS $$
BEGIN
    RETURN EXISTS (SELECT 1 FROM order_items i WHERE i.tenant_id = p_tenant AND i.id = p_id AND i.line_id = p_line);
END
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION order_line_stored(uuid, uuid, uuid), order_item_stored(uuid, uuid, uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION order_line_stored(uuid, uuid, uuid), order_item_stored(uuid, uuid, uuid) TO encomendo_app;

CREATE POLICY system_upsert ON order_lines FOR INSERT
    WITH CHECK (tenant_id = current_tenant_id() AND current_is_system()
        AND order_line_stored(tenant_id, id, order_id));
CREATE POLICY system_upsert ON order_items FOR INSERT
    WITH CHECK (tenant_id = current_tenant_id() AND current_is_system()
        AND order_item_stored(tenant_id, id, line_id));
CREATE POLICY system_update ON orders FOR UPDATE
    USING (tenant_id = current_tenant_id() AND current_is_system())
    WITH CHECK (tenant_id = current_tenant_id() AND current_is_system());
CREATE POLICY system_update ON order_lines FOR UPDATE
    USING (tenant_id = current_tenant_id() AND current_is_system())
    WITH CHECK (tenant_id = current_tenant_id() AND current_is_system() AND order_line_stored(tenant_id, id, order_id));
CREATE POLICY system_update ON order_items FOR UPDATE
    USING (tenant_id = current_tenant_id() AND current_is_system())
    WITH CHECK (tenant_id = current_tenant_id() AND current_is_system() AND order_item_stored(tenant_id, id, line_id));
CREATE POLICY system_read ON order_item_sourcing FOR SELECT
    USING (tenant_id = current_tenant_id() AND current_is_system());
CREATE POLICY system_insert ON order_item_sourcing FOR INSERT
    WITH CHECK (tenant_id = current_tenant_id() AND current_is_system());
CREATE POLICY system_update ON order_item_sourcing FOR UPDATE
    USING (tenant_id = current_tenant_id() AND current_is_system())
    WITH CHECK (tenant_id = current_tenant_id() AND current_is_system());
CREATE POLICY system_read ON item_costs FOR SELECT
    USING (tenant_id = current_tenant_id() AND current_is_system());
CREATE POLICY system_read ON supplier_items FOR SELECT
    USING (tenant_id = current_tenant_id() AND current_is_system());
CREATE POLICY system_read ON suppliers FOR SELECT
    USING (tenant_id = current_tenant_id() AND current_is_system());
CREATE POLICY system_read ON stock_items FOR SELECT
    USING (tenant_id = current_tenant_id() AND current_is_system());
CREATE POLICY system_lock ON stock_items FOR UPDATE
    USING (tenant_id = current_tenant_id() AND current_is_system())
    WITH CHECK (false);
CREATE POLICY system_read ON stock_movements FOR SELECT
    USING (tenant_id = current_tenant_id() AND current_is_system());
CREATE POLICY system_read ON stock_reservations FOR SELECT
    USING (tenant_id = current_tenant_id() AND current_is_system());
CREATE POLICY system_insert ON stock_reservations FOR INSERT
    WITH CHECK (tenant_id = current_tenant_id() AND current_is_system());
CREATE POLICY system_update ON stock_reservations FOR UPDATE
    USING (tenant_id = current_tenant_id() AND current_is_system())
    WITH CHECK (tenant_id = current_tenant_id() AND current_is_system());

-- Row level security: system_or_staff on all five, as 0019's tables.
-- +goose StatementBegin
DO $$
DECLARE
    t text;
BEGIN
    FOREACH t IN ARRAY ARRAY['payment_accounts', 'charges', 'charge_attempts', 'charge_events', 'charge_log'] LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
        EXECUTE format('CREATE POLICY system_or_staff ON %I
            USING (tenant_id = current_tenant_id() AND (current_user_id() IS NOT NULL OR current_is_system()))
            WITH CHECK (tenant_id = current_tenant_id() AND (current_user_id() IS NOT NULL OR current_is_system()))', t);
        -- The 0021 fence: none of them is on the store page's allow-list.
        EXECUTE format('CREATE POLICY not_store ON %I AS RESTRICTIVE FOR ALL TO encomendo_app
            USING (NOT current_is_store()) WITH CHECK (NOT current_is_store())', t);
    END LOOP;
END
$$;
-- +goose StatementEnd

-- Grants: nothing is deleted. The account's reference and the Asaas ids of
-- an attempt never change; an event is written only by asaas_webhook_event.
GRANT SELECT, INSERT ON payment_accounts TO encomendo_app;
GRANT UPDATE (provider_account_id, wallet_id, api_key_ciphertext, api_key_key_id, webhook_token_hash, state,
    state_reason, anticipation, installment_cost, terms_version, terms_accepted_by, terms_accepted_at,
    last_refreshed_at, version, updated_at) ON payment_accounts TO encomendo_app;
GRANT SELECT, INSERT ON charges TO encomendo_app;
GRANT UPDATE (state, expires_at, version, updated_at) ON charges TO encomendo_app;
GRANT SELECT, INSERT ON charge_attempts TO encomendo_app;
GRANT UPDATE (provider_installment_id, state, fee_refunded_cents, refunded_cents, payment_id, pix_expires_at,
    pix_payload, pix_qr_image, invoice_url, updated_at) ON charge_attempts TO encomendo_app;
GRANT SELECT, INSERT ON charge_log TO encomendo_app;
GRANT SELECT ON charge_events TO encomendo_app;
GRANT UPDATE (body, processed_at, next_attempt_at, failed_at, attempts, last_error, updated_at) ON charge_events
    TO encomendo_app;

-- The worker's store lists (cmd/worker, as encomendo_platform, as 0019 and
-- 0023 do): which stores have webhook events due, and which have an Asaas
-- account and whether it is approved (the read-back of lost webhooks, the
-- expiry of staff Cobranças and the daily refresh). Never an event's type
-- or body, an account's key, reference, token hash or Asaas ids.
GRANT SELECT (tenant_id, processed_at, failed_at, next_attempt_at) ON charge_events TO encomendo_platform;
CREATE POLICY platform_list ON charge_events FOR SELECT TO encomendo_platform USING (true);
GRANT SELECT (tenant_id, state) ON payment_accounts TO encomendo_platform;
CREATE POLICY platform_list ON payment_accounts FOR SELECT TO encomendo_platform USING (true);

-- Audit (ADR 0034): the account (its key and token never reach the log, see
-- audit_row) and the charges. The account's daily refresh is not an entry:
-- an update that changes only the refresh time, the version or the update
-- time is not recorded.
CREATE TRIGGER payment_accounts_audit_write AFTER INSERT OR DELETE ON payment_accounts
    FOR EACH ROW EXECUTE FUNCTION audit_row();
CREATE TRIGGER payment_accounts_audit_update AFTER UPDATE ON payment_accounts
    FOR EACH ROW
    WHEN (to_jsonb(OLD) - '{last_refreshed_at,version,updated_at}'::text[]
        IS DISTINCT FROM to_jsonb(NEW) - '{last_refreshed_at,version,updated_at}'::text[])
    EXECUTE FUNCTION audit_row();
CREATE TRIGGER charges_audit AFTER INSERT OR UPDATE OR DELETE ON charges
    FOR EACH ROW EXECUTE FUNCTION audit_row();

-- What encomendo_store_fn reads and writes for the store functions below,
-- column by column, under its own policies, all bounded by the store page's
-- own store. It reads no webhook column: those are encomendo_webhook_fn's.
GRANT SELECT (tenant_id, id, provider_account_id, state, installment_cost, api_key_ciphertext, api_key_key_id)
    ON payment_accounts TO encomendo_store_fn;
GRANT SELECT (tenant_id, id, order_id, kind, amount_cents, currency, origin, expires_at, state, created_at)
    ON charges TO encomendo_store_fn;
GRANT INSERT (tenant_id, id, order_id, kind, amount_cents, currency, origin, state) ON charges TO encomendo_store_fn;
GRANT SELECT (tenant_id, id, charge_id, provider_payment_id, method, installments, amount_cents, currency,
    card_cost_cents, pix_expires_at, pix_payload, pix_qr_image, invoice_url, state, created_at)
    ON charge_attempts TO encomendo_store_fn;
GRANT INSERT (tenant_id, id, charge_id, provider_payment_id, provider_installment_id, method, installments,
    amount_cents, currency, card_cost_cents, fee_cents, pix_expires_at, pix_payload, pix_qr_image, invoice_url, state)
    ON charge_attempts TO encomendo_store_fn;
GRANT SELECT (refunded_cents) ON payments TO encomendo_store_fn;
-- The sinal check of a store page order (store_order_deposit_check, below).
GRANT SELECT (asks_deposit, deposit_percent) ON tenant_settings TO encomendo_store_fn;
GRANT SELECT (asks_deposit) ON items TO encomendo_store_fn;

CREATE POLICY store_fn_read ON payment_accounts FOR SELECT TO encomendo_store_fn
    USING (tenant_id = current_tenant_id() AND current_is_store());
CREATE POLICY store_fn_read ON charges FOR SELECT TO encomendo_store_fn
    USING (tenant_id = current_tenant_id() AND current_is_store());
CREATE POLICY store_fn_insert ON charges FOR INSERT TO encomendo_store_fn
    WITH CHECK (tenant_id = current_tenant_id() AND current_is_store());
CREATE POLICY store_fn_read ON charge_attempts FOR SELECT TO encomendo_store_fn
    USING (tenant_id = current_tenant_id() AND current_is_store());
CREATE POLICY store_fn_insert ON charge_attempts FOR INSERT TO encomendo_store_fn
    WITH CHECK (tenant_id = current_tenant_id() AND current_is_store());
-- What encomendo_webhook_fn, the webhook functions' own NOLOGIN role, reads
-- and writes: an account's reference and token hash, and the inbox, in an
-- empty scope only, as store_tenant reads tenants (0021). It never sees an
-- account's key. It is created outside migrations, as encomendo_store_fn is
-- (deploy/postgres/init.sql; deploy/README.md for an existing database):
-- this migration fails until it exists, on purpose.
GRANT USAGE ON SCHEMA public TO encomendo_webhook_fn;
GRANT EXECUTE ON FUNCTION current_tenant_id(), current_user_id(), current_client_account_id(), current_is_system(),
    current_is_store() TO encomendo_webhook_fn;
GRANT SELECT (tenant_id, account_ref, webhook_token_hash) ON payment_accounts TO encomendo_webhook_fn;
GRANT INSERT (tenant_id, id, provider_event_id, event_type, body) ON charge_events TO encomendo_webhook_fn;
CREATE POLICY webhook_fn_read ON payment_accounts FOR SELECT TO encomendo_webhook_fn
    USING (current_tenant_id() IS NULL AND current_user_id() IS NULL AND current_client_account_id() IS NULL
        AND NOT current_is_store() AND NOT current_is_system());
-- What encomendo_online_fn, the NOLOGIN role of store_takes_online, reads:
-- an account's state, nothing else, and only in a client account's scope (the
-- orders of Minhas encomendas) or the store page's own store. It never sees
-- a key, a reference or a token hash, and no function but that one runs as
-- it. Created outside migrations, as the other two (deploy/postgres/init.sql;
-- deploy/README.md for an existing database).
GRANT USAGE ON SCHEMA public TO encomendo_online_fn;
GRANT EXECUTE ON FUNCTION current_tenant_id(), current_user_id(), current_client_account_id(), current_is_system(),
    current_is_store() TO encomendo_online_fn;
GRANT SELECT (tenant_id, state) ON payment_accounts TO encomendo_online_fn;
CREATE POLICY online_fn_read ON payment_accounts FOR SELECT TO encomendo_online_fn
    USING ((current_tenant_id() IS NULL AND current_client_account_id() IS NOT NULL)
        OR (current_is_store() AND tenant_id = current_tenant_id()));

CREATE POLICY webhook_fn_insert ON charge_events FOR INSERT TO encomendo_webhook_fn
    WITH CHECK (current_tenant_id() IS NULL AND current_user_id() IS NULL AND current_client_account_id() IS NULL
        AND NOT current_is_store() AND NOT current_is_system());

-- asaas_webhook_account returns the store whose webhook URL carries p_ref,
-- and the SHA-256 of its webhook token, for the handler's constant-time
-- check; no row for an unknown or malformed reference. It runs before any
-- store is known: in an empty scope.
-- +goose StatementBegin
CREATE FUNCTION asaas_webhook_account(p_ref text) RETURNS TABLE (tenant_id uuid, webhook_token_hash bytea)
    LANGUAGE plpgsql STABLE SECURITY DEFINER
    SET search_path = pg_catalog, public, pg_temp
    AS $$
BEGIN
    IF current_tenant_id() IS NOT NULL OR current_user_id() IS NOT NULL OR current_client_account_id() IS NOT NULL
        OR current_is_store() OR current_is_system() THEN
        RAISE EXCEPTION 'asaas_webhook_account runs only in an empty scope' USING ERRCODE = '42501';
    END IF;
    RETURN QUERY SELECT a.tenant_id, a.webhook_token_hash FROM payment_accounts a
        WHERE p_ref ~ '^[A-Za-z0-9_-]{22,64}$' AND a.account_ref = p_ref;
END
$$;
-- +goose StatementEnd

-- asaas_webhook_event stores one webhook event in the inbox of the store
-- whose URL carries p_ref, when the SHA-256 of p_token is that store's
-- webhook token hash. It returns stored, duplicate (the store already has
-- that event id) or refused (unknown reference or wrong token), and nothing
-- else: the caller learns no store. The handler checks the token in
-- constant time first (asaas_webhook_account); this check keeps the inbox
-- closed to any caller that skipped it. A timing difference here reveals
-- only how a hash of the guess compares, never the token. Bad arguments,
-- a body over the inbox's 256 KB included, are 22023.
-- +goose StatementBegin
CREATE FUNCTION asaas_webhook_event(p_ref text, p_token text, p_event_id text, p_event_type text, p_body jsonb)
    RETURNS text
    LANGUAGE plpgsql VOLATILE SECURITY DEFINER
    SET search_path = pg_catalog, public, pg_temp
    AS $$
DECLARE
    store uuid;
BEGIN
    IF current_tenant_id() IS NOT NULL OR current_user_id() IS NOT NULL OR current_client_account_id() IS NOT NULL
        OR current_is_store() OR current_is_system() THEN
        RAISE EXCEPTION 'asaas_webhook_event runs only in an empty scope' USING ERRCODE = '42501';
    END IF;
    IF p_event_id IS NULL OR char_length(p_event_id) NOT BETWEEN 1 AND 200
        OR p_event_type IS NULL OR char_length(p_event_type) NOT BETWEEN 1 AND 100
        OR p_body IS NULL OR jsonb_typeof(p_body) <> 'object' THEN
        RAISE EXCEPTION 'asaas_webhook_event: bad event' USING ERRCODE = '22023';
    END IF;
    IF p_ref IS NULL OR p_ref !~ '^[A-Za-z0-9_-]{22,64}$' OR p_token IS NULL OR char_length(p_token) NOT BETWEEN 1 AND 255 THEN
        RETURN 'refused';
    END IF;
    SELECT a.tenant_id INTO store FROM payment_accounts a
    WHERE a.account_ref = p_ref AND a.webhook_token_hash = sha256(convert_to(p_token, 'UTF8'));
    IF store IS NULL THEN
        RETURN 'refused';
    END IF;
    -- A UUIDv7, as store_customer makes one (0021). A replay meets the
    -- unique event id; catching it, rather than ON CONFLICT, keeps the role
    -- without any SELECT on the inbox.
    BEGIN
        INSERT INTO charge_events (tenant_id, id, provider_event_id, event_type, body)
        VALUES (store,
            encode(set_bit(set_bit(overlay(uuid_send(gen_random_uuid())
                placing substring(int8send(floor(extract(epoch FROM clock_timestamp()) * 1000)::bigint) FROM 3)
                FROM 1 FOR 6), 52, 1), 53, 1), 'hex')::uuid,
            p_event_id, p_event_type, p_body);
    EXCEPTION
        WHEN unique_violation THEN
            RETURN 'duplicate';
        WHEN check_violation THEN
            RAISE EXCEPTION 'asaas_webhook_event: the body is too large' USING ERRCODE = '22023';
    END;
    RETURN 'stored';
END
$$;
-- +goose StatementEnd

-- order_amount_open is what the order still owes: its total less what was
-- paid, a voided payment not counted and a payment counted less what was
-- refunded of it. Run as its caller, the store functions' role; the one
-- expression of what a store page may still ask for.
-- +goose StatementBegin
CREATE FUNCTION order_amount_open(p_tenant uuid, p_order uuid) RETURNS bigint
    LANGUAGE sql STABLE
    SET search_path = pg_catalog, public, pg_temp
    AS $$
SELECT o.subtotal_cents + o.freight_cents - o.discount_cents
    - coalesce((SELECT sum(p.amount_cents - p.refunded_cents) FROM payments p
        WHERE p.tenant_id = o.tenant_id AND p.order_id = o.id AND p.voided_at IS NULL), 0)
FROM orders o WHERE o.tenant_id = p_tenant AND o.id = p_order
$$;
-- +goose StatementEnd

-- store_order_payable returns the id of the store's order with this plain
-- tracking token when it is not cancelled and still owes money, else null.
-- +goose StatementBegin
CREATE FUNCTION store_order_payable(p_token text) RETURNS uuid
    LANGUAGE sql STABLE
    SET search_path = pg_catalog, public, pg_temp
    AS $$
SELECT o.id FROM orders o
WHERE o.tenant_id = current_tenant_id() AND o.tracking_token_hash = tracking_token_hash(p_token)
  AND o.cancelled_at IS NULL AND order_amount_open(o.tenant_id, o.id) > 0
$$;
-- +goose StatementEnd

-- store_payment_settings returns, for the store page's own store, who pays
-- the installment cost and whether its Asaas account is approved, or no row
-- when the store has no account. Approved means the store page offers the
-- online payment and hides the manual PIX key (ADR 0039, section 1).
-- +goose StatementBegin
CREATE FUNCTION store_payment_settings() RETURNS TABLE (installment_cost text, approved boolean)
    LANGUAGE plpgsql STABLE SECURITY DEFINER
    SET search_path = pg_catalog, public, pg_temp
    AS $$
BEGIN
    IF NOT current_is_store() THEN
        RAISE EXCEPTION 'store_payment_settings runs only in a store page scope' USING ERRCODE = '42501';
    END IF;
    RETURN QUERY SELECT a.installment_cost, a.state = 'approved' FROM payment_accounts a
        WHERE a.tenant_id = current_tenant_id();
END
$$;
-- +goose StatementEnd

-- store_payment_key returns the encrypted key of the store's approved Asaas
-- account, its key id, its Asaas account id and the account's own id, only
-- when this plain tracking token names an order of the store that is not
-- cancelled and still owes money: the store page needs the key only to make
-- or read that order's charge. No row otherwise. Only the server can
-- decrypt the key (PAYMENT_ACCOUNT_KEY).
-- +goose StatementBegin
CREATE FUNCTION store_payment_key(p_token text)
    RETURNS TABLE (api_key_ciphertext bytea, api_key_key_id text, provider_account_id text, account_id uuid)
    LANGUAGE plpgsql STABLE SECURITY DEFINER
    SET search_path = pg_catalog, public, pg_temp
    AS $$
BEGIN
    IF NOT current_is_store() THEN
        RAISE EXCEPTION 'store_payment_key runs only in a store page scope' USING ERRCODE = '42501';
    END IF;
    IF store_order_payable(p_token) IS NULL THEN
        RETURN;
    END IF;
    RETURN QUERY SELECT a.api_key_ciphertext, a.api_key_key_id, a.provider_account_id, a.id FROM payment_accounts a
        WHERE a.tenant_id = current_tenant_id() AND a.state = 'approved' AND a.api_key_ciphertext IS NOT NULL;
END
$$;
-- +goose StatementEnd

-- store_order_charges returns the open or paid Cobranças of the store's
-- order with this plain tracking token, one row per attempt not cancelled
-- (attempt columns null for a Cobrança with none yet), newest first: what
-- the tracking page shows and the app reuses. No row for a malformed token,
-- another store's, or a cancelled order. Never the fee, the author or the
-- installment id.
-- +goose StatementBegin
CREATE FUNCTION store_order_charges(p_token text)
    RETURNS TABLE (charge_id uuid, kind text, amount_cents bigint, currency char(3), origin text, charge_state text,
        expires_at timestamptz, attempt_id uuid, provider_payment_id text, method text, installments int,
        card_cost_cents bigint, pix_expires_at timestamptz, pix_payload text, pix_qr_image text, invoice_url text,
        attempt_state text)
    LANGUAGE plpgsql STABLE SECURITY DEFINER
    SET search_path = pg_catalog, public, pg_temp
    AS $$
BEGIN
    IF NOT current_is_store() THEN
        RAISE EXCEPTION 'store_order_charges runs only in a store page scope' USING ERRCODE = '42501';
    END IF;
    RETURN QUERY SELECT c.id, c.kind, c.amount_cents, c.currency, c.origin, c.state, c.expires_at,
            a.id, a.provider_payment_id, a.method, a.installments, a.card_cost_cents, a.pix_expires_at,
            a.pix_payload, a.pix_qr_image, a.invoice_url, a.state
        FROM orders o
        JOIN charges c ON c.tenant_id = o.tenant_id AND c.order_id = o.id
        LEFT JOIN charge_attempts a ON a.tenant_id = c.tenant_id AND a.charge_id = c.id AND a.state <> 'cancelled'
        WHERE o.tenant_id = current_tenant_id() AND o.tracking_token_hash = tracking_token_hash(p_token)
          AND o.cancelled_at IS NULL AND c.state IN ('open', 'paid')
        ORDER BY c.created_at DESC, c.id DESC, a.created_at DESC, a.id DESC;
END
$$;
-- +goose StatementEnd

-- store_open_charge makes p_id, a store page Cobrança of p_amount_cents
-- (kind p_kind) on the store's order with this plain tracking token, in the
-- order's currency, and returns true. It returns false when the token names
-- no order of the store, and when the order already has an open store page
-- Cobrança of that kind: the app reads that one with store_order_charges and
-- reuses it (one open per order and kind, charges_store_page_open_idx). The
-- order must not be cancelled, and the amount must fit what it still owes
-- (order_amount_open): the app decides the amount (the sinal, or the whole
-- order); this bound keeps a store page scope from asking more. Bad
-- arguments, a cancelled order and an amount that does not fit are 22023.
-- +goose StatementBegin
CREATE FUNCTION store_open_charge(p_token text, p_id uuid, p_kind text, p_amount_cents bigint) RETURNS boolean
    LANGUAGE plpgsql VOLATILE SECURITY DEFINER
    SET search_path = pg_catalog, public, pg_temp
    AS $$
DECLARE
    o record;
BEGIN
    IF NOT current_is_store() THEN
        RAISE EXCEPTION 'store_open_charge runs only in a store page scope' USING ERRCODE = '42501';
    END IF;
    IF p_id IS NULL OR p_kind IS NULL OR p_kind NOT IN ('deposit', 'balance') OR p_amount_cents IS NULL
        OR p_amount_cents < 1 THEN
        RAISE EXCEPTION 'store_open_charge: bad arguments' USING ERRCODE = '22023';
    END IF;
    SELECT x.id, x.currency, x.cancelled_at INTO o
    FROM orders x
    WHERE x.tenant_id = current_tenant_id() AND x.tracking_token_hash = tracking_token_hash(p_token);
    IF NOT FOUND THEN
        RETURN false;
    END IF;
    IF o.cancelled_at IS NOT NULL OR p_amount_cents > order_amount_open(current_tenant_id(), o.id) THEN
        RAISE EXCEPTION 'store_open_charge: the order owes no such amount' USING ERRCODE = '22023';
    END IF;
    BEGIN
        INSERT INTO charges (tenant_id, id, order_id, kind, amount_cents, currency, origin, state)
        VALUES (current_tenant_id(), p_id, o.id, p_kind, p_amount_cents, o.currency, 'store_page', 'open');
    EXCEPTION WHEN unique_violation THEN
        RETURN false;
    END;
    RETURN true;
END
$$;
-- +goose StatementEnd

-- store_add_charge_attempt records p_id, the Asaas payment the app just made
-- for the open, unexpired Cobrança p_charge of the store's order with this
-- plain tracking token, as pending and for the Cobrança's own amount, and
-- returns true. It returns false when p_charge is no open Cobrança of that
-- order, when the order is cancelled, and when the Cobrança asks more than
-- the order still owes (order_amount_open): a cancelled or reduced order
-- stops being payable at once, before the worker cancels its charges. The
-- method's fields follow the table's checks (a Pix code has no
-- installments, a card no Pix code). Bad arguments are 22023.
-- +goose StatementBegin
CREATE FUNCTION store_add_charge_attempt(p_token text, p_charge uuid, p_id uuid, p_provider_payment_id text,
    p_provider_installment_id text, p_method text, p_installments int, p_card_cost_cents bigint, p_fee_cents bigint,
    p_pix_expires_at timestamptz, p_pix_payload text, p_pix_qr_image text, p_invoice_url text) RETURNS boolean
    LANGUAGE plpgsql VOLATILE SECURITY DEFINER
    SET search_path = pg_catalog, public, pg_temp
    AS $$
DECLARE
    c record;
BEGIN
    IF NOT current_is_store() THEN
        RAISE EXCEPTION 'store_add_charge_attempt runs only in a store page scope' USING ERRCODE = '42501';
    END IF;
    IF p_charge IS NULL OR p_id IS NULL OR p_method IS NULL OR p_installments IS NULL OR p_card_cost_cents IS NULL
        OR p_fee_cents IS NULL THEN
        RAISE EXCEPTION 'store_add_charge_attempt: bad arguments' USING ERRCODE = '22023';
    END IF;
    SELECT ch.id, ch.amount_cents, ch.currency INTO c
    FROM orders o
    JOIN charges ch ON ch.tenant_id = o.tenant_id AND ch.order_id = o.id
    WHERE o.tenant_id = current_tenant_id() AND o.tracking_token_hash = tracking_token_hash(p_token)
      AND o.cancelled_at IS NULL AND ch.id = p_charge AND ch.state = 'open'
      AND (ch.expires_at IS NULL OR ch.expires_at > now())
      AND ch.amount_cents <= order_amount_open(o.tenant_id, o.id);
    IF NOT FOUND THEN
        RETURN false;
    END IF;
    BEGIN
        INSERT INTO charge_attempts (tenant_id, id, charge_id, provider_payment_id, provider_installment_id, method,
            installments, amount_cents, currency, card_cost_cents, fee_cents, pix_expires_at, pix_payload,
            pix_qr_image, invoice_url, state)
        VALUES (current_tenant_id(), p_id, c.id, p_provider_payment_id, p_provider_installment_id, p_method,
            p_installments, c.amount_cents, c.currency, p_card_cost_cents, p_fee_cents, p_pix_expires_at,
            p_pix_payload, p_pix_qr_image, p_invoice_url, 'pending');
    EXCEPTION WHEN check_violation OR not_null_violation THEN
        RAISE EXCEPTION 'store_add_charge_attempt: bad attempt' USING ERRCODE = '22023';
    END;
    RETURN true;
END
$$;
-- +goose StatementEnd

-- store_order_deposit_check is the database's own check of a store page
-- order's sinal (ADR 0039, section 9; order.DepositPercentFor): at commit,
-- the order's deposit percent is the store's while the store asks for a
-- sinal and any of its items does, and 0 otherwise. An item asks unless it
-- names a catalog item of the store that does not ask, so an item with no
-- catalog reference, or one the store lacks, asks: a forged line can never
-- drop the sinal. A kit line holds one item per kit item, so a kit asks
-- when any of its items does. It checks only what a store page scope
-- inserted; staff set any percent (order:manage). Deferred constraint
-- triggers on orders and order_items run it at commit, once the order's
-- items are in.
-- +goose StatementBegin
CREATE FUNCTION store_order_deposit_check() RETURNS trigger
    LANGUAGE plpgsql SECURITY DEFINER
    SET search_path = pg_catalog, public, pg_temp
    AS $$
DECLARE
    target uuid;
    o record;
    asks boolean;
    expected int;
BEGIN
    IF NOT current_is_store() THEN
        RETURN NULL;
    END IF;
    IF TG_TABLE_NAME = 'orders' THEN
        target := NEW.id;
    ELSE
        target := NEW.order_id;
    END IF;
    SELECT x.deposit_percent, s.asks_deposit AS store_asks, s.deposit_percent AS store_percent INTO o
    FROM orders x JOIN tenant_settings s ON s.tenant_id = x.tenant_id
    WHERE x.tenant_id = current_tenant_id() AND x.id = target AND x.origin = 'store';
    IF NOT FOUND THEN
        RETURN NULL;
    END IF;
    asks := EXISTS (SELECT 1 FROM order_items i
        WHERE i.tenant_id = current_tenant_id() AND i.order_id = target
          AND NOT EXISTS (SELECT 1 FROM items c WHERE c.tenant_id = i.tenant_id
              AND c.id::text = i.snapshot ->> 'catalogItem' AND NOT c.asks_deposit));
    expected := CASE WHEN o.store_asks AND asks THEN o.store_percent ELSE 0 END;
    IF o.deposit_percent <> expected THEN
        RAISE EXCEPTION 'store order %: the deposit percent is not the one its lines and the store ask', target
            USING ERRCODE = '23514';
    END IF;
    RETURN NULL;
END
$$;
-- +goose StatementEnd
CREATE CONSTRAINT TRIGGER orders_store_deposit AFTER INSERT ON orders
    DEFERRABLE INITIALLY DEFERRED FOR EACH ROW WHEN (NEW.origin = 'store')
    EXECUTE FUNCTION store_order_deposit_check();
CREATE CONSTRAINT TRIGGER order_items_store_deposit AFTER INSERT ON order_items
    DEFERRABLE INITIALLY DEFERRED FOR EACH ROW
    EXECUTE FUNCTION store_order_deposit_check();

-- store_takes_online says whether a store has an approved Asaas account: the
-- one fact about the account that Minhas encomendas (and the store page) may
-- read. It is public, since the store page shows the Asaas Pix or not, so it
-- takes any tenant; what it reads is the state column alone, through its own
-- role, so no policy opens the account's row to encomendo_store_fn.
-- +goose StatementBegin
CREATE FUNCTION store_takes_online(p_tenant uuid) RETURNS boolean
    LANGUAGE sql STABLE SECURITY DEFINER
    SET search_path = pg_catalog, public, pg_temp
    AS $$
    SELECT EXISTS (SELECT 1 FROM payment_accounts a WHERE a.tenant_id = p_tenant AND a.state = 'approved')
$$;
-- +goose StatementEnd

-- The RLS helpers of the store page's events (store_own_events, below):
-- whether an attempt of that Cobrança with that Asaas payment, or a payment
-- account, is the current store's. False outside a store page scope. They run as
-- encomendo_store_fn, which reads those columns of its own store only.
-- +goose StatementBegin
CREATE FUNCTION store_attempt_is(p_charge uuid, p_attempt uuid, p_provider_payment text) RETURNS boolean
    LANGUAGE sql STABLE SECURITY DEFINER
    SET search_path = pg_catalog, public, pg_temp
    AS $$
    SELECT current_is_store() AND EXISTS (SELECT 1 FROM charge_attempts a
        WHERE a.tenant_id = current_tenant_id() AND a.charge_id = p_charge AND a.id = p_attempt
          AND a.provider_payment_id = p_provider_payment)
$$;
CREATE FUNCTION store_account_is(p_account uuid) RETURNS boolean
    LANGUAGE sql STABLE SECURITY DEFINER
    SET search_path = pg_catalog, public, pg_temp
    AS $$
    SELECT current_is_store() AND EXISTS (SELECT 1 FROM payment_accounts a
        WHERE a.tenant_id = current_tenant_id() AND a.id = p_account)
$$;
-- +goose StatementEnd

-- Grants first: once encomendo_store_fn and encomendo_webhook_fn own them,
-- encomendo_owner, which inherits neither, can no longer grant on them
-- (0021). The two helpers and the trigger function are run only by their
-- owner, from the functions above and the triggers.
REVOKE ALL ON FUNCTION asaas_webhook_account(text), asaas_webhook_event(text, text, text, text, jsonb),
    order_amount_open(uuid, uuid), store_order_payable(text), store_payment_settings(), store_payment_key(text),
    store_order_charges(text), store_open_charge(text, uuid, text, bigint),
    store_add_charge_attempt(text, uuid, uuid, text, text, text, int, bigint, bigint, timestamptz, text, text, text),
    store_order_deposit_check(), store_takes_online(uuid), store_attempt_is(uuid, uuid, text), store_account_is(uuid)
    FROM PUBLIC;
-- A policy's functions run as whoever writes the row: the API's role.
GRANT EXECUTE ON FUNCTION store_attempt_is(uuid, uuid, text), store_account_is(uuid) TO encomendo_app;
-- A view's function is checked against whoever reads the view, so the API's
-- role holds it too; it answers only in a client's or the store page's scope.
GRANT EXECUTE ON FUNCTION store_takes_online(uuid) TO encomendo_store_fn, encomendo_app;
GRANT EXECUTE ON FUNCTION asaas_webhook_account(text), asaas_webhook_event(text, text, text, text, jsonb),
    store_payment_settings(), store_payment_key(text), store_order_charges(text),
    store_open_charge(text, uuid, text, bigint),
    store_add_charge_attempt(text, uuid, uuid, text, text, text, int, bigint, bigint, timestamptz, text, text, text)
    TO encomendo_app;

-- Hand the functions to their roles, and count refunds in the client view
-- as encomendo_store_fn (it owns the view; 0022 replaced it the same way).
-- The view's columns stay as they were.
GRANT CREATE ON SCHEMA public TO encomendo_webhook_fn;
ALTER FUNCTION asaas_webhook_account(text) OWNER TO encomendo_webhook_fn;
ALTER FUNCTION asaas_webhook_event(text, text, text, text, jsonb) OWNER TO encomendo_webhook_fn;
REVOKE CREATE ON SCHEMA public FROM encomendo_webhook_fn;
GRANT CREATE ON SCHEMA public TO encomendo_online_fn;
ALTER FUNCTION store_takes_online(uuid) OWNER TO encomendo_online_fn;
REVOKE CREATE ON SCHEMA public FROM encomendo_online_fn;
GRANT CREATE ON SCHEMA public TO encomendo_store_fn;
ALTER FUNCTION order_amount_open(uuid, uuid) OWNER TO encomendo_store_fn;
ALTER FUNCTION store_order_payable(text) OWNER TO encomendo_store_fn;
ALTER FUNCTION store_payment_settings() OWNER TO encomendo_store_fn;
ALTER FUNCTION store_payment_key(text) OWNER TO encomendo_store_fn;
ALTER FUNCTION store_order_charges(text) OWNER TO encomendo_store_fn;
ALTER FUNCTION store_open_charge(text, uuid, text, bigint) OWNER TO encomendo_store_fn;
ALTER FUNCTION store_add_charge_attempt(text, uuid, uuid, text, text, text, int, bigint, bigint, timestamptz, text,
    text, text) OWNER TO encomendo_store_fn;
ALTER FUNCTION store_order_deposit_check() OWNER TO encomendo_store_fn;
ALTER FUNCTION store_attempt_is(uuid, uuid, text) OWNER TO encomendo_store_fn;
ALTER FUNCTION store_account_is(uuid) OWNER TO encomendo_store_fn;
SET LOCAL ROLE encomendo_store_fn;
-- What was paid, by kind: voided payments do not count, and a payment
-- counts less what was refunded of it (ADR 0039, section 7).
CREATE OR REPLACE VIEW client_order_payments WITH (security_barrier = true) AS
SELECT p.tenant_id, p.order_id, p.kind, p.currency, sum(p.amount_cents - p.refunded_cents)::bigint AS amount_cents
FROM payments p
JOIN orders o ON o.tenant_id = p.tenant_id AND o.id = p.order_id
WHERE p.voided_at IS NULL
  AND ((current_is_store() AND o.tenant_id = current_tenant_id())
    OR (current_tenant_id() IS NULL AND current_client_account_id() IS NOT NULL
        AND o.client_account_id = current_client_account_id()))
GROUP BY p.tenant_id, p.order_id, p.kind, p.currency;
-- client_orders gains, last, whether the store's account is approved (ADR
-- 0039): the client views learn nothing else of the account.
CREATE OR REPLACE VIEW client_orders WITH (security_barrier = true) AS
SELECT o.id, o.tenant_id, o.number, o.origin, o.workflow_id, o.workflow_version, o.status_key,
       o.cancelled_at IS NOT NULL AS cancelled, o.delivery_date, o.handover, o.currency,
       o.subtotal_cents, o.freight_cents, o.discount_cents, o.deposit_percent, o.deposit_confirmed_cents,
       o.client_account_id IS NOT NULL AS linked, o.created_at,
       t.name AS store_name, t.slug AS store_slug, s.logo_key AS store_logo_key,
       s.info ->> 'pickupAddress' AS store_pickup_address,
       s.pix_kind AS store_pix_kind, s.pix_value AS store_pix_value, s.pix_receiver AS store_pix_receiver,
       ts.whatsapp_phone AS store_whatsapp_phone,
       store_takes_online(o.tenant_id) AS store_pays_online
FROM orders o
JOIN tenants t ON t.id = o.tenant_id
LEFT JOIN storefronts s ON s.tenant_id = o.tenant_id
LEFT JOIN tenant_settings ts ON ts.tenant_id = o.tenant_id
WHERE (current_is_store() AND o.tenant_id = current_tenant_id())
   OR (current_tenant_id() IS NULL AND current_client_account_id() IS NOT NULL
       AND o.client_account_id = current_client_account_id());
RESET ROLE;
REVOKE CREATE ON SCHEMA public FROM encomendo_store_fn;

-- A store page order may now be written at 0% (no line asks for a sinal,
-- or the store asks for none) or at the store's percent while the store
-- asks: the lines are not in when the order row goes in, so the policy
-- takes either, and store_order_deposit_check (above) holds the order to
-- the one its lines call for at commit (ADR 0039, section 9). Everything
-- else as in 0022.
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
                AND (orders.deposit_percent = 0 OR (s.asks_deposit AND s.deposit_percent = orders.deposit_percent)))
            AND number = (SELECT c.last_number FROM order_counters c WHERE c.tenant_id = orders.tenant_id))));

-- The store page publishes, besides the creation of its own new order (0021),
-- the events milestone 10 gave it, each of its own store, and no other, so
-- it can forge none for the worker to act on (ADR 0039, decided during the
-- build, step 10.11): the release of the new order it placed with no sinal
-- (order.placed_without_deposit, which the worker runs), a payment its check
-- saw at Asaas for one of its attempts (charge.payment_seen; the worker reads
-- the payment back from Asaas before it records anything), and a key Asaas
-- refused during one of its calls (charge.key_rejected, for its own account).
-- CASE, not OR: a cast runs only for the event it belongs to.
DROP POLICY store_order_created ON outbox_events;
CREATE POLICY store_own_events ON outbox_events AS RESTRICTIVE FOR INSERT TO encomendo_app
    WITH CHECK (CASE WHEN NOT current_is_store() THEN true
        ELSE CASE name
            WHEN 'order.created' THEN store_order_is_new((payload ->> 'order')::uuid)
                OR store_order_claimed_now((payload ->> 'order')::uuid)
            WHEN 'order.placed_without_deposit' THEN store_order_is_new((payload ->> 'order')::uuid)
            WHEN 'charge.payment_seen' THEN store_attempt_is((payload ->> 'charge')::uuid, (payload ->> 'attempt')::uuid,
                payload ->> 'providerPayment')
            WHEN 'charge.key_rejected' THEN store_account_is((payload ->> 'account')::uuid)
            ELSE false END END);

-- +goose Down
DROP POLICY store_own_events ON outbox_events;
CREATE POLICY store_order_created ON outbox_events AS RESTRICTIVE FOR INSERT TO encomendo_app
    WITH CHECK (CASE WHEN NOT current_is_store() THEN true
        ELSE name = 'order.created' AND (store_order_is_new((payload ->> 'order')::uuid)
            OR store_order_claimed_now((payload ->> 'order')::uuid)) END);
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

DROP TRIGGER order_items_store_deposit ON order_items;
DROP TRIGGER orders_store_deposit ON orders;
-- encomendo_owner does not inherit encomendo_store_fn, so it puts the view
-- back and drops that role's functions as that role.
GRANT CREATE ON SCHEMA public TO encomendo_store_fn;
SET LOCAL ROLE encomendo_store_fn;
CREATE OR REPLACE VIEW client_order_payments WITH (security_barrier = true) AS
SELECT p.tenant_id, p.order_id, p.kind, p.currency, sum(p.amount_cents)::bigint AS amount_cents
FROM payments p
JOIN orders o ON o.tenant_id = p.tenant_id AND o.id = p.order_id
WHERE p.voided_at IS NULL
  AND ((current_is_store() AND o.tenant_id = current_tenant_id())
    OR (current_tenant_id() IS NULL AND current_client_account_id() IS NOT NULL
        AND o.client_account_id = current_client_account_id()))
GROUP BY p.tenant_id, p.order_id, p.kind, p.currency;
-- A view loses a column only by being made again, as in 0022's Down.
DROP VIEW client_orders;
CREATE VIEW client_orders WITH (security_barrier = true) AS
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
GRANT SELECT ON client_orders TO encomendo_app;
DROP FUNCTION store_account_is(uuid);
DROP FUNCTION store_attempt_is(uuid, uuid, text);
DROP FUNCTION store_order_deposit_check();
DROP FUNCTION store_add_charge_attempt(text, uuid, uuid, text, text, text, int, bigint, bigint, timestamptz, text,
    text, text);
DROP FUNCTION store_open_charge(text, uuid, text, bigint);
DROP FUNCTION store_order_charges(text);
DROP FUNCTION store_payment_key(text);
DROP FUNCTION store_payment_settings();
DROP FUNCTION store_order_payable(text);
DROP FUNCTION order_amount_open(uuid, uuid);
RESET ROLE;
REVOKE CREATE ON SCHEMA public FROM encomendo_store_fn;
SET LOCAL ROLE encomendo_online_fn;
DROP FUNCTION store_takes_online(uuid);
RESET ROLE;
SET LOCAL ROLE encomendo_webhook_fn;
DROP FUNCTION asaas_webhook_event(text, text, text, text, jsonb);
DROP FUNCTION asaas_webhook_account(text);
RESET ROLE;
REVOKE SELECT (asks_deposit, deposit_percent) ON tenant_settings FROM encomendo_store_fn;
REVOKE SELECT (asks_deposit) ON items FROM encomendo_store_fn;
REVOKE EXECUTE ON FUNCTION current_tenant_id(), current_user_id(), current_client_account_id(), current_is_system(),
    current_is_store() FROM encomendo_webhook_fn;
REVOKE USAGE ON SCHEMA public FROM encomendo_webhook_fn;
REVOKE EXECUTE ON FUNCTION current_tenant_id(), current_user_id(), current_client_account_id(), current_is_system(),
    current_is_store() FROM encomendo_online_fn;
REVOKE USAGE ON SCHEMA public FROM encomendo_online_fn;

ALTER TABLE order_status_history NO FORCE ROW LEVEL SECURITY;
DELETE FROM order_status_history WHERE kind IN ('released_no_deposit', 'payment_refunded');
ALTER TABLE order_status_history FORCE ROW LEVEL SECURITY;
ALTER TABLE order_status_history DROP CONSTRAINT order_status_history_system_kinds;
ALTER TABLE order_status_history DROP CONSTRAINT order_status_history_kind_check;
ALTER TABLE order_status_history ADD CONSTRAINT order_status_history_kind_check
    CHECK (kind IN ('created', 'status', 'item', 'backup_supplier', 'payment', 'payment_voided', 'released',
        'date', 'changed', 'tracking_link', 'cancelled', 'promised_date', 'stock_reserved', 'out_of_stock',
        'stock_defect', 'production_stage', 'alert', 'client_linked', 'client_unlinked', 'client_deleted'));

DROP POLICY system_update ON stock_reservations;
DROP POLICY system_insert ON stock_reservations;
DROP POLICY system_read ON stock_reservations;
DROP POLICY system_read ON stock_movements;
DROP POLICY system_lock ON stock_items;
DROP POLICY system_read ON stock_items;
DROP POLICY system_read ON suppliers;
DROP POLICY system_read ON supplier_items;
DROP POLICY system_read ON item_costs;
DROP POLICY system_update ON order_item_sourcing;
DROP POLICY system_insert ON order_item_sourcing;
DROP POLICY system_read ON order_item_sourcing;
DROP POLICY system_update ON order_items;
DROP POLICY system_update ON order_lines;
DROP POLICY system_update ON orders;
DROP POLICY system_upsert ON order_items;
DROP POLICY system_upsert ON order_lines;
DROP FUNCTION order_item_stored(uuid, uuid, uuid);
DROP FUNCTION order_line_stored(uuid, uuid, uuid);

DROP TRIGGER payments_same_order ON payments;
DROP FUNCTION payments_same_order();
DROP POLICY staff_update ON payments;
CREATE POLICY staff_update ON payments FOR UPDATE
    USING (tenant_id = current_tenant_id() AND current_user_id() IS NOT NULL)
    WITH CHECK (tenant_id = current_tenant_id() AND current_user_id() IS NOT NULL);
DROP POLICY staff_insert ON payments;
CREATE POLICY staff_insert ON payments FOR INSERT
    WITH CHECK (tenant_id = current_tenant_id() AND current_user_id() IS NOT NULL);
REVOKE SELECT (refunded_cents) ON payments FROM encomendo_store_fn;
DROP POLICY system_update ON payments;
DROP POLICY system_insert ON payments;
REVOKE UPDATE (refunded_cents) ON payments FROM encomendo_app;
DROP INDEX payments_tenant_charge_attempt_idx;
ALTER TABLE payments
    DROP CONSTRAINT payments_online_method,
    DROP CONSTRAINT payments_online_only,
    DROP CONSTRAINT payments_charge_attempt_fk,
    DROP COLUMN refunded_cents,
    DROP COLUMN card_cost_cents,
    DROP COLUMN charge_attempt_id;

DROP TABLE charge_log;
DROP TABLE charge_events;
DROP TABLE charge_attempts;
DROP TABLE charges;
DROP TABLE payment_accounts;

REVOKE UPDATE (asks_deposit) ON items FROM encomendo_app;
REVOKE UPDATE (asks_deposit) ON tenant_settings FROM encomendo_app;
ALTER TABLE items DROP COLUMN asks_deposit;
ALTER TABLE tenant_settings DROP COLUMN asks_deposit;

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
