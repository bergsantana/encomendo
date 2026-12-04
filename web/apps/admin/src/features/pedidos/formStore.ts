import {
  ApiError,
  changeOrder,
  type ChangedOrder,
  createOrder,
  type CreatedOrder,
  type Customer,
  type CustomerSummary,
  type DocumentInput,
  getCustomer,
  getItem,
  getLead,
  getKit,
  getOrder,
  getSettings,
  type Item,
  type ItemSummary,
  type Kit,
  type KitSummary,
  type Lead,
  listCustomers,
  listItems,
  listKits,
  listOrderCharges,
  newIdempotencyKey,
  type Order,
  type Quote,
  quoteOrder,
  quoteOrderShipping,
  sendTrackingLink,
  type ShippingQuote,
  type TenantSettings,
  type TermsInput,
  type UF,
} from '@encomendo/api'
import { type DocumentDraft, documentError, documentInput, documentLine, emptyDocument } from '@encomendo/ui'
import { defineStore } from 'pinia'
import { computed, reactive, ref, shallowRef, watch } from 'vue'

import { api } from '../../api'
import { type FieldCheck, useForm } from '../../composables/useForm'
import { errorMessage, issuesByField } from '../../errorMessage'
import { useSessionStore } from '../../stores/session'
import { customerChecks, emptyDraft } from '../clientes/customerForm'
import { searchTerm } from '../clientes/store'
import { useWordsStore } from '../../words'
import { centsToText, parseCents } from '../../format'
import { formatWhatsapp, whatsappDigits } from '../../phone'
import { openWhatsapp } from '../../openLink'
import {
  type CatalogOption,
  effectiveItems,
  emptyOrderDraft,
  type LineDraft,
  newAddressChoice,
  optionKey,
  type OrderDraft,
  termsChecks,
  termsFromOrder,
  toLineRequest,
  toTerms,
  wholeQuantity,
} from './orderForm'
import { optionName, shippingProblems } from '../../shippingLabels'
import { pickOf, quoteFingerprint, type ShippingPick, withShipping } from './shippingQuote'

const quoteDelayMs = 300
const searchSize = 20
const conflictMessage = 'Outra pessoa alterou este pedido. Recarregue para ver a versão atual.'
const quoteChangedMessage = 'O frete mudou. Confira o novo valor e salve de novo.'
const optionGoneMessage = 'Esta opção de frete não está mais disponível. Escolha outra.'
const needsAddressMessage = 'Escolha o endereço de entrega para calcular o frete.'

/** termsFieldOf maps the field of an API error to the form field it is about, or null for one the form has no place for. */
function termsFieldOf(apiField: string): string | null {
  const name = apiField.toLowerCase()
  const known: [string, string][] = [
    ['discount', 'discount'],
    ['freight', 'freight'],
    ['address', 'address'],
    ['deposit', 'depositPercent'],
    ['assembly', 'assemblyDays'],
    ['safety', 'safetyMarginDays'],
  ]
  return known.find(([part]) => name.includes(part))?.[1] ?? null
}

/**
 * addressFieldOf maps the field of an API error about the new address,
 * `terms.newAddress.cep`, to the field the address fields of Clientes read,
 * `addresses[0].cep`; `terms.newAddress` (the limit of 10 addresses) is
 * `addresses`. It is null for any other field.
 */
function addressFieldOf(apiField: string): string | null {
  if (apiField === 'terms.newAddress') return 'addresses'
  const match = /^terms\.newAddress\.(\w+)$/.exec(apiField)
  return match === null ? null : `addresses[0].${match[1]}`
}

/** MissingOption is a required option of a line that has no choice yet. */
export interface MissingOption {
  field: string
  name: string
}

/**
 * useOrderFormStore backs "Novo pedido" and "Alterar pedido": the customer,
 * the lines with their swaps and options, the terms, and the quote. Totals,
 * deposit and dates are never added up here: `POST /orders/quote` prices the
 * form 300 ms after the last edit and only its newest answer is kept. One
 * `Idempotency-Key` is made per save and kept for its retries; it is made
 * again only when the body changes (ADR 0030).
 */
