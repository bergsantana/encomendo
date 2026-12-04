import { addLeadNote, anonymizeLead, ApiError, getLead, type Lead, type LeadStatus, moveLead, updateLead } from '@encomendo/api'
import { defineStore } from 'pinia'
import { computed, ref, shallowRef } from 'vue'

import { api } from '../../api'
import { type FieldCheck, useForm } from '../../composables/useForm'
import { errorMessage } from '../../errorMessage'
import { openWhatsapp } from '../../openLink'
import { allowedMoves } from './labels'

/** codes is the screen's wording for the answers the Interessado's routes add (docs/product/design-document.md, Interessados). */
const codes = {
  version_conflict: 'Este interessado mudou. Recarregue e tente de novo.',
  lead_anonymized: 'Os dados deste interessado foram apagados.',
  not_found: 'Interessado não encontrado.',
}

const notes = { note: 'Escreva a observação.', long: 'Use uma observação de até 1000 caracteres.' }

/**
 * useLeadStore backs the page of one Interessado (`order:read`, ADR 0043): its
 * data, the history the server sends (newest 100, newest first) and the
 * actions. Each action sends the version it read, so a second device saving
 * first shows as a conflict with "Recarregar" and never overwrites. The
 * statuses an action may reach are the server's call; `moves` only decides
 * which buttons to offer. "Chamar no WhatsApp" opens the server's `wa.me` link
 * and changes nothing: after it a "Novo" Interessado is offered "Marcar como Em
 * conversa", and the status moves only when the team says so.
 */
export const useLeadStore = defineStore('lead', () => {
  const lead = shallowRef<Lead | null>(null)
  const loading = ref(false)
  const loadError = ref<string | null>(null)
  /** notFound is true for an address that names no Interessado of the store. */
  const notFound = ref(false)
  /** notice is the line of the last action: "Status alterado.", "Dados corrigidos." … */
  const notice = ref<string | null>(null)
  /** actionError is why the last action was refused; with a conflict the screen offers "Recarregar". */
  const actionError = ref<string | null>(null)
  const conflict = ref(false)
  const busy = ref(false)
  /** offerTalking is true after "Chamar no WhatsApp" on a "Novo" Interessado: the page asks "Já falou com a pessoa?". */
  const offerTalking = ref(false)
  const editing = useForm()
  const noting = useForm()
  let arrival: string | null = null
  let read = 0

  const moves = computed<readonly Exclude<LeadStatus, 'new'>[]>(() => (lead.value === null || lead.value.anonymized ? [] : allowedMoves[lead.value.status]))

  /** announce leaves a line for the next time the page opens, such as "Interessado cadastrado." after "Novo interessado". */
  function announce(text: string): void {
    arrival = text
  }

  function forget(): void {
    notice.value = null
    actionError.value = null
    conflict.value = false
    editing.clear()
    noting.clear()
  }

  /** open reads the Interessado, forgetting the messages of an earlier visit. */
  async function open(leadId: string): Promise<void> {
    const mine = ++read
    forget()
    offerTalking.value = false
    notFound.value = false
    loadError.value = null
    if (lead.value?.id !== leadId) lead.value = null
    notice.value = arrival
    arrival = null
    loading.value = true
    try {
      const found = await getLead(api, leadId)
      if (mine === read) lead.value = found
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      if (mine !== read) return
      lead.value = null
      notFound.value = failure.status === 404
      loadError.value = notFound.value ? null : errorMessage(failure)
    } finally {
      if (mine === read) loading.value = false
    }
  }

  /** reload reads the Interessado again after a conflict. */
  async function reload(): Promise<void> {
    if (lead.value !== null) await open(lead.value.id)
  }

  /** run calls one action on the Interessado and shows what it said; it resolves whether it worked. */
  async function run(call: (current: Lead) => Promise<Lead>, done: string): Promise<boolean> {
    const current = lead.value
    if (current === null || busy.value) return false
    forget()
    busy.value = true
    try {
      lead.value = await call(current)
      notice.value = done
      return true
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      conflict.value = needsReload(failure.code)
      actionError.value = errorMessage(failure, codes)
      return false
    } finally {
      busy.value = false
    }
  }

  /** move changes the status ("Mudar status", "Marcar como Em conversa"). */
  async function move(status: Exclude<LeadStatus, 'new'>): Promise<boolean> {
    const moved = await run((current) => moveLead(api, current.id, { status, version: current.version }), 'Status alterado.')
    if (moved) offerTalking.value = false
    return moved
  }

  /** call is "Chamar no WhatsApp": it opens the server's link and never changes the status. */
  function call(url: string | undefined, status: LeadStatus): void {
    if (url === undefined) return
    openWhatsapp(url)
    offerTalking.value = status === 'new'
  }

  /** erase is "Apagar dados": the person's data are erased now, for good. */
  function erase(): Promise<boolean> {
    return run((current) => anonymizeLead(api, current.id, current.version), 'Dados apagados.')
  }

  function nameChecks(name: string, email: string): FieldCheck[] {
    return [
      ['name', name.trim(), 'Informe o nome.'],
      ['name', name, 'O nome é longo demais.', (text) => text.trim().length <= 120],
      ['email', email.trim(), 'Confira o e-mail.', (text) => text === '' || /^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(text)],
    ]
  }

  /** needsReload says whether a refusal means the page is out of date: someone saved first, or the data were erased. */
  function needsReload(code: string | null): boolean {
    return code === 'version_conflict' || code === 'lead_anonymized'
  }

  /** correct is "Salvar" on "Corrigir dados": the name and the e-mail; an empty e-mail removes it. */
  async function correct(name: string, email: string): Promise<boolean> {
    const current = lead.value
    if (current === null || busy.value) return false
    forget()
    let refusal: string | null = null
    busy.value = true
    let worked: boolean
    try {
      worked = await editing.attempt(nameChecks(name, email), { byCode: codes }, async () => {
        try {
          lead.value = await updateLead(api, current.id, { name: name.trim(), email: email.trim() === '' ? null : email.trim(), version: current.version })
        } catch (failure) {
          if (failure instanceof ApiError) refusal = failure.code
          throw failure
        }
      })
    } finally {
      busy.value = false
    }
    if (worked) notice.value = 'Dados corrigidos.'
    conflict.value = needsReload(refusal)
    return worked
  }

  /** addNote is "Adicionar" on "Adicionar observação". A note takes no version, so two at once are both kept. */
  async function addNote(text: string): Promise<boolean> {
    const current = lead.value
    if (current === null || busy.value) return false
    forget()
    let refusal: string | null = null
    busy.value = true
    let worked: boolean
    try {
      worked = await noting.attempt(
        [
          ['text', text.trim(), notes.note],
          ['text', text, notes.long, (value) => value.length <= 1000],
        ],
        { byCode: codes },
        async () => {
          try {
            lead.value = await addLeadNote(api, current.id, { text: text.trim() })
          } catch (failure) {
            if (failure instanceof ApiError) refusal = failure.code
            throw failure
          }
        },
      )
    } finally {
      busy.value = false
    }
    if (worked) notice.value = 'Observação adicionada.'
    conflict.value = needsReload(refusal)
    return worked
  }

  return {
    lead,
    loading,
    loadError,
    notFound,
    notice,
    actionError,
    conflict,
    busy,
    offerTalking,
    moves,
    editError: editing.error,
    editFieldErrors: editing.fieldErrors,
    noteError: noting.error,
    noteFieldErrors: noting.fieldErrors,
    announce,
    open,
    reload,
    move,
    call,
    erase,
    correct,
    addNote,
  }
})
