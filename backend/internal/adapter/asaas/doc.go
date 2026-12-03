// Package asaas is the payment provider adapter: a hand-written net/http
// client of Asaas's API v3 that implements app/charge.Provider, and the
// parser of its webhook bodies (ADR 0039; the API notes are in
// docs/plans/m10-asaas-api-notes.md). It has no SDK and no generated code.
//
// What it guarantees:
//   - Every call has a timeout. Only reads are retried, a few times, and
//     never on a 429; a write is sent once, so a timeout never doubles a
//     charge.
//   - Money is parsed from Asaas's decimal JSON numbers to integer cents by
//     string arithmetic, and written back with two decimals, so no float
//     touches an amount (ParseCents, FormatCents).
//   - Identifiers are opaque text, event ids with '&' included.
//   - A failure matches one of app/charge's sentinels: an outage or a 5xx is
//     ErrProviderUnavailable, a 400 is a *RefusedError that keeps Asaas's
//     own reasons for the owner, a 401 or 403 is ErrProviderUnauthorized, a
//     404 is ErrNotFound.
//   - No key, token or CPF is ever in an error text or a log line: the
//     keys travel in a header and a Secret, reasons Asaas echoes are masked,
//     and the client logs the method, the path and the status only.
//
// Everything a sandbox check could change lives in assumptions.go.
package asaas
