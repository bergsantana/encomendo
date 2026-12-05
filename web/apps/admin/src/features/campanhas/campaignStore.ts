import {
  type AudiencePreview,
  ApiError,
  cancelCampaign,
  type Campaign,
  createCampaign,
  deleteCampaignDraft,
  getCampaign,
  getWhatsAppAccount,
  listMessageTemplates,
  type MessageTemplate,
  newIdempotencyKey,
  previewCampaignAudience,
  sendCampaign,
  updateCampaign,
  type WhatsAppAccount,
} from '@encomendo/api'
import { defineStore } from 'pinia'
import { ref, shallowRef } from 'vue'

import { api } from '../../api'
import { useForm } from '../../composables/useForm'
import { errorMessage } from '../../errorMessage'
import { useStoreFeaturesStore } from '../../stores/storeFeatures'
import { audienceOf, type CampaignDraft, campaignChecks, draftOf, emptyCampaignDraft, toCampaignRequest } from './campaignForm'
import { useCampanhasStore } from './store'

const previewDelay = 300

/** saveCodes is the screen's wording for the answers a save can get (docs/product/design-document.md, Campanhas). */
const saveCodes = {
  invalid: 'Confira os campos destacados.',
  version_conflict: 'Esta campanha mudou. Recarregue e tente de novo.',
  invalid_transition: 'Esta campanha já foi enviada.',
  whatsapp_not_connected: 'Conecte o WhatsApp em Configurações › Anúncios.',
}

/** noOne is the refusal of a send to an audience with nobody in it. */
const noOne = 'Não há ninguém com aceite para receber esta campanha.'

/**
 * useCampaignStore backs the page of one campaign and "Nova campanha" (ADR 0043,
 * phase 5): the draft as typed, the templates to choose from, the server's live
 * count and estimated cost for the audience, "Salvar rascunho", "Enviar
 * campanha", "Cancelar envio" and "Excluir rascunho". The count, the cost and
 * every status are the server's: the screen never adds up people or money. A
 * send carries the count the person confirmed (`expectedRecipients`); when the
 * server's recount differs nothing starts and the new count is shown
 * (`audience_changed`), so the cost agreed is the cost sent. One
 * Idempotency-Key is kept for a send while its body stays the same, and an
 * unchanged draft is not saved again, so a retry after no answer is a replay.
 */
