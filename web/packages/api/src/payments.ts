import type { HttpClient } from './http'
import { idempotencyHeaders } from './idempotency'
import type { TrackingLink } from './orders'
import type { components } from './types/schema'

type Schemas = components['schemas']

/** PaymentAccount is Configurações › Pagamento: the store's Asaas account, its settings and the terms. It never carries the key. */
export type PaymentAccount = Schemas['PaymentAccount']
/** PaymentAccountState is "Envie os documentos", "Em análise", "Aprovada" or "Recusada". */
export type PaymentAccountState = Schemas['PaymentAccountState']
/** InstallmentCost says who pays the card installment cost: the store or the client. */
export type InstallmentCost = Schemas['InstallmentCost']
/** AnticipationPayer says who pays the card anticipation ("Taxa de antecipação"): the store or the client (ADR 0048). */
export type AnticipationPayer = Schemas['AnticipationPayer']
/** AnticipationEstimate is the cost note by "Antecipação automática do cartão": the monthly rates, where they came from and two worked examples. */
export type AnticipationEstimate = Schemas['AnticipationEstimate']
/** OpenPaymentAccountRequest is the Asaas form of "Criar conta no Asaas". */
export type OpenPaymentAccountRequest = Schemas['OpenPaymentAccountRequest']
/** PaymentOpenItem is one kind of open thing, with its count, that keeps the Asaas account in use. */
export type PaymentOpenItem = Schemas['PaymentOpenItem']
/** MonthFeeList is "Taxa do Encomendo › Ver por mês". */
export type MonthFeeList = Schemas['MonthFeeList']
/** PaymentAttentionList is Hoje's online payments "A devolver" and "Contestada". */
export type PaymentAttentionList = Schemas['PaymentAttentionList']
/** PaymentAttentionKind is `to_refund` ("A devolver") or `contested` ("Contestada"). */
export type PaymentAttentionKind = Schemas['PaymentAttentionKind']
/** OrderCharge is one Cobrança on the order screen, with its Pix or card attempts. */
export type OrderCharge = Schemas['OrderCharge']
/** OrderChargeList is the order's Cobranças, newest first. */
export type OrderChargeList = Schemas['OrderChargeList']
/** ChargeEvent is one thing done to a Cobrança: made, cancelled or a refund asked, with who did it (null for the system) and the amount. */
export type ChargeEvent = Schemas['ChargeEvent']
/** ChargeAttempt is one Pix code or card try of a Cobrança. */
export type ChargeAttempt = Schemas['ChargeAttempt']
/** ChargeState is the state of a Cobrança: Aberta, Paga, Expirada, Cancelada, Devolvida, Contestada or A devolver. */
export type ChargeState = Schemas['ChargeState']
/** CreateChargeRequest names what a new Cobrança asks for: the sinal or the saldo. */
export type CreateChargeRequest = Schemas['CreateChargeRequest']
/** RefundChargeRequest is the body of "Devolver pelo Asaas". */
export type RefundChargeRequest = Schemas['RefundChargeRequest']

const admin = '/api/v1/admin'

function chargePath(orderId: string, rest = ''): string {
  return `${admin}/orders/${encodeURIComponent(orderId)}/charges${rest}`
}

/**
 * getPaymentAccount calls GET /api/v1/admin/payments/account (owner). A store
 * with no account answers `exists: false`. Every payment route answers 404
 * while the server's Asaas switch is off, which the screen reads as "the
 * feature is not available".
 */
export function getPaymentAccount(client: HttpClient): Promise<PaymentAccount> {
  return client.get<PaymentAccount>(`${admin}/payments/account`)
}

/**
 * openPaymentAccount calls POST /api/v1/admin/payments/account ("Criar conta
 * no Asaas"). Throws `invalid` with field issues, `account_exists`,
 * `document_has_account` (422: the CPF or CNPJ already has an Asaas account,
 * such as an unlinked one), `provider_refused` (the title carries Asaas's
 * reason) and `provider_unavailable`.
 */
export function openPaymentAccount(client: HttpClient, body: OpenPaymentAccountRequest): Promise<PaymentAccount> {
  return client.post<PaymentAccount>(`${admin}/payments/account`, body)
}

/**
 * unlinkPaymentAccount calls DELETE /api/v1/admin/payments/account ("Desvincular
 * conta do Asaas", owner, ADR 0047): Encomendo forgets the account, which
 * keeps existing at Asaas. Resolves with nothing on a 204. Throws `account_in_use`
 * (409) with `openItems` (kind and count) and `references` (the orders, named
 * "P-0231", `id` is the order id) when something is still open, and
 * `payment_account_not_found` (404) when there is no account any more (another
 * session unlinked it first), which the screen reads as done.
 */
export async function unlinkPaymentAccount(client: HttpClient): Promise<void> {
  await client.delete<unknown>(`${admin}/payments/account`)
}

