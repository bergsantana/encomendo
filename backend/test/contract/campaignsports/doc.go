// Package campaignsports holds the contract suites of app/campaigns' driven
// persistence ports (ADR 0043, phase 5), run against the in-memory fakes
// here and against the Postgres adapters in test/integration/postgres. A
// fake that fails its contract is a bug. The suites of the WhatsApp port
// (Meta) live in whatsapp*.go.
package campaignsports
