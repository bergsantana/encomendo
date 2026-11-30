-- Names sort the way Portuguese sorts them (ADR 0034; the user's decision of
-- 2026-11-26, extended to every name-sorted list on 2026-11-29): "Água"
-- before "Zebra", "ana" next to "Ana". Until now lists paged by lower(name),
-- which is byte order.
--
-- encomendo_ptbr is an ICU collation (postgres:17 is built --with-icu), so
-- the order does not depend on the database's libc locale, nor on the image
-- (Alpine or Debian). It is deterministic: two names tie only when they are
-- the same bytes, so (name, id) stays a strict keyset order. The fakes sort
-- with golang.org/x/text/collate, and the contract suites pin one list both
-- must agree on.
--
-- An ICU upgrade in the Postgres image can change the order: then REINDEX
-- these indexes and ALTER COLLATION encomendo_ptbr REFRESH VERSION
-- (deploy/README.md). Postgres warns about a version mismatch.
--
-- The lower(name) unique keys of categories and attributes stay: they are
-- about equality, not order.

-- +goose Up
CREATE COLLATION encomendo_ptbr (provider = icu, locale = 'pt-BR', deterministic = true);

DROP INDEX items_tenant_lower_name_idx;
CREATE INDEX items_tenant_name_ptbr_idx ON items (tenant_id, (name COLLATE encomendo_ptbr), id);
DROP INDEX kits_tenant_lower_name_idx;
CREATE INDEX kits_tenant_name_ptbr_idx ON kits (tenant_id, (name COLLATE encomendo_ptbr), id);
DROP INDEX suppliers_tenant_lower_name_idx;
CREATE INDEX suppliers_tenant_name_ptbr_idx ON suppliers (tenant_id, (name COLLATE encomendo_ptbr), id);
DROP INDEX customers_tenant_name_idx;
CREATE INDEX customers_tenant_name_ptbr_idx ON customers (tenant_id, (name COLLATE encomendo_ptbr), id);

-- +goose Down
DROP INDEX customers_tenant_name_ptbr_idx;
CREATE INDEX customers_tenant_name_idx ON customers (tenant_id, lower(name), id);
DROP INDEX suppliers_tenant_name_ptbr_idx;
CREATE INDEX suppliers_tenant_lower_name_idx ON suppliers (tenant_id, lower(name), id);
DROP INDEX kits_tenant_name_ptbr_idx;
CREATE INDEX kits_tenant_lower_name_idx ON kits (tenant_id, lower(name), id);
DROP INDEX items_tenant_name_ptbr_idx;
CREATE INDEX items_tenant_lower_name_idx ON items (tenant_id, lower(name), id);
DROP COLLATION encomendo_ptbr;
