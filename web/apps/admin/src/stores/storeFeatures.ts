import { ApiError, getSettings, type TenantSettings } from '@encomendo/api'
import { defineStore } from 'pinia'
import { ref } from 'vue'

import { api } from '../api'

/**
 * useStoreFeaturesStore says which optional parts the selected store turned
 * on (Estoque, Produção própria) and its time zone, so the menu can hide what
 * is off (docs/product/design-document.md, "Milestone 6 screens", Menu). It
 * only hides UI: Estoque off is also `409 stock_disabled` on every stock call.
 * Everything is off until the settings are read, so a menu never shows an
 * entry that then leads to a refusal. Configurações tells it about a save, so
 * the owner's change shows without a reload.
 */
export const useStoreFeaturesStore = defineStore('storeFeatures', () => {
  const stockEnabled = ref(false)
  const productionEnabled = ref(false)
  /** timeZone is the store's, for the day shown on a date; undefined until read, then the viewer's stands in. */
  const timeZone = ref<string | undefined>(undefined)

  /** apply takes the settings as the API sent them. */
  function apply(settings: Pick<TenantSettings, 'stockEnabled' | 'productionEnabled' | 'timeZone'>): void {
    stockEnabled.value = settings.stockEnabled
    productionEnabled.value = settings.productionEnabled
    timeZone.value = settings.timeZone
  }

  /** load reads the settings (every role may); a failed read leaves the features off, and the next page load tries again. */
  async function load(): Promise<void> {
    try {
      apply(await getSettings(api))
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
    }
  }

  /** stockTurnedOff records that an Estoque call answered `stock_disabled`, so the menu stops offering it. */
  function stockTurnedOff(): void {
    stockEnabled.value = false
  }

  return { stockEnabled, productionEnabled, timeZone, apply, load, stockTurnedOff }
})
