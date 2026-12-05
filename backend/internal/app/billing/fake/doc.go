// Package fake holds hand-written in-memory fakes of the ports of
// app/billing, for use case tests (docs/architecture.md section 9): the
// Store (the Repository and the webhook Inbox over one set of rows) and the
// Provider (Encomendo's own Asaas account). The Store passes the same
// contract suite as the Postgres repository (test/contract/billingports).
// Fakes refuse calls outside a fake transaction and undo their writes when
// it fails, as sharedfake's TxManager arranges.
package fake
