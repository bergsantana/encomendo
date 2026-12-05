import type { HttpClient } from './http'
import { idempotencyHeaders } from './idempotency'
import { type PageRequest, queryString } from './query'
import type { components } from './types/schema'

type Schemas = components['schemas']

/** StorePlan is the store's plan, its state, dates and features, as every role reads it (ADR 0049). */
export type StorePlan = Schemas['StorePlan']
/** PlanKey is `basico`, `profissional` or `avancado`. */
export type PlanKey = Schemas['PlanKey']
/** PlanCycle is `monthly` or `yearly`. */
export type PlanCycle = Schemas['PlanCycle']
/** PlanFeature is what the plan switches on: `ads`, `leads` or `campaigns`. */
export type PlanFeature = Schemas['PlanFeature']
/** PlanChoice names one row of the plan catalogue: the plan, its cycle and the version. */
export type PlanChoice = Schemas['PlanChoice']
/** PendingPlanChange is the plan marked for later. */
export type PendingPlanChange = Schemas['PendingPlanChange']
/** PlanOffer is one card of "Planos": the price and the rate per sale, from the backend's catalogue. */
export type PlanOffer = Schemas['PlanOffer']
/** Billing is Configurações › Plano for the Dono: the subscription, the Dados de cobrança, the catalogue and the open invoices. */
export type Billing = Schemas['Billing']
/** BillingDetails is the Dados de cobrança with the document masked. */
export type BillingDetails = Schemas['BillingDetails']
/** BillingDetailsInput is the body of "Salvar dados". */
export type BillingDetailsInput = Schemas['BillingDetailsInput']
/** BillingInvoice is one Fatura, never called "Cobrança". */
export type BillingInvoice = Schemas['BillingInvoice']
/** BillingInvoicePage is one page of Faturas, newest first. */
export type BillingInvoicePage = Schemas['BillingInvoicePage']
/** BillingInstallmentLine is one "Em quantas vezes?" line: the count, the installment, the total and the Acréscimo do cartão. */
export type BillingInstallmentLine = Schemas['BillingInstallmentLine']
/** PlanChangePreview is what a plan change would do now, for the dialog; it changes nothing. */
export type PlanChangePreview = Schemas['PlanChangePreview']
/** PayInvoiceInput is the body of "Pagar": Pix, boleto or a card in full (`any`), or a card in installments. */
export type PayInvoiceInput = Schemas['PayInvoiceInput']
/** PayInvoice is where to pay: Asaas's page, opened in a new tab. */
export type PayInvoice = Schemas['PayInvoice']
/** CancelOutcome is when "Cancelar assinatura" asked now would take effect. */
export type CancelOutcome = Schemas['CancelOutcome']

const admin = '/api/v1/admin'

/**
 * getStorePlan calls GET /api/v1/admin/plan (every role). A 404 means billing
 * is off on this server, which the caller reads as "every feature included".
 * While the store is unpaid only its Dono gets an answer; every other role gets
 * `403 tenant_unpaid`, and a plan without a feature leaves it out of `features`.
 */
export function getStorePlan(client: HttpClient): Promise<StorePlan> {
  return client.get<StorePlan>(`${admin}/plan`)
}

/** getBilling calls GET /api/v1/admin/billing (Dono, `billing:manage`): Configurações › Plano. It works while the store is unpaid. */
export function getBilling(client: HttpClient): Promise<Billing> {
  return client.get<Billing>(`${admin}/billing`)
}

/**
 * setBillingDetails calls PUT …/billing/details ("Salvar dados"). `idempotencyKey`
 * is made once per user action and sent again on a retry. Throws `invalid` with
 * field issues, `provider_refused` (the title carries Asaas's reason) and
 * `provider_unavailable`.
 */
export function setBillingDetails(client: HttpClient, body: BillingDetailsInput, idempotencyKey: string): Promise<Billing> {
  return client.put<Billing>(`${admin}/billing/details`, body, { headers: idempotencyHeaders(idempotencyKey) })
}

