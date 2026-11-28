-- Milestone 7: the store page scope, its orders, and client reads (ADR 0033;
-- docs/plans/m7-code-design.md section 2.2). The security core of the
-- milestone.
--
-- The store page is a scope anyone on the internet gets, for any store, by
-- picking the Host: a tenant, no user, and app.store = 'on' (set only by the
-- storefront middleware; tx.go writes it on every transaction). Invitation
-- preview and acceptance and tenant creation also run with a tenant and no
-- user, so the mark is what tells the store page apart.
--
--   - The fence: every table with RLS outside one allow-list (below) gets a
--     RESTRICTIVE policy refusing the store scope; an allow-listed table
--     gets one per command it is not allowed. The global identity tables get
--     RLS for the first time, with a permissive "everyone" policy, so the
--     fence is the only thing that changes for them. The fence names
--     encomendo_app: the store functions and the client views run as
--     encomendo_store_fn, which the fence must not stop.
--   - Orders, lines and items take only a brand-new store order from the
--     store scope; payments and customers are staff-only for every write
--     (customers and their addresses for reads too).
--   - SECURITY DEFINER functions owned by encomendo_store_fn answer the
--     one-fact questions of the store page (slug, customer by phone, stock
--     yes or no, started units, the order of a token, claim, unlink).
--   - A trigger keeps orders.client_account_id for store_claim_order and
--     staff_unlink_client alone.
--   - Clients and the store page read orders only through three views
--     owned by encomendo_store_fn, which pick the allowed columns and filter
--     the rows themselves. 0013's client_read policies go.
--
-- encomendo_store_fn is a NOLOGIN role created outside migrations, as the
-- other roles are (deploy/postgres/init.sql for new databases;
-- deploy/README.md for an existing one), and granted to encomendo_owner
-- WITH INHERIT FALSE: the owner may hand it objects but never acts with its
-- grants. This migration fails until it exists, on purpose.
--
-- encomendo_app keeps its table-wide SELECT on orders: the order repository
-- reads tracking_token_hash to restore an order (models/order.go), so the
-- column grant without it waits for that read to go (step 7.5 report).

-- +goose Up

-- current_is_store reports whether the transaction serves the store page.
-- +goose StatementBegin
CREATE FUNCTION current_is_store() RETURNS boolean
    LANGUAGE sql STABLE PARALLEL SAFE
    AS $$ SELECT pg_catalog.current_setting('app.store', true) IS NOT DISTINCT FROM 'on' $$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION current_is_store() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION current_is_store() TO encomendo_app;

-- The reserved store addresses of domain/tenancy ReservedSlugs (ADR 0033).
-- Adding the check fails if a store already has one of the new labels: rename
-- it first (deploy/README.md).
ALTER TABLE tenants DROP CONSTRAINT tenants_slug_check;
ALTER TABLE tenants ADD CONSTRAINT tenants_slug_check
    CHECK (char_length(slug) BETWEEN 3 AND 40
       AND slug ~ '^[a-z0-9]+(-[a-z0-9]+)*$'
       AND slug NOT IN ('www', 'api', 'admin', 'app', 'conta', 'mail', 'static',
           'ajuda', 'blog', 'cdn', 'docs', 'fotos', 'loja', 'lojas', 'status', 'suporte', 'www2',
           'assets', 'auth', 'autoconfig', 'autodiscover', 'entrar', 'imap', 'login', 'media', 'mta-sts',
           'smtp', 'webmail'));

-- A store page order (ADR 0033): its origin and what the client typed. The
-- customer is matched by phone only and keeps its stored name; everything
-- the client is shown uses placed_contact.
ALTER TABLE orders
    ADD COLUMN origin text NOT NULL DEFAULT 'admin' CHECK (origin IN ('admin', 'store')),
    ADD COLUMN placed_contact jsonb CHECK (jsonb_typeof(placed_contact) = 'object'),
    ADD CONSTRAINT orders_store_contact CHECK ((origin = 'store') = (placed_contact IS NOT NULL)),
    ADD CONSTRAINT orders_store_creator CHECK (origin = 'admin' OR created_by IS NULL);
-- Never client_account_id: only the store functions write it.
GRANT INSERT (origin, placed_contact) ON orders TO encomendo_app;

ALTER TABLE order_status_history DROP CONSTRAINT order_status_history_kind_check;
ALTER TABLE order_status_history ADD CONSTRAINT order_status_history_kind_check
    CHECK (kind IN ('created', 'status', 'item', 'backup_supplier', 'payment', 'payment_voided', 'released',
        'date', 'changed', 'tracking_link', 'cancelled', 'promised_date', 'stock_reserved', 'out_of_stock',
        'stock_defect', 'production_stage', 'alert', 'client_linked', 'client_unlinked'));

-- Client sign-in codes (ADR 0033): 5 wrong attempts per code, and the two
-- budgets of wrong attempts, per email and client IP (10 in 24 hours) and
-- per email from any IP (50), counted over client_login_attempts. The IP is
-- kept only as its pseudonym (HMAC-SHA256 in hex, ratelimit.Pseudonyms).
-- Global, like the other identity tables. Rows older than a day may go.
ALTER TABLE client_login_codes DROP CONSTRAINT client_login_codes_attempts_check;
ALTER TABLE client_login_codes ADD CONSTRAINT client_login_codes_attempts_check CHECK (attempts BETWEEN 0 AND 5);

CREATE TABLE client_login_attempts (
    id           bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    email        citext      NOT NULL CHECK (char_length(email) BETWEEN 3 AND 254 AND email ~ '^[ -~]+$'),
    ip_pseudonym text        NOT NULL CHECK (ip_pseudonym ~ '^[0-9a-f]{64}$'),
    at           timestamptz NOT NULL DEFAULT now()
);
-- Serves both budgets: an email's attempts in a window, then by IP.
CREATE INDEX client_login_attempts_email_idx ON client_login_attempts (email, at DESC);
CREATE INDEX client_login_attempts_at_idx ON client_login_attempts (at);
GRANT SELECT, INSERT, DELETE ON client_login_attempts TO encomendo_app;

-- The global identity tables get RLS, only so the fence below can shut the
-- store page out of them: "everyone" keeps every other scope as it was
-- (login, refresh and reset find their rows before any store is known).
-- +goose StatementBegin
DO $$
DECLARE
    t text;
BEGIN
    FOREACH t IN ARRAY ARRAY['users', 'client_accounts', 'client_identities', 'client_login_codes',
        'client_login_attempts', 'password_reset_codes', 'refresh_families', 'refresh_tokens'] LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
        EXECUTE format('CREATE POLICY everyone ON %I USING (true) WITH CHECK (true)', t);
    END LOOP;
END
$$;
-- +goose StatementEnd

-- What encomendo_store_fn reads and writes, column by column, for the
-- functions and views below. Its policies, further down, are each limited to
-- the current store or the client's own orders.
GRANT USAGE ON SCHEMA public TO encomendo_store_fn;
GRANT EXECUTE ON FUNCTION current_tenant_id(), current_user_id(), current_client_account_id(),
    current_is_system(), current_is_store() TO encomendo_store_fn;
