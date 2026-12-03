// Package charge holds the application layer of online payments through
// Asaas (ADR 0039, milestone 10): the driven ports the use cases need to
// talk to the payment provider and to keep its secrets, and the errors
// those ports return. The use cases come in a later step.
//
// Rules this package states for its adapters:
//   - money crosses every port as integer cents of BRL, never as a float;
//   - no secret (an account key, a webhook token, a CPF or CNPJ) is ever in
//     an error text or a log line: they travel as Secret, which prints as
//     "[redacted]";
//   - a provider outage is never taken for a refusal, so the caller can
//     retry the first and show the owner the second.
package charge