export const useCampaignStore = defineStore('campaign', () => {
  const campaign = shallowRef<Campaign | null>(null)
  const draft = ref<CampaignDraft>(emptyCampaignDraft())
  const templates = shallowRef<MessageTemplate[]>([])
  const account = shallowRef<WhatsAppAccount | null>(null)
  const preview = shallowRef<AudiencePreview | null>(null)
  const previewing = ref(false)
  const previewError = ref<string | null>(null)
  const loading = ref(false)
  const loadError = ref<string | null>(null)
  const notFound = ref(false)
  const notice = ref<string | null>(null)
  const actionError = ref<string | null>(null)
  const conflict = ref(false)
  const busy = ref(false)
  /** confirming is true while "Enviar para {n} pessoas?" is on the screen. */
  const confirming = ref(false)
  const saving = useForm()
  let arrival: string | null = null
  let read = 0
  let previewRead = 0
  let previewTimer: ReturnType<typeof setTimeout> | undefined
  let previewAbort: AbortController | undefined
  /** savedBody is the request the server holds for this draft, to tell an unchanged draft from one to save again. */
  let savedBody = ''
  let sendAttempt: { key: string; body: string } | null = null

  /** announce leaves a line for the next time the page opens, such as "Rascunho salvo." after a first save. */
  function announce(text: string): void {
    arrival = text
  }

  function forget(): void {
    saving.clear()
    notice.value = null
    actionError.value = null
    conflict.value = false
    confirming.value = false
  }

  function clearPreview(): void {
    clearTimeout(previewTimer)
    previewAbort?.abort()
    previewRead += 1
    previewing.value = false
    previewError.value = null
  }

  function campaignsOff(failure: ApiError): boolean {
    if (failure.status !== 404) return false
    useStoreFeaturesStore().campaignsTurnedOff()
    return true
  }

  /** loadAround reads what the form chooses from: the templates and the WhatsApp account. A failure leaves them empty, and the server checks the choice again. */
  async function loadAround(): Promise<void> {
    const [found, state] = await Promise.allSettled([listMessageTemplates(api), getWhatsAppAccount(api)])
    templates.value = found.status === 'fulfilled' ? found.value.items : []
    account.value = state.status === 'fulfilled' ? state.value : null
    for (const result of [found, state]) {
      if (result.status === 'rejected' && !(result.reason instanceof ApiError)) throw result.reason
    }
  }

  /** leave drops what is still pending when the screen closes: a count asked for but not yet read. */
  function leave(): void {
    clearPreview()
  }

  /** openNew starts "Nova campanha" empty. */
  async function openNew(): Promise<void> {
    read += 1
    clearPreview()
    forget()
    campaign.value = null
    draft.value = emptyCampaignDraft()
    preview.value = null
    notFound.value = false
    loadError.value = null
    savedBody = ''
    sendAttempt = null
    notice.value = arrival
    arrival = null
    await loadAround()
  }

  /** open reads one campaign and what its form chooses from. */
  async function open(campaignId: string): Promise<void> {
    const mine = ++read
    clearPreview()
    forget()
    notFound.value = false
    loadError.value = null
    sendAttempt = null
    if (campaign.value?.id !== campaignId) campaign.value = null
    notice.value = arrival
    arrival = null
    loading.value = true
    try {
      const [found] = await Promise.all([getCampaign(api, campaignId), loadAround()])
      if (mine !== read) return
      campaign.value = found
      draft.value = draftOf(found)
      preview.value = found.preview ?? null
      savedBody = JSON.stringify(toCampaignRequest(draft.value))
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      if (mine !== read) return
      if (failure.status === 404) {
        // Also what the API answers while campaigns are off; the menu's own read of the WhatsApp account is what hides them.
        notFound.value = true
        return
      }
      loadError.value = errorMessage(failure)
    } finally {
      if (mine === read) loading.value = false
    }
  }

  /** refresh reads the campaign again without a spinner, for a page showing the progress of a send; a failure keeps what is on screen. */
  async function refresh(): Promise<void> {
    const current = campaign.value
    if (current === null || busy.value) return
    const mine = read
    try {
      const found = await getCampaign(api, current.id)
      if (mine === read && campaign.value?.id === found.id) campaign.value = found
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
    }
  }

  /** readPreview asks the server for the count and the cost now; an answer that arrives after a newer question is dropped. */
  async function readPreview(): Promise<void> {
    clearTimeout(previewTimer)
    previewAbort?.abort()
    const audience = audienceOf(draft.value)
    const mine = ++previewRead
    if (audience === null) {
      preview.value = null
      previewing.value = false
      return
    }
    previewAbort = new AbortController()
    previewing.value = true
    previewError.value = null
    try {
      const answer = await previewCampaignAudience(api, { audience, ...(draft.value.templateId === '' ? {} : { templateId: draft.value.templateId }) }, { signal: previewAbort.signal })
      if (mine === previewRead) preview.value = answer
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      if (mine !== previewRead) return
      preview.value = null
      if (!campaignsOff(failure)) previewError.value = errorMessage(failure)
    } finally {
      if (mine === previewRead) previewing.value = false
    }
  }

  /** audienceChanged is called when "Quem recebe" or "Modelo" changes: the count is asked again once the typing settles. */
  function audienceChanged(): void {
    clearTimeout(previewTimer)
    previewTimer = setTimeout(() => void readPreview(), previewDelay)
  }

  function saveMessage(failure: ApiError): string {
    return errorMessage(failure, saveCodes)
  }

  /** persist saves the draft as a new campaign or onto the one open, and keeps the answer. It throws what the API refused. */
  async function persist(): Promise<Campaign> {
    const body = toCampaignRequest(draft.value)
    if (body === null) throw new Error('persist needs a complete audience')
    const text = JSON.stringify(body)
    const current = campaign.value
    if (current !== null && text === savedBody) return current
    const saved = current === null ? await createCampaign(api, body) : await updateCampaign(api, current.id, { ...body, version: current.version })
    campaign.value = saved
    savedBody = text
    return saved
  }

  /** save is "Salvar rascunho". It resolves the campaign, or null when a field needs fixing or the API refused. */
  async function save(): Promise<Campaign | null> {
    notice.value = null
    actionError.value = null
    conflict.value = false
    let saved: Campaign | null = null
    let refusal = ''
    const ok = await saving.attempt(campaignChecks(draft.value), { byCode: saveCodes }, async () => {
      try {
        saved = await persist()
      } catch (failure) {
        if (failure instanceof ApiError) refusal = failure.code
        throw failure
      }
    })
    conflict.value = refusal === 'version_conflict'
    if (ok) notice.value = 'Rascunho salvo.'
    return ok ? saved : null
  }

  /**
   * askToSend is "Enviar campanha": the checks, then a fresh count from the
   * server, then the confirmation. An audience with nobody is refused here.
   */
  async function askToSend(): Promise<void> {
    notice.value = null
    actionError.value = null
    saving.clear()
    const wrong = campaignChecks(draft.value).filter(([, value, , isValid = (text: string) => text !== '']) => !isValid(value))
    if (wrong.length > 0) {
      saving.fieldErrors.value = Object.fromEntries(wrong.map(([field, , message]) => [field, message]))
      saving.error.value = 'Confira os campos destacados.'
      return
    }
    await readPreview()
    if (preview.value === null || preview.value.recipients === 0) {
      actionError.value = previewError.value ?? noOne
      return
    }
    confirming.value = true
  }

  function sendRefusal(failure: ApiError): string {
    const picked = templates.value.find((template) => template.id === draft.value.templateId)
    if (failure.code === 'template_not_approved') {
      if (picked?.otherAccount) return 'Este modelo é de outra conta do WhatsApp.'
      if (picked?.status === 'paused') return 'Este modelo foi pausado pela Meta.'
      if (picked?.status === 'disabled') return 'Este modelo foi desativado pela Meta.'
      return 'Este modelo ainda não foi aprovado pela Meta.'
    }
    if (failure.code === 'whatsapp_not_ready') {
      if (account.value?.billingReady === false) return 'Falta cadastrar a forma de pagamento na conta do WhatsApp na Meta.'
      if (account.value?.nameStatus === 'rejected') return 'A Meta recusou o nome exibido do número. Corrija no WhatsApp Manager da Meta.'
      return failure.title
    }
    return errorMessage(failure, {
      ...saveCodes,
      audience_changed: 'O número de pessoas mudou. Confira e envie de novo.',
      campaign_sending: 'Outra campanha está sendo enviada. Espere terminar ou cancele-a.',
      whatsapp_not_connected: account.value?.state === 'needs_reconnect' ? 'A Meta pediu para conectar o WhatsApp de novo.' : saveCodes.whatsapp_not_connected,
      conflict: 'Esta campanha ainda está sendo enviada. Tente de novo em instantes.',
    })
  }

  /**
   * confirmSend is "Enviar" on the confirmation: it saves the draft when it
   * changed, then sends with the count the person confirmed. It resolves the
   * campaign id when it started, so the screen can open its page.
   */
  async function confirmSend(): Promise<string | null> {
    const confirmed = preview.value?.recipients
    if (confirmed === undefined) return null
    busy.value = true
    actionError.value = null
    conflict.value = false
    try {
      const saved = await persist()
      const body = { version: saved.version, expectedRecipients: confirmed }
      const text = JSON.stringify({ id: saved.id, ...body })
      if (sendAttempt === null || sendAttempt.body !== text) sendAttempt = { key: newIdempotencyKey(), body: text }
      campaign.value = await sendCampaign(api, saved.id, body, sendAttempt.key)
      confirming.value = false
      announce('Campanha em envio.')
      return campaign.value.id
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      confirming.value = false
      if (failure.code === 'audience_changed' && failure.audiencePreview !== undefined) preview.value = failure.audiencePreview
      const message = failure.status === 400 && failure.fieldIssues.length > 0 ? (failure.fieldIssues[0]?.message ?? noOne) : sendRefusal(failure)
      actionError.value = message
      conflict.value = failure.code === 'version_conflict'
      return null
    } finally {
      busy.value = false
    }
  }

  /** cancel is "Cancelar envio" on a campaign in `sending`; what already went stays sent. It resolves whether it was cancelled. */
  async function cancel(): Promise<boolean> {
    const current = campaign.value
    if (current === null) return false
    busy.value = true
    actionError.value = null
    conflict.value = false
    try {
      campaign.value = await cancelCampaign(api, current.id, current.version)
      notice.value = 'Envio cancelado.'
      return true
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      actionError.value = errorMessage(failure, { version_conflict: saveCodes.version_conflict, invalid_transition: 'Só uma campanha em envio pode ser cancelada.' })
      conflict.value = failure.code === 'version_conflict'
      return false
    } finally {
      busy.value = false
    }
  }

  /** removeDraft is "Excluir rascunho". It resolves whether it is gone; the list says so on its next visit. */
  async function removeDraft(): Promise<boolean> {
    const current = campaign.value
    if (current === null) return false
    busy.value = true
    actionError.value = null
    try {
      await deleteCampaignDraft(api, current.id)
      useCampanhasStore().announce('Rascunho excluído.')
      return true
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      actionError.value = errorMessage(failure, { invalid_transition: 'Só um rascunho pode ser excluído.' })
      return false
    } finally {
      busy.value = false
    }
  }

  return {
    campaign,
    draft,
    templates,
    account,
    preview,
    previewing,
    previewError,
    loading,
    loadError,
    notFound,
    notice,
    actionError,
    conflict,
    busy,
    confirming,
    saving: saving.submitting,
    saveError: saving.error,
    saveFieldErrors: saving.fieldErrors,
    announce,
    leave,
    openNew,
    open,
    refresh,
    audienceChanged,
    save,
    askToSend,
    confirmSend,
    cancel,
    removeDraft,
    saveMessage,
  }
})