/** refreshPaymentAccount calls POST …/account/refresh ("Atualizar situação"): the state is read again from Asaas. */
export function refreshPaymentAccount(client: HttpClient): Promise<PaymentAccount> {
  return client.post<PaymentAccount>(`${admin}/payments/account/refresh`, {})
}

/** setPaymentAnticipation calls PUT …/account/anticipation: "Antecipação automática do cartão" on or off. */
export function setPaymentAnticipation(client: HttpClient, enabled: boolean): Promise<PaymentAccount> {
  return client.put<PaymentAccount>(`${admin}/payments/account/anticipation`, { enabled })
}

/**
 * setPaymentAnticipationPayer calls PUT …/account/anticipation-payer ("Taxa de
 * antecipação", owner, ADR 0048). `idempotencyKey` is made once per user
 * action. The choice is kept while anticipation is off.
 */
export function setPaymentAnticipationPayer(client: HttpClient, payer: AnticipationPayer, idempotencyKey: string): Promise<PaymentAccount> {
  return client.put<PaymentAccount>(`${admin}/payments/account/anticipation-payer`, { payer }, { headers: idempotencyHeaders(idempotencyKey) })
}

/** setPaymentInstallmentCost calls PUT …/account/installment-cost: "Juros do parcelamento". */
export function setPaymentInstallmentCost(client: HttpClient, installmentCost: InstallmentCost): Promise<PaymentAccount> {
  return client.put<PaymentAccount>(`${admin}/payments/account/installment-cost`, { installmentCost })
}

/** acceptPaymentTerms calls POST …/account/terms ("Ler e aceitar"): the owner accepts the terms version the account view named. */
export function acceptPaymentTerms(client: HttpClient, version: number): Promise<PaymentAccount> {
  return client.post<PaymentAccount>(`${admin}/payments/account/terms`, { version })
}

/** listPaymentFees calls GET …/fees (owner): the Taxa do Encomendo per month, newest first. */
export function listPaymentFees(client: HttpClient, months?: number): Promise<MonthFeeList> {
  return client.get<MonthFeeList>(`${admin}/payments/fees${months === undefined ? '' : `?months=${months}`}`)
}

/** listPaymentAttention calls GET …/attention: the online payments Hoje shows as "A devolver" and "Contestada". */
export function listPaymentAttention(client: HttpClient): Promise<PaymentAttentionList> {
  return client.get<PaymentAttentionList>(`${admin}/payments/attention`)
}

/** listOrderCharges calls GET /api/v1/admin/orders/{id}/charges. Only the owner's answer carries the Taxa do Encomendo. */
export function listOrderCharges(client: HttpClient, orderId: string): Promise<OrderChargeList> {
  return client.get<OrderChargeList>(chargePath(orderId))
}

/**
 * createOrderCharge calls POST …/charges ("Criar cobrança"). The amount is
 * never sent: it is what the order still owes of `kind`. `idempotencyKey` is
 * made once per user action and sent again on a retry. Throws
 * `below_minimum`, `account_not_approved`, `nothing_to_charge` and
 * `online_payment_off`.
 */
export function createOrderCharge(client: HttpClient, orderId: string, body: CreateChargeRequest, idempotencyKey: string): Promise<OrderCharge> {
  return client.post<OrderCharge>(chargePath(orderId), body, { headers: idempotencyHeaders(idempotencyKey) })
}

/** cancelOrderCharge calls POST …/charges/{id}/cancel ("Cancelar cobrança"): the link stops working. */
export function cancelOrderCharge(client: HttpClient, orderId: string, chargeId: string): Promise<OrderCharge> {
  return client.post<OrderCharge>(chargePath(orderId, `/${encodeURIComponent(chargeId)}/cancel`), {})
}

/**
 * refundOrderCharge calls POST …/charges/{id}/refund ("Devolver pelo Asaas",
 * owner). Left without `amountCents`, everything the payment still holds goes
 * back. The order's payment changes when Asaas confirms.
 */
export function refundOrderCharge(client: HttpClient, orderId: string, chargeId: string, body: RefundChargeRequest, idempotencyKey: string): Promise<OrderCharge> {
  return client.post<OrderCharge>(chargePath(orderId, `/${encodeURIComponent(chargeId)}/refund`), body, { headers: idempotencyHeaders(idempotencyKey) })
}

/**
 * sendChargeLink calls POST …/charges/{id}/tracking-link ("Enviar pelo
 * WhatsApp" of a Cobrança): a new tracking link, with the `wa.me` message that
 * asks the client to pay this Cobrança; the previous link stops working and
 * the Cobrança stays payable on the new one. The client never sends an amount.
 * Throws `charge_not_open` (409) for a Cobrança that is paid, cancelled,
 * refunded or expired.
 */
export function sendChargeLink(client: HttpClient, orderId: string, chargeId: string): Promise<TrackingLink> {
  return client.post<TrackingLink>(chargePath(orderId, `/${encodeURIComponent(chargeId)}/tracking-link`), {})
}
