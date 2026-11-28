import {
  addRestockLine,
  adjustStock,
  ApiError,
  getItem,
  listItems,
  listStock,
  listStockMovements,
  newIdempotencyKey,
  recordStockCount,
  recordStockEntry,
  setStockMinimum,
  type StockItem,
  type StockMovement,
  type StockReview,
} from '@encomendo/api'
import { defineStore } from 'pinia'
import { computed, ref, shallowRef } from 'vue'

import { api } from '../../api'
import { type FieldCheck, type FormMessages, useForm } from '../../composables/useForm'
import { errorMessage, issuesByField } from '../../errorMessage'
import { useSessionStore } from '../../stores/session'
import { useStoreFeaturesStore } from '../../stores/storeFeatures'
import { countRequest, differences, parseWhole, rowProblems } from './count'
import {
  adjustDone,
  belowReservedMessage,
  chooseItemMessage,
  chooseOption,
  conflictMessage,
  countDone,
  entryDone,
  maxQuantityMessage,
  minimumSaved,
  noMainSupplierMessage,
  quantityMessage,
  reasonMessage,
  restockDone,
  restockPendingMessage,
  sameQuantityMessage,
  stockMovedMessage,
  stockName,
  stockOffMessage,
  wholeNumberMessage,
} from './labels'

const movementsPageSize = 30
const catalogSearchSize = 100

/** EstoqueTab is a tab of Estoque; `?tab=` carries it. */
export type EstoqueTab = 'itens' | 'contagem'

/** StockFilter is the "Todos" / "Estoque baixo" filter of Itens. */
export type StockFilter = 'all' | 'low'

/** Notice is what the last action did, kept on the screen until the next one; "Ver em Compras" goes with a restock. */
export interface Notice {
  text: string
  seeInCompras: boolean
}

/** SplitOption is an option of a catalog item marked "Separa o estoque", with the choices a person picks one of. */
export interface SplitOption {
  optionId: string
  name: string
  choices: { id: string; label: string }[]
}

/** EntryTarget is the Estoque item picked in "Entrada": what the catalog says splits its stock. */
export interface EntryTarget {
  catalogItemId: string
  name: string
  options: SplitOption[]
}

/** EntryDraft is what the "Entrada" sheet holds besides the item (`entryTarget`): one choice per split option, the quantity and the note. */
export interface EntryDraft {
  /** picked is the chosen choice id by option id. */
  picked: Record<string, string>
  quantity: string
  note: string
}

/** AdjustDraft is what the "Ajustar" sheet holds. */
export interface AdjustDraft {
  onHand: string
  reason: string
  note: string
}

/** RestockInfo is what "Repor estoque" learned from the catalog about the item's main supplier. */
export interface RestockInfo {
  loading: boolean
  /** supplierName is null once the catalog said the item has no main supplier. */
  supplierName: string | null
  /** known is false while the catalog item could not be read; the sheet then lets the person try anyway. */
  known: boolean
}

/** failureOf narrows a thrown value to the API's refusal; a programming error is thrown on. */
function failureOf(error: unknown): ApiError {
  if (!(error instanceof ApiError)) throw error
  return error
}

/**
 * useEstoqueStore backs Estoque: "Itens" (the list, its search and filter,
 * and the sheets "Entrada", "Ajustar", "Movimentos", "Estoque mínimo" and
 * "Repor estoque") and "Contagem". Quantities, `low` and `available` are what
 * the API sent, never worked out here; the only arithmetic is a count's
 * difference, which is shown and then settled by the server. Every write that
 * creates something keeps its `Idempotency-Key` across retries until its
 * fields change or it succeeds. Only `inventory:adjust` sees the actions; the
 * API checks it again.
 */
