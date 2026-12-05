import {
  ApiError,
  type Billing,
  type BillingDetailsInput,
  type BillingInstallmentLine,
  type BillingInvoice,
  cancelPlanChange,
  cancelSubscription,
  changePlan,
  getBilling,
  keepSubscription,
  listBillingInvoices,
  listInvoiceInstallments,
  newIdempotencyKey,
  type PayInvoiceInput,
  payInvoice,
  type PlanChangePreview,
  type PlanChoice,
  previewPlanChange,
  setBillingDetails,
} from '@encomendo/api'
import { defineStore } from 'pinia'
import { ref, shallowRef } from 'vue'

import { api } from '../../../api'
import { useForm } from '../../../composables/useForm'
import { errorMessage } from '../../../errorMessage'
import { useSessionStore } from '../../../stores/session'
import { formatCivilDate } from '../../../format'
import { useStoreFeaturesStore } from '../../../stores/storeFeatures'
import { type DetailsDraft, detailsChecks, toDetailsInput } from './detailsForm'
import { planName } from './labels'
import { billingProblems, reloadCodes } from './problems'

const pageSize = 12
const keptSubscription = 'Assinatura mantida.'
const keptChange = 'Mudança de plano desfeita.'

/**
 * usePlanStore backs Configurações › Plano (the Dono, `billing:manage`, ADR
 * 0049): the subscription, the Dados de cobrança, the catalogue and the
 * invoices as the API sends them. Nothing is worked out here: every price,
 * rate, date and instalment is the backend's, and the preview says what a plan
 * change will do before the Dono confirms it. While the server's billing switch
 * is off every route answers 404, which `available` reads as "not offered".
 * Each action that writes has its own Idempotency-Key, made when the intent
 * starts, sent again on a retry and dropped once it worked (ADR 0030).
 */
