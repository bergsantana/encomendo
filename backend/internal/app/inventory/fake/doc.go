// Package fake holds hand-written in-memory fakes of the ports of
// app/inventory, for use case tests (docs/architecture.md section 9). The
// Repository passes the same contract suite as the Postgres one
// (test/contract/inventoryports). Fakes refuse calls outside a fake
// transaction and undo their writes when it fails, as sharedfake's
// TxManager arranges.
package fake
