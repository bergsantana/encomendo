import { type AdStatus, type AdSummary, ApiError, getMetaConnection, listAds, type MetaConnection } from '@encomendo/api'
import { defineStore } from 'pinia'
import { computed, ref, shallowRef } from 'vue'

import { api } from '../../api'
import { errorMessage } from '../../errorMessage'
import { useStoreFeaturesStore } from '../../stores/storeFeatures'

const pageSize = 20

/** failures is the screen's wording for the answers a plain read can get (ADR 0043). */
const failures = {
  provider_unavailable: 'Não foi possível falar com a Meta agora. Tente de novo em instantes.',
}

/**
 * useAnunciosStore backs the list of Anúncios (`ads:read`, ADR 0043): the
 * store's ads newest first, page by page with the API's opaque cursor, under
 * one status filter, and the Meta connection beside it so the screen can say
 * what is missing. The list is read from Encomendo only, so it works in any
 * connection state. Statuses, spends and results are the server's; the screen
 * adds nothing up. Changing the filter reads again from the start, and an
 * answer that arrives after a newer question is dropped.
 */
export const useAnunciosStore = defineStore('anuncios', () => {
  const items = shallowRef<AdSummary[]>([])
  const filter = ref<AdStatus | ''>('')
  const nextCursor = ref<string | undefined>(undefined)
  const connection = shallowRef<MetaConnection | null>(null)
  const loading = ref(false)
  const loadingMore = ref(false)
  /** loaded is true once a read answered, so "Nenhum anúncio ainda." never shows before it. */
  const loaded = ref(false)
  const error = ref<string | null>(null)
  /** notice is a line another screen left for the list, such as "Rascunho excluído.". */
  const notice = ref<string | null>(null)
  /** available is false once the server answered 404: Meta is off on this server. */
  const available = ref(true)
  const hasMore = computed(() => nextCursor.value !== undefined)
  /** updatedAt is the latest read of the worker over the ads on screen, or null before the first read. */
  const updatedAt = computed<string | null>(() => {
    let latest: string | null = null
    for (const item of items.value) {
      if (item.resultsUpdatedAt !== undefined && (latest === null || Date.parse(item.resultsUpdatedAt) > Date.parse(latest))) latest = item.resultsUpdatedAt
    }
    return latest
  })
  let read = 0
  let arrival: string | null = null

  /** announce leaves a line for the next time the list opens. */
  function announce(text: string): void {
    arrival = text
  }

  function fail(failure: ApiError): void {
    if (failure.status === 403 && failure.code === 'plan_feature_unavailable') {
      // The store's plan has no such feature (Básico, ADR 0049): the screen offers the plans instead.
      available.value = false
      useStoreFeaturesStore().planFeatureUnavailable()
      return
    }
    if (failure.status === 404) {
      available.value = false
      useStoreFeaturesStore().adsTurnedOff()
      return
    }
    error.value = errorMessage(failure, failures)
  }

  async function loadConnection(): Promise<void> {
    try {
      connection.value = await getMetaConnection(api)
    } catch (failure) {
      // The list stays useful without it: only the "Conecte a Meta" notice is lost.
      if (!(failure instanceof ApiError)) throw failure
      connection.value = null
    }
  }

  /** reload reads the first page again under the current filter. */
  async function reload(): Promise<void> {
    const mine = ++read
    loading.value = true
    loadingMore.value = false
    error.value = null
    items.value = []
    nextCursor.value = undefined
    try {
      const page = await listAds(api, { limit: pageSize, status: filter.value === '' ? undefined : filter.value })
      if (mine !== read) return
      items.value = page.items
      nextCursor.value = page.nextCursor
      loaded.value = true
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      if (mine === read) fail(failure)
    } finally {
      if (mine === read) loading.value = false
    }
  }

  /** open starts from "Todos" and reads the connection and the first page. */
  async function open(): Promise<void> {
    filter.value = ''
    loaded.value = false
    available.value = true
    notice.value = arrival
    arrival = null
    await Promise.all([loadConnection(), reload()])
  }

  /** choose picks a status filter and reads from the start. */
  async function choose(status: AdStatus | ''): Promise<void> {
    filter.value = status
    await reload()
  }

  /** loadMore is "Carregar mais": the next page, appended. */
  async function loadMore(): Promise<void> {
    const cursor = nextCursor.value
    if (cursor === undefined || loadingMore.value) return
    const mine = read
    loadingMore.value = true
    error.value = null
    try {
      const page = await listAds(api, { cursor, limit: pageSize, status: filter.value === '' ? undefined : filter.value })
      if (mine !== read) return
      items.value = [...items.value, ...page.items]
      nextCursor.value = page.nextCursor
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      if (mine === read) fail(failure)
    } finally {
      if (mine === read) loadingMore.value = false
    }
  }

  return { items, filter, connection, loading, loadingMore, loaded, error, available, hasMore, updatedAt, notice, announce, open, reload, choose, loadMore }
})