GRANT SELECT (id, slug, status, name) ON tenants TO encomendo_store_fn;
GRANT SELECT (tenant_id, stock_enabled) ON tenant_settings TO encomendo_store_fn;
GRANT SELECT (tenant_id, logo_key, info) ON storefronts TO encomendo_store_fn;
GRANT SELECT (workflow_id, workflow_version, key, position, phase) ON workflow_statuses TO encomendo_store_fn;
GRANT SELECT (id, tenant_id, published, archived_at, sourcing_mode) ON items TO encomendo_store_fn;
GRANT SELECT (id, tenant_id, catalog_item_id, choice_key) ON stock_items TO encomendo_store_fn;
GRANT SELECT (tenant_id, stock_item_id, quantity) ON stock_movements TO encomendo_store_fn;
GRANT SELECT (tenant_id, stock_item_id, quantity, state) ON stock_reservations TO encomendo_store_fn;
GRANT SELECT (tenant_id, order_item_id, started_on) ON order_item_progress TO encomendo_store_fn;
GRANT SELECT (id, tenant_id, whatsapp_phone) ON customers TO encomendo_store_fn;
GRANT INSERT (tenant_id, id, name, whatsapp_phone) ON customers TO encomendo_store_fn;
GRANT SELECT (id, tenant_id, number, origin, workflow_id, workflow_version, status_key, cancelled_at,
    delivery_date, handover, currency, subtotal_cents, freight_cents, discount_cents, deposit_percent,
    deposit_confirmed_cents, client_account_id, tracking_token_hash, created_at, xmin) ON orders TO encomendo_store_fn;
GRANT UPDATE (client_account_id) ON orders TO encomendo_store_fn;
GRANT SELECT (tenant_id, id, order_id, position, kit) ON order_lines TO encomendo_store_fn;
GRANT SELECT (tenant_id, id, order_id, line_id, position, snapshot, sourcing_mode, quantity, status)
    ON order_items TO encomendo_store_fn;
GRANT SELECT (tenant_id, order_id, kind, amount_cents, currency, voided_at) ON payments TO encomendo_store_fn;
-- The audit trigger runs as the caller, which inside a store function is
-- encomendo_store_fn (a new customer, a claim, an unlink).
GRANT INSERT (tenant_id, table_name, action, actor_user_id, old_row, new_row) ON audit_log TO encomendo_store_fn;

-- tracking_token_hash returns the SHA-256 of a tracking token as
-- shared.Secret.Reveal writes it (43 characters of unpadded base64url), or
-- null for any other spelling: re-encoding must give the token back, so a
-- token has exactly one spelling, as shared.ParseSecret requires. Pure; only
-- the store functions run it.
-- +goose StatementBegin
CREATE FUNCTION tracking_token_hash(p_token text) RETURNS bytea
    LANGUAGE plpgsql IMMUTABLE PARALLEL SAFE
    SET search_path = pg_catalog, pg_temp
    AS $$
DECLARE
    raw bytea;
BEGIN
    IF p_token IS NULL OR p_token !~ '^[A-Za-z0-9_-]{43}$' THEN
        RETURN NULL;
    END IF;
    raw := decode(translate(p_token, '-_', '+/') || '=', 'base64');
    IF octet_length(raw) <> 32 OR rtrim(translate(encode(raw, 'base64'), '+/', '-_'), '=') <> p_token THEN
        RETURN NULL;
    END IF;
    RETURN sha256(raw);
