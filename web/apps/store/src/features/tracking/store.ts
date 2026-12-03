import { ApiError, getClientOrder, getStoreTracking, type StoreTracking } from '@encomendo/api'
import { defineStore } from 'pinia'
import { ref, shallowRef } from 'vue'

import { api } from '../../api'
import { storeErrorMessage } from '../../errors'

/** TrackingStatus is where reading an order stands. `not_found` is its own state: the screen words it by where the link came from. */
export type TrackingStatus = 'idle' | 'loading' | 'ready' | 'not_found' | 'failed'

/**
 * useTrackingStore holds the order a client is looking at: by its tracking
 * link (`/p/{token}`, no account needed) or, from Minhas encomendas, by its id.
 * The token is passed in for one call and is never kept here.
 */
export const useTrackingStore = defineStore('tracking', () => {
  const status = ref<TrackingStatus>('idle')
  const tracking = shallowRef<StoreTracking | null>(null)
  const error = ref<string | null>(null)
  let reads = 0

  async function read(call: () => Promise<StoreTracking>): Promise<void> {
    reads += 1
    const mine = reads
    status.value = 'loading'
    error.value = null
    tracking.value = null
    try {
      const found = await call()
      if (mine !== reads) return
      tracking.value = found
      status.value = 'ready'
    } catch (failure) {
      if (mine !== reads) return
      if (failure instanceof ApiError && (failure.code === 'tracking_not_found' || failure.code === 'not_found')) {
        status.value = 'not_found'
        return
      }
      status.value = 'failed'
      error.value = failure instanceof ApiError ? storeErrorMessage(failure) : 'Não foi possível abrir o pedido. Tente de novo.'
    }
  }

  /** loadByToken reads the order of a `/p/{token}` link. The call is anonymous: the link is the key. */
  function loadByToken(token: string): Promise<void> {
    return read(() => getStoreTracking(api, token))
  }

  /**
   * refresh reads the order again without a loading state, so the page stays
   * as it is while the new totals arrive (after an online payment was seen).
   * A failed read keeps what the client already sees.
   */
  async function refresh(token: string): Promise<void> {
    reads += 1
    const mine = reads
    try {
      const found = await getStoreTracking(api, token)
      if (mine === reads) tracking.value = found
    } catch {
      // The order on screen is still the last good one; the next visit reads it again.
    }
  }

  /** loadById reads one of the signed-in client's orders, from Minhas encomendas. */
  function loadById(orderId: string): Promise<void> {
    return read(() => getClientOrder(api, orderId))
  }

  /** reset forgets the order, so a screen that waits before reading never shows the one before. */
  function reset(): void {
    reads += 1
    status.value = 'idle'
    tracking.value = null
    error.value = null
  }

  return { status, tracking, error, loadByToken, loadById, refresh, reset }
})
