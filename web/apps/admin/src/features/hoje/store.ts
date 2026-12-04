import { ApiError, getLeadsToday, getShippingSettings, getToday, inventoryToday, listPaymentAttention, type PaymentAttentionList, type ProductionToday, productionToday, type PurchasingToday, purchasingToday, type StockItem, type Today } from '@encomendo/api'
import { defineStore } from 'pinia'
import { ref, shallowRef, watch } from 'vue'

import { api } from '../../api'
import { errorMessage } from '../../errorMessage'
import { useSessionStore } from '../../stores/session'
import { useStoreFeaturesStore } from '../../stores/storeFeatures'

/**
 * useHojeStore backs Hoje: the answer of GET /today as the server built it
 * (counts, "Precisa de você" and "Próximas entregas", for the store's day).
 * Nothing is counted or sorted here, so the screen can never disagree with
 * the server or with the Android shell. The roles that buy (`purchase:write`)
 * also read what purchasing needs today ("Compras a enviar" and its entries
 * of "Precisa de você"); the other roles never call that endpoint. With
 * Produção on, every role also sees "Produção desta semana"; with Estoque on,
 * the Dono and Admin (`inventory:adjust`) see the items below their minimum in
 * "Precisa de você". Both are the server's answer, read only for a store that
 * uses them. The roles that write orders (`order:write`) also read the online
 * payments that need the store ("A devolver", "Contestada"); a server with
 * Asaas off answers 404 and the list is then empty. The same roles read the
 * count of new Interessados (ADR 0043), one entry of "Precisa de você".
 */
export const useHojeStore = defineStore('hoje', () => {
  const session = useSessionStore()
  const features = useStoreFeaturesStore()
  const today = shallowRef<Today | null>(null)
  /** purchasing is Compras' part of Hoje, or null for a role that does not buy or when it could not be read. */
  const purchasing = shallowRef<PurchasingToday | null>(null)
  /** production is "Produção desta semana", or null when the store does not use Produção or it could not be read. */
  const production = shallowRef<ProductionToday | null>(null)
  /** lowStock are the items de estoque below their minimum ("Estoque baixo"), for the roles that change the stock. */
  const lowStock = shallowRef<StockItem[]>([])
  /** payments are the online payments "A devolver" and "Contestada", for the roles that write orders; empty when the server has Asaas off. */
  const payments = shallowRef<PaymentAttentionList['items']>([])
  /** newLeads is the count of Interessados in "Novo" for the roles that write orders; 0 for the others, while Meta is off on the server and when it could not be read. */
  const newLeads = ref(0)
  /** reconnect is true when the Dono's Melhor Envio link needs to be renewed ("Reconecte o Melhor Envio para calcular fretes."); false for every other role and while the server has Melhor Envio off. */
  const reconnect = ref(false)
  const loading = ref(false)
  /** loadError is why the last read failed; the screen then offers "Tentar de novo". */
  const loadError = ref<string | null>(null)
  let read = 0
  let extrasRead = 0

  /** readPurchasing reads Compras' part of Hoje; Hoje works without it, so a failed read leaves it out and says nothing. */
  async function readPurchasing(): Promise<PurchasingToday | null> {
    // The endpoint is purchase:write only: skipping the call spares every other role a 403 on each load of Hoje. The API still decides.
    if (!session.can('purchase:write')) return null
    try {
      return await purchasingToday(api)
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      return null
    }
  }

  /** readProduction reads "Produção desta semana"; Hoje works without it, so a failed read leaves it out. */
  async function readProduction(): Promise<ProductionToday | null> {
    if (!features.productionEnabled) return null
    try {
      const answer = await productionToday(api)
      return answer.enabled ? answer : null
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      return null
    }
  }

  /** readLowStock reads the items below their minimum; only `inventory:adjust` calls it, and only with Estoque on. */
  async function readLowStock(): Promise<StockItem[]> {
    if (!features.stockEnabled || !session.can('inventory:adjust')) return []
    try {
      return (await inventoryToday(api)).low
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      return []
    }
  }

  /** readPayments reads the online payments that need the store; Hoje works without them, so a 404 (Asaas off) or any failed read leaves them out. */
  async function readPayments(): Promise<PaymentAttentionList['items']> {
    if (!session.can('order:write')) return []
    try {
      return (await listPaymentAttention(api)).items
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      return []
    }
  }

  /** readNewLeads reads the count of "Novo" Interessados; Hoje works without it, so a failed read leaves the entry out. The server answers 0 while Meta is off. */
  async function readNewLeads(): Promise<number> {
    if (!session.can('order:write')) return 0
    try {
      return (await getLeadsToday(api)).newCount
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      return 0
    }
  }

  /** readReconnect asks the Dono's Configurações › Envio whether the Melhor Envio link needs renewing; Hoje works without it, so a failed read leaves the entry out. */
  async function readReconnect(): Promise<boolean> {
    if (!session.can('shipping:connect')) return false
    try {
      const settings = await getShippingSettings(api)
      return settings.melhorEnvioEnabled && settings.connection.state === 'needs_reconnect'
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      return false
    }
  }

  /**
   * refreshExtras reads Produção's and Estoque's parts again. The screen calls
   * it when the store's settings arrive after Hoje opened, so the cards do not
   * wait for the next visit.
   */
  async function refreshExtras(): Promise<void> {
    const mine = ++extrasRead
    const [made, low] = await Promise.all([readProduction(), readLowStock()])
    // A newer read started meanwhile, perhaps with the settings known: its answer is the one to show.
    if (mine !== extrasRead) return
    production.value = made
    lowStock.value = low
  }

  /** open reads Hoje again. A slower, older read never replaces a newer one. */
  async function open(): Promise<void> {
    const mine = ++read
    loading.value = true
    loadError.value = null
    try {
      const [answer, purchases, attention, renew, leads] = await Promise.all([getToday(api), readPurchasing(), readPayments(), readReconnect(), readNewLeads()])
      if (mine === read) {
        today.value = answer
        purchasing.value = purchases
        payments.value = attention
        reconnect.value = renew
        newLeads.value = leads
      }
      // After the day itself, so the store's settings have had their chance to arrive first.
      await refreshExtras()
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      if (mine === read) loadError.value = errorMessage(failure)
    } finally {
      if (mine === read) loading.value = false
    }
  }

  // The store's settings may arrive after Hoje opened (a reload on this screen): then Produção's and Estoque's parts are read.
  watch(
    () => [features.productionEnabled, features.stockEnabled],
    () => void refreshExtras(),
  )

  return { today, purchasing, production, lowStock, payments, newLeads, reconnect, loading, loadError, open }
})