END
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION tracking_token_hash(text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION tracking_token_hash(text) TO encomendo_store_fn;

-- The store functions. Each is SECURITY DEFINER, owned by
-- encomendo_store_fn (so it reads only that role's column grants, under its
-- policies), has a fixed search_path, takes no tenant, and refuses to run
-- outside the scope it serves with 42501. Bad arguments are 22023.

-- store_tenant returns the store with slug exactly, and its state, or no
-- row. It runs before any store is known: in a scope with nothing set.
-- +goose StatementBegin
CREATE FUNCTION store_tenant(p_slug text) RETURNS TABLE (tenant_id uuid, status text)
    LANGUAGE plpgsql STABLE SECURITY DEFINER
    SET search_path = pg_catalog, public, pg_temp
    AS $$
BEGIN
    IF current_tenant_id() IS NOT NULL OR current_user_id() IS NOT NULL OR current_client_account_id() IS NOT NULL
        OR current_is_store() OR current_is_system() THEN
        RAISE EXCEPTION 'store_tenant runs only in an empty scope' USING ERRCODE = '42501';
    END IF;
    RETURN QUERY SELECT t.id, t.status FROM tenants t WHERE t.slug = p_slug;
END
$$;
-- +goose StatementEnd

-- store_customer returns the store's customer with this WhatsApp phone,
-- making one named p_name when there is none. An existing customer's name
-- is never changed (ADR 0033). Two first orders for one phone get one
-- customer: the insert waits for the other and does nothing, and the select
-- then finds it; the loop tries once more if a racing insert rolled back.
-- +goose StatementBegin
CREATE FUNCTION store_customer(p_phone text, p_name text) RETURNS uuid
    LANGUAGE plpgsql VOLATILE SECURITY DEFINER
    SET search_path = pg_catalog, public, pg_temp
    AS $$
DECLARE
    found_id uuid;
BEGIN
    IF NOT current_is_store() THEN
        RAISE EXCEPTION 'store_customer runs only in a store page scope' USING ERRCODE = '42501';
    END IF;
    IF p_phone IS NULL OR p_phone !~ '^55[1-9]{2}[0-9]{8,9}$' THEN
        RAISE EXCEPTION 'store_customer: bad phone' USING ERRCODE = '22023';
    END IF;
    IF p_name IS NULL OR char_length(p_name) NOT BETWEEN 1 AND 120 OR p_name <> btrim(p_name) THEN
        RAISE EXCEPTION 'store_customer: bad name' USING ERRCODE = '22023';
    END IF;
    FOR attempt IN 1..2 LOOP
        -- A UUIDv7, as the Go generator makes: 48 bits of Unix milliseconds,
        -- then random bits with the version set to 7.
        INSERT INTO customers (tenant_id, id, name, whatsapp_phone)
        VALUES (current_tenant_id(),
            encode(set_bit(set_bit(overlay(uuid_send(gen_random_uuid())
                placing substring(int8send(floor(extract(epoch FROM clock_timestamp()) * 1000)::bigint) FROM 3)
                FROM 1 FOR 6), 52, 1), 53, 1), 'hex')::uuid,
            p_name, p_phone)
        ON CONFLICT (tenant_id, whatsapp_phone) DO NOTHING
        RETURNING id INTO found_id;
        IF found_id IS NOT NULL THEN
            RETURN found_id;
        END IF;
        SELECT c.id INTO found_id FROM customers c
        WHERE c.tenant_id = current_tenant_id() AND c.whatsapp_phone = p_phone;
        IF found_id IS NOT NULL THEN
            RETURN found_id;
        END IF;
    END LOOP;
    RAISE EXCEPTION 'store_customer: no customer after two tries' USING ERRCODE = '40001';
END
$$;
-- +goose StatementEnd

-- store_stock_available says whether p_quantity (1 to 99) units of the stock
-- item (p_item, p_choice_key) are free now: on hand less active
-- reservations. False unless Estoque is on and the item is published,
-- unarchived and of origin Estoque. It never locks, and it never returns a
-- count (ADR 0033, Availability and capacity).
-- +goose StatementBegin
CREATE FUNCTION store_stock_available(p_item uuid, p_choice_key text, p_quantity int) RETURNS boolean
    LANGUAGE plpgsql STABLE SECURITY DEFINER
    SET search_path = pg_catalog, public, pg_temp
    AS $$
BEGIN
    IF NOT current_is_store() THEN
        RAISE EXCEPTION 'store_stock_available runs only in a store page scope' USING ERRCODE = '42501';
    END IF;
    IF p_item IS NULL OR p_choice_key IS NULL OR p_quantity IS NULL OR p_quantity NOT BETWEEN 1 AND 99 THEN
        RAISE EXCEPTION 'store_stock_available: bad arguments' USING ERRCODE = '22023';
    END IF;
    RETURN coalesce((
        SELECT (SELECT coalesce(sum(m.quantity), 0) FROM stock_movements m
                WHERE m.tenant_id = si.tenant_id AND m.stock_item_id = si.id)
             - (SELECT coalesce(sum(r.quantity), 0) FROM stock_reservations r
                WHERE r.tenant_id = si.tenant_id AND r.stock_item_id = si.id AND r.state = 'active')
             >= p_quantity
        FROM stock_items si
        JOIN items i ON i.tenant_id = si.tenant_id AND i.id = si.catalog_item_id
        JOIN tenant_settings ts ON ts.tenant_id = si.tenant_id
        WHERE si.tenant_id = current_tenant_id() AND si.catalog_item_id = p_item AND si.choice_key = p_choice_key
          AND ts.stock_enabled AND i.published AND i.archived_at IS NULL AND i.sourcing_mode = 'stock'), false);
END
$$;
-- +goose StatementEnd

-- store_started_units returns the units of in-house items whose production
-- started in [p_from, p_to), at most 7 days apart, as the staff capacity
-- plan counts them (adapter/postgres Orders.StartedUnits). The plan asks for
-- the current week, so p_from may lie at most 8 days back (a day of slack
-- for the store's time zone): the store page never reads a past week's
-- production.
-- +goose StatementBegin
CREATE FUNCTION store_started_units(p_from date, p_to date) RETURNS int
    LANGUAGE plpgsql STABLE SECURITY DEFINER
    SET search_path = pg_catalog, public, pg_temp
    AS $$
BEGIN
    IF NOT current_is_store() THEN
        RAISE EXCEPTION 'store_started_units runs only in a store page scope' USING ERRCODE = '42501';
    END IF;
    IF p_from IS NULL OR p_to IS NULL OR p_to - p_from NOT BETWEEN 0 AND 7 OR p_from < current_date - 8 THEN
        RAISE EXCEPTION 'store_started_units: bad range' USING ERRCODE = '22023';
    END IF;
    RETURN (SELECT coalesce(sum(i.quantity), 0)::int
        FROM order_item_progress p
        JOIN order_items i ON i.tenant_id = p.tenant_id AND i.id = p.order_item_id
        WHERE p.tenant_id = current_tenant_id() AND p.started_on >= p_from AND p.started_on < p_to);
END
$$;
-- +goose StatementEnd

-- store_order_by_token returns the id of the store's order with this plain
-- tracking token, or null: for a malformed token, and for another store's.
-- +goose StatementBegin
CREATE FUNCTION store_order_by_token(p_token text) RETURNS uuid
    LANGUAGE plpgsql STABLE SECURITY DEFINER
    SET search_path = pg_catalog, public, pg_temp
    AS $$
BEGIN
    IF NOT current_is_store() THEN
        RAISE EXCEPTION 'store_order_by_token runs only in a store page scope' USING ERRCODE = '42501';
    END IF;
    RETURN (SELECT o.id FROM orders o
        WHERE o.tenant_id = current_tenant_id() AND o.tracking_token_hash = tracking_token_hash(p_token));
END
$$;
-- +goose StatementEnd

-- store_claim_order links the store's order with this tracking token to
-- p_account, the account of a verified client token, when no account has it
-- (the first claim wins). It returns claimed, already_yours, other_account
-- or not_found, and changes nothing but the one column.
-- +goose StatementBegin
CREATE FUNCTION store_claim_order(p_token text, p_account uuid) RETURNS text
    LANGUAGE plpgsql VOLATILE SECURITY DEFINER
    SET search_path = pg_catalog, public, pg_temp
    AS $$
DECLARE
    order_id uuid;
    holder uuid;
BEGIN
    IF NOT current_is_store() THEN
        RAISE EXCEPTION 'store_claim_order runs only in a store page scope' USING ERRCODE = '42501';
    END IF;
    IF p_account IS NULL THEN
        RAISE EXCEPTION 'store_claim_order: no account' USING ERRCODE = '22023';
    END IF;
    SELECT o.id, o.client_account_id INTO order_id, holder FROM orders o
    WHERE o.tenant_id = current_tenant_id() AND o.tracking_token_hash = tracking_token_hash(p_token)
    FOR UPDATE;
    IF order_id IS NULL THEN
        RETURN 'not_found';
    END IF;
    IF holder IS NULL THEN
        UPDATE orders o SET client_account_id = p_account WHERE o.tenant_id = current_tenant_id() AND o.id = order_id;
        RETURN 'claimed';
    END IF;
    IF holder = p_account THEN
        RETURN 'already_yours';
    END IF;
    RETURN 'other_account';
END
$$;
-- +goose StatementEnd

-- staff_unlink_client takes the store's order p_order out of p_account and
-- returns true, or returns false when the order is not linked to that
-- account. It needs a staff scope; order:manage is the app's check.
-- +goose StatementBegin
CREATE FUNCTION staff_unlink_client(p_order uuid, p_account uuid) RETURNS boolean
    LANGUAGE plpgsql VOLATILE SECURITY DEFINER
    SET search_path = pg_catalog, public, pg_temp
    AS $$
BEGIN
    IF current_tenant_id() IS NULL OR current_user_id() IS NULL OR current_is_store() THEN
        RAISE EXCEPTION 'staff_unlink_client runs only in a staff scope' USING ERRCODE = '42501';
    END IF;
    IF p_order IS NULL OR p_account IS NULL THEN
        RAISE EXCEPTION 'staff_unlink_client: bad arguments' USING ERRCODE = '22023';
    END IF;
    UPDATE orders o SET client_account_id = NULL
    WHERE o.tenant_id = current_tenant_id() AND o.id = p_order AND o.client_account_id = p_account;
    RETURN FOUND;
END
$$;
-- +goose StatementEnd

-- written_by_this_transaction says whether a row whose xmin is p_xmin was
-- written by the current transaction, in any of its savepoints. Only the
-- store functions run it, on rows they can see.
--   - A row this transaction wrote is the only visible row whose xmin is
--     still in progress; a savepoint's row has the savepoint's xid, so the
--     32-bit xmin is widened to the xid8 nearest this transaction's own
--     (every unfrozen xid is within 2^31 of it, and this transaction's
--     savepoints come right after it).
--   - Frozen and special xids (below 3) are never this transaction's. A row
--     more than 2^31 transactions old that is not yet frozen would make
--     pg_xact_status raise: the caller fails closed.
-- +goose StatementBegin
CREATE FUNCTION written_by_this_transaction(p_xmin xid) RETURNS boolean
    LANGUAGE sql STABLE
    SET search_path = pg_catalog, pg_temp
    AS $$
SELECT p_xmin::text::bigint >= 3 AND coalesce((
    SELECT pg_xact_status((CASE
            WHEN x.candidate - x.own > 2147483648 THEN x.candidate - 4294967296
            WHEN x.own - x.candidate > 2147483648 THEN x.candidate + 4294967296
            ELSE x.candidate END)::text::xid8) = 'in progress'
    FROM (SELECT pg_current_xact_id()::text::bigint AS own) n,
        LATERAL (SELECT ((n.own >> 32) << 32) | p_xmin::text::bigint AS candidate, n.own) x), false)
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION written_by_this_transaction(xid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION written_by_this_transaction(xid) TO encomendo_store_fn;

-- store_order_is_new is the RLS helper of the store page's inserts: true
-- when p_order is a store order of the current store that this transaction
-- inserted, in any of its savepoints, and that no account has claimed yet.
-- False outside a store page scope. store_claim_order rewrites an old
-- order's row in a store scope, which gives it this transaction's xmin too:
-- a claimed order is never new, so a store order's lines, items and
-- "created" entry go in before a claim made at checkout.
-- +goose StatementBegin
CREATE FUNCTION store_order_is_new(p_order uuid) RETURNS boolean
    LANGUAGE sql STABLE SECURITY DEFINER
    SET search_path = pg_catalog, public, pg_temp
    AS $$
SELECT current_is_store() AND coalesce((
    SELECT written_by_this_transaction(o.xmin) FROM orders o
    WHERE o.tenant_id = current_tenant_id() AND o.id = p_order
      AND o.origin = 'store' AND o.client_account_id IS NULL), false)
$$;
-- +goose StatementEnd

-- store_order_claimed_now is the RLS helper of a claim's "client_linked"
-- entry: true when this transaction linked p_order, of the current store,
-- to an account (store_claim_order is the only way it can have). False
-- outside a store page scope.
-- +goose StatementBegin
CREATE FUNCTION store_order_claimed_now(p_order uuid) RETURNS boolean
    LANGUAGE sql STABLE SECURITY DEFINER
    SET search_path = pg_catalog, public, pg_temp
    AS $$
SELECT current_is_store() AND coalesce((
    SELECT written_by_this_transaction(o.xmin) FROM orders o
    WHERE o.tenant_id = current_tenant_id() AND o.id = p_order AND o.client_account_id IS NOT NULL), false)
$$;
-- +goose StatementEnd

-- store_first_deposit_status says whether p_key is the first status of
-- phase awaiting_deposit in that workflow version, where a store page order
-- starts (ADR 0033). The workflow tables are global.
-- +goose StatementBegin
CREATE FUNCTION store_first_deposit_status(p_workflow uuid, p_version int, p_key text) RETURNS boolean
    LANGUAGE sql STABLE SECURITY DEFINER
    SET search_path = pg_catalog, public, pg_temp
    AS $$
SELECT coalesce(p_key = (SELECT s.key FROM workflow_statuses s
    WHERE s.workflow_id = p_workflow AND s.workflow_version = p_version AND s.phase = 'awaiting_deposit'
    ORDER BY s.position LIMIT 1), false)
$$;
-- +goose StatementEnd

-- Grants first: once encomendo_store_fn owns them, encomendo_owner, which
-- does not inherit it, can no longer grant on them.
REVOKE ALL ON FUNCTION store_tenant(text), store_customer(text, text), store_stock_available(uuid, text, int),
    store_started_units(date, date), store_order_by_token(text), store_claim_order(text, uuid),
    staff_unlink_client(uuid, uuid), store_order_is_new(uuid), store_order_claimed_now(uuid),
    store_first_deposit_status(uuid, int, text)
    FROM PUBLIC;
GRANT EXECUTE ON FUNCTION store_tenant(text), store_customer(text, text), store_stock_available(uuid, text, int),
    store_started_units(date, date), store_order_by_token(text), store_claim_order(text, uuid),
    staff_unlink_client(uuid, uuid), store_order_is_new(uuid), store_order_claimed_now(uuid),
    store_first_deposit_status(uuid, int, text)
    TO encomendo_app;

-- The trigger of the client account column: only the two functions owned
-- by encomendo_store_fn may change it. Inside a SECURITY DEFINER function
-- current_user is the function's owner, so no other caller passes, the
-- app, the owner and a superuser included.
-- +goose StatementBegin
CREATE FUNCTION orders_client_account_guard() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path = pg_catalog, pg_temp
    AS $$
BEGIN
    IF NEW.client_account_id IS DISTINCT FROM OLD.client_account_id AND current_user <> 'encomendo_store_fn' THEN
        RAISE EXCEPTION 'client_account_id changes only through store_claim_order or staff_unlink_client'
            USING ERRCODE = '42501';
    END IF;
    RETURN NEW;
END
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION orders_client_account_guard() FROM PUBLIC;
CREATE TRIGGER orders_client_account_guard BEFORE UPDATE OF client_account_id ON orders
    FOR EACH ROW EXECUTE FUNCTION orders_client_account_guard();

-- The policies of the order tables, one per command (ADR 0033). The fence
-- below keeps the store scope from reading them; its inserts carry no
-- RETURNING, and foreign key checks need no SELECT policy.
DROP POLICY tenant_isolation ON orders;
DROP POLICY client_read ON orders;
CREATE POLICY tenant_read ON orders FOR SELECT
    USING (tenant_id = current_tenant_id());
CREATE POLICY tenant_insert ON orders FOR INSERT
    WITH CHECK (tenant_id = current_tenant_id() AND (current_user_id() IS NOT NULL
        OR (current_is_store() AND origin = 'store' AND created_by IS NULL AND client_account_id IS NULL
            AND release_date IS NULL AND released_by IS NULL AND deposit_confirmed_cents IS NULL
            AND freight_cents = 0 AND discount_cents = 0 AND cancelled_at IS NULL AND handed_over_at IS NULL
            AND NOT promise_changed_by_hand AND version = 1
            AND store_first_deposit_status(workflow_id, workflow_version, status_key)
            -- The client sends no terms: the store's workflow and defaults,
            -- and the number this transaction took from the counter.
            AND EXISTS (SELECT 1 FROM tenant_settings s WHERE s.tenant_id = orders.tenant_id
                AND s.status_workflow_id = orders.workflow_id AND s.status_workflow_version = orders.workflow_version
                AND s.deposit_percent = orders.deposit_percent AND s.assembly_days = orders.assembly_days
                AND s.safety_margin_days = orders.safety_margin_days)
            AND number = (SELECT c.last_number FROM order_counters c WHERE c.tenant_id = orders.tenant_id))));
CREATE POLICY staff_update ON orders FOR UPDATE
    USING (tenant_id = current_tenant_id() AND current_user_id() IS NOT NULL)
    WITH CHECK (tenant_id = current_tenant_id() AND current_user_id() IS NOT NULL);
CREATE POLICY staff_delete ON orders FOR DELETE
    USING (tenant_id = current_tenant_id() AND current_user_id() IS NOT NULL);

DROP POLICY tenant_isolation ON order_lines;
DROP POLICY client_read ON order_lines;
CREATE POLICY tenant_read ON order_lines FOR SELECT
    USING (tenant_id = current_tenant_id());
CREATE POLICY tenant_insert ON order_lines FOR INSERT
    WITH CHECK (tenant_id = current_tenant_id() AND (current_user_id() IS NOT NULL
        OR (current_is_store() AND store_order_is_new(order_id))));
CREATE POLICY staff_update ON order_lines FOR UPDATE
    USING (tenant_id = current_tenant_id() AND current_user_id() IS NOT NULL)
    WITH CHECK (tenant_id = current_tenant_id() AND current_user_id() IS NOT NULL);
CREATE POLICY staff_delete ON order_lines FOR DELETE
    USING (tenant_id = current_tenant_id() AND current_user_id() IS NOT NULL);

-- A store page item starts where any new item starts, with no check and no
-- arrival, so it never shows up in Compras or Receber itens.
DROP POLICY tenant_isolation ON order_items;
DROP POLICY client_read ON order_items;
CREATE POLICY tenant_read ON order_items FOR SELECT
    USING (tenant_id = current_tenant_id());
CREATE POLICY tenant_insert ON order_items FOR INSERT
    WITH CHECK (tenant_id = current_tenant_id() AND (current_user_id() IS NOT NULL
        OR (current_is_store() AND status IN ('to_buy', 'planned') AND check_result IS NULL AND arrived_on IS NULL
            AND store_order_is_new(order_id))));
CREATE POLICY staff_update ON order_items FOR UPDATE
    USING (tenant_id = current_tenant_id() AND current_user_id() IS NOT NULL)
    WITH CHECK (tenant_id = current_tenant_id() AND current_user_id() IS NOT NULL);
CREATE POLICY staff_delete ON order_items FOR DELETE
    USING (tenant_id = current_tenant_id() AND current_user_id() IS NOT NULL);

-- Payments are read by the store's scopes (the worker's check included)
-- and written by staff only.
DROP POLICY tenant_isolation ON payments;
DROP POLICY client_read ON payments;
CREATE POLICY tenant_read ON payments FOR SELECT
    USING (tenant_id = current_tenant_id());
CREATE POLICY staff_insert ON payments FOR INSERT
    WITH CHECK (tenant_id = current_tenant_id() AND current_user_id() IS NOT NULL);
CREATE POLICY staff_update ON payments FOR UPDATE
    USING (tenant_id = current_tenant_id() AND current_user_id() IS NOT NULL)
    WITH CHECK (tenant_id = current_tenant_id() AND current_user_id() IS NOT NULL);
CREATE POLICY staff_delete ON payments FOR DELETE
    USING (tenant_id = current_tenant_id() AND current_user_id() IS NOT NULL);

-- History: any other scope of the store writes as before; the store page
-- writes only its new order's "created" entry and the "client_linked" entry
-- of a claim it made, with no author.
DROP POLICY history_write ON order_status_history;
CREATE POLICY history_write ON order_status_history FOR INSERT
    WITH CHECK (tenant_id = current_tenant_id() AND (NOT current_is_store()
        OR (by_user IS NULL AND ((kind = 'client_linked' AND store_order_claimed_now(order_id))
            OR (kind = 'created' AND store_order_is_new(order_id))))));

-- Customers and their addresses are staff data (ADR 0033): the store page
-- finds its customer through store_customer only, and the worker reads
-- neither.
DROP POLICY tenant_isolation ON customers;
CREATE POLICY staff_only ON customers
    USING (tenant_id = current_tenant_id() AND current_user_id() IS NOT NULL)
    WITH CHECK (tenant_id = current_tenant_id() AND current_user_id() IS NOT NULL);
DROP POLICY tenant_isolation ON customer_addresses;
CREATE POLICY staff_only ON customer_addresses
    USING (tenant_id = current_tenant_id() AND current_user_id() IS NOT NULL)
    WITH CHECK (tenant_id = current_tenant_id() AND current_user_id() IS NOT NULL);

-- The policies of encomendo_store_fn, each for its command and bounded by
-- the current store or the client's own orders. The policies above apply
-- to it too (they name no role), and the fence does not.
--
-- The store picker's policy on tenants (0007) reads memberships, which a
-- policy's subquery may do only with the reader's own grant. It serves the
-- app alone, so it names the app, and encomendo_store_fn needs no grant on
-- memberships.
ALTER POLICY member_stores ON tenants TO encomendo_app;
CREATE POLICY store_fn_read ON tenants FOR SELECT TO encomendo_store_fn
    USING ((current_tenant_id() IS NULL AND current_user_id() IS NULL AND current_client_account_id() IS NULL
            AND NOT current_is_store() AND NOT current_is_system())
        OR (current_tenant_id() IS NULL AND current_client_account_id() IS NOT NULL AND EXISTS (
            SELECT 1 FROM orders o WHERE o.tenant_id = tenants.id AND o.client_account_id = current_client_account_id())));
CREATE POLICY store_fn_read ON storefronts FOR SELECT TO encomendo_store_fn
    USING (current_tenant_id() IS NULL AND current_client_account_id() IS NOT NULL AND EXISTS (
        SELECT 1 FROM orders o WHERE o.tenant_id = storefronts.tenant_id AND o.client_account_id = current_client_account_id()));
CREATE POLICY store_fn_read ON tenant_settings FOR SELECT TO encomendo_store_fn
    USING (tenant_id = current_tenant_id() AND current_is_store());
CREATE POLICY store_fn_read ON items FOR SELECT TO encomendo_store_fn
    USING (tenant_id = current_tenant_id() AND current_is_store());
CREATE POLICY store_fn_read ON stock_items FOR SELECT TO encomendo_store_fn
    USING (tenant_id = current_tenant_id() AND current_is_store());
CREATE POLICY store_fn_read ON stock_movements FOR SELECT TO encomendo_store_fn
    USING (tenant_id = current_tenant_id() AND current_is_store());
CREATE POLICY store_fn_read ON stock_reservations FOR SELECT TO encomendo_store_fn
    USING (tenant_id = current_tenant_id() AND current_is_store());
CREATE POLICY store_fn_read ON order_item_progress FOR SELECT TO encomendo_store_fn
    USING (tenant_id = current_tenant_id() AND current_is_store());
CREATE POLICY store_fn_read ON customers FOR SELECT TO encomendo_store_fn
    USING (tenant_id = current_tenant_id() AND current_is_store());
CREATE POLICY store_fn_insert ON customers FOR INSERT TO encomendo_store_fn
    WITH CHECK (tenant_id = current_tenant_id() AND current_is_store());
CREATE POLICY store_fn_read ON orders FOR SELECT TO encomendo_store_fn
    USING ((tenant_id = current_tenant_id() AND current_is_store())
        OR (current_tenant_id() IS NULL AND client_account_id IS NOT NULL
            AND client_account_id = current_client_account_id()));
-- The claim (store scope) and the unlink (staff scope), the one column the
-- role may update.
CREATE POLICY store_fn_link ON orders FOR UPDATE TO encomendo_store_fn
    USING (tenant_id = current_tenant_id())
    WITH CHECK (tenant_id = current_tenant_id());
CREATE POLICY store_fn_read ON order_lines FOR SELECT TO encomendo_store_fn
    USING ((tenant_id = current_tenant_id() AND current_is_store())
        OR (current_tenant_id() IS NULL AND current_client_account_id() IS NOT NULL AND EXISTS (
            SELECT 1 FROM orders o WHERE o.tenant_id = order_lines.tenant_id AND o.id = order_lines.order_id
              AND o.client_account_id = current_client_account_id())));
CREATE POLICY store_fn_read ON order_items FOR SELECT TO encomendo_store_fn
    USING ((tenant_id = current_tenant_id() AND current_is_store())
        OR (current_tenant_id() IS NULL AND current_client_account_id() IS NOT NULL AND EXISTS (
            SELECT 1 FROM orders o WHERE o.tenant_id = order_items.tenant_id AND o.id = order_items.order_id
              AND o.client_account_id = current_client_account_id())));
CREATE POLICY store_fn_read ON payments FOR SELECT TO encomendo_store_fn
    USING ((tenant_id = current_tenant_id() AND current_is_store())
        OR (current_tenant_id() IS NULL AND current_client_account_id() IS NOT NULL AND EXISTS (
            SELECT 1 FROM orders o WHERE o.tenant_id = payments.tenant_id AND o.id = payments.order_id
              AND o.client_account_id = current_client_account_id())));

-- The client views (ADR 0033, Client reads). Owned by encomendo_store_fn and
-- not security_invoker, so they read the order tables with that role's
-- column grants and policies; security_barrier, so no caller's condition
-- runs before their own filter. Each filters its rows itself: the store's
-- orders in a store page scope, the account's own in a client scope, none
-- in any other. They carry no expected date, check, raw item status,
-- address, contact, customer, tracking hash, payment author or void
-- reason, safety margin or assembly days.
CREATE VIEW client_orders WITH (security_barrier = true) AS
SELECT o.id, o.tenant_id, o.number, o.origin, o.workflow_id, o.workflow_version, o.status_key,
       o.cancelled_at IS NOT NULL AS cancelled, o.delivery_date, o.handover, o.currency,
       o.subtotal_cents, o.freight_cents, o.discount_cents, o.deposit_percent, o.deposit_confirmed_cents,
       o.client_account_id IS NOT NULL AS linked, o.created_at,
       t.name AS store_name, t.slug AS store_slug, s.logo_key AS store_logo_key,
       s.info ->> 'pickupAddress' AS store_pickup_address
FROM orders o
JOIN tenants t ON t.id = o.tenant_id
LEFT JOIN storefronts s ON s.tenant_id = o.tenant_id
WHERE (current_is_store() AND o.tenant_id = current_tenant_id())
   OR (current_tenant_id() IS NULL AND current_client_account_id() IS NOT NULL
       AND o.client_account_id = current_client_account_id());

-- client_state is domain/order ClientStateOf, in SQL: no word before the
-- order is released or once it is cancelled; then ready, reserved, in
-- production, or waiting. TestClientOrderItems_MatchesClientStateOf keeps
-- the two equal.
CREATE VIEW client_order_items WITH (security_barrier = true) AS
SELECT i.id, i.tenant_id, i.order_id, i.line_id, l.position AS line_position, l.kit ->> 'name' AS kit_name,
       i.position, i.snapshot ->> 'name' AS name, i.quantity,
       (SELECT coalesce(jsonb_agg(jsonb_build_object('name', e.c ->> 'name', 'label', e.c ->> 'label') ORDER BY e.n),
            '[]'::jsonb)
        FROM jsonb_array_elements(coalesce(i.snapshot -> 'options', '[]'::jsonb)) WITH ORDINALITY AS e (c, n)) AS options,
       CASE WHEN o.cancelled_at IS NOT NULL OR ws.phase IN ('draft', 'awaiting_deposit') THEN NULL
            WHEN i.status IN ('received', 'ready', 'installed') THEN 'ready'
            WHEN i.status = 'reserved' THEN 'reserved'
            WHEN i.status IN ('planned', 'in_production') THEN 'in_production'
            WHEN i.sourcing_mode = 'in_house' THEN 'in_production'
            ELSE 'waiting' END AS client_state
FROM order_items i
JOIN orders o ON o.tenant_id = i.tenant_id AND o.id = i.order_id
JOIN order_lines l ON l.tenant_id = i.tenant_id AND l.id = i.line_id
JOIN workflow_statuses ws ON ws.workflow_id = o.workflow_id AND ws.workflow_version = o.workflow_version
    AND ws.key = o.status_key
WHERE (current_is_store() AND o.tenant_id = current_tenant_id())
   OR (current_tenant_id() IS NULL AND current_client_account_id() IS NOT NULL
       AND o.client_account_id = current_client_account_id());

-- What was paid, by kind: voided payments do not count.
CREATE VIEW client_order_payments WITH (security_barrier = true) AS
SELECT p.tenant_id, p.order_id, p.kind, p.currency, sum(p.amount_cents)::bigint AS amount_cents
FROM payments p
JOIN orders o ON o.tenant_id = p.tenant_id AND o.id = p.order_id
WHERE p.voided_at IS NULL
  AND ((current_is_store() AND o.tenant_id = current_tenant_id())
    OR (current_tenant_id() IS NULL AND current_client_account_id() IS NOT NULL
        AND o.client_account_id = current_client_account_id()))
GROUP BY p.tenant_id, p.order_id, p.kind, p.currency;

GRANT SELECT ON client_orders, client_order_items, client_order_payments TO encomendo_app;

-- Hand the functions and views to encomendo_store_fn. ALTER … OWNER needs the
-- new owner to hold CREATE on the schema, for that statement only.
GRANT CREATE ON SCHEMA public TO encomendo_store_fn;
ALTER FUNCTION store_tenant(text) OWNER TO encomendo_store_fn;
ALTER FUNCTION store_customer(text, text) OWNER TO encomendo_store_fn;
ALTER FUNCTION store_stock_available(uuid, text, int) OWNER TO encomendo_store_fn;
ALTER FUNCTION store_started_units(date, date) OWNER TO encomendo_store_fn;
ALTER FUNCTION store_order_by_token(text) OWNER TO encomendo_store_fn;
ALTER FUNCTION store_claim_order(text, uuid) OWNER TO encomendo_store_fn;
ALTER FUNCTION staff_unlink_client(uuid, uuid) OWNER TO encomendo_store_fn;
ALTER FUNCTION store_order_is_new(uuid) OWNER TO encomendo_store_fn;
ALTER FUNCTION store_order_claimed_now(uuid) OWNER TO encomendo_store_fn;
ALTER FUNCTION store_first_deposit_status(uuid, int, text) OWNER TO encomendo_store_fn;
ALTER VIEW client_orders OWNER TO encomendo_store_fn;
ALTER VIEW client_order_items OWNER TO encomendo_store_fn;
ALTER VIEW client_order_payments OWNER TO encomendo_store_fn;
REVOKE CREATE ON SCHEMA public FROM encomendo_store_fn;

-- The fence (ADR 0033), generated from this one allow-list, so the SQL and
-- TestStoreScope_FenceAllowList (which holds the same list) cannot drift.
-- For each table with RLS, the store page scope may do only what its entry
-- says, r(ead) i(nsert) u(pdate) d(elete), within its other policies; a
-- table not listed gets nothing. The global templates and status workflow
-- tables have no RLS: the store page reads them, and no scope may write
-- them (grants). audit_log takes the audit rows of the store page's own
-- order insert (narrowed below); idempotency_keys loses only expired keys.
-- +goose StatementBegin
DO $$
DECLARE
    allowed CONSTANT jsonb := '{
        "tenants": "r", "tenant_settings": "r", "storefronts": "r",
        "categories": "r", "attributes": "r", "attribute_values": "r", "items": "r",
        "item_attribute_values": "r", "customization_options": "r", "kits": "r", "kit_items": "r",
        "kit_item_alternatives": "r", "kit_attribute_values": "r", "photos": "r",
        "orders": "i", "order_lines": "i", "order_items": "i", "order_status_history": "i",
        "outbox_events": "i", "audit_log": "i",
        "order_counters": "riu", "idempotency_keys": "rid"
    }';
    commands CONSTANT text[] := ARRAY['select', 'insert', 'update', 'delete'];
    letters CONSTANT text[] := ARRAY['r', 'i', 'u', 'd'];
    tbl text;
    ops text;
    k int;
BEGIN
    FOR tbl IN SELECT jsonb_object_keys(allowed) LOOP
        IF NOT EXISTS (SELECT 1 FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
                WHERE n.nspname = 'public' AND c.relkind = 'r' AND c.relname = tbl AND c.relrowsecurity) THEN
            RAISE EXCEPTION 'fence allow-list names % , which is not a table with RLS', tbl;
        END IF;
    END LOOP;
    FOR tbl IN SELECT c.relname FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
            WHERE n.nspname = 'public' AND c.relkind = 'r' AND c.relrowsecurity ORDER BY c.relname LOOP
        ops := coalesce(allowed ->> tbl, '');
        IF ops = '' THEN
            EXECUTE format('CREATE POLICY not_store ON %I AS RESTRICTIVE FOR ALL TO encomendo_app
                USING (NOT current_is_store()) WITH CHECK (NOT current_is_store())', tbl);
            CONTINUE;
        END IF;
        FOR k IN 1..4 LOOP
            CONTINUE WHEN strpos(ops, letters[k]) > 0;
            EXECUTE format('CREATE POLICY %I ON %I AS RESTRICTIVE FOR %s TO encomendo_app %s',
                'not_store_' || commands[k], tbl, commands[k],
                CASE commands[k]
                    WHEN 'insert' THEN 'WITH CHECK (NOT current_is_store())'
                    WHEN 'update' THEN 'USING (NOT current_is_store()) WITH CHECK (NOT current_is_store())'
                    ELSE 'USING (NOT current_is_store())' END);
        END LOOP;
    END LOOP;
END
$$;
-- +goose StatementEnd

-- The store page writes only the audit rows of its own new order: the audit
-- trigger runs as the caller, so the order insert needs audit_log, but a
-- store scope must not forge any other entry in a log staff trust.
-- CASE, not OR: the casts must never run outside a store scope, where any
-- table's row is audited.
CREATE POLICY store_own_order ON audit_log AS RESTRICTIVE FOR INSERT TO encomendo_app
    WITH CHECK (CASE WHEN NOT current_is_store() THEN true
        ELSE action = 'insert' AND old_row IS NULL AND actor_user_id IS NULL
            AND table_name IN ('orders', 'order_lines', 'order_items')
            AND store_order_is_new(CASE WHEN table_name = 'orders' THEN (new_row ->> 'id')::uuid
                ELSE (new_row ->> 'order_id')::uuid END) END);
-- A recall replaces an expired key (0014); a live one stays.
CREATE POLICY store_expired_only ON idempotency_keys AS RESTRICTIVE FOR DELETE TO encomendo_app
    USING (NOT current_is_store() OR expires_at <= now());

-- The store page publishes only the creation of its own new order (or of
-- one it claimed in this transaction, at checkout): no other event, so it
-- can forge none for the worker to relay.
CREATE POLICY store_order_created ON outbox_events AS RESTRICTIVE FOR INSERT TO encomendo_app
    WITH CHECK (CASE WHEN NOT current_is_store() THEN true
        ELSE name = 'order.created' AND (store_order_is_new((payload ->> 'order')::uuid)
            OR store_order_claimed_now((payload ->> 'order')::uuid)) END);

-- The store page takes the next order number and nothing else: it makes the
-- counter at 0 and moves it by one, as Orders.NextNumber does, so it can
-- never rewind or overflow a store's numbers.
-- +goose StatementBegin
CREATE FUNCTION order_counters_store_step() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path = pg_catalog, public, pg_temp
    AS $$
BEGIN
    IF current_is_store() AND ((TG_OP = 'INSERT' AND NEW.last_number <> 0)
        OR (TG_OP = 'UPDATE' AND (NEW.last_number <> OLD.last_number + 1 OR NEW.tenant_id <> OLD.tenant_id))) THEN
        RAISE EXCEPTION 'the store page only takes the next order number' USING ERRCODE = '42501';
    END IF;
    RETURN NEW;
END
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION order_counters_store_step() FROM PUBLIC;
CREATE TRIGGER order_counters_store_step BEFORE INSERT OR UPDATE ON order_counters
    FOR EACH ROW EXECUTE FUNCTION order_counters_store_step();

-- +goose Down
DROP TRIGGER order_counters_store_step ON order_counters;
DROP FUNCTION order_counters_store_step();
DROP POLICY store_order_created ON outbox_events;
DROP POLICY store_expired_only ON idempotency_keys;
DROP POLICY store_own_order ON audit_log;
-- +goose StatementBegin
DO $$
DECLARE
    p record;
BEGIN
    FOR p IN SELECT tablename, policyname FROM pg_policies WHERE schemaname = 'public'
            AND policyname IN ('not_store', 'not_store_select', 'not_store_insert', 'not_store_update', 'not_store_delete') LOOP
        EXECUTE format('DROP POLICY %I ON %I', p.policyname, p.tablename);
    END LOOP;
END
$$;
-- +goose StatementEnd

DROP POLICY store_fn_read ON payments;
DROP POLICY store_fn_read ON order_items;
DROP POLICY store_fn_read ON order_lines;
DROP POLICY store_fn_link ON orders;
DROP POLICY store_fn_read ON orders;
DROP POLICY store_fn_insert ON customers;
DROP POLICY store_fn_read ON customers;
DROP POLICY store_fn_read ON order_item_progress;
DROP POLICY store_fn_read ON stock_reservations;
DROP POLICY store_fn_read ON stock_movements;
DROP POLICY store_fn_read ON stock_items;
DROP POLICY store_fn_read ON items;
DROP POLICY store_fn_read ON tenant_settings;
DROP POLICY store_fn_read ON storefronts;
DROP POLICY store_fn_read ON tenants;
ALTER POLICY member_stores ON tenants TO public;

DROP POLICY staff_only ON customer_addresses;
CREATE POLICY tenant_isolation ON customer_addresses
    USING (tenant_id = current_tenant_id())
    WITH CHECK (tenant_id = current_tenant_id());
DROP POLICY staff_only ON customers;
CREATE POLICY tenant_isolation ON customers
    USING (tenant_id = current_tenant_id())
    WITH CHECK (tenant_id = current_tenant_id());

DROP POLICY history_write ON order_status_history;
CREATE POLICY history_write ON order_status_history FOR INSERT
    WITH CHECK (tenant_id = current_tenant_id());

DROP POLICY staff_delete ON payments;
DROP POLICY staff_update ON payments;
DROP POLICY staff_insert ON payments;
DROP POLICY tenant_read ON payments;
CREATE POLICY tenant_isolation ON payments
    USING (tenant_id = current_tenant_id())
    WITH CHECK (tenant_id = current_tenant_id());
CREATE POLICY client_read ON payments FOR SELECT
    USING (current_tenant_id() IS NULL AND EXISTS (SELECT 1 FROM orders o
        WHERE o.tenant_id = payments.tenant_id AND o.id = payments.order_id
          AND o.client_account_id IS NOT NULL AND o.client_account_id = current_client_account_id()));

DROP POLICY staff_delete ON order_items;
DROP POLICY staff_update ON order_items;
DROP POLICY tenant_insert ON order_items;
DROP POLICY tenant_read ON order_items;
CREATE POLICY tenant_isolation ON order_items
    USING (tenant_id = current_tenant_id())
    WITH CHECK (tenant_id = current_tenant_id());
CREATE POLICY client_read ON order_items FOR SELECT
    USING (current_tenant_id() IS NULL AND EXISTS (SELECT 1 FROM orders o
        WHERE o.tenant_id = order_items.tenant_id AND o.id = order_items.order_id
          AND o.client_account_id IS NOT NULL AND o.client_account_id = current_client_account_id()));

DROP POLICY staff_delete ON order_lines;
DROP POLICY staff_update ON order_lines;
DROP POLICY tenant_insert ON order_lines;
DROP POLICY tenant_read ON order_lines;
CREATE POLICY tenant_isolation ON order_lines
    USING (tenant_id = current_tenant_id())
    WITH CHECK (tenant_id = current_tenant_id());
CREATE POLICY client_read ON order_lines FOR SELECT
    USING (current_tenant_id() IS NULL AND EXISTS (SELECT 1 FROM orders o
        WHERE o.tenant_id = order_lines.tenant_id AND o.id = order_lines.order_id
          AND o.client_account_id IS NOT NULL AND o.client_account_id = current_client_account_id()));

DROP POLICY staff_delete ON orders;
DROP POLICY staff_update ON orders;
DROP POLICY tenant_insert ON orders;
DROP POLICY tenant_read ON orders;
CREATE POLICY tenant_isolation ON orders
    USING (tenant_id = current_tenant_id())
    WITH CHECK (tenant_id = current_tenant_id());
CREATE POLICY client_read ON orders FOR SELECT
    USING (current_tenant_id() IS NULL AND client_account_id IS NOT NULL
        AND client_account_id = current_client_account_id());

DROP TRIGGER orders_client_account_guard ON orders;
DROP FUNCTION orders_client_account_guard();

-- encomendo_owner does not inherit encomendo_store_fn, so it drops that
-- role's views and functions as that role.
SET LOCAL ROLE encomendo_store_fn;
DROP VIEW client_order_payments;
DROP VIEW client_order_items;
DROP VIEW client_orders;
DROP FUNCTION store_first_deposit_status(uuid, int, text);
DROP FUNCTION store_order_claimed_now(uuid);
DROP FUNCTION store_order_is_new(uuid);
DROP FUNCTION staff_unlink_client(uuid, uuid);
DROP FUNCTION store_claim_order(text, uuid);
DROP FUNCTION store_order_by_token(text);
DROP FUNCTION store_started_units(date, date);
DROP FUNCTION store_stock_available(uuid, text, int);
DROP FUNCTION store_customer(text, text);
DROP FUNCTION store_tenant(text);
RESET ROLE;
DROP FUNCTION written_by_this_transaction(xid);
DROP FUNCTION tracking_token_hash(text);

REVOKE ALL ON tenants, tenant_settings, storefronts, workflow_statuses, items, stock_items, stock_movements,
    stock_reservations, order_item_progress, customers, orders, order_lines, order_items, payments, audit_log
    FROM encomendo_store_fn;
REVOKE EXECUTE ON FUNCTION current_tenant_id(), current_user_id(), current_client_account_id(),
    current_is_system(), current_is_store() FROM encomendo_store_fn;
REVOKE USAGE ON SCHEMA public FROM encomendo_store_fn;

-- +goose StatementBegin
DO $$
DECLARE
    t text;
BEGIN
    FOREACH t IN ARRAY ARRAY['users', 'client_accounts', 'client_identities', 'client_login_codes',
        'client_login_attempts', 'password_reset_codes', 'refresh_families', 'refresh_tokens'] LOOP
        EXECUTE format('DROP POLICY everyone ON %I', t);
        EXECUTE format('ALTER TABLE %I NO FORCE ROW LEVEL SECURITY', t);
        EXECUTE format('ALTER TABLE %I DISABLE ROW LEVEL SECURITY', t);
    END LOOP;
END
$$;
-- +goose StatementEnd

DROP TABLE client_login_attempts;
ALTER TABLE client_login_codes DROP CONSTRAINT client_login_codes_attempts_check;
ALTER TABLE client_login_codes ADD CONSTRAINT client_login_codes_attempts_check CHECK (attempts >= 0);

ALTER TABLE order_status_history NO FORCE ROW LEVEL SECURITY;
DELETE FROM order_status_history WHERE kind IN ('client_linked', 'client_unlinked');
ALTER TABLE order_status_history FORCE ROW LEVEL SECURITY;
ALTER TABLE order_status_history DROP CONSTRAINT order_status_history_kind_check;
ALTER TABLE order_status_history ADD CONSTRAINT order_status_history_kind_check
    CHECK (kind IN ('created', 'status', 'item', 'backup_supplier', 'payment', 'payment_voided', 'released',
        'date', 'changed', 'tracking_link', 'cancelled', 'promised_date', 'stock_reserved', 'out_of_stock',
        'stock_defect', 'production_stage', 'alert'));

ALTER TABLE orders
    DROP CONSTRAINT orders_store_creator,
    DROP CONSTRAINT orders_store_contact,
    DROP COLUMN placed_contact,
    DROP COLUMN origin;

ALTER TABLE tenants DROP CONSTRAINT tenants_slug_check;
ALTER TABLE tenants ADD CONSTRAINT tenants_slug_check
    CHECK (char_length(slug) BETWEEN 3 AND 40
       AND slug ~ '^[a-z0-9]+(-[a-z0-9]+)*$'
       AND slug NOT IN ('www', 'api', 'admin', 'app', 'conta', 'mail', 'static'));

DROP FUNCTION current_is_store();