/**
 * previewPlanChange calls POST …/billing/plan-change/preview: what choosing a
 * plan would do now (at once with today's charge, at the period's end, or at
 * the trial's end). It changes nothing. Throws `plan_unchanged`,
 * `billing_invoice_open`, `billing_cancel_pending` and `plan_upgraded_today`.
 */
export function previewPlanChange(client: HttpClient, choice: PlanChoice): Promise<PlanChangePreview> {
  return client.post<PlanChangePreview>(`${admin}/billing/plan-change/preview`, choice)
}

/**
 * changePlan calls PUT …/billing/plan ("Mudar agora", "Marcar mudança",
 * "Escolher", "Gerar fatura"): it does what the preview said. `idempotencyKey`
 * is made once per user action. Throws the codes of `previewPlanChange`, plus
 * `billing_details_required` and `version_conflict`.
 */
export function changePlan(client: HttpClient, choice: PlanChoice, idempotencyKey: string): Promise<Billing> {
  return client.put<Billing>(`${admin}/billing/plan`, choice, { headers: idempotencyHeaders(idempotencyKey) })
}

/** cancelPlanChange calls DELETE …/billing/plan-change?version= ("Manter o plano atual"): the change marked for later is withdrawn. */
export function cancelPlanChange(client: HttpClient, version: number): Promise<Billing> {
  return client.delete<Billing>(`${admin}/billing/plan-change${queryString({ version })}`)
}

/**
 * cancelSubscription calls POST …/billing/cancel ("Cancelar assinatura"). It
 * answers the billing view with `cancelOn`, or the `cancelled` state when it
 * took effect at once. Throws `billing_not_cancellable`, `billing_invoice_open`
 * and `version_conflict`.
 */
export function cancelSubscription(client: HttpClient, version: number): Promise<Billing> {
  return client.post<Billing>(`${admin}/billing/cancel`, { version })
}

/** keepSubscription calls DELETE …/billing/cancel?version= ("Manter a assinatura"): a pending cancel is withdrawn. */
export function keepSubscription(client: HttpClient, version: number): Promise<Billing> {
  return client.delete<Billing>(`${admin}/billing/cancel${queryString({ version })}`)
}

/** listBillingInvoices calls GET …/billing/invoices: Faturas, newest first, void ones included. */
export function listBillingInvoices(client: HttpClient, page: PageRequest = {}): Promise<BillingInvoicePage> {
  return client.get<BillingInvoicePage>(`${admin}/billing/invoices${queryString({ cursor: page.cursor, limit: page.limit })}`)
}

/**
 * listInvoiceInstallments calls GET …/billing/invoices/{id}/installments:
 * "Em quantas vezes?" for an open invoice of a yearly plan, each line priced by
 * the backend with the Acréscimo do cartão. Throws `invoice_not_open`.
 */
export function listInvoiceInstallments(client: HttpClient, invoiceId: string): Promise<BillingInstallmentLine[]> {
  return client.get<{ items: BillingInstallmentLine[] }>(`${admin}/billing/invoices/${encodeURIComponent(invoiceId)}/installments`).then((list) => list.items)
}

/**
 * payInvoice calls POST …/billing/invoices/{id}/pay ("Pagar"). It never sends
 * an amount: the backend prices it. `idempotencyKey` is made once per user
 * action. Open `invoiceUrl` in a new tab. Throws `invoice_not_open`,
 * `billing_details_required`, `provider_refused` and `provider_unavailable`.
 */
export function payInvoice(client: HttpClient, invoiceId: string, body: PayInvoiceInput, idempotencyKey: string): Promise<PayInvoice> {
  return client.post<PayInvoice>(`${admin}/billing/invoices/${encodeURIComponent(invoiceId)}/pay`, body, { headers: idempotencyHeaders(idempotencyKey) })
}
