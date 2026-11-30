// Package auditports holds the contract suite for app/audit's Rows port. It
// runs against the in-memory fake (fakes_test.go) and against the Postgres
// repository (test/integration/postgres), so the fake pages whole
// transactions exactly as the SQL does (backend/CLAUDE.md, Testing).
package auditports
