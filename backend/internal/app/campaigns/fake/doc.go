// Package fake holds in-memory implementations of app/campaigns' driven
// persistence ports for use case and contract tests (ADR 0043, phase 5).
// Each keeps the rules the Postgres adapters keep: a transaction, a staff or
// system scope of one store (the store page only inserts its finalizar
// aceite and reads whether the store asks), versions, the unique keys, and
// a failed transaction undone. They pass the suites in
// test/contract/campaignsports, as the adapters do.
package fake
