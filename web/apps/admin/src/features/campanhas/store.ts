import { ApiError, type CampaignStatus, type CampaignSummary, getWhatsAppAccount, listCampaigns, type WhatsAppAccount } from '@encomendo/api'
import { defineStore } from 'pinia'
import { computed, ref, shallowRef } from 'vue'

import { api } from '../../api'
import { errorMessage } from '../../errorMessage'
import { useStoreFeaturesStore } from '../../stores/storeFeatures'

const pageSize = 20

/**
 * useCampanhasStore backs the list of "Campanhas de WhatsApp" (`ads:read`, ADR
 * 0043, phase 5): the store's campaigns newest first, page by page with the
 * API's opaque cursor, under one status filter, and the WhatsApp account beside
 * it so the screen can say what is missing. Statuses and counts are the
 * server's; the screen adds nothing up. Changing the filter reads again from
 * the start, and an answer that arrives after a newer question is dropped. A 404
 * says WhatsApp campaigns are off on this server.
 */
export const useCampanhasStore = defineStore('campanhas', () => {
  const items = shallowRef<CampaignSummary[]>([])
  const filter = ref<CampaignStatus | ''>('')
  const nextCursor = ref<string | undefined>(undefined)
  const account = shallowRef<WhatsAppAccount | null>(null)
  const loading = ref(false)
  const loadingMore = ref(false)
  /** loaded is true once a read answered, so "Nenhuma campanha ainda." never shows before it. */
  const loaded = ref(false)
  const error = ref<string | null>(null)
  /** notice is a line another screen left for the list, such as "Rascunho excluído.". */
  const notice = ref<string | null>(null)
  /** available is false once the server answered 404: WhatsApp campaigns are off. */
  const available = ref(true)
  const hasMore = computed(() => nextCursor.value !== undefined)
  /** ready is true while the WhatsApp is connected, so "Nova campanha" can end in a send. */
  const ready = computed(() => account.value?.state === 'connected')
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
      useStoreFeaturesStore().campaignsTurnedOff()
      return
    }
    error.value = errorMessage(failure)
  }

  async function loadAccount(): Promise<void> {
    try {
      account.value = await getWhatsAppAccount(api)
    } catch (failure) {
      // The list stays useful without it: only the "Conecte o WhatsApp" notice is lost.
      if (!(failure instanceof ApiError)) throw failure
      account.value = null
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
      const page = await listCampaigns(api, { limit: pageSize, status: filter.value === '' ? undefined : filter.value })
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

  /** open starts from "Todas" and reads the account and the first page. */
  async function open(): Promise<void> {
    filter.value = ''
    loaded.value = false
    available.value = true
    notice.value = arrival
    arrival = null
    await Promise.all([loadAccount(), reload()])
  }

  /** choose picks a status filter and reads from the start. */
  async function choose(status: CampaignStatus | ''): Promise<void> {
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
      const page = await listCampaigns(api, { cursor, limit: pageSize, status: filter.value === '' ? undefined : filter.value })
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

  return { items, filter, account, loading, loadingMore, loaded, error, available, hasMore, ready, notice, announce, open, reload, choose, loadMore }
})
