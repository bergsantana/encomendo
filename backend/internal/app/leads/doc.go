// Package leads is the application layer of the leads context (ADR 0043):
// the "Interessados" list, fed by Meta's lead forms and worked by staff with
// order:write.
//
// Phase 0 holds only the driven port that reads a lead back from Meta
// (ports.go). The webhook inbox, the worker that makes an Interessado, the
// repository and the use cases come with phase 3.
//
// Rules this package states for its adapters and callers:
//
//   - The webhook only says a lead exists (leadgen_id, page_id, form_id,
//     ad_id). The worker reads the lead from Meta at once, because Meta keeps
//     leads for a limited time, and trusts nothing in the webhook body.
//   - A lead is idempotent by its leadgen id.
//   - Interessados are staff data and never reach the store page.
package leads