export const usePlanStore = defineStore('plan', () => {
  /** billing is the last answer; null until read and while billing is off. */
  const billing = shallowRef<Billing | null>(null)
  /** available is false when the API answered 404 (billing is off), and null before the first read. */
  const available = ref<boolean | null>(null)
  const loadError = ref<string | null>(null)
  const notice = ref<string | null>(null)
  const error = ref<string | null>(null)
  /** busy is true while one of the quick actions ("Manter…", "Cancelar assinatura") sends. */
  const busy = ref(false)

  const invoices = shallowRef<BillingInvoice[]>([])
  const nextCursor = ref<string | undefined>(undefined)
  const invoicesLoaded = ref(false)
  const invoicesError = ref<string | null>(null)
  const loadingMoreInvoices = ref(false)

  /** previewing is the choice whose "Mudar de plano" dialog is open; null while none is. */
  const previewing = shallowRef<PlanChoice | null>(null)
  /** preview is what the backend says that choice does now; null while it loads, and for a reactivation, which has none. */
  const preview = shallowRef<PlanChangePreview | null>(null)
  const previewError = ref<string | null>(null)
  const loadingPreview = ref(false)
  const changing = ref(false)
  const changeError = ref<string | null>(null)

  /** detailsOpen shows the "Dados de cobrança" form; `afterDetails` is the choice to go on with once they are saved. */
  const detailsOpen = ref(false)
  const afterDetails = shallowRef<PlanChoice | null>(null)
  const details = useForm()

  /** paying is the invoice whose Asaas page is being opened ("Abrindo a página do Asaas…"). */
  const paying = ref<string | null>(null)
  /** paymentUrl is the page the last "Pagar" made, kept as a link in case the browser blocked the new tab. */
  const paymentUrl = ref<string | null>(null)
  /** installmentsFor is the invoice whose "Em quantas vezes?" dialog is open. */
  const installmentsFor = shallowRef<BillingInvoice | null>(null)
  const lines = shallowRef<BillingInstallmentLine[]>([])
  const linesError = ref<string | null>(null)
  const loadingLines = ref(false)
  const payError = ref<string | null>(null)
  /** cancelOpen shows the "Cancelar a assinatura?" confirmation. */
  const cancelOpen = ref(false)
  const cancelError = ref<string | null>(null)

  const keys = new Map<string, string>()
  /** keyFor is the Idempotency-Key of an intent: made once, the same on every retry, until `done` drops it. */
  function keyFor(intent: string): string {
    let key = keys.get(intent)
    if (key === undefined) {
      key = newIdempotencyKey()
      keys.set(intent, key)
    }
    return key
  }

  /** take keeps an answer of the billing view and tells the session and the menu about it. */
  function take(answer: Billing): void {
    billing.value = answer
    available.value = true
    // The API says whether the store is unpaid (ADR 0049, C4); the session follows it, so paying lifts the block at once.
    const unpaid = answer.unpaid
    const session = useSessionStore()
    const features = useStoreFeaturesStore()
    if (session.tenantUnpaid !== unpaid) {
      session.setUnpaid(unpaid)
      void features.load()
      return
    }
    void features.refreshPlan()
  }

  function readInvoices(page: { items: BillingInvoice[]; nextCursor?: string }, append: boolean): void {
    invoices.value = append ? [...invoices.value, ...page.items] : page.items
    nextCursor.value = page.nextCursor
    invoicesLoaded.value = true
  }

  /** reloadInvoices reads the first page of Faturas again. */
  async function reloadInvoices(): Promise<void> {
    invoicesError.value = null
    try {
      readInvoices(await listBillingInvoices(api, { limit: pageSize }), false)
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      invoicesError.value = errorMessage(failure, billingProblems)
    }
  }

  /** loadMoreInvoices reads the next page of Faturas. */
  async function loadMoreInvoices(): Promise<void> {
    if (nextCursor.value === undefined || loadingMoreInvoices.value) return
    loadingMoreInvoices.value = true
    invoicesError.value = null
    try {
      readInvoices(await listBillingInvoices(api, { cursor: nextCursor.value, limit: pageSize }), true)
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      invoicesError.value = errorMessage(failure, billingProblems)
    } finally {
      loadingMoreInvoices.value = false
    }
  }

  /** open reads the subscription and the invoices. A 404 means billing is off here, not an error. */
  async function open(): Promise<void> {
    loadError.value = null
    notice.value = null
    error.value = null
    try {
      take(await getBilling(api))
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      if (failure.status === 404) {
        available.value = false
        billing.value = null
        return
      }
      loadError.value = errorMessage(failure, billingProblems)
      return
    }
    await reloadInvoices()
  }

  /** reload reads both again after a change, keeping the message the change left. */
  async function reload(): Promise<void> {
    try {
      take(await getBilling(api))
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      error.value = errorMessage(failure, billingProblems)
      return
    }
    await reloadInvoices()
  }

  let refreshing = false
  /**
   * refresh reads the subscription and the invoices again when the Dono comes
   * back to the tab, while there is something to pay or the store is unpaid:
   * paying on Asaas's page then shows as paid, and reactivates the store, with
   * no reload by hand. One read at a time; a failure says nothing, as the
   * screen still shows the last answer.
   */
  async function refresh(): Promise<void> {
    const current = billing.value
    if (refreshing || current === null || (current.openInvoices.length === 0 && !current.unpaid)) return
    refreshing = true
    try {
      take(await getBilling(api))
      await reloadInvoices()
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
    } finally {
      refreshing = false
    }
  }

  /** failed turns a refused action into its sentence, and reads the subscription again when the refusal says the screen was old. */
  function failed(failure: ApiError, own: Partial<Record<string, string>> = {}): string {
    if (reloadCodes.has(failure.code)) void reload()
    return errorMessage(failure, { ...billingProblems, ...own })
  }

  /** closePreview closes the "Mudar de plano" dialog and forgets what it showed. */
  function closePreview(): void {
    previewing.value = null
    preview.value = null
    previewError.value = null
    changeError.value = null
  }

  /** startChange opens the "Mudar de plano" dialog and asks the backend what the choice would do. A reactivation has no preview: its invoice is the whole price. */
  async function startChange(choice: PlanChoice): Promise<void> {
    previewing.value = choice
    preview.value = null
    previewError.value = null
    changeError.value = null
    if (billing.value?.state === 'cancelled') return
    loadingPreview.value = true
    try {
      const answer = await previewPlanChange(api, choice)
      if (previewing.value === choice) preview.value = answer
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      if (previewing.value === choice) previewError.value = failed(failure)
    } finally {
      loadingPreview.value = false
    }
  }

  /** choose is "Escolher este plano": the Dados de cobrança come first when the store has none, then the preview. */
  async function choose(choice: PlanChoice): Promise<void> {
    notice.value = null
    error.value = null
    if (billing.value?.details === undefined) {
      afterDetails.value = choice
      details.clear()
      detailsOpen.value = true
      return
    }
    await startChange(choice)
  }

  /** openDetails is "Alterar dados de cobrança". */
  function openDetails(): void {
    afterDetails.value = null
    details.clear()
    detailsOpen.value = true
  }

  /** closeDetails leaves the form; the choice that waited for it is dropped. */
  function closeDetails(): void {
    detailsOpen.value = false
    afterDetails.value = null
    details.clear()
  }

  /**
   * saveDetails is "Salvar dados": the checks first, then the call. A retry of
   * the same data reuses its key; changed data is a new intent. It resolves
   * whether the data were saved; the choice that waited for them goes on.
   */
  async function saveDetails(draft: DetailsDraft): Promise<boolean> {
    const body: BillingDetailsInput = toDetailsInput(draft)
    const intent = `details:${JSON.stringify(body)}`
    const saved = await details.attempt(
      detailsChecks(draft),
      { byCode: { ...billingProblems, invalid: 'Confira os campos destacados.' } },
      async () => {
        try {
          take(await setBillingDetails(api, body, keyFor(intent)))
        } catch (failure) {
          // Asaas's reason is the problem's title; the form says it above the fields.
          if (failure instanceof ApiError && failure.code === 'provider_refused') throw new ApiError(failure.status, { code: failure.code, title: `O Asaas recusou estes dados: ${failure.title.replace(/[.\s]+$/, '')}.` })
          throw failure
        }
        keys.delete(intent)
      },
    )
    if (!saved) return false
    detailsOpen.value = false
    notice.value = 'Dados de cobrança salvos.'
    const next = afterDetails.value
    afterDetails.value = null
    if (next !== null) await startChange(next)
    return true
  }

  /** changeNotice is what the Dono reads after a change, by what it did. */
  function changeNotice(choice: PlanChoice, answer: Billing): string {
    if (answer.state === 'trialing') return 'Plano escolhido para depois do teste.'
    if (answer.pendingChange !== undefined && answer.pendingChange.effectiveOn !== undefined) return `Mudança marcada para ${formatCivilDate(answer.pendingChange.effectiveOn)}.`
    if (answer.state === 'cancelled') return 'Fatura gerada. Pague-a para reativar a loja.'
    if (answer.state === 'suspended') return `Plano alterado para ${planName(choice.plan)}. A nova fatura aparece em instantes: pague-a para reativar a loja.`
    if (answer.state === 'past_due') return `Plano alterado para ${planName(choice.plan)}. A nova fatura aparece em instantes.`
    return `Plano alterado para ${planName(choice.plan)}.`
  }

  /** confirm is "Mudar agora", "Marcar mudança", "Escolher" or "Gerar fatura": it does what the preview said. It resolves whether it worked. */
  async function confirm(choice: PlanChoice): Promise<boolean> {
    const intent = `plan:${choice.plan}:${choice.cycle}:${choice.version}`
    changing.value = true
    changeError.value = null
    try {
      const answer = await changePlan(api, choice, keyFor(intent))
      keys.delete(intent)
      take(answer)
      closePreview()
      notice.value = changeNotice(choice, answer)
      await reloadInvoices()
      return true
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      if (failure.code === 'billing_details_required') {
        // The details were never saved, or another session removed them: ask for them, then come back to this choice.
        closePreview()
        afterDetails.value = choice
        details.clear()
        detailsOpen.value = true
        return false
      }
      changeError.value = failed(failure)
      return false
    } finally {
      changing.value = false
    }
  }

  /** run does one quick action on the subscription and keeps the answer; it resolves whether it worked. */
  async function run(call: (version: number) => Promise<Billing>, done: (answer: Billing) => string, onError: (message: string) => void): Promise<boolean> {
    const current = billing.value
    if (current === null) return false
    busy.value = true
    notice.value = null
    error.value = null
    try {
      const answer = await call(current.version)
      take(answer)
      notice.value = done(answer)
      await reloadInvoices()
      return true
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      onError(failed(failure))
      return false
    } finally {
      busy.value = false
    }
  }

  /** keepPlan is "Manter o plano atual": the change marked for later is withdrawn. */
  function keepPlan(): Promise<boolean> {
    return run((version) => cancelPlanChange(api, version), () => keptChange, (message) => (error.value = message))
  }

  /** keep is "Manter a assinatura": a pending cancel is withdrawn. */
  function keep(): Promise<boolean> {
    return run(
      (version) => keepSubscription(api, version),
      (answer) => (answer.state === 'trialing' || answer.periodEnd === undefined ? keptSubscription : `${keptSubscription} A próxima fatura vence em ${formatCivilDate(answer.periodEnd)}.`),
      (message) => (error.value = message),
    )
  }

  /** askCancel opens "Cancelar a assinatura?". */
  function askCancel(): void {
    cancelError.value = null
    cancelOpen.value = true
  }

  /** closeCancel leaves the confirmation. */
  function closeCancel(): void {
    cancelOpen.value = false
    cancelError.value = null
  }

  /** cancel is "Cancelar assinatura" in its confirmation: it takes effect at the date the confirmation named, or at once. */
  async function cancel(): Promise<boolean> {
    const done = await run(
      (version) => cancelSubscription(api, version),
      (answer) => {
        if (answer.state === 'cancelled' || answer.cancelOn === undefined) return 'Assinatura cancelada. A loja está suspensa.'
        return `Assinatura cancelada. A loja funciona até ${formatCivilDate(answer.cancelOn)}.`
      },
      (message) => (cancelError.value = message),
    )
    if (done) closeCancel()
    return done
  }

  /** openWindow opens Asaas's page in a new tab, if it is an http(s) address; anything else is ignored. */
  function openWindow(url: string): void {
    let parsed: URL
    try {
      parsed = new URL(url)
    } catch {
      return
    }
    if (parsed.protocol !== 'https:' && parsed.protocol !== 'http:') return
    window.open(parsed.href, '_blank', 'noopener')
  }

  /**
   * pay is "Pagar" (Pix, boleto or a card in full) and "Pagar em {n}x": the
   * backend prices it, never the client. Asaas's page opens in a new tab. A
   * retry of the same choice reuses its key; once it worked the key is dropped,
   * so a later payment of the same invoice is a new intent. It resolves whether
   * the page was made.
   */
  async function pay(invoice: BillingInvoice, body: PayInvoiceInput): Promise<boolean> {
    const intent = `pay:${invoice.id}:${body.mode}:${body.installments ?? 1}`
    paying.value = invoice.id
    payError.value = null
    paymentUrl.value = null
    notice.value = null
    error.value = null
    try {
      const answer = await payInvoice(api, invoice.id, body, keyFor(intent))
      keys.delete(intent)
      paymentUrl.value = answer.invoiceUrl
      openWindow(answer.invoiceUrl)
      notice.value = 'Quando o Asaas confirmar o pagamento, a fatura aparece como paga. O Pix confirma em instantes; o boleto, em até 3 dias úteis.'
      installmentsFor.value = null
      return true
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      payError.value = failed(failure)
      // The dialog of the instalments shows it there; a plain "Pagar" shows it above the list.
      if (installmentsFor.value === null) error.value = payError.value
      return false
    } finally {
      paying.value = null
    }
  }

  /** openInstallments is "Pagar no cartão em até 12x": the lines come from the backend, with the Acréscimo do cartão. */
  async function openInstallments(invoice: BillingInvoice): Promise<void> {
    installmentsFor.value = invoice
    lines.value = []
    linesError.value = null
    payError.value = null
    loadingLines.value = true
    try {
      const answer = await listInvoiceInstallments(api, invoice.id)
      if (installmentsFor.value?.id === invoice.id) lines.value = answer
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      if (installmentsFor.value?.id === invoice.id) linesError.value = failed(failure)
    } finally {
      loadingLines.value = false
    }
  }

  /** closeInstallments leaves "Em quantas vezes?". */
  function closeInstallments(): void {
    installmentsFor.value = null
    payError.value = null
  }

  return {
    billing,
    available,
    loadError,
    notice,
    error,
    busy,
    invoices,
    nextCursor,
    invoicesLoaded,
    invoicesError,
    loadingMoreInvoices,
    previewing,
    preview,
    previewError,
    loadingPreview,
    changing,
    changeError,
    detailsOpen,
    afterDetails,
    detailsBusy: details.submitting,
    detailsError: details.error,
    detailsFieldErrors: details.fieldErrors,
    paying,
    paymentUrl,
    installmentsFor,
    lines,
    linesError,
    loadingLines,
    payError,
    cancelOpen,
    cancelError,
    open,
    reload,
    refresh,
    loadMoreInvoices,
    choose,
    startChange,
    closePreview,
    confirm,
    openDetails,
    closeDetails,
    saveDetails,
    keepPlan,
    keep,
    askCancel,
    closeCancel,
    cancel,
    pay,
    openInstallments,
    closeInstallments,
  }
})
