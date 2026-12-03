/**
 * The pt-BR sentences for the problem codes of the online payment calls
 * (ADR 0039, docs/product/design-document.md "Milestone 10 screens"). Every
 * screen that calls the payment routes passes the ones it can meet to
 * `errorMessage`, so one problem reads the same everywhere. Codes the design
 * document does not word (`account_not_approved`, `provider_key_rejected`,
 * `online_payment_off`) have a short sentence of their own, noted below.
 */

/** providerUnavailable is Asaas not answering (`provider_unavailable`, 503): the design document's sentence, never the generic server one. */
export const providerUnavailable = 'Não foi possível falar com o Asaas agora. Tente de novo em instantes.'

/** paymentProblems are the sentences of the codes every payment call may answer. `provider_refused` has none here: its title already carries Asaas's reason. */
export const paymentProblems: Readonly<Record<string, string>> = {
  provider_unavailable: providerUnavailable,
  // Not in the design document: the account is not approved yet, so nothing can be charged or set.
  account_not_approved: 'A conta no Asaas ainda não foi aprovada.',
  // Not in the design document: Asaas stopped accepting the account's key (only support can fix it).
  provider_key_rejected: 'O Asaas deixou de aceitar a chave de acesso da conta. Fale com o suporte do Encomendo.',
  // Not in the design document: the order was cancelled or handed over meanwhile.
  online_payment_off: 'Este pedido não aceita mais pagamento online.',
  conflict: 'Esta ação ainda está sendo feita. Tente de novo em instantes.',
}
