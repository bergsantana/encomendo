// Package mefake is an in-memory Melhor Envio: the OAuth pages, the subset of
// the API that adapter/melhorenvio calls, and /dev endpoints that play what
// only Melhor Envio does (a label posted, delivered, a balance spent). It
// serves cmd/fakemelhorenvio in the dev compose stack, Playwright and the
// API e2e while there are no sandbox credentials, as asaasfake does for
// Asaas (docs/plans/m11-code-design.md, amendment A16).
//
// It is a development tool, never part of a production image, and it has no
// authentication beyond the tokens it issues: do not expose it. Prices are
// deterministic: the same CEPs and weight always cost the same (see quote.go),
// so a test can assert a number.
package mefake
