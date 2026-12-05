-- Creates the database and its roles for local development and CI.
--
-- LOCAL AND CI ONLY. These passwords are public on purpose. Production roles
-- are created by the infrastructure with secrets from the secret store.
--
-- encomendo_owner  owns the tables and runs migrations (cmd/migrate)
-- encomendo_app    the API: no superuser, no BYPASSRLS, no DDL (docs/architecture.md 5.5)
-- encomendo_platform  cmd/worker's store list: reads only what 0019 grants, read-only (ADR 0032)
-- encomendo_store_fn  no login: owns the store page functions and client views of 0021 (ADR 0033)
-- encomendo_webhook_fn  no login: owns the Asaas webhook functions of 0029 (ADR 0039)
-- encomendo_online_fn  no login: owns store_takes_online of 0029, reads an account's state only (ADR 0039)
-- encomendo_meta_fn    no login: owns the Meta webhook function of 0037, reads a connection's Page only (ADR 0043)
-- encomendo_billing_fn no login: owns billing_sync_tenant of 0045, writes a store's fee and status only (ADR 0049)
-- encomendo_backup    the backup sidecar's WAL-G connection: may start and stop a backup, nothing else (ADR 0034)

CREATE ROLE encomendo_owner LOGIN PASSWORD 'encomendo_owner_dev';
CREATE ROLE encomendo_app LOGIN PASSWORD 'encomendo_app_dev'
  NOSUPERUSER NOBYPASSRLS NOCREATEDB NOCREATEROLE NOINHERIT;
CREATE ROLE encomendo_platform LOGIN PASSWORD 'encomendo_platform_dev'
  NOSUPERUSER NOBYPASSRLS NOCREATEDB NOCREATEROLE NOINHERIT;
ALTER ROLE encomendo_platform SET default_transaction_read_only = on;
CREATE ROLE encomendo_store_fn NOLOGIN NOSUPERUSER NOBYPASSRLS NOCREATEDB NOCREATEROLE NOINHERIT;
-- Migrations hand it objects; the owner never acts with its grants.
GRANT encomendo_store_fn TO encomendo_owner WITH INHERIT FALSE;
CREATE ROLE encomendo_webhook_fn NOLOGIN NOSUPERUSER NOBYPASSRLS NOCREATEDB NOCREATEROLE NOINHERIT;
GRANT encomendo_webhook_fn TO encomendo_owner WITH INHERIT FALSE;
CREATE ROLE encomendo_online_fn NOLOGIN NOSUPERUSER NOBYPASSRLS NOCREATEDB NOCREATEROLE NOINHERIT;
GRANT encomendo_online_fn TO encomendo_owner WITH INHERIT FALSE;
CREATE ROLE encomendo_meta_fn NOLOGIN NOSUPERUSER NOBYPASSRLS NOCREATEDB NOCREATEROLE NOINHERIT;
GRANT encomendo_meta_fn TO encomendo_owner WITH INHERIT FALSE;
CREATE ROLE encomendo_billing_fn NOLOGIN NOSUPERUSER NOBYPASSRLS NOCREATEDB NOCREATEROLE NOINHERIT;
GRANT encomendo_billing_fn TO encomendo_owner WITH INHERIT FALSE;

-- No superuser, no REPLICATION: the grants in database.sqlinc are all that
-- WAL-G's backup-push needs, so the role reads no table and no WAL stream.
CREATE ROLE encomendo_backup LOGIN PASSWORD 'encomendo_backup_dev'
  NOSUPERUSER NOREPLICATION NOBYPASSRLS NOCREATEDB NOCREATEROLE NOINHERIT;

\ir database.sqlinc
