import { ApiError, getStoreCatalog, getStorePage, type StoreCatalog, type StoreFilter, type StorePage, type StoreWords } from '@encomendo/api'
import { defineStore } from 'pinia'
import { computed, ref, shallowRef } from 'vue'

import { api, callOptions } from '../api'
import { storeErrorMessage } from '../errors'
import { createTabStorage, type TabStorage } from '../storage'

/** PageStatus is where loading the store page stands. */
export type PageStatus = 'idle' | 'loading' | 'ready' | 'unpublished' | 'not_found' | 'failed'

/** noWords keeps components safe before the page arrives; the API's words replace them at once. */
const noWords: StoreWords = { item: 'item', items: 'Itens', assembly: 'Montagem', fits: null, fitsQuestion: null }

/**
 * usePageStore holds the store page and its catalog for this Host: the page's
 * settings, the "Serve em" choice and what the page offers. The choice is kept
 * in the tab's sessionStorage per store, so it stays while the client moves
 * around the page. Nothing here is ever an internal setting: the API sends none.
 */
export const usePageStore = defineStore('page', () => {
  const status = ref<PageStatus>('idle')
  const page = shallowRef<StorePage | null>(null)
  const catalog = shallowRef<StoreCatalog | null>(null)
  const catalogLoading = ref(false)
  /** error is the pt-BR text of a failed read, with a "Tentar de novo" on the screen. */
  const error = ref<string | null>(null)
  /** fitsAnswered is true once the client chose a value or "Ver tudo". */
  const fitsAnswered = ref(false)
  /** fitsValue is the chosen "Serve em" value's id, or null for "Ver tudo". */
  const fitsValue = ref<string | null>(null)

  let storage: TabStorage | null = null
  let slugLoaded = ''
  let catalogRead = 0

  const words = computed<StoreWords>(() => page.value?.words ?? noWords)
  const filter = computed<StoreFilter | undefined>(() => page.value?.filter)
  const sections = computed(() => page.value?.sections ?? { kits: false, build: false, tracking: false })
  /** needsFits is true while the page waits for the client's answer to "Serve em". */
  const needsFits = computed(() => filter.value !== undefined && !fitsAnswered.value)
  const fitsLabel = computed(() => filter.value?.values.find((value) => value.id === fitsValue.value)?.label)
  /** nothingForFits says the catalog has nothing for the chosen value. */
  const nothingForFits = computed(
    () => fitsValue.value !== null && catalog.value !== null && catalog.value.items.length === 0 && catalog.value.kits.length === 0,
  )

  function restoreFits(): void {
    const saved = storage?.read<{ value: string | null }>('fits') ?? null
    const known = saved !== null && (saved.value === null || filter.value?.values.some((value) => value.id === saved.value) === true)
    fitsAnswered.value = known
    fitsValue.value = known && saved !== null ? saved.value : null
  }

  /** load reads the page for a store and, when it is published and nothing is asked first, its catalog. */
  async function load(slug: string): Promise<void> {
    storage = createTabStorage(slug)
    slugLoaded = slug
    status.value = 'loading'
    error.value = null
    try {
      page.value = await getStorePage(api, callOptions())
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      status.value = failure.code === 'store_not_found' ? 'not_found' : 'failed'
      error.value = status.value === 'failed' ? storeErrorMessage(failure) : null
      return
    }
    if (!page.value.published) {
      status.value = 'unpublished'
      return
    }
    restoreFits()
    // Ready only once the catalog is in, so a link straight to a kit finds it there.
    if (!needsFits.value) await loadCatalog()
    if (status.value === 'loading') status.value = 'ready'
  }

  /** loadCatalog reads what the page offers, narrowed by the "Serve em" choice. */
  async function loadCatalog(): Promise<void> {
    const read = ++catalogRead
    catalogLoading.value = true
    error.value = null
    try {
      const next = await getStoreCatalog(api, fitsValue.value ?? undefined, callOptions())
      if (read === catalogRead) catalog.value = next
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      if (read !== catalogRead) return
      if (failure.code === 'store_not_published') status.value = 'unpublished'
      else error.value = storeErrorMessage(failure)
    } finally {
      if (read === catalogRead) catalogLoading.value = false
    }
  }

  /** chooseFits keeps the "Serve em" answer for the visit and reads the catalog again. */
  async function chooseFits(valueId: string | null): Promise<void> {
    fitsAnswered.value = true
    fitsValue.value = valueId
    storage?.write('fits', { value: valueId })
    await loadCatalog()
  }

  /** retry reads the page again after a failure, for the store it was loading. */
  async function retry(): Promise<void> {
    await load(slugLoaded)
  }

  return { status, page, catalog, catalogLoading, error, fitsAnswered, fitsValue, words, filter, sections, needsFits, fitsLabel, nothingForFits, load, loadCatalog, chooseFits, retry }
})
