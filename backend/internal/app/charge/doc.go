// Package charge holds the application layer of online payments through
// Asaas (ADR 0039, milestone 10): the use cases, and the driven ports they
// need to talk to the payment provider, to keep its secrets and to store
// accounts and Cobranças.
//
// Three driving sides, one Service:
//   - UseCases, for staff: the owner's Pagamento section (open and refresh
//     the account, installment cost, anticipation, terms, the Taxa do
//     Encomendo per month; payment:account), and the order's Cobranças
//     (create and cancel, order:write; read, order:read; refund,
//     order:override). The fee is in the owner's answers only.
//   - ForStorefront, for the store page by tracking token (a store page
//     scope): payment options, "Pagar com Pix", "Pagar com cartão" and a
//     check that reads the client's own attempt back from Asaas. Its
//     answers carry nothing staff-only, and the payer's CPF only passes to
//     Asaas.
//   - ForSystem, for the worker in a store's system scope: ApplyPayment (the
//     one path that records, refunds or flags a payment, from a webhook,
//     a read-back or a check), CancelOpenCharges, RefreshStore and
//     friends. The worker's loops call them; they hold the rules.
//
// Rules this package states for its adapters and callers:
//   - money crosses every port as integer cents of BRL, never as a float;
//   - no secret (an account key, a webhook token, a CPF or CNPJ) is ever in
//     an error text, a log line or an event: they travel as Secret, which
//     prints as "[redacted]". The account key is opened with the KeyVault,
//     bound to its store, only inside the use case that makes the Provider
//     call, and never kept;
//   - a provider outage is never taken for a refusal, so the caller can
//     retry the first and show the owner the second;
//   - no Provider call runs inside a database transaction: a use case reads
//     in one, calls Asaas, and writes in another, and each step is safe to
//     repeat;
//   - the order changes only through OrderPayments, in the system scope,
//     when Asaas confirms: a refund asked is only a request until then.
package charge
