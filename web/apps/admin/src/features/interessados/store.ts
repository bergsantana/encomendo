import { ApiError, createLead, type LeadStatus, type LeadSummary, listLeads, type NewLeadRequest, type Reference } from '@encomendo/api'
import { defineStore } from 'pinia'
import { computed, ref, shallowRef } from 'vue'

import { api } from '../../api'
import { type FieldCheck, useForm } from '../../composables/useForm'
import { errorMessage } from '../../errorMessage'
import { isWhatsappNumber } from '../../phone'
import { useStoreFeaturesStore } from '../../stores/storeFeatures'
import { searchTerm } from '../clientes/store'
import { useLeadStore } from './leadStore'

const pageSize = 20
const phoneTakenMessage = 'Já existe um interessado com este WhatsApp.'

/** NewLeadDraft is what "Novo interessado" holds while it is typed. */
export interface NewLeadDraft {
  name: string
  phone: string
  email: string
  note: string
}

/** emptyLeadDraft is a blank "Novo interessado". */
export function emptyLeadDraft(): NewLeadDraft {
  return { name: '', phone: '', email: '', note: '' }
}

/** emailLooksRight is the cheap check before the call; the server judges the e-mail again. */
function emailLooksRight(text: string): boolean {
  return text === '' || /^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(text)
}

/**
 * leadChecks is what "Novo interessado" needs before it calls the API, with the
 * words of the product. The two checks of one field never fail together, so the
 * message of a field is always the one that applies.
 */
function leadChecks(draft: NewLeadDraft): FieldCheck[] {
  const name = draft.name.trim()
  return [
    ['name', name, 'Informe o nome.'],
    ['name', name, 'O nome é longo demais.', (text) => text.length <= 120],
    ['phone', draft.phone.trim(), 'Informe o WhatsApp.'],
    ['phone', draft.phone, 'Confira o número: use DDD e 8 ou 9 dígitos.', (text) => text.trim() === '' || isWhatsappNumber(text)],
    ['email', draft.email.trim(), 'Confira o e-mail.', emailLooksRight],
    ['note', draft.note, 'Use uma observação de até 1000 caracteres.', (text) => text.length <= 1000],
  ]
}

/**
 * useLeadsStore backs the list of Interessados (`order:read`, ADR 0043): the
 * store's people, latest activity first, page by page with the API's opaque
 * cursor, under a status filter, a search of a name or WhatsApp digits and the
 * chip of one ad. Any change of those reads from the start, and an answer that
 * arrives after a newer question is dropped. It also holds "Novo interessado"
 * (`order:write`): its draft, its messages and, when the WhatsApp is taken, the
 * Interessado who already has it. Statuses, dates and origins are the server's.
 */
export const useLeadsStore = defineStore('leads', () => {
  const items = shallowRef<LeadSummary[]>([])
  const filter = ref<LeadStatus | ''>('')
  const query = ref('')
  /** ad is the chip "Anúncio: {nome} ×": the ad whose form the list is narrowed to. */
  const ad = shallowRef<{ id: string; name: string } | null>(null)
  const nextCursor = ref<string | undefined>(undefined)
  const loading = ref(false)
  const loadingMore = ref(false)
  /** loaded is true once a read answered, so "Nenhum interessado ainda." never shows before it. */
  const loaded = ref(false)
  const error = ref<string | null>(null)
  /** available is false once the server answered 404: Meta is off on this server. */
  const available = ref(true)
  const hasMore = computed(() => nextCursor.value !== undefined)
  let read = 0

  const form = useForm()
  /** taken is the Interessado that already has the WhatsApp typed, for "Abrir interessado". */
  const taken = shallowRef<Reference | null>(null)

  function fail(failure: ApiError): void {
    if (failure.status === 403 && failure.code === 'plan_feature_unavailable') {
      // The store's plan has no such feature (Básico, ADR 0049): the screen offers the plans instead.
      available.value = false
      useStoreFeaturesStore().planFeatureUnavailable()
      return
    }
    if (failure.status === 404) {
      available.value = false
      useStoreFeaturesStore().adsTurnedOff()
      return
    }
    error.value = errorMessage(failure)
  }

  function request(cursor?: string) {
    return { cursor, limit: pageSize, status: filter.value === '' ? undefined : filter.value, q: searchTerm(query.value), adId: ad.value?.id }
  }

  /** reload reads the first page again under the current filters. */
  async function reload(): Promise<void> {
    const mine = ++read
    loading.value = true
    loadingMore.value = false
    error.value = null
    items.value = []
    nextCursor.value = undefined
    try {
      const page = await listLeads(api, request())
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

  /** open starts from the filters the address names (Hoje's "Ver", an ad's "Ver interessados") and reads the first page. */
  async function open(start: { status?: LeadStatus; adId?: string; adName?: string } = {}): Promise<void> {
    filter.value = start.status ?? ''
    query.value = ''
    ad.value = start.adId === undefined ? null : { id: start.adId, name: start.adName ?? 'selecionado' }
    loaded.value = false
    available.value = true
    await reload()
  }

  /** choose picks a status filter and reads from the start. */
  async function choose(status: LeadStatus | ''): Promise<void> {
    filter.value = status
    await reload()
  }

  /** clearAd takes the ad's chip off and reads from the start. */
  async function clearAd(): Promise<void> {
    ad.value = null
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
      const page = await listLeads(api, request(cursor))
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

  function toRequest(draft: NewLeadDraft): NewLeadRequest {
    const body: NewLeadRequest = { name: draft.name.trim(), phone: draft.phone.trim() }
    if (draft.email.trim() !== '') body.email = draft.email.trim()
    if (draft.note.trim() !== '') body.note = draft.note.trim()
    return body
  }

  /**
   * create is "Salvar" on "Novo interessado". It resolves the new Interessado's
   * id, or null when a field is wrong or the server refused; a WhatsApp the store
   * already has leaves `taken` for "Abrir interessado".
   */
  async function create(draft: NewLeadDraft): Promise<string | null> {
    taken.value = null
    let madeId: string | null = null
    await form.attempt(
      leadChecks(draft),
      { byCode: { phone_taken: phoneTakenMessage } },
      async () => {
        try {
          const made = await createLead(api, toRequest(draft))
          madeId = made.id
          useLeadStore().announce('Interessado cadastrado.')
        } catch (failure) {
          if (failure instanceof ApiError && failure.code === 'phone_taken') taken.value = failure.references[0] ?? null
          throw failure
        }
      },
    )
    return madeId
  }

  /** forgetDraft drops the messages of an earlier "Novo interessado". */
  function forgetDraft(): void {
    form.clear()
    taken.value = null
  }

  return {
    items,
    filter,
    query,
    ad,
    loading,
    loadingMore,
    loaded,
    error,
    available,
    hasMore,
    saving: form.submitting,
    formError: form.error,
    fieldErrors: form.fieldErrors,
    taken,
    open,
    reload,
    choose,
    clearAd,
    loadMore,
    create,
    forgetDraft,
  }
})
