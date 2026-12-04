import { ApiError, getMyMembership, type MyMembership, setStoreOrderNotices, type StoreOrderNoticesInput } from '@encomendo/api'
import { defineStore } from 'pinia'
import { ref, shallowRef } from 'vue'

import { api } from '../../api'
import { errorMessage } from '../../errorMessage'

const conflictMessage = 'Este aviso foi alterado em outro lugar. Recarregue para ver como está.'
const failedMessage = 'Não foi possível salvar. Tente de novo.'

/**
 * useAccountStore backs Minha conta: the caller's own membership in the
 * selected store (store, role and the e-mail notice switches: store page orders
 * and, while Meta is on, new Interessados). Every role may
 * read and change it; the switches are per store. A switch saves at once with
 * the membership's version, so another device saving first shows as a
 * conflict instead of being overwritten, and a failed save puts the switch
 * back where it was.
 */
export const useAccountStore = defineStore('account', () => {
  const membership = shallowRef<MyMembership | null>(null)
  /** loadError is why the last read failed, with "Tentar de novo" on the screen. */
  const loadError = ref<string | null>(null)
  const loading = ref(false)
  const saving = ref(false)
  /** notice says the switch was saved: "Aviso ligado." or "Aviso desligado.". */
  const notice = ref<string | null>(null)
  /** saveError is why the last save failed. */
  const saveError = ref<string | null>(null)
  /** conflict is true when another device changed the switch first: the screen offers "Recarregar". */
  const conflict = ref(false)

  function clearMessages(): void {
    notice.value = null
    saveError.value = null
    conflict.value = false
  }

  /** open reads the membership, forgetting the messages of an earlier visit. */
  async function open(): Promise<void> {
    clearMessages()
    loading.value = true
    loadError.value = null
    try {
      membership.value = await getMyMembership(api)
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      membership.value = null
      loadError.value = errorMessage(failure)
    } finally {
      loading.value = false
    }
  }

  /**
   * save sends one switch and resolves whether it was saved. Nothing changes on
   * screen until the server answers, so a refusal leaves the switch where it was.
   */
  async function save(on: boolean, body: (current: MyMembership) => StoreOrderNoticesInput): Promise<boolean> {
    const current = membership.value
    if (current === null || saving.value) return false
    clearMessages()
    saving.value = true
    try {
      membership.value = await setStoreOrderNotices(api, body(current))
      notice.value = on ? 'Aviso ligado.' : 'Aviso desligado.'
      return true
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      if (failure.code === 'version_conflict') conflict.value = true
      saveError.value = failure.code === 'version_conflict' ? conflictMessage : failedMessage
      return false
    } finally {
      saving.value = false
    }
  }

  /** setStoreOrders turns "Avisar quando chegar um pedido pela página da loja" on or off. */
  function setStoreOrders(on: boolean): Promise<boolean> {
    return save(on, (current) => ({ storeOrders: on, version: current.version }))
  }

  /**
   * setNewLeads turns "Avisar quando chegar um novo interessado" on or off (ADR
   * 0043). The body carries the other switch as it is, so the two never undo each other.
   */
  function setNewLeads(on: boolean): Promise<boolean> {
    return save(on, (current) => ({ storeOrders: current.notifyStoreOrders, newLeads: on, version: current.version }))
  }

  return { membership, loading, loadError, saving, notice, saveError, conflict, open, setStoreOrders, setNewLeads }
})
