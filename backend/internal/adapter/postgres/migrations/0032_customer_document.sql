-- 0032: the client's CPF or CNPJ (ADR 0042).
--
-- A customer keeps one document and every new order keeps its own copy, the
-- one its label and payments use. Each is stored sealed, never in the clear
-- and never masked (a mask shows six of a CPF's nine base digits):
--   - document_kind: cpf or cnpj;
--   - document_ciphertext: AES-GCM by the server (adapter/secretbox, key ring
--     PERSONAL_DATA_KEYS), bound to the row type, the store and the row id, so
--     it opens on no other row; the database never sees the document itself;
--   - document_key_id: the key that sealed it;
--   - document_set_at (customers only): when the document was given or last
--     changed. The repository writes it, and re-seals, only when the value
--     changes, so Atividade reads "CPF ou CNPJ informado / alterado" from it
--     without any value. An order's document is written once, with the order.
-- All are set or all null: rows saved before ADR 0042 have none. audit_row
-- drops *_hash, *_ciphertext and *_key_id columns (0029, 0030), so the sealed
-- bytes and the key id never reach audit_log.
--
-- The store page finds its customer by phone alone (store_customer, 0021), so
-- an anonymous visitor could type anyone's phone. store_customer_document
-- therefore gives the customer the typed document only when this very
-- transaction created the customer (checked twice: the function by
-- created_at = now(), the policy by the row's xmin); for any other customer
-- it answers the stored document sealed,
-- for the server to compare. The order always keeps the typed one, and
-- document_differs marks one that is not the customer's (none counts as not
-- the customer's). Nothing a store page answers carries either.

-- +goose Up

ALTER TABLE customers
    ADD COLUMN document_kind       text        CHECK (document_kind IN ('cpf', 'cnpj')),
    ADD COLUMN document_ciphertext bytea       CHECK (octet_length(document_ciphertext) BETWEEN 28 AND 256),
    ADD COLUMN document_key_id     text        CHECK (document_key_id ~ '^[A-Za-z0-9._-]{1,64}$'),
    ADD COLUMN document_set_at     timestamptz,
    ADD CONSTRAINT customers_document_whole
        CHECK (num_nulls(document_kind, document_ciphertext, document_key_id, document_set_at) IN (0, 4));

ALTER TABLE orders
    ADD COLUMN document_kind       text    CHECK (document_kind IN ('cpf', 'cnpj')),
    ADD COLUMN document_ciphertext bytea   CHECK (octet_length(document_ciphertext) BETWEEN 28 AND 256),
    ADD COLUMN document_key_id     text    CHECK (document_key_id ~ '^[A-Za-z0-9._-]{1,64}$'),
    ADD COLUMN document_differs    boolean NOT NULL DEFAULT false,
    ADD CONSTRAINT orders_document_whole
        CHECK (num_nulls(document_kind, document_ciphertext, document_key_id) IN (0, 3)),
    -- Only a store page order compares, and only one with a document.
    ADD CONSTRAINT orders_document_differs
        CHECK (NOT document_differs OR (document_kind IS NOT NULL AND origin = 'store'));

GRANT INSERT (document_kind, document_ciphertext, document_key_id, document_set_at),
      UPDATE (document_kind, document_ciphertext, document_key_id, document_set_at)
    ON customers TO encomendo_app;
-- Written with the order, never changed: no UPDATE.
GRANT INSERT (document_kind, document_ciphertext, document_key_id, document_differs)
    ON orders TO encomendo_app;

-- store_customer_document gives the store page order's customer the document
-- it typed, sealed by the server, only when this transaction created that
-- customer (store_customer, just before) and it has none, and answers
-- filled = true. Any other customer keeps what it has, with or without a
-- document: the answer is filled = false with the stored kind and sealed
-- bytes (null for none), which only the server can open, to tell whether the
-- order's document is the customer's. It runs only in a store page scope, on
-- a customer of the scope's own store.
-- +goose StatementBegin
CREATE FUNCTION store_customer_document(p_customer uuid, p_kind text, p_ciphertext bytea, p_key_id text)
    RETURNS TABLE (filled boolean, stored_kind text, stored_ciphertext bytea, stored_key_id text)
    LANGUAGE plpgsql VOLATILE SECURITY DEFINER
    SET search_path = pg_catalog, public, pg_temp
    AS $$
DECLARE
    done uuid;
BEGIN
    IF NOT current_is_store() THEN
        RAISE EXCEPTION 'store_customer_document runs only in a store page scope' USING ERRCODE = '42501';
    END IF;
    IF p_customer IS NULL OR p_kind IS NULL OR p_ciphertext IS NULL OR p_key_id IS NULL THEN
        RAISE EXCEPTION 'store_customer_document: missing argument' USING ERRCODE = '22023';
    END IF;
    UPDATE customers c
    SET document_kind = p_kind, document_ciphertext = p_ciphertext, document_key_id = p_key_id,
        document_set_at = now(), version = c.version + 1, updated_at = now()
    -- Made in this transaction: its created_at, the column's default now(),
    -- is this transaction's start. The policy below checks the same with the
    -- row's xmin, which the function cannot read through column grants.
    WHERE c.tenant_id = current_tenant_id() AND c.id = p_customer AND c.document_kind IS NULL
      AND c.created_at = now()
    RETURNING c.id INTO done;
    IF done IS NOT NULL THEN
        RETURN QUERY SELECT true, NULL::text, NULL::bytea, NULL::text;
        RETURN;
    END IF;
    RETURN QUERY
    SELECT false, c.document_kind, c.document_ciphertext, c.document_key_id
    FROM customers c
    WHERE c.tenant_id = current_tenant_id() AND c.id = p_customer;
    IF NOT FOUND THEN
        RAISE EXCEPTION 'store_customer_document: no such customer' USING ERRCODE = 'P0002';
    END IF;
END
$$;
-- +goose StatementEnd

GRANT SELECT (document_kind, document_ciphertext, document_key_id, version, created_at) ON customers TO encomendo_store_fn;
GRANT UPDATE (document_kind, document_ciphertext, document_key_id, document_set_at, version, updated_at)
    ON customers TO encomendo_store_fn;
-- The function's own write, in the store page scope only, and only on a
-- customer this transaction created that has no document yet: even a bug in
-- the function cannot give an existing customer a document (ADR 0042).
CREATE POLICY store_fn_fill_document ON customers FOR UPDATE TO encomendo_store_fn
    USING (tenant_id = current_tenant_id() AND current_is_store() AND document_kind IS NULL
        AND xmin = pg_current_xact_id()::xid)
    WITH CHECK (tenant_id = current_tenant_id() AND current_is_store());
-- Privileges first: once encomendo_store_fn owns it, a REVOKE by the
-- migration's role changes nothing.
REVOKE ALL ON FUNCTION store_customer_document(uuid, text, bytea, text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION store_customer_document(uuid, text, bytea, text) TO encomendo_app;
GRANT CREATE ON SCHEMA public TO encomendo_store_fn;
ALTER FUNCTION store_customer_document(uuid, text, bytea, text) OWNER TO encomendo_store_fn;
REVOKE CREATE ON SCHEMA public FROM encomendo_store_fn;

-- store_order_document returns the store's order with this plain tracking
-- token and its document, sealed, when it has one: the payment step's "Usar
-- o CPF/CNPJ informado no pedido" (ADR 0042). No row for a malformed token,
-- another store's order, or an order without a document. Only the server
-- can open the document (PERSONAL_DATA_KEYS), and no answer carries it: the
-- tracking page learns only that there is one.
-- +goose StatementBegin
CREATE FUNCTION store_order_document(p_token text)
    RETURNS TABLE (order_id uuid, document_kind text, document_ciphertext bytea, document_key_id text)
    LANGUAGE plpgsql STABLE SECURITY DEFINER
    SET search_path = pg_catalog, public, pg_temp
    AS $$
BEGIN
    IF NOT current_is_store() THEN
        RAISE EXCEPTION 'store_order_document runs only in a store page scope' USING ERRCODE = '42501';
    END IF;
    RETURN QUERY SELECT o.id, o.document_kind, o.document_ciphertext, o.document_key_id FROM orders o
        WHERE o.tenant_id = current_tenant_id() AND o.tracking_token_hash = tracking_token_hash(p_token)
          AND o.document_kind IS NOT NULL;
END
$$;
-- +goose StatementEnd

GRANT SELECT (document_kind, document_ciphertext, document_key_id) ON orders TO encomendo_store_fn;
-- Privileges first: once encomendo_store_fn owns it, a REVOKE by the
-- migration's role changes nothing.
REVOKE ALL ON FUNCTION store_order_document(text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION store_order_document(text) TO encomendo_app;
GRANT CREATE ON SCHEMA public TO encomendo_store_fn;
ALTER FUNCTION store_order_document(text) OWNER TO encomendo_store_fn;
REVOKE CREATE ON SCHEMA public FROM encomendo_store_fn;

-- +goose Down

DROP FUNCTION store_order_document(text);
REVOKE SELECT (document_kind, document_ciphertext, document_key_id) ON orders FROM encomendo_store_fn;
DROP FUNCTION store_customer_document(uuid, text, bytea, text);
DROP POLICY store_fn_fill_document ON customers;
REVOKE UPDATE (document_kind, document_ciphertext, document_key_id, document_set_at, version, updated_at)
    ON customers FROM encomendo_store_fn;
REVOKE SELECT (document_kind, document_ciphertext, document_key_id, version, created_at) ON customers FROM encomendo_store_fn;
-- The column privileges go with the columns.
ALTER TABLE orders
    DROP CONSTRAINT orders_document_differs,
    DROP CONSTRAINT orders_document_whole,
    DROP COLUMN document_differs,
    DROP COLUMN document_key_id,
    DROP COLUMN document_ciphertext,
    DROP COLUMN document_kind;
ALTER TABLE customers
    DROP CONSTRAINT customers_document_whole,
    DROP COLUMN document_set_at,
    DROP COLUMN document_key_id,
    DROP COLUMN document_ciphertext,
    DROP COLUMN document_kind;
