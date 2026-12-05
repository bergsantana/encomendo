import { ApiError, getMetaConnection, getSettings, getWhatsAppAccount, type TenantSettings } from '@encomendo/api'
import { defineStore } from 'pinia'
import { ref } from 'vue'

import { api } from '../api'
import { useSessionStore } from './session'

/**
 * useStoreFeaturesStore says which optional parts the selected store turned
 * on (Estoque, Produção própria) and its time zone, so the menu can hide what
 * is off (docs/product/design-document.md, "Milestone 6 screens", Menu). It
 * only hides UI: Estoque off is also `409 stock_disabled` on every stock call.
 * Everything is off until the settings are read, and again at the start of
 * every read, so a failed read after a store switch never keeps the previous
 * store's flags and a menu never shows an entry that then leads to a refusal.
 * Configurações tells it about a save, so the owner's change shows without a
 * reload. Anúncios is a server switch (`META_ENABLED`), not a store setting:
 * it is on until the connection read answers 404, and the menu waits for that
 * read, so an entry is never drawn and then taken back. WhatsApp campaigns
 * are a second server switch (`META_WHATSAPP_CONFIG_ID`): they are on only
 * once the WhatsApp account read answered, and every route of theirs answers
 * 404 while it is off, so the tab, the section and the aceite lines stay hidden.
 */
export const useStoreFeaturesStore = defineStore('storeFeatures', () => {
  const stockEnabled = ref(false)
  const productionEnabled = ref(false)
  /** timeZone is the store's, for the day shown on a date; undefined until read, then the viewer's stands in. */
  const timeZone = ref<string | undefined>(undefined)
  /** adsEnabled is true once the server answered that Meta is on; false until read, and when it answered 404. */
  const adsEnabled = ref(false)
  /** campaignsEnabled is true once the server answered the WhatsApp account read (ADR 0043, phase 5); false until read, when it answered 404 and when the read failed. */
  const campaignsEnabled = ref(false)

  /** apply takes the settings as the API sent them. */
  function apply(settings: Pick<TenantSettings, 'stockEnabled' | 'productionEnabled' | 'timeZone'>): void {
    stockEnabled.value = settings.stockEnabled
    productionEnabled.value = settings.productionEnabled
    timeZone.value = settings.timeZone
  }

  /** reset turns everything off and forgets the time zone. */
  function reset(): void {
    stockEnabled.value = false
    productionEnabled.value = false
    timeZone.value = undefined
    adsEnabled.value = false
    campaignsEnabled.value = false
  }

  /** loadAds asks the server whether Meta is on, for a role that reads Anúncios; only a 404 says it is off. */
  async function loadAds(): Promise<void> {
    if (!useSessionStore().can('ads:read')) return
    try {
      await getMetaConnection(api)
      adsEnabled.value = true
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      // Any other failure leaves the entry on: the screen says what went wrong.
      adsEnabled.value = failure.status !== 404
      return
    }
    await loadCampaigns()
  }

  /** loadCampaigns asks whether WhatsApp campaigns are on; anything but an answer leaves them off, since their screens are extra and say what went wrong when opened. */
  async function loadCampaigns(): Promise<void> {
    try {
      await getWhatsAppAccount(api)
      campaignsEnabled.value = true
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      campaignsEnabled.value = false
    }
  }

  /** load reads the settings (every role may). It starts from everything off, so a failed read leaves the features off, and the next page load tries again. */
  async function load(): Promise<void> {
    reset()
    await Promise.all([loadSettings(), loadAds()])
  }

  async function loadSettings(): Promise<void> {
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

  /** productionTurnedOff records that a Produção call answered `production_disabled`, so the menu stops offering it. */
  function productionTurnedOff(): void {
    productionEnabled.value = false
  }

  /** adsTurnedOff records that an Anúncios call answered 404 (Meta is off on the server), so the menu stops offering it. */
  function adsTurnedOff(): void {
    adsEnabled.value = false
    campaignsEnabled.value = false
  }

  /** campaignsTurnedOff records that a campaigns call answered 404 (WhatsApp campaigns are off on the server), so their tab and sections go away. */
  function campaignsTurnedOff(): void {
    campaignsEnabled.value = false
  }

  return { stockEnabled, productionEnabled, timeZone, adsEnabled, campaignsEnabled, apply, load, stockTurnedOff, productionTurnedOff, adsTurnedOff, campaignsTurnedOff }
})
