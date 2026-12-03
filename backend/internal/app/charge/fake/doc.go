// Package fake holds hand-written in-memory fakes of the ports of
// app/charge, for use case tests (docs/architecture.md section 9): the
// Ledger (accounts, charges, the store page's functions and the monthly
// report over one set of rows), the Provider, the Vault, the order side, the
// store facts and the limiter. The Ledger's ports pass the same contract
// suites as the Postgres repositories (test/contract/chargeports). Fakes
// refuse calls outside a fake transaction and undo their writes when it
// fails, as sharedfake's TxManager arranges.
package fake
