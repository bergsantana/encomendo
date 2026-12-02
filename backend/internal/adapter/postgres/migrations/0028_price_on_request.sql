-- "Preço sob consulta" for items and kits (ADR 0037, section 8).
--
-- An item or kit on request has no price: price_cents is null exactly when
-- price_on_request is true. Every existing row has a price, so the default
-- false keeps the check true and nothing is backfilled. The old range check
-- (1 to 100000000000) stays and passes on null.
--
-- Such an item is never sold: the catalog refuses it in kits and swap
-- alternatives, and orders refuse it in their lines. Those rules live in the
-- domain and app layers; order_items keep their own price snapshot (0013),
-- so no past order changes.
--
-- RLS: the policies of 0008 cover the whole row. Grants: encomendo_app gets
-- UPDATE on the new column, as on price_cents.

-- +goose Up
ALTER TABLE items
    ADD COLUMN price_on_request boolean NOT NULL DEFAULT false,
    ALTER COLUMN price_cents DROP NOT NULL,
    ADD CONSTRAINT items_price_on_request CHECK ((price_cents IS NULL) = price_on_request);
ALTER TABLE kits
    ADD COLUMN price_on_request boolean NOT NULL DEFAULT false,
    ALTER COLUMN price_cents DROP NOT NULL,
    ADD CONSTRAINT kits_price_on_request CHECK ((price_cents IS NULL) = price_on_request);

GRANT UPDATE (price_on_request) ON items TO encomendo_app;
GRANT UPDATE (price_on_request) ON kits TO encomendo_app;

-- +goose Down
-- A row on request has no price to fall back to: the down migration refuses
-- to run while one exists, instead of inventing a price.
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM items WHERE price_on_request) OR EXISTS (SELECT 1 FROM kits WHERE price_on_request) THEN
        RAISE EXCEPTION 'items or kits are on request; give them a price before migrating down';
    END IF;
END $$;
-- +goose StatementEnd
ALTER TABLE kits
    DROP CONSTRAINT kits_price_on_request,
    ALTER COLUMN price_cents SET NOT NULL,
    DROP COLUMN price_on_request;
ALTER TABLE items
    DROP CONSTRAINT items_price_on_request,
    ALTER COLUMN price_cents SET NOT NULL,
    DROP COLUMN price_on_request;
