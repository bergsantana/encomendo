// Package asaasfake is an in-memory fake of the subset of Asaas's API v3 that
// adapter/asaas uses: the same paths, JSON shapes and access_token header,
// with a key issued per subaccount, and the webhooks Asaas would send.
//
// It is for tests and for the dev stack only (cmd/fakeasaas runs it behind
// the dev compose file and Playwright); it is never built into a production
// image. Contract tests run adapter/asaas against it, so a fake that
// contradicts docs/plans/m10-asaas-api-notes.md is a bug here.
//
// Encomendo's own (parent) account is served too: its key, Options.
// ParentKey, reaches the customers, payments, installments and fees APIs
// like a subaccount's, plus /subscriptions and /webhooks (ADR 0049 section
// 10). A subscription generates a payment only when asked (GenerateNext, the
// dev action "Gerar próxima fatura"), a payment of billingType UNDEFINED is
// chosen on its invoice page (Pix, boleto or card), and the parent's
// webhooks are delivered with their authToken. Where Asaas's behaviour is
// unverified the fake follows adapter/asaas/billing_assumptions.go.
//
// Besides the API it serves dev pages, labelled "FAKE ASAAS", to approve an
// account, pay, refund and charge back a payment, and an invoice page where
// a card payment is paid and the client returns to callback.successUrl. They
// have no authentication: never expose the server.
//
// Choices the notes leave open, made here and visible in the tests:
//   - a full refund with no splitRefunds gives every split back, a partial
//     one gives back only the splits it names;
//   - a Pix code lasts until the end of the day the payment is due;
//   - a successUrl must be on the host of the account's site unless
//     Options.IgnoreSuccessURL is set;
//   - the CPF TakenDocument (390.533.447-05) is refused as already having an
//     Asaas account, so the dev stack and Playwright can show "Este CPF ou
//     CNPJ já tem uma conta no Asaas." (ADR 0047). Other documents may open
//     any number of accounts, so repeated runs never collide.
package asaasfake

// TakenDocument is the CPF the fake refuses as already having an Asaas
// account (ADR 0047). It has valid check digits.
const TakenDocument = "39053344705"
