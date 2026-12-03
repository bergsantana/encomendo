// Package chargeports holds the contract suite for app/charge's Provider
// port. It runs against adapter/asaas talking to fixtures copied from
// Asaas's documentation and against the same adapter talking to the dev fake
// (adapter/asaas/asaasfake), so a fake that drifts from what the adapter
// expects, or an adapter that drifts from the fixtures, fails here
// (backend/CLAUDE.md, Testing). The suite never calls Asaas.
package chargeports
