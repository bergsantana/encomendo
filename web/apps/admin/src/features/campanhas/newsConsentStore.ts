import { ApiError, getCustomerNewsConsent, getLeadNewsConsent, type NewsConsentState, setCustomerNewsConsent, setLeadNewsConsent } from '@encomendo/api'
import { defineStore } from 'pinia'
import { ref, shallowRef } from 'vue'

import { api } from '../../api'
import { errorMessage } from '../../errorMessage'

/** Subject is whose "Novidades pelo WhatsApp" this is: a customer or an Interessado, by id. A phone number never goes in an address. */
export interface Subject {
  kind: 'customer' | 'lead'
  id: string
}

const codes = {
  lead_anonymized: 'Os dados deste interessado foram apagados.',
  invalid: 'Não foi possível salvar. Tente de novo.',
}

/**
 * useNewsConsentStore backs "Novidades pelo WhatsApp" in a customer's drawer
 * and on an Interessado's page (ADR 0043, phase 5): whether the person's
 * WhatsApp receives the store's news and the history of the aceites, newest
 * first. Everyone who reads orders (`order:read`) reads it; whoever writes
 * orders (`order:write`) marks and stops it, the call is idempotent and takes no
 * version. A 404 means WhatsApp campaigns are off, and the section is not
 * drawn. The state is the server's: nothing is worked out here.
 */
export const useNewsConsentStore = defineStore('newsConsent', () => {
  const state = shallowRef<NewsConsentState | null>(null)
  const loading = ref(false)
  /** available is false once the server answered 404: WhatsApp campaigns are off. */
  const available = ref(true)
  /** erased is true when the server says the Interessado's data were erased: there is no aceite to show. */
  const erased = ref(false)
  const loadError = ref<string | null>(null)
  const actionError = ref<string | null>(null)
  const notice = ref<string | null>(null)
  const busy = ref(false)
  let current: Subject | null = null
  let read = 0

  function forget(): void {
    loadError.value = null
    actionError.value = null
    notice.value = null
  }

  /** open reads the aceite of one customer or Interessado. */
  async function open(subject: Subject): Promise<void> {
    const mine = ++read
    current = subject
    forget()
    state.value = null
    erased.value = false
    available.value = true
    loading.value = true
    try {
      const found = subject.kind === 'customer' ? await getCustomerNewsConsent(api, subject.id) : await getLeadNewsConsent(api, subject.id)
      if (mine === read) state.value = found
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      if (mine !== read) return
      if (failure.status === 404) available.value = false
      else if (failure.code === 'lead_anonymized') erased.value = true
      else loadError.value = errorMessage(failure, codes)
    } finally {
      if (mine === read) loading.value = false
    }
  }

  /** set is "Marcar que quer receber" (`true`) or "Parar de enviar" (`false`). It resolves whether it was saved. */
  async function set(subscribed: boolean): Promise<boolean> {
    const subject = current
    if (subject === null) return false
    busy.value = true
    forget()
    try {
      const saved = subject.kind === 'customer' ? await setCustomerNewsConsent(api, subject.id, subscribed) : await setLeadNewsConsent(api, subject.id, subscribed)
      if (current === subject) {
        state.value = saved
        notice.value = subscribed ? 'Aceite registrado.' : 'Envio de novidades parado.'
      }
      return true
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      if (failure.code === 'lead_anonymized') erased.value = true
      actionError.value = errorMessage(failure, codes)
      return false
    } finally {
      busy.value = false
    }
  }

  return { state, loading, available, erased, loadError, actionError, notice, busy, open, set }
})
