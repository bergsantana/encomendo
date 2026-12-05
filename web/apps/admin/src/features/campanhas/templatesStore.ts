import { ApiError, createMessageTemplate, deleteMessageTemplate, type ItemSummary, type KitSummary, listItems, listKits, listMessageTemplates, type MessageTemplate, newIdempotencyKey } from '@encomendo/api'
import { defineStore } from 'pinia'
import { ref, shallowRef } from 'vue'

import { api } from '../../api'
import { useForm } from '../../composables/useForm'
import { errorMessage } from '../../errorMessage'
import { useStoreFeaturesStore } from '../../stores/storeFeatures'
import { emptyTemplateDraft, type TemplateDraft, templateChecks, toTemplateRequest } from './newTemplateForm'

/** createCodes is the screen's wording for the answers "Enviar para análise" can get (docs/product/design-document.md, Modelos de mensagem). */
const createCodes = {
  invalid: 'Confira os campos destacados.',
  whatsapp_not_connected: 'Conecte o WhatsApp em Configurações › Anúncios.',
  store_not_published: 'Publique a página da loja antes de criar um modelo com botão.',
  provider_refused: 'A Meta recusou o modelo. Confira o texto e tente de novo.',
  provider_unavailable: 'Não foi possível falar com a Meta agora. Tente de novo em instantes.',
}

/** deleteCodes is the wording for "Excluir"; `template_in_use` names the campaigns apart. */
const deleteCodes = {
  template_in_use: 'Este modelo está em uma campanha em rascunho ou em envio. Troque o modelo da campanha ou cancele-a antes.',
  provider_unavailable: 'Não foi possível falar com a Meta agora. Tente de novo em instantes.',
}

/**
 * useTemplatesStore backs "Modelos de mensagem" (`ads:read` reads, `ads:manage`
 * writes; ADR 0043, phase 5): the store's templates with Meta's review status as
 * the worker last saved it, "Novo modelo" and "Excluir". The status words, the
 * "Como a pessoa vê" text and who may use a template are the server's; the
 * screen shows them. "Enviar para análise" sends one Idempotency-Key per
 * action, kept while the body stays the same, so a retry after no answer never
 * makes a second template at Meta. A 404 means WhatsApp campaigns are off.
 */
export const useTemplatesStore = defineStore('messageTemplates', () => {
  const items = shallowRef<MessageTemplate[]>([])
  const loading = ref(false)
  const loaded = ref(false)
  const error = ref<string | null>(null)
  const available = ref(true)
  const notice = ref<string | null>(null)
  /** removeError is why the last "Excluir" was refused, with the campaigns that hold the template. */
  const removeError = ref<string | null>(null)
  const removeReferences = ref<string[]>([])
  const draft = ref<TemplateDraft>(emptyTemplateDraft())
  const creating = useForm()
  const removing = ref(false)
  const pickerItems = shallowRef<ItemSummary[]>([])
  const pickerKits = shallowRef<KitSummary[]>([])
  const searching = ref(false)
  const pickerError = ref<string | null>(null)
  let attempt: { key: string; body: string } | null = null
  let pickerRead = 0

  function fail(failure: ApiError): string | null {
    if (failure.status === 404) {
      available.value = false
      useStoreFeaturesStore().campaignsTurnedOff()
      return null
    }
    return errorMessage(failure)
  }

  /** open reads the templates, forgetting the messages of an earlier visit. */
  async function open(): Promise<void> {
    loading.value = true
    error.value = null
    notice.value = null
    removeError.value = null
    available.value = true
    try {
      items.value = (await listMessageTemplates(api)).items
      loaded.value = true
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      error.value = fail(failure)
    } finally {
      loading.value = false
    }
  }

  /** startNew opens "Novo modelo" empty. */
  function startNew(): void {
    draft.value = emptyTemplateDraft()
    creating.clear()
    attempt = null
    pickerError.value = null
  }

  /** chooseButton answers "Botão (opcional)": a new choice forgets the old target. */
  function chooseButton(kind: TemplateDraft['buttonKind']): void {
    draft.value.buttonKind = kind
    draft.value.target = null
    delete creating.fieldErrors.value['button.target']
  }

  /** searchTargets reads the catalog for "Buscar kit" and "Buscar item"; only what shows on the store page is offered. */
  async function searchTargets(what: 'items' | 'kits', text: string): Promise<void> {
    const mine = ++pickerRead
    searching.value = true
    pickerError.value = null
    try {
      const request = { q: text.trim() === '' ? undefined : text.trim(), limit: 20 }
      if (what === 'items') {
        const found = (await listItems(api, request)).items.filter((item) => item.published && !item.archived)
        if (mine === pickerRead) pickerItems.value = found
      } else {
        const found = (await listKits(api, request)).items.filter((kit) => kit.published && !kit.archived)
        if (mine === pickerRead) pickerKits.value = found
      }
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      if (mine === pickerRead) pickerError.value = errorMessage(failure)
    } finally {
      if (mine === pickerRead) searching.value = false
    }
  }

  /** chooseTarget picks the kit or item the button opens, from what the picker listed. */
  function chooseTarget(id: string): void {
    const found = draft.value.buttonKind === 'kit' ? pickerKits.value.find((kit) => kit.id === id) : pickerItems.value.find((item) => item.id === id)
    if (found !== undefined) draft.value.target = { id: found.id, name: found.name }
    delete creating.fieldErrors.value['button.target']
  }

  /** create is "Enviar para análise". It resolves whether Meta has the template now (in review). */
  async function create(): Promise<boolean> {
    notice.value = null
    const body = toTemplateRequest(draft.value)
    const text = JSON.stringify(body)
    const saved = await creating.attempt(templateChecks(draft.value), { byCode: createCodes }, async () => {
      if (attempt === null || attempt.body !== text) attempt = { key: newIdempotencyKey(), body: text }
      const made = await createMessageTemplate(api, body, attempt.key)
      items.value = [made, ...items.value.filter((one) => one.id !== made.id)]
    })
    if (saved) {
      attempt = null
      notice.value = 'Modelo enviado. A Meta vai analisar antes do primeiro envio.'
    }
    return saved
  }

  /** remove is "Excluir" on a template. It resolves whether it is gone. */
  async function remove(template: MessageTemplate): Promise<boolean> {
    removing.value = true
    removeError.value = null
    removeReferences.value = []
    notice.value = null
    try {
      await deleteMessageTemplate(api, template.id)
      items.value = items.value.filter((one) => one.id !== template.id)
      notice.value = 'Modelo excluído.'
      return true
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      removeError.value = errorMessage(failure, deleteCodes)
      removeReferences.value = failure.references.map((reference) => reference.name)
      return false
    } finally {
      removing.value = false
    }
  }

  return {
    items,
    loading,
    loaded,
    error,
    available,
    notice,
    removeError,
    removeReferences,
    draft,
    creating: creating.submitting,
    createError: creating.error,
    createFieldErrors: creating.fieldErrors,
    removing,
    pickerItems,
    pickerKits,
    searching,
    pickerError,
    open,
    startNew,
    chooseButton,
    searchTargets,
    chooseTarget,
    create,
    remove,
  }
})
