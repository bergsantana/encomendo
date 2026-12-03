// Package melhorenvio is the shipping provider adapter: a hand-written
// net/http client of Melhor Envio's API that implements
// app/shipping.Provider, the checker of its webhook signature and the parser
// of its webhook bodies (ADR 0038; docs/plans/m11-code-design.md section
// 4.1). It has no SDK and no generated code.
//
// What it guarantees:
//   - Every call has a timeout. Reads (quotes, status, tracking, the
//     account) are retried once after an outage; a write (cart, checkout,
//     generate, cancel) is sent once, so a timeout never buys a label twice.
//   - Money is parsed from Melhor Envio's decimal strings or numbers to
//     integer cents by string arithmetic, and written back with two
//     decimals; weights go out as decimal kilograms built from grams. No
//     float touches an amount (ParseCents, FormatReais, GramsToKg).
//   - A failure matches one of app/shipping's sentinels: a timeout, a
//     connection error, a 5xx or a 429 is ErrProviderUnavailable, a 401 or
//     403 is ErrProviderUnauthorized, a 404 is ErrProviderNotFound, a
//     checkout the balance cannot pay is ErrInsufficientBalance and any
//     other 4xx is a *RefusedError holding Melhor Envio's reasons.
//   - No token, secret, CPF or CNPJ is ever in an error text or a log line:
//     tokens travel in a header and a Secret, reasons Melhor Envio echoes
//     are masked by shipping.NewRefusedError, and the client logs the
//     method, the path, the status and the duration only.
//   - VerifySignature checks X-ME-Signature over the raw body, in constant
//     time, before ParseWebhook reads anything.
//
// Everything a sandbox check could change lives in assumptions.go; mefake is
// the in-memory Melhor Envio that cmd/fakemelhorenvio serves in development
// and that the API e2e runs against.
package melhorenvio