export const useOrderFormStore = defineStore('orderForm', () => {
  const session = useSessionStore()

  const order = shallowRef<Order | null>(null)
  /** hasOpenCharge is true when the order being changed has an open Cobrança, which saving new values cancels (ADR 0039 section 6). */
  const hasOpenCharge = ref(false)
  const loading = ref(false)
  const loadError = ref<string | null>(null)
  const settings = shallowRef<TenantSettings | null>(null)
  const customer = shallowRef<Customer | null>(null)
  /** newCustomer is the "Novo cliente" typed for this order, with its CPF or CNPJ: the API makes it (or finds it by WhatsApp) with the order. */
  const newCustomer = shallowRef<{ name: string; phone: string; document: DocumentInput } | null>(null)
  /** orderDocument is the CPF or CNPJ typed for a customer who has none yet; the order saves it on the customer too (ADR 0042). */
  const orderDocument = ref<DocumentDraft>(emptyDocument())
  /**
   * lead is the Interessado "Criar pedido" came from (ADR 0043): the order is made for it and the save sends its `leadId`, so the server moves it to
   * "Virou pedido" in the same transaction. It stays for the life of the form, even if another customer is chosen.
   */
  const lead = shallowRef<Lead | null>(null)
  /** leadReadError is why the Interessado of the address could not be used: not found, or its data were erased. The order is then made without it. */
  const leadReadError = ref<string | null>(null)
  /** prefill is the "Novo cliente" the Interessado's name and WhatsApp start, for the picker to open with; null when there is none or a customer was found for it. */
  const prefill = shallowRef<{ name: string; phone: string } | null>(null)
  const draft = reactive<OrderDraft>(emptyOrderDraft())
  const kits = shallowRef<Record<string, Kit>>({})
  const items = shallowRef<Record<string, Item>>({})
  /** archivedNames are the items or kits the last answer named as archived (`item_unavailable`). */
  const archivedNames = ref<string[]>([])

  const quote = shallowRef<Quote | null>(null)
  const quoting = ref(false)
  const quoteError = ref<string | null>(null)
  const quoteIssues = ref<Record<string, string>>({})

  /** shippingQuote is the last "Calcular frete" answer: the options, cheapest first, and why Melhor Envio gave none. */
  const shippingQuote = shallowRef<ShippingQuote | null>(null)
  const shippingCalculating = ref(false)
  const shippingError = ref<string | null>(null)
  /** pick is the option the form took; the order's own earlier choice is `order.shipping`, until someone picks again. */
  const pick = shallowRef<ShippingPick | null>(null)
  /** shippingAnchor is what the chosen frete was quoted for (`quoteFingerprint`); null for a choice the order came with already stale. */
  const shippingAnchor = ref<string | null>(null)
  /** quotedFor is what the last "Calcular frete" was asked for, so choosing from it anchors the frete to those lines and that CEP. */
  let quotedFor = ''
  let shippingRead = 0

  const form = useForm()
  const conflict = ref(false)
  const created = shallowRef<CreatedOrder | null>(null)
  const changed = shallowRef<ChangedOrder | null>(null)
  const notice = ref<string | null>(null)

  const customerResults = shallowRef<CustomerSummary[]>([])
  const customerSearching = ref(false)
  const customerForm = useForm()
  /** needsDocument is true for a new order of an existing customer who has no CPF or CNPJ: the form asks it (ADR 0042). */
  const needsDocument = computed(() => order.value === null && customer.value !== null && customer.value.document === undefined)
  /** chosenDocument is the customer's document as a line, whole or masked as the API gave it, or null when there is none to show. */
  const chosenDocument = computed(() => {
    if (customer.value?.document !== undefined) return documentLine(customer.value.document)
    return newCustomer.value === null ? null : documentLine({ ...newCustomer.value.document, masked: '' })
  })

  const catalogResults = shallowRef<{ kits: KitSummary[]; items: ItemSummary[] }>({ kits: [], items: [] })
  const catalogSearching = ref(false)
  const catalogError = ref<string | null>(null)

  let saveKey: string | null = null
  let saveBody = ''
  let initial = ''
  let timer: ReturnType<typeof setTimeout> | undefined
  let latest = 0
  let controller: AbortController | undefined
  let searchRead = 0
  let catalogRead = 0

  const mode = computed<'new' | 'change'>(() => (order.value === null ? 'new' : 'change'))
  const canManage = computed(() => session.can('order:manage'))

  /** needsApproval is true while the order being changed was paid: the seller confirms the customer agreed. */
  const needsApproval = computed(() => order.value?.editable === 'approval')

  // ---- Frete (ADR 0038) ----

  /** deliveryAddress is the CEP and UF of where the order goes, or null for a pickup or while no address is chosen. */
  const deliveryAddress = computed<{ cep: string; state: UF | '' } | null>(() => {
    if (draft.terms.handover !== 'delivery') return null
    if (draft.terms.addressId === newAddressChoice) {
      const typed = draft.terms.newAddress
      return typed.cep.replace(/\D/g, '').length === 8 ? { cep: typed.cep, state: typed.state } : null
    }
    const chosen = customer.value?.addresses.find((address) => address.id === draft.terms.addressId)
    return chosen === undefined ? null : { cep: chosen.cep, state: chosen.state }
  })

  function currentFingerprint(): string {
    return quoteFingerprint(draft.lines.map(toLineRequest), deliveryAddress.value?.cep ?? '')
  }

  /** hasShippingChoice is true when a frete option is in play: one picked now, or the order's own, on a delivery. */
  const hasShippingChoice = computed(() => draft.terms.handover === 'delivery' && (pick.value !== null || order.value?.shipping != null))

  /** shippingStale is "Os itens mudaram. Recalcular frete?": the lines or the address changed since the frete was quoted. The frete stays until someone recalculates. */
  const shippingStale = computed(() => hasShippingChoice.value && (shippingAnchor.value === null || shippingAnchor.value !== currentFingerprint()))

  /** shippingName is the option the frete came from: "Correios SEDEX" or the store's rule name. */
  const shippingName = computed(() => {
    if (!hasShippingChoice.value) return null
    if (pick.value !== null) return pick.value.name
    return order.value?.shipping == null ? null : optionName(order.value.shipping)
  })

  /** freightAdjustedFrom is the quoted price when staff typed another frete ("Frete ajustado: a cotação era R$ {valor}."), or null while Frete is the option's. */
  const freightAdjustedFrom = computed(() => {
    if (!hasShippingChoice.value) return null
    const quoted = pick.value?.priceCents ?? order.value?.shipping?.price.cents
    if (quoted === undefined) return null
    return (parseCents(draft.terms.freight) ?? 0) === quoted ? null : quoted
  })

  /** termsWithShipping adds the chosen frete option to the terms of a save; a pickup carries none and drops the order's own. */
  function termsWithShipping(terms: TermsInput, forQuote: boolean): TermsInput {
    const delivery = draft.terms.handover === 'delivery'
    // The price of the order's Resumo follows the typed frete while the option is stale: asking the server for an option quoted for other lines would only be refused.
    const chosen = delivery && !(forQuote && shippingStale.value) ? pick.value : null
    return withShipping(terms, chosen, !delivery && order.value?.shipping != null)
  }

  // ---- Quote ----

  /** missingOptions lists the required options of a line that have no choice. */
  function missingOptions(line: LineDraft): MissingOption[] {
    const missing: MissingOption[] = []
    const kit = kits.value[line.catalogId]
    for (const itemId of effectiveItems(line, kit)) {
      for (const option of items.value[itemId]?.options ?? []) {
        if (option.required && line.choices[optionKey(itemId, option.id)] === undefined) {
          missing.push({ field: `option.${line.key}.${itemId}.${option.id}`, name: option.name })
        }
      }
    }
    return missing
  }

  const access = computed(() => ({ canManage: canManage.value }))

  /**
   * fieldErrors are the messages next to the fields: what the last save
   * found wrong, and what the quote's refusal said about a field of "Entrega"
   * or "Valores" (the API names them `terms.discountCents` and the like).
   */
  const fieldErrors = computed<Record<string, string>>(() => {
    const fromApi: Record<string, string> = {}
    const refused = { ...quoteIssues.value, ...Object.fromEntries(Object.entries(form.fieldErrors.value).filter(([field]) => field.startsWith('terms.'))) }
    for (const [apiField, message] of Object.entries(refused)) {
      const field = addressFieldOf(apiField) ?? termsFieldOf(apiField)
      if (field !== null) fromApi[field] ??= message
    }
    const own = Object.entries(form.fieldErrors.value).filter(([field]) => !field.startsWith('terms.'))
    return { ...fromApi, ...Object.fromEntries(own) }
  })

  /** leadError is why the Interessado cannot be used: what reading it found, or the server's answer on `leadId` when saving. */
  const leadError = computed(() => fieldErrors.value.leadId ?? leadReadError.value)

  /** documentFieldError is what the check or the API said about the CPF or CNPJ: `document.value` for a customer found, `newCustomer.document.value` for a new one. */
  const documentFieldError = computed(() => fieldErrors.value.document ?? fieldErrors.value['document.value'] ?? fieldErrors.value['newCustomer.document.value'] ?? null)

  /**
   * quoteBody is what the quote is asked for, or null while the form cannot
   * be priced yet: no lines, a quantity or value that is not a number, a
   * required option without a choice, or the details of an item still loading.
   */
  const quoteBody = computed(() => {
    if (draft.lines.length === 0) return null
    if (draft.lines.some((line) => (line.kind === 'item' && wholeQuantity(line.quantity) === null) || missingOptions(line).length > 0)) return null
    if (draft.lines.some((line) => line.kind === 'kit' && kits.value[line.catalogId] === undefined)) return null
    if (termsChecks(draft.terms, access.value).some(([, value, , isValid = (text: string) => text !== '']) => !isValid(value))) return null
    return {
      lines: draft.lines.map(toLineRequest),
      terms: termsWithShipping(toTerms(draft.terms, access.value), true),
      ...(order.value === null ? {} : { orderId: order.value.id }),
    }
  })

  async function runQuote(body: NonNullable<typeof quoteBody.value>): Promise<void> {
    const mine = ++latest
    controller?.abort()
    controller = new AbortController()
    try {
      const answer = await quoteOrder(api, body, { signal: controller.signal })
      if (mine !== latest) return
      quote.value = answer
      quoteError.value = null
      quoteIssues.value = {}
      archivedNames.value = []
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      // A newer edit is already being priced: this answer is stale, whatever it says.
      if (mine !== latest) return
      quote.value = null
      quoteIssues.value = issuesByField(failure)
      quoteError.value = errorMessage(failure, { item_unavailable: unavailableMessage(failure), shipping_quote_changed: quoteChangedMessage, shipping_option_gone: optionGoneMessage })
      if (failure.code === 'shipping_quote_changed' || failure.code === 'shipping_option_gone') refreshShipping(failure)
      archivedNames.value = failure.code === 'item_unavailable' ? failure.references.map((reference) => reference.name) : []
    } finally {
      if (mine === latest) quoting.value = false
    }
  }

  watch(
    () => JSON.stringify(quoteBody.value),
    () => {
      clearTimeout(timer)
      latest += 1
      controller?.abort()
      const body = quoteBody.value
      quote.value = null
      quoteError.value = null
      quoteIssues.value = {}
      quoting.value = body !== null
      if (body !== null) timer = setTimeout(() => void runQuote(body), quoteDelayMs)
    },
  )

  // ---- Frete ----

  /** canCalculateShipping is true when the form holds a delivery that can be priced: lines the quote accepts. The address is checked when "Calcular frete" is pressed, so the sentence about it can be shown. */
  const canCalculateShipping = computed(() => draft.terms.handover === 'delivery' && quoteBody.value !== null)

  /**
   * calculateShipping is "Calcular frete": the options for the lines and the
   * CEP of the chosen address. Nothing is saved; the options are cached by the
   * server for ten minutes, so saving reads the same one.
   */
  async function calculateShipping(): Promise<void> {
    shippingError.value = null
    const address = deliveryAddress.value
    if (address === null) {
      shippingError.value = needsAddressMessage
      return
    }
    if (quoteBody.value === null) return
    const mine = ++shippingRead
    const asked = currentFingerprint()
    shippingCalculating.value = true
    try {
      const answer = await quoteOrderShipping(api, {
        lines: draft.lines.map(toLineRequest),
        cep: address.cep.replace(/\D/g, ''),
        ...(address.state === '' ? {} : { state: address.state }),
        ...(order.value === null ? {} : { orderId: order.value.id }),
      })
      if (mine !== shippingRead) return
      shippingQuote.value = answer
      quotedFor = asked
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      if (mine === shippingRead) shippingError.value = errorMessage(failure, shippingProblems)
    } finally {
      if (mine === shippingRead) shippingCalculating.value = false
    }
  }

  /** chooseShipping takes an option of the last quote: "Frete" gets its price and the form remembers what it was quoted for. */
  function chooseShipping(optionId: string): void {
    const option = shippingQuote.value?.options.find((candidate) => candidate.id === optionId)
    if (option === undefined) return
    pick.value = pickOf(option)
    draft.terms.freight = centsToText(option.price.cents)
    shippingAnchor.value = quotedFor
  }

  /** keepShipping is "Manter R$ {valor}": the frete stays as it is and the question goes away until the next change. */
  function keepShipping(): void {
    shippingAnchor.value = currentFingerprint()
  }

  function forgetShipping(): void {
    shippingRead += 1
    shippingQuote.value = null
    shippingCalculating.value = false
    shippingError.value = null
    pick.value = null
    shippingAnchor.value = null
    quotedFor = ''
  }

  /**
   * refreshShipping takes the options a refused save sent back: a price that
   * moved updates the chosen option and "Frete" to the new one, to confirm and
   * save again; an option no longer offered is dropped.
   */
  function refreshShipping(failure: ApiError): void {
    if (failure.code === 'shipping_option_gone') {
      pick.value = null
      return
    }
    const fresh = failure.shippingQuote
    if (fresh === undefined) return
    shippingQuote.value = fresh
    const same = fresh.options.find((option) => option.id === pick.value?.optionId)
    if (same === undefined) {
      pick.value = null
      return
    }
    pick.value = pickOf(same)
    draft.terms.freight = centsToText(same.price.cents)
  }

  // ---- Catalog ----

  async function ensureItems(ids: readonly string[]): Promise<void> {
    const missing = [...new Set(ids)].filter((id) => items.value[id] === undefined)
    const read = await Promise.all(missing.map((id) => getItem(api, id)))
    items.value = { ...items.value, ...Object.fromEntries(read.map((item) => [item.id, item])) }
  }

  async function ensureKit(id: string): Promise<Kit> {
    const known = kits.value[id]
    if (known !== undefined) return known
    const kit = await getKit(api, id)
    await ensureItems(kit.items.flatMap((item) => [item.itemId, ...item.alternativeItemIds]))
    kits.value = { ...kits.value, [id]: kit }
    return kit
  }

  /** searchCatalog reads the kits or the items that match a name, for "Adicionar kit" and "Adicionar item". */
  async function searchCatalog(what: 'kits' | 'items', text: string): Promise<void> {
    const read = ++catalogRead
    catalogSearching.value = true
    catalogError.value = null
    const q = text.trim() === '' ? undefined : text.trim()
    try {
      const found = what === 'kits' ? (await listKits(api, { q, limit: searchSize })).items : (await listItems(api, { q, limit: searchSize })).items
      if (read !== catalogRead) return
      catalogResults.value = what === 'kits' ? { kits: found as KitSummary[], items: [] } : { kits: [], items: found as ItemSummary[] }
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      if (read === catalogRead) catalogError.value = errorMessage(failure)
    } finally {
      if (read === catalogRead) catalogSearching.value = false
    }
  }

  let lineCount = 0
  function nextKey(): string {
    lineCount += 1
    return `line-${lineCount}`
  }

  /** addKit puts a kit in the order, with its items and alternatives read for the swaps and options. */
  async function addKit(kitId: string): Promise<boolean> {
    try {
      const kit = await ensureKit(kitId)
      draft.lines.push({ key: nextKey(), kind: 'kit', catalogId: kit.id, name: kit.name, quantity: '1', swaps: {}, choices: {} })
      return true
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      catalogError.value = errorMessage(failure)
      return false
    }
  }

  /** addItem puts a loose item in the order, with its options read. */
  async function addItem(itemId: string): Promise<boolean> {
    try {
      await ensureItems([itemId])
      const item = items.value[itemId]
      if (item === undefined) return false
      draft.lines.push({ key: nextKey(), kind: 'item', catalogId: item.id, name: item.name, quantity: '1', swaps: {}, choices: {} })
      return true
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      catalogError.value = errorMessage(failure)
      return false
    }
  }

  function removeLine(key: string): void {
    const index = draft.lines.findIndex((line) => line.key === key)
    if (index >= 0) draft.lines.splice(index, 1)
  }

  /** swap puts `withItemId` in the place of a kit's item, or the original back when it is ''. The options of the item that left are forgotten. */
  function swap(key: string, itemId: string, withItemId: string): void {
    const line = draft.lines.find((candidate) => candidate.key === key)
    if (line === undefined) return
    const leaving = line.swaps[itemId] ?? itemId
    line.choices = Object.fromEntries(Object.entries(line.choices).filter(([choice]) => !choice.startsWith(`${leaving}:`)))
    const kept = Object.entries(line.swaps).filter(([original]) => original !== itemId)
    line.swaps = Object.fromEntries(withItemId === '' || withItemId === itemId ? kept : [...kept, [itemId, withItemId]])
  }

  /** choose records the client's choice of an option, or clears it when `choiceId` is ''. */
  function choose(key: string, itemId: string, option: CatalogOption, choiceId: string): void {
    const line = draft.lines.find((candidate) => candidate.key === key)
    if (line === undefined) return
    const chosenKey = optionKey(itemId, option.id)
    const kept = Object.entries(line.choices).filter(([existing]) => existing !== chosenKey)
    line.choices = Object.fromEntries(choiceId === '' ? kept : [...kept, [chosenKey, choiceId]])
  }

  // ---- Customer ----

  /** searchCustomers reads the customers matching "Buscar cliente" (a name or a WhatsApp number). */
  async function searchCustomers(text: string): Promise<void> {
    const read = ++searchRead
    customerSearching.value = true
    try {
      const page = await listCustomers(api, { q: searchTerm(text), limit: searchSize })
      if (read === searchRead) customerResults.value = page.items
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      if (read === searchRead) customerForm.error.value = errorMessage(failure)
    } finally {
      if (read === searchRead) customerSearching.value = false
    }
  }

  function useCustomer(chosen: Customer): void {
    customer.value = chosen
    newCustomer.value = null
    orderDocument.value = emptyDocument()
    draft.terms.addressId = ''
    customerResults.value = []
    customerForm.clear()
  }

  /** chooseCustomer reads the customer with the addresses and puts it on the order. */
  async function chooseCustomer(customerId: string): Promise<void> {
    try {
      useCustomer(await getCustomer(api, customerId))
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      customerForm.error.value = errorMessage(failure)
    }
  }

  /** clearCustomer takes the customer off the order to choose another. */
  function clearCustomer(): void {
    customer.value = null
    newCustomer.value = null
    orderDocument.value = emptyDocument()
    draft.terms.addressId = ''
  }

  /**
   * useNewCustomer takes the "Novo cliente" (Nome, WhatsApp and CPF ou CNPJ)
   * for the order after checking them. Nothing is saved yet: the order's save
   * makes the customer, or finds the one that has this WhatsApp, in the same
   * transaction (`newCustomer`).
   */
  function useNewCustomer(name: string, phone: string, document: DocumentDraft): boolean {
    const typed = { ...emptyDraft(), name, phone, document }
    const wrong = customerChecks(typed).filter(([field, value, , isValid = (text: string) => text !== '']) => ['name', 'phone', 'document'].includes(field) && !isValid(value))
    customerForm.clear()
    if (wrong.length > 0) {
      customerForm.fieldErrors.value = Object.fromEntries(wrong.map(([field, , message]) => [field, message]))
      customerForm.error.value = 'Confira os campos destacados.'
      return false
    }
    customer.value = null
    newCustomer.value = { name: name.trim(), phone: whatsappDigits(phone), document: documentInput(document) }
    draft.terms.addressId = ''
    customerResults.value = []
    return true
  }

  // ---- Starting ----

  function reset(): void {
    clearTimeout(timer)
    latest += 1
    controller?.abort()
    order.value = null
    hasOpenCharge.value = false
    customer.value = null
    newCustomer.value = null
    orderDocument.value = emptyDocument()
    lead.value = null
    leadReadError.value = null
    prefill.value = null
    Object.assign(draft, emptyOrderDraft())
    quote.value = null
    quoting.value = false
    quoteError.value = null
    quoteIssues.value = {}
    archivedNames.value = []
    form.clear()
    customerForm.clear()
    conflict.value = false
    created.value = null
    changed.value = null
    notice.value = null
    loadError.value = null
    customerResults.value = []
    catalogResults.value = { kits: [], items: [] }
    saveKey = null
    saveBody = ''
    forgetShipping()
  }

  async function readSettings(): Promise<void> {
    try {
      settings.value = await getSettings(api)
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      // The defaults are only hints; the form works without them.
    }
  }

  function snapshot(): string {
    return JSON.stringify({ customer: customer.value?.id ?? null, newCustomer: newCustomer.value, document: orderDocument.value, lines: draft.lines.map((line) => [line.kind, line.catalogId, line.quantity, line.swaps, line.choices]), terms: draft.terms, pick: pick.value?.optionId ?? null, approved: draft.customerApproved })
  }

  /** stop cancels the quote still waiting or in flight, for when the form is left. */
  function stop(): void {
    clearTimeout(timer)
    latest += 1
    controller?.abort()
    quoting.value = false
  }

  /**
   * readLead reads the Interessado "Criar pedido" opened this form for. A
   * customer of the store with the same WhatsApp is chosen at once ("Já é
   * cliente"); otherwise "Novo cliente" starts with the name and the WhatsApp,
   * and the CPF or CNPJ is asked there as for any new customer (ADR 0042). One
   * that cannot be found or whose data were erased is told, and the order goes
   * ahead without it.
   */
  async function readLead(leadId: string): Promise<void> {
    try {
      const found = await getLead(api, leadId)
      if (found.anonymized) {
        leadReadError.value = 'Os dados deste interessado foram apagados.'
        return
      }
      lead.value = found
      if (found.customer !== undefined) await chooseCustomer(found.customer.id)
      else if (found.name !== undefined && found.phone !== undefined) prefill.value = { name: found.name, phone: formatWhatsapp(found.phone) }
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      leadReadError.value = failure.status === 404 ? 'Este interessado não foi encontrado.' : errorMessage(failure)
    }
  }

  /** startNew opens an empty "Novo pedido", or one for an Interessado when `leadId` is given. */
  async function startNew(leadId?: string): Promise<void> {
    reset()
    await Promise.all([readSettings(), leadId === undefined ? undefined : readLead(leadId)])
    initial = snapshot()
  }

  /**
   * lineFromOrder rebuilds a line of the order for the form: the kit with its
   * swaps (a kit line is one kit), or the loose item, with the options the client chose.
   */
  function lineFromOrder(source: Order, index: number): LineDraft | null {
    const line = source.lines[index]
    if (line === undefined) return null
    const lineItems = source.items.filter((item) => item.lineId === line.id)
    const choices: Record<string, string> = {}
    for (const item of lineItems) {
      for (const chosen of item.options) choices[optionKey(item.catalogItemId, chosen.optionId)] = chosen.choiceId
    }
    if (line.kit === null) {
      const only = lineItems[0]
      if (only === undefined) return null
      return { key: nextKey(), kind: 'item', catalogId: only.catalogItemId, name: only.name, quantity: String(only.quantity), swaps: {}, choices }
    }
    const swaps = Object.fromEntries(line.kit.swaps.map((swapped) => [swapped.removedItemId, swapped.addedItemId]))
    return { key: nextKey(), kind: 'kit', catalogId: line.kit.id, name: line.kit.name, quantity: '1', swaps, choices }
  }

  /**
   * readOpenCharge says whether the order has an open Cobrança, which a save
   * that changes the values cancels. A store without online payment answers
   * 404 and a role without the right a refusal; either way there is nothing to
   * warn about, so a failed read only leaves the warning out.
   */
  async function readOpenCharge(orderId: string): Promise<boolean> {
    try {
      return (await listOrderCharges(api, orderId)).items.some((charge) => charge.state === 'open')
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      return false
    }
  }

  /** startChange reads the order and fills the form with it ("Alterar pedido"). */
  async function startChange(orderId: string): Promise<void> {
    reset()
    loading.value = true
    try {
      const [read, openCharge] = await Promise.all([getOrder(api, orderId), readOpenCharge(orderId), readSettings()])
      const kitIds = read.lines.flatMap((line) => (line.kit === null ? [] : [line.kit.id]))
      await Promise.all(kitIds.map(ensureKit))
      await ensureItems(read.items.map((item) => item.catalogItemId))
      const found = await getCustomer(api, read.customer.id)
      order.value = read
      hasOpenCharge.value = openCharge
      customer.value = found
      draft.lines = read.lines.flatMap((_line, index) => lineFromOrder(read, index) ?? [])
      draft.terms = termsFromOrder(read)
      // A choice the server already calls stale stays stale until someone recalculates; any other is quoted for the lines the order came with.
      shippingAnchor.value = read.shipping == null || read.shipping.stale ? null : currentFingerprint()
      initial = snapshot()
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      loadError.value = errorMessage(failure, { not_found: 'Pedido não encontrado.' })
    } finally {
      loading.value = false
    }
  }

  /** dirty is true when the form holds edits that were not saved, so leaving asks "Descartar as alterações?". */
  const dirty = computed(() => created.value === null && changed.value === null && snapshot() !== initial)

  // ---- Saving ----

  function unavailableMessage(failure: ApiError): string {
    const names = failure.references.map((reference) => reference.name)
    if (names.length === 0) return 'Um item ou kit do pedido está arquivado.'
    return names.map((name) => `${name} está arquivado e não pode entrar no pedido.`).join(' ')
  }

  function saveChecks(): FieldCheck[] {
    const checks: FieldCheck[] = [['lines', String(draft.lines.length), 'Adicione ao menos um item ou kit.', (count) => count !== '0']]
    if (order.value === null) checks.unshift(['customer', customer.value?.id ?? newCustomer.value?.phone ?? '', 'Informe o cliente do pedido.'])
    if (needsDocument.value) checks.push(['document', orderDocument.value.value, documentError(orderDocument.value) ?? '', () => documentError(orderDocument.value) === null])
    for (const line of draft.lines) {
      if (line.kind === 'item') checks.push([`quantity.${line.key}`, line.quantity, 'Use uma quantidade de 1 a 99.', (text) => wholeQuantity(text) !== null])
      for (const missing of missingOptions(line)) checks.push([missing.field, '', `Escolha ${missing.name}.`])
    }
    checks.push(['address', draft.terms.handover === 'delivery' ? draft.terms.addressId : 'pickup', 'Escolha o endereço de entrega.'])
    if (needsApproval.value) checks.push(['approval', draft.customerApproved ? 'yes' : '', 'Confirme que o cliente aprovou a mudança.'])
    return [...checks, ...termsChecks(draft.terms, access.value)]
  }

  /** keyFor makes the key of this save, and keeps it while the body stays the same, so a retry is answered with the first result. */
  function keyFor(body: unknown): string {
    const text = JSON.stringify(body)
    if (saveKey === null || text !== saveBody) {
      saveKey = newIdempotencyKey()
      saveBody = text
    }
    return saveKey
  }

  async function submit(sendToCustomer: boolean): Promise<void> {
    const lines = draft.lines.map(toLineRequest)
    const terms = termsWithShipping(toTerms(draft.terms, access.value), false)
    const current = order.value
    if (current !== null) {
      changed.value = await changeOrder(api, current.id, { lines, terms, customerApproved: draft.customerApproved, version: current.version })
      return
    }
    const who = customer.value === null ? { newCustomer: newCustomer.value ?? undefined } : { customerId: customer.value.id, ...(needsDocument.value ? { document: documentInput(orderDocument.value) } : {}) }
    const body = { ...who, lines, terms, sendToCustomer, ...(lead.value === null ? {} : { leadId: lead.value.id }) }
    created.value = await createOrder(api, body, keyFor(body))
    saveKey = null
  }

  /**
   * save creates the order, or saves the change, and resolves whether it
   * worked. With `sendToCustomer` the order goes to its next status and the
   * answer's wa.me link opens. A refusal stays on the form with its message;
   * the idempotency key stays too, so pressing "Salvar" again is a retry.
   */
  async function save(sendToCustomer: boolean): Promise<boolean> {
    conflict.value = false
    archivedNames.value = []
    const saved = await form.attempt(
      saveChecks(),
      { byCode: { version_conflict: conflictMessage, shipping_quote_changed: quoteChangedMessage, shipping_option_gone: optionGoneMessage, order_not_editable: `Este pedido já está em ${useWordsStore().words.assembly} e não pode mais ser alterado.` } },
      async () => {
        try {
          await submit(sendToCustomer)
        } catch (failure) {
          if (failure instanceof ApiError) onSaveRefused(failure)
          throw failure
        }
      },
    )
    if (!saved) {
      if (archivedNames.value.length > 0) form.error.value = archivedNames.value.map((name) => `${name} está arquivado e não pode entrar no pedido.`).join(' ')
      return false
    }
    const url = created.value?.whatsappUrl
    if (sendToCustomer && url !== undefined) openWhatsapp(url)
    return true
  }

  function onSaveRefused(failure: ApiError): void {
    conflict.value = failure.code === 'version_conflict'
    if (failure.code === 'item_unavailable') archivedNames.value = failure.references.map((reference) => reference.name)
    if (failure.code === 'shipping_quote_changed' || failure.code === 'shipping_option_gone') refreshShipping(failure)
    // The same key with another body is a new action: the next try makes a new key.
    if (failure.code === 'idempotency_key_reused') saveKey = null
  }

  /** reload reads the order again after a version conflict, keeping nothing of the lost edits. */
  async function reload(): Promise<void> {
    const current = order.value
    if (current !== null) await startChange(current.id)
  }

  /** sendTracking opens WhatsApp with the tracking link of the order just created; a draft saved without sending asks for a new link first. */
  async function sendTracking(): Promise<void> {
    const made = created.value
    if (made === null) return
    if (made.whatsappUrl !== undefined) {
      openWhatsapp(made.whatsappUrl)
      return
    }
    try {
      const link = await sendTrackingLink(api, made.order.id)
      created.value = { order: made.order, trackingUrl: link.trackingUrl, whatsappUrl: link.whatsappUrl }
      openWhatsapp(link.whatsappUrl)
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      notice.value = errorMessage(failure)
    }
  }

  /** openChangeMessage opens the wa.me link that tells the customer about a paid order's change. */
  function openChangeMessage(): void {
    const url = changed.value?.whatsappUrl
    if (url !== undefined) openWhatsapp(url)
  }

  return {
    order,
    mode,
    loading,
    loadError,
    settings,
    customer,
    draft,
    kits,
    items,
    quote,
    quoting,
    quoteError,
    quoteIssues,
    archivedNames,
    needsApproval,
    canManage,
    newCustomer,
    orderDocument,
    lead,
    leadError,
    prefill,
    needsDocument,
    chosenDocument,
    documentFieldError,
    saving: form.submitting,
    formError: form.error,
    fieldErrors,
    conflict,
    created,
    changed,
    notice,
    dirty,
    customerResults,
    customerSearching,
    customerError: customerForm.error,
    customerFieldErrors: customerForm.fieldErrors,
    catalogResults,
    catalogSearching,
    catalogError,
    missingOptions,
    hasOpenCharge,
    shippingQuote,
    shippingCalculating,
    shippingError,
    shippingName,
    shippingStale,
    freightAdjustedFrom,
    canCalculateShipping,
    pick,
    calculateShipping,
    chooseShipping,
    keepShipping,
    startNew,
    startChange,
    stop,
    reload,
    searchCatalog,
    addKit,
    addItem,
    removeLine,
    swap,
    choose,
    searchCustomers,
    chooseCustomer,
    clearCustomer,
    useNewCustomer,
    save,
    sendTracking,
    openChangeMessage,
  }
})
