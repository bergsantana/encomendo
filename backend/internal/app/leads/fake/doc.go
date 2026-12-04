// Package fake holds in-memory implementations of app/leads' driven ports
// for use case and contract tests. Each keeps the scope rules the real
// adapters keep: a transaction, a staff or system scope of one store, and a
// failed transaction undone.
package fake
