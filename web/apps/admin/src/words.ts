import { ApiError, getStoreWords, type StoreWords } from '@encomendo/api'
import { defineStore } from 'pinia'
import { ref } from 'vue'

import { api } from './api'

/**
 * genericWords are the words of the Genérico template. Screens read them
 * until the store's own words arrive, and for good when the read fails: a
 * missing word must never block a screen (ADR 0033).
 */
export const genericWords: StoreWords = {
  item: 'item',
  items: 'Itens',
  assembly: 'Montagem',
  fits: null,
  fitsQuestion: null,
}

/**
 * useWordsStore holds the niche words of the selected store's template
 * ("Peças", "Montagem" or "Instalação"), read once per store from
 * `GET /store-words`. Components take their niche words from `words` and
 * never write them as literals. The read never blocks a screen: until it
 * answers, and when it fails, the Genérico words stand in.
 */
export const useWordsStore = defineStore('words', () => {
  const words = ref<StoreWords>(genericWords)
  let loadedFor: string | null = null
  let read = 0

  /**
   * load reads the words of a store, once: asking again for the same store
   * does nothing. Asking for another store (a store switch) starts from
   * Genérico, so one store's words never show in another.
   */
  async function load(tenantId: string): Promise<void> {
    if (loadedFor === tenantId) return
    loadedFor = tenantId
    words.value = genericWords
    const mine = ++read
    try {
      const answer = await getStoreWords(api)
      if (mine === read) words.value = answer
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      // Genérico stands in; the next page load or store switch tries again.
      if (mine === read) loadedFor = null
    }
  }

  /** apply takes the words a template change answered, so every screen shows them at once. */
  function apply(next: StoreWords): void {
    read += 1
    words.value = next
  }

  return { words, load, apply }
})
