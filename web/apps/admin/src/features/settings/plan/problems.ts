import { providerUnavailable } from '../../../paymentProblems'

/**
 * The pt-BR sentences of the problem codes of the billing calls, from
 * docs/product/design-document.md, "Sentences of the new problem codes" and
 * "Mudar de plano". Codes the design document does not word (`conflict`,
 * `version_conflict`) have a short sentence of their own, noted below.
 */
export const billingProblems: Readonly<Record<string, string>> = {
  tenant_unpaid: 'Esta loja está suspensa por falta de pagamento do Encomendo.',
  plan_feature_unavailable: 'Disponível nos planos Profissional e Avançado.',
  billing_details_required: 'Preencha os dados de cobrança antes.',
  billing_invoice_open: 'Há uma fatura da mudança de plano em aberto. Pague-a antes.',
  billing_cancel_pending: 'A assinatura está com o cancelamento marcado. Toque em Manter a assinatura para mudar de plano.',
  billing_not_cancellable: 'A assinatura já está cancelada ou suspensa.',
  plan_unchanged: 'Este já é o seu plano.',
  plan_upgraded_today: 'O plano já mudou hoje. Tente de novo amanhã.',
  invoice_not_open: 'Esta fatura não está mais em aberto. Recarregue para ver as faturas.',
  provider_unavailable: providerUnavailable,
  // The design document words this one for the plan dialog: another session changed the subscription first.
  version_conflict: 'O plano mudou em outra sessão. Recarregue para ver a situação atual.',
  // Not in the design document: the same action is still being made, as in the payment screens.
  conflict: 'Esta ação ainda está sendo feita. Tente de novo em instantes.',
}

/** reloadCodes are the answers that mean the screen shows an old situation, so it reads the subscription again. */
export const reloadCodes: ReadonlySet<string> = new Set(['version_conflict', 'billing_not_cancellable', 'invoice_not_open', 'plan_unchanged', 'billing_cancel_pending', 'billing_invoice_open'])