export const useEstoqueStore = defineStore('estoque', () => {
  const session = useSessionStore()
  const features = useStoreFeaturesStore()

  /** canAdjust is whether the role may change the stock (owner, admin); it only hides UI. */
  const canAdjust = computed(() => session.can('inventory:adjust'))
  /** disabled is true once a call answered `stock_disabled`: the store turned Estoque off while the screen was open. */
  const disabled = ref(false)
  const notice = shallowRef<Notice | null>(null)

  function stockOff(): void {
    disabled.value = true
    features.stockTurnedOff()
  }

  // ---- Itens ----

  const items = shallowRef<StockItem[]>([])
  const review = shallowRef<StockReview[]>([])
  const loaded = ref(false)
  const loading = ref(false)
  const loadError = ref<string | null>(null)
  const query = ref('')
  const filter = ref<StockFilter>('all')
  let itemsRead = 0

  /** load reads the list again with the search and the filter, forgetting a refusal of the last read; a notice stays. */
  async function load(): Promise<void> {
    const read = ++itemsRead
    loading.value = true
    loadError.value = null
    try {
      const answer = await listStock(api, { q: query.value.trim() === '' ? undefined : query.value.trim(), low: filter.value === 'low' ? true : undefined })
      // A newer read started meanwhile: its answer is the one to show.
      if (read !== itemsRead) return
      items.value = answer.items
      review.value = answer.review
      loaded.value = true
      disabled.value = false
    } catch (failure) {
      if (read !== itemsRead) return
      const refusal = failureOf(failure)
      if (refusal.code === 'stock_disabled') stockOff()
      else loadError.value = errorMessage(refusal)
    } finally {
      if (read === itemsRead) loading.value = false
    }
  }

  /** open is the first read of a visit to Itens; what the last visit left on screen is dropped. */
  async function open(): Promise<void> {
    notice.value = null
    await load()
  }

  /** search applies the typed text and reads the list again. */
  async function search(text: string): Promise<void> {
    query.value = text
    await load()
  }

  /** setFilter picks "Todos" or "Estoque baixo" and reads the list again. */
  async function setFilter(next: StockFilter): Promise<void> {
    filter.value = next
    await load()
  }

  // ---- The sheets: one is open at a time, so they share one form ----

  const sheet = useForm()
  /** sheetConflict is true when the refusal is `version_conflict`, so the sheet offers "Recarregar". */
  const sheetConflict = ref(false)

  /** clearSheet forgets the errors of the last sheet; call it when one opens. */
  function clearSheet(): void {
    sheet.clear()
    sheetConflict.value = false
    notice.value = null
  }

  const sheetMessages: FormMessages = {
    byCode: {
      version_conflict: conflictMessage,
      stock_disabled: stockOffMessage,
      restock_pending: restockPendingMessage,
      no_main_supplier: noMainSupplierMessage,
    },
  }

  /** submit runs a sheet's write through the shared form, noting a conflict and an Estoque turned off. */
  async function submit(checks: FieldCheck[], call: () => Promise<unknown>): Promise<boolean> {
    sheetConflict.value = false
    const saved = await sheet.attempt(checks, sheetMessages, async () => {
      try {
        await call()
      } catch (failure) {
        const refusal = failureOf(failure)
        sheetConflict.value = refusal.code === 'version_conflict'
        if (refusal.code === 'stock_disabled') stockOff()
        throw failure
      }
    })
    return saved
  }

  /** keyFor keeps one Idempotency-Key per write while its fields stay the same, and makes a new one when they change. */
  function keeper() {
    let current: { signature: string; key: string } | null = null
    return {
      keyFor(signature: string): string {
        if (current === null || current.signature !== signature) current = { signature, key: newIdempotencyKey() }
        return current.key
      },
      forget(): void {
        current = null
      },
    }
  }

  // ---- Entrada ----

  const candidates = shallowRef<{ id: string; name: string }[]>([])
  const candidatesLoading = ref(false)
  const candidatesError = ref<string | null>(null)
  const targetLoading = ref(false)
  let candidatesRead = 0
  const entryKeys = keeper()

  /**
   * searchCatalog lists the catalog's Estoque items by name.
   *
   * Known gap: `listItems` has no filter by origin (`sourcingMode`), so this
   * reads one name search of up to 100 items and filters it on the client. A
   * store with many items bought to order may hide an Estoque item from a
   * broad search; a more specific name finds it. Follow-up: a `sourcingMode`
   * filter on `listItems`, then drop the client-side filter.
   */
  async function searchCatalog(text: string): Promise<void> {
    const read = ++candidatesRead
    candidatesLoading.value = true
    candidatesError.value = null
    try {
      const page = await listItems(api, { q: text.trim() === '' ? undefined : text.trim(), limit: catalogSearchSize })
      if (read !== candidatesRead) return
      candidates.value = page.items.filter((item) => item.sourcingMode === 'stock' && !item.archived).map((item) => ({ id: item.id, name: item.name }))
    } catch (failure) {
      if (read === candidatesRead) candidatesError.value = errorMessage(failureOf(failure))
    } finally {
      if (read === candidatesRead) candidatesLoading.value = false
    }
  }

  /** entryTarget is the Estoque item "Entrada" works on, once picked. */
  const entryTarget = shallowRef<EntryTarget | null>(null)

  /** pickCatalogItem reads the item to learn which of its options split the stock, and makes it the target of "Entrada". */
  async function pickCatalogItem(catalogItemId: string): Promise<void> {
    targetLoading.value = true
    candidatesError.value = null
    try {
      const item = await getItem(api, catalogItemId)
      const options = item.options
        .filter((option) => option.splitsStock === true)
        .map((option) => ({ optionId: option.id, name: option.name, choices: option.choices.map((choice) => ({ id: choice.id, label: choice.label })) }))
      entryTarget.value = { catalogItemId: item.id, name: item.name, options }
    } catch (failure) {
      candidatesError.value = errorMessage(failureOf(failure))
    } finally {
      targetLoading.value = false
    }
  }

  /** openEntry starts "Entrada": from a row it works on that item, otherwise it lists the catalog's Estoque items to pick from. */
  async function openEntry(catalogItemId: string | null): Promise<void> {
    clearSheet()
    // A key lives for one sheet session: a deliberate second entry with the same values is a new action.
    entryKeys.forget()
    entryTarget.value = null
    if (catalogItemId === null) await searchCatalog('')
    else await pickCatalogItem(catalogItemId)
  }

  /** changeEntryItem goes back to the search, so another item can be picked. */
  async function changeEntryItem(): Promise<void> {
    entryTarget.value = null
    await searchCatalog('')
  }

  /** recordEntry checks the draft, then adds the quantity to the stock ("Registrar entrada"). */
  async function recordEntry(draft: EntryDraft): Promise<boolean> {
    const target = entryTarget.value
    const quantity = parseWhole(draft.quantity)
    const checks: FieldCheck[] = [
      ['item', target === null ? '' : target.catalogItemId, chooseItemMessage],
      ...(target?.options ?? []).map((option): FieldCheck => [`option-${option.optionId}`, draft.picked[option.optionId] ?? '', chooseOption(option.name)]),
      ['quantity', draft.quantity, quantityMessage, () => quantity !== null && quantity > 0],
      ['quantity', draft.quantity, maxQuantityMessage, () => quantity === null || quantity <= 9999],
    ]
    if (target === null || quantity === null) return submit(checks, () => Promise.resolve())
    const choiceIds = target.options.map((option) => draft.picked[option.optionId] ?? '')
    const note = draft.note.trim()
    const signature = JSON.stringify([target.catalogItemId, choiceIds, quantity, note])
    const saved = await submit(checks, async () => {
      const entered = await recordStockEntry(api, { catalogItemId: target.catalogItemId, choiceIds, quantity, ...(note === '' ? {} : { note }) }, entryKeys.keyFor(signature))
      notice.value = { text: entryDone(quantity, stockName(entered)), seeInCompras: false }
    })
    if (saved) {
      entryKeys.forget()
      // The sheet closes now; the list catches up when its read lands.
      void load()
    }
    return saved
  }

  // ---- Ajustar ----

  /** adjust checks the draft, then sets what is on the shelf with the reason ("Salvar ajuste"). */
  async function adjust(item: StockItem, draft: AdjustDraft): Promise<boolean> {
    const onHand = parseWhole(draft.onHand)
    const checks: FieldCheck[] = [
      ['onHand', draft.onHand, wholeNumberMessage, () => onHand !== null],
      ['onHand', draft.onHand, belowReservedMessage(item.reserved), () => onHand === null || onHand >= item.reserved],
      ['onHand', draft.onHand, sameQuantityMessage, () => onHand === null || onHand !== item.onHand],
      ['reason', draft.reason, reasonMessage, (reason) => reasonValue(reason) !== null],
    ]
    const reason = reasonValue(draft.reason)
    if (onHand === null || reason === null) return submit(checks, () => Promise.resolve())
    const note = draft.note.trim()
    const saved = await submit(checks, async () => {
      const adjusted = await adjustStock(api, item.id, { onHand, reason, ...(note === '' ? {} : { note }), version: item.version })
      notice.value = { text: adjustDone(stockName(adjusted), adjusted.onHand), seeInCompras: false }
    })
    if (saved) void load()
    return saved
  }

  // ---- Estoque mínimo ----

  /** saveMinimum sets the warning level; empty removes the warning ("Salvar"). */
  async function saveMinimum(item: StockItem, text: string): Promise<boolean> {
    const empty = text.trim() === ''
    const minimum = empty ? null : parseWhole(text)
    const checks: FieldCheck[] = [['minQuantity', text, wholeNumberMessage, () => empty || minimum !== null]]
    const saved = await submit(checks, async () => {
      await setStockMinimum(api, item.id, { minQuantity: minimum, version: item.version })
      notice.value = { text: minimumSaved, seeInCompras: false }
    })
    if (saved) void load()
    return saved
  }

  // ---- Repor estoque ----

  const restockInfo = ref<RestockInfo>({ loading: false, supplierName: null, known: false })
  const restockKeys = keeper()

  /**
   * suggestedRestock is the quantity "Repor estoque" starts with: the minimum
   * less what is available, at least 1 (design document). It is only a
   * suggestion the person edits; the server takes what is sent.
   */
  function suggestedRestock(item: StockItem): number {
    return Math.max(1, (item.minQuantity ?? 0) - item.available)
  }

  /** openRestock reads the catalog item for its main supplier, so the sheet can say where the line goes, or that there is none. */
  async function openRestock(item: StockItem): Promise<void> {
    // Same as `openEntry`: closing the sheet ends the action, so a new sheet gets a new key.
    restockKeys.forget()
    restockInfo.value = { loading: true, supplierName: null, known: false }
    try {
      const catalogItem = await getItem(api, item.catalogItemId)
      restockInfo.value = { loading: false, supplierName: catalogItem.mainSupplier?.supplierName ?? null, known: true }
    } catch (failure) {
      failureOf(failure)
      restockInfo.value = { loading: false, supplierName: null, known: false }
    }
  }

  /** addToCompras puts a restock line in "A comprar" for the item's main supplier ("Adicionar a Compras"). */
  async function addToCompras(item: StockItem, quantityText: string): Promise<boolean> {
    const quantity = parseWhole(quantityText)
    const checks: FieldCheck[] = [
      ['quantity', quantityText, quantityMessage, () => quantity !== null && quantity > 0],
      ['quantity', quantityText, maxQuantityMessage, () => quantity === null || quantity <= 9999],
    ]
    if (quantity === null) return submit(checks, () => Promise.resolve())
    const saved = await submit(checks, async () => {
      await addRestockLine(api, { stockItemId: item.id, quantity }, restockKeys.keyFor(`${item.id}:${quantity}`))
      notice.value = { text: restockDone(quantity, stockName(item)), seeInCompras: true }
    })
    if (saved) restockKeys.forget()
    return saved
  }

  // ---- Movimentos ----

  const movementsOf = shallowRef<StockItem | null>(null)
  const movements = shallowRef<StockMovement[]>([])
  const movementsCursor = ref<string | undefined>(undefined)
  const movementsLoaded = ref(false)
  const movementsLoading = ref(false)
  const movementsError = ref<string | null>(null)
  let movementsRead = 0

  async function readMovements(item: StockItem, cursor: string | undefined, keep: StockMovement[]): Promise<void> {
    const read = ++movementsRead
    movementsLoading.value = true
    movementsError.value = null
    try {
      const page = await listStockMovements(api, item.id, { cursor, limit: movementsPageSize })
      if (read !== movementsRead) return
      movements.value = [...keep, ...page.items]
      movementsCursor.value = page.nextCursor
      movementsLoaded.value = true
    } catch (failure) {
      if (read !== movementsRead) return
      const refusal = failureOf(failure)
      if (refusal.code === 'stock_disabled') stockOff()
      else movementsError.value = errorMessage(refusal)
    } finally {
      if (read === movementsRead) movementsLoading.value = false
    }
  }

  /** openMovements shows the newest movements of an item. */
  async function openMovements(item: StockItem): Promise<void> {
    movementsOf.value = item
    movements.value = []
    movementsCursor.value = undefined
    movementsLoaded.value = false
    await readMovements(item, undefined, [])
  }

  /** loadMoreMovements appends the next page ("Carregar mais"). */
  async function loadMoreMovements(): Promise<void> {
    const item = movementsOf.value
    if (item === null || movementsCursor.value === undefined) return
    await readMovements(item, movementsCursor.value, movements.value)
  }

  /** retryMovements reads again what failed: the first page, or the page "Carregar mais" asked for. */
  async function retryMovements(): Promise<void> {
    const item = movementsOf.value
    if (item === null) return
    if (movementsLoaded.value) await loadMoreMovements()
    else await openMovements(item)
  }

  /** closeMovements drops the list, and an answer still on its way. */
  function closeMovements(): void {
    movementsRead += 1
    movementsOf.value = null
    movements.value = []
    movementsLoading.value = false
  }

  // ---- Contagem ----

  const countItems = shallowRef<StockItem[]>([])
  const countLoaded = ref(false)
  const countLoading = ref(false)
  const countError = ref<string | null>(null)
  const countNotice = ref<string | null>(null)
  /** typed is what was typed in "Contado", by item de estoque id; a row left empty is not counted. */
  const typed = ref<Record<string, string>>({})
  /** rowErrors are the messages of the rows to confirm again, by item de estoque id. */
  const rowErrors = ref<Record<string, string>>({})
  const countSaving = ref(false)
  const countQuery = ref('')
  const countKeys = keeper()
  let countRead = 0

  /** diffs are the rows that will become adjustments. */
  const diffs = computed(() => differences(countItems.value, typed.value))

  /** loadCount reads every item de estoque, with no filter, keeping what was typed for the rows that are still there. */
  async function loadCount(): Promise<void> {
    const read = ++countRead
    countLoading.value = true
    countError.value = null
    try {
      const answer = await listStock(api)
      if (read !== countRead) return
      countItems.value = answer.items
      countLoaded.value = true
      disabled.value = false
      const here = new Set(answer.items.map((item) => item.id))
      typed.value = Object.fromEntries(Object.entries(typed.value).filter(([id]) => here.has(id)))
    } catch (failure) {
      if (read !== countRead) return
      const refusal = failureOf(failure)
      if (refusal.code === 'stock_disabled') stockOff()
      else countError.value = errorMessage(refusal)
    } finally {
      if (read === countRead) countLoading.value = false
    }
  }

  /** openCount is the first read of a visit to Contagem; the last visit's counts and messages are dropped. */
  async function openCount(): Promise<void> {
    typed.value = {}
    rowErrors.value = {}
    countNotice.value = null
    countQuery.value = ''
    await loadCount()
  }

  /** setCounted keeps what was typed in a row, and drops the row's old message. */
  function setCounted(stockItemId: string, text: string): void {
    typed.value = { ...typed.value, [stockItemId]: text }
    rowErrors.value = Object.fromEntries(Object.entries(rowErrors.value).filter(([id]) => id !== stockItemId))
    countNotice.value = null
  }

  /** nameOf is how a message names the item de estoque with this id. */
  function nameOf(stockItemId: string, fallback: string): string {
    const item = countItems.value.find((candidate) => candidate.id === stockItemId)
    return item === undefined ? fallback : stockName(item)
  }

  /** moved shows the rows whose item changed during the count: their new "Em estoque", what was typed kept, and a message each. */
  async function showMoved(references: readonly { id: string; name: string }[]): Promise<void> {
    countQuery.value = ''
    await loadCount()
    rowErrors.value = Object.fromEntries(references.map((reference) => [reference.id, stockMovedMessage(nameOf(reference.id, reference.name))]))
  }

  /** saveCount sends the counted rows; all or nothing. A row that moved meanwhile stops it and is shown again. */
  async function saveCount(): Promise<boolean> {
    countNotice.value = null
    countError.value = null
    const problems = rowProblems(countItems.value, typed.value)
    rowErrors.value = problems
    if (Object.keys(problems).length > 0) return false
    const body = countRequest(countItems.value, typed.value)
    countSaving.value = true
    try {
      const result = await recordStockCount(api, body, countKeys.keyFor(JSON.stringify(body)))
      countKeys.forget()
      typed.value = {}
      rowErrors.value = {}
      countNotice.value = countDone(result.adjusted.length)
      await loadCount()
      return true
    } catch (failure) {
      await explainCountRefusal(failureOf(failure), body.lines)
      return false
    } finally {
      countSaving.value = false
    }
  }

  async function explainCountRefusal(refusal: ApiError, lines: readonly { stockItemId: string }[]): Promise<void> {
    if (refusal.code === 'stock_moved') return showMoved(refusal.references)
    if (refusal.code === 'stock_disabled') return stockOff()
    if (refusal.code === 'version_conflict') {
      countError.value = conflictMessage
      return loadCount()
    }
    // `lines[2].counted`: the row's own message, which names it.
    const own: Record<string, string> = {}
    for (const [field, message] of Object.entries(issuesByField(refusal))) {
      const index = /^lines\[(\d+)\]/.exec(field)?.[1]
      const line = index === undefined ? undefined : lines[Number(index)]
      if (line !== undefined) own[line.stockItemId] = message
    }
    if (Object.keys(own).length > 0) rowErrors.value = own
    else countError.value = errorMessage(refusal)
  }

  return {
    canAdjust,
    disabled,
    notice,
    items,
    review,
    loaded,
    loading,
    loadError,
    query,
    filter,
    open,
    load,
    search,
    setFilter,
    saving: sheet.submitting,
    sheetError: sheet.error,
    sheetFieldErrors: sheet.fieldErrors,
    sheetConflict,
    clearSheet,
    candidates,
    candidatesLoading,
    candidatesError,
    targetLoading,
    entryTarget,
    searchCatalog,
    pickCatalogItem,
    openEntry,
    changeEntryItem,
    recordEntry,
    adjust,
    saveMinimum,
    restockInfo,
    suggestedRestock,
    openRestock,
    addToCompras,
    movementsOf,
    movements,
    movementsCursor,
    movementsLoaded,
    movementsLoading,
    movementsError,
    openMovements,
    loadMoreMovements,
    retryMovements,
    closeMovements,
    countItems,
    countLoaded,
    countLoading,
    countError,
    countNotice,
    typed,
    rowErrors,
    countSaving,
    countQuery,
    diffs,
    openCount,
    loadCount,
    setCounted,
    saveCount,
  }
})

/** reasonValue narrows the "Motivo" select to a reason the API takes, or null when none is chosen. */
function reasonValue(text: string): 'count' | 'loss' | 'damage' | 'correction' | null {
  return text === 'count' || text === 'loss' || text === 'damage' || text === 'correction' ? text : null
}
