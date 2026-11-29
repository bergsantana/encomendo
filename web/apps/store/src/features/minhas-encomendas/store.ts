import { ApiError, type ClientOrderSummary, getClientProfile, listClientOrders, renameClient } from '@encomendo/api'
import { defineStore } from 'pinia'
import { computed, ref, shallowRef } from 'vue'

import { api } from '../../api'
import { storeErrorMessage } from '../../errors'
import { useClientStore } from '../../stores/client'

/** pageSize is how many orders one "Carregar mais" brings. */
export const pageSize = 20

/** OrdersStatus is where reading Minhas encomendas stands. */
export type OrdersStatus = 'idle' | 'loading' | 'ready' | 'failed'

/** StoreChip is one store of the filter chips. */
export interface StoreChip {
  slug: string
  name: string
}

/**
 * useOrdersStore is Minhas encomendas: the client's orders across stores,
 * newest first, a page at a time, and the "Seu nome" rename. The filter by
 * store works on what is loaded; the list never holds anything but what the
 * API sends a client.
 */
export const useOrdersStore = defineStore('minhas-encomendas', () => {
  const client = useClientStore()
  const status = ref<OrdersStatus>('idle')
  const orders = shallowRef<ClientOrderSummary[]>([])
  const nextCursor = ref<string | undefined>(undefined)
  const loadingMore = ref(false)
  const error = ref<string | null>(null)
  /** storeFilter is the slug of the chosen chip, or null for all stores. */
  const storeFilter = ref<string | null>(null)
  const nameError = ref<string | null>(null)
  const nameSaved = ref(false)

  const stores = computed<StoreChip[]>(() => {
    const seen = new Map<string, StoreChip>()
    for (const order of orders.value) seen.set(order.store.slug, { slug: order.store.slug, name: order.store.name })
    return [...seen.values()]
  })
  const visible = computed(() => (storeFilter.value === null ? orders.value : orders.value.filter((order) => order.store.slug === storeFilter.value)))

  function fail(failure: unknown): string {
    client.sync()
    return failure instanceof ApiError ? storeErrorMessage(failure) : 'Não foi possível abrir suas encomendas. Tente de novo.'
  }

  /** load reads the first page; it is the screen's way in and its "Tentar de novo". */
  async function load(): Promise<void> {
    status.value = 'loading'
    error.value = null
    storeFilter.value = null
    try {
      const page = await listClientOrders(api, { limit: pageSize })
      orders.value = page.items
      nextCursor.value = page.nextCursor
      status.value = 'ready'
    } catch (failure) {
      error.value = fail(failure)
      status.value = 'failed'
    }
  }

  /** loadMore is "Carregar mais". */
  async function loadMore(): Promise<void> {
    if (nextCursor.value === undefined || loadingMore.value) return
    loadingMore.value = true
    try {
      const page = await listClientOrders(api, { cursor: nextCursor.value, limit: pageSize })
      orders.value = [...orders.value, ...page.items]
      nextCursor.value = page.nextCursor
    } catch (failure) {
      error.value = fail(failure)
    } finally {
      loadingMore.value = false
    }
  }

  /** rename is "Salvar" of "Seu nome". A stale version reloads the account and asks to save again. */
  async function rename(name: string): Promise<void> {
    nameError.value = null
    nameSaved.value = false
    const version = client.profile?.version
    if (version === undefined) return
    try {
      client.setProfile(await renameClient(api, { name: name.trim(), version }))
      nameSaved.value = true
    } catch (failure) {
      if (failure instanceof ApiError && failure.code === 'version_conflict') {
        nameError.value = 'Seu nome foi alterado em outro lugar. Confira e salve de novo.'
        try {
          client.setProfile(await getClientProfile(api))
        } catch {
          // The next save asks again; the message above already says what to do.
        }
        return
      }
      nameError.value = failure instanceof ApiError ? storeErrorMessage(failure) : 'Não foi possível salvar. Tente de novo.'
    }
  }

  /** filterBy picks a store chip by its slug, or all stores with null. */
  function filterBy(slug: string | null): void {
    storeFilter.value = slug
  }

  /** nameEdited clears "Nome salvo." once the client types again, so it never describes a name that was not saved. */
  function nameEdited(): void {
    nameSaved.value = false
  }

  /** reset forgets the list, for "Sair": the next client must not see it. */
  function reset(): void {
    status.value = 'idle'
    orders.value = []
    nextCursor.value = undefined
    error.value = null
    storeFilter.value = null
    nameError.value = null
    nameSaved.value = false
  }

  return { status, orders, nextCursor, loadingMore, error, storeFilter, nameError, nameSaved, stores, visible, load, loadMore, rename, filterBy, nameEdited, reset }
})
