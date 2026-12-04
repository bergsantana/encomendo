import { ApiError, getStorePrivacy, type StorePrivacy } from '@encomendo/api'
import { defineStore } from 'pinia'
import { ref, shallowRef } from 'vue'

import { api } from '../../api'

/** PrivacyStatus is where reading the notice's data stands. `not_found` is its own state: an unknown or suspended store. */
export type PrivacyStatus = 'idle' | 'loading' | 'ready' | 'not_found' | 'failed'

/**
 * usePrivacyStore holds what the store's privacy notice fills in (`/privacidade`,
 * ADR 0043): the store's name, CNPJ, WhatsApp, e-mail, the text's date and the
 * retention. The call is anonymous and answers for an unpublished store too,
 * because a Meta form may link to the notice while the page is off the air. An
 * answer that arrives after a newer read is dropped.
 */
export const usePrivacyStore = defineStore('privacy', () => {
  const status = ref<PrivacyStatus>('idle')
  const data = shallowRef<StorePrivacy | null>(null)
  const error = ref<string | null>(null)
  let reads = 0

  /** load reads the notice's data. */
  async function load(): Promise<void> {
    const mine = ++reads
    status.value = 'loading'
    error.value = null
    try {
      const found = await getStorePrivacy(api)
      if (mine !== reads) return
      data.value = found
      status.value = 'ready'
    } catch (failure) {
      if (mine !== reads) return
      data.value = null
      if (failure instanceof ApiError && failure.code === 'store_not_found') {
        status.value = 'not_found'
        return
      }
      status.value = 'failed'
      error.value = 'Não foi possível carregar o aviso. Tente de novo.'
      // Only an ApiError is a failed answer; anything else is a bug and must show.
      if (!(failure instanceof ApiError)) throw failure
    }
  }

  return { status, data, error, load }
})

