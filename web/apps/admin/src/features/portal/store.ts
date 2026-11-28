import {
  type Attribute,
  ApiError,
  getSettings,
  getStorefront,
  listAttributes,
  listTemplates,
  PhotoFileError,
  PhotoUploadError,
  type PortalPhotoSlot,
  previewStorefront,
  publishStorefront,
  saveStorefrontInfo,
  saveStorefrontLook,
  saveStorefrontPix,
  saveStorefrontSections,
  setPortalPhoto,
  type StorePreview,
  type Storefront,
  type Template,
  unpublishStorefront,
  uploadPortalPhoto,
  useTemplate as applyTemplate,
} from '@encomendo/api'
import { defineStore } from 'pinia'
import { computed, ref, shallowRef } from 'vue'

import { api } from '../../api'
import { copyText } from '../../clipboard'
import { errorMessage, issuesByField } from '../../errorMessage'
import { useWordsStore } from '../../words'
import {
  checkInfo,
  checkPix,
  checkSections,
  conflictMessage,
  type Draft,
  draftFrom,
  fixTheFields,
  infoDraft,
  infoRequest,
  type Issues,
  mergePreview,
  nothingPublishedMessage,
  pixDraft,
  pixRequest,
  savedMessage,
  sectionsDraft,
  sectionsRequest,
  type SuggestedWorkflow,
} from './form'

const notSent = 'A foto não foi enviada. Tente de novo.'

/**
 * photoRefusal is what a failed logo or cover upload says, or null when the
 * person cancelled it. The wording is Catálogo's, with the portal's 5 MB limit.
 */
export function photoRefusal(failure: unknown): string | null {
  if (failure instanceof PhotoFileError) return failure.code === 'photo_too_large' ? 'Esta foto passa de 5 MB.' : 'Use uma foto JPEG, PNG ou WebP.'
  if (failure instanceof PhotoUploadError) return notSent
  if (failure instanceof DOMException && failure.name === 'AbortError') return null
  if (!(failure instanceof ApiError)) throw failure
  return errorMessage(failure, { photo_invalid: 'Use uma foto JPEG, PNG ou WebP de até 5 MB.', photo_not_uploaded: notSent, version_conflict: conflictMessage })
}

/**
 * usePortalStore backs "Página da loja": the page as saved, the templates,
 * the form drafts of each tab and the preview that merges them over the
 * published page. Every write sends the `version` that was read and takes the
 * page it answers, so someone saving first shows as a conflict ("Recarregar")
 * instead of being overwritten. The server judges every rule; the checks here
 * only spare a round trip. Only `portal:write` opens the screen; the API
 * checks it again.
 */
export const usePortalStore = defineStore('portal', () => {
  const words = useWordsStore()
  const storefront = shallowRef<Storefront | null>(null)
  const templates = shallowRef<Template[]>([])
  const attributes = shallowRef<Attribute[]>([])
  const preview = shallowRef<StorePreview | null>(null)
  const previewError = ref<string | null>(null)
  const loadError = ref<string | null>(null)
  const draft = ref<Draft | null>(null)
  /** whatsappPhone is the number of Configurações the page's "Falar com a loja" uses, or null when none is set. */
  const whatsappPhone = ref<string | null>(null)

  const busy = ref(false)
  const notice = ref<string | null>(null)
  const error = ref<string | null>(null)
  const issues = ref<Issues>({})
  const conflict = ref(false)
  const nothingPublished = ref(false)
  /** suggested is the status list the last template suggests, when it differs from the store's. */
  const suggested = shallowRef<SuggestedWorkflow | null>(null)
  /** uploading is the photo slot being sent. */
  const uploading = ref<PortalPhotoSlot | null>(null)
  /** photoError is why the last logo or cover change was refused. */
  const photoError = ref<string | null>(null)
  /** copied is the answer of "Copiar": true, false (the browser refused) or null. */
  const copied = ref<boolean | null>(null)
  let uploads: AbortController | null = null

  function clearMessages(): void {
    notice.value = null
    error.value = null
    issues.value = {}
    conflict.value = false
    nothingPublished.value = false
    photoError.value = null
    copied.value = null
  }

  /** refreshPreview reads the published page and catalog the preview shows; a failure leaves a message and the form working. */
  async function refreshPreview(): Promise<void> {
    previewError.value = null
    try {
      preview.value = await previewStorefront(api)
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      previewError.value = 'Não foi possível carregar a prévia.'
    }
  }

  /** open reads the page, the templates, the store's fields and the preview, dropping the edits and messages of an earlier visit. */
  async function open(): Promise<void> {
    clearMessages()
    suggested.value = null
    loadError.value = null
    try {
      const [page, list, fields] = await Promise.all([getStorefront(api), listTemplates(api), listAttributes(api)])
      storefront.value = page
      templates.value = list.items
      attributes.value = fields.items
      draft.value = draftFrom(page)
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      loadError.value = errorMessage(failure)
      return
    }
    await Promise.all([refreshPreview(), readWhatsapp()])
  }

  /** readWhatsapp reads the store's number to show it; without it the tab says nothing is set. */
  async function readWhatsapp(): Promise<void> {
    try {
      whatsappPhone.value = (await getSettings(api)).whatsappPhone
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
      whatsappPhone.value = null
    }
  }

  function current(): Storefront {
    if (storefront.value === null) throw new Error('the page is not loaded')
    return storefront.value
  }

  function currentDraft(): Draft {
    if (draft.value === null) throw new Error('the page is not loaded')
    return draft.value
  }

  /** fail turns a refusal into the message above the tab and the messages next to its fields. */
  function fail(failure: unknown): void {
    if (!(failure instanceof ApiError)) throw failure
    conflict.value = failure.code === 'version_conflict'
    nothingPublished.value = failure.code === 'nothing_published'
    issues.value = issuesByField(failure)
    const fieldsToFix = Object.keys(issues.value).length > 0
    error.value = errorMessage(failure, {
      version_conflict: conflictMessage,
      nothing_published: nothingPublishedMessage,
      ...(failure.code === 'invalid' && fieldsToFix ? { invalid: fixTheFields } : {}),
    })
  }

  /** write runs one save; it resolves whether it worked, and the answer becomes the page. */
  async function write(call: (version: number) => Promise<Storefront>, done: string | null, refresh = false): Promise<boolean> {
    clearMessages()
    busy.value = true
    try {
      storefront.value = await call(current().version)
      notice.value = done
      if (refresh) await refreshPreview()
      return true
    } catch (failure) {
      fail(failure)
      return false
    } finally {
      busy.value = false
    }
  }

  /** stop aborts a photo still going up, when the screen closes. */
  function stop(): void {
    uploads?.abort()
    uploads = null
  }

  /** reload is "Recarregar": read everything again, dropping the edits that lost the race. */
  async function reload(): Promise<void> {
    await open()
  }

  // ---- Modelo ----

  /** useTemplate is "Usar modelo": the words change at once and nothing is deleted. */
  async function useTemplate(template: Template): Promise<boolean> {
    clearMessages()
    suggested.value = null
    busy.value = true
    try {
      const answer = await applyTemplate(api, { key: template.key, version: current().version })
      storefront.value = answer.storefront
      suggested.value = answer.suggestedWorkflow ?? null
      words.apply(template.words)
      notice.value = `Modelo ${template.name} em uso.`
      // The template may have created categories and the "Serve em" field, and set the filter.
      currentDraft().sections.filterAttributeId = answer.storefront.filterAttributeId ?? currentDraft().sections.filterAttributeId
      await Promise.all([refreshPreview(), refreshAttributes()])
      return true
    } catch (failure) {
      fail(failure)
      return false
    } finally {
      busy.value = false
    }
  }

  async function refreshAttributes(): Promise<void> {
    try {
      attributes.value = (await listAttributes(api)).items
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
    }
  }

  // ---- Aparência ----

  /** saveLook saves "Cor da loja". */
  async function saveLook(): Promise<boolean> {
    const colour = currentDraft().colour
    return write((version) => saveStorefrontLook(api, { colour, version }), savedMessage)
  }

  /** uploadPhoto sends the logo or the cover and confirms it. */
  async function uploadPhoto(slot: PortalPhotoSlot, file: File): Promise<void> {
    clearMessages()
    uploading.value = slot
    uploads = new AbortController()
    try {
      storefront.value = await uploadPortalPhoto(api, { slot, file, version: current().version, signal: uploads.signal })
    } catch (failure) {
      const message = photoRefusal(failure)
      photoError.value = message
      conflict.value = failure instanceof ApiError && failure.code === 'version_conflict'
    } finally {
      uploading.value = null
    }
  }

  /** removePhoto is "Remover" on the logo or the cover. */
  async function removePhoto(slot: PortalPhotoSlot): Promise<void> {
    clearMessages()
    uploading.value = slot
    try {
      storefront.value = await setPortalPhoto(api, slot, { key: null, version: current().version })
    } catch (failure) {
      photoError.value = photoRefusal(failure)
      conflict.value = failure instanceof ApiError && failure.code === 'version_conflict'
    } finally {
      uploading.value = null
    }
  }

  // ---- Seções, Informações, Pagamento ----

  /** saveSections saves the switches and the "Filtro da página". */
  async function saveSections(): Promise<boolean> {
    const sections = currentDraft().sections
    const wrong = checkSections(sections)
    if (Object.keys(wrong).length > 0) {
      clearMessages()
      issues.value = wrong
      return false
    }
    const done = await write((version) => saveStorefrontSections(api, sectionsRequest(sections, version)), savedMessage)
    if (done) currentDraft().sections = sectionsDraft(current())
    return done
  }

  /** saveInfo saves "Informações"; what the server kept (trimmed, in order) comes back into the form. */
  async function saveInfo(): Promise<boolean> {
    const info = currentDraft().info
    const wrong = checkInfo(info)
    if (Object.keys(wrong).length > 0) {
      clearMessages()
      issues.value = wrong
      error.value = fixTheFields
      return false
    }
    const done = await write((version) => saveStorefrontInfo(api, infoRequest(info, version)), savedMessage)
    if (done) currentDraft().info = infoDraft(current())
    return done
  }

  /** savePix saves "Pagamento"; an empty key removes the PIX key. */
  async function savePix(): Promise<boolean> {
    const pix = currentDraft().pix
    const wrong = checkPix(pix)
    if (Object.keys(wrong).length > 0) {
      clearMessages()
      issues.value = wrong
      error.value = fixTheFields
      return false
    }
    const done = await write((version) => saveStorefrontPix(api, pixRequest(pix, version)), savedMessage)
    if (done) currentDraft().pix = pixDraft(current())
    return done
  }

  // ---- Publicar ----

  /** publish is "Publicar" after its confirmation. */
  async function publish(): Promise<boolean> {
    return write((version) => publishStorefront(api, { version }), 'Página publicada.', true)
  }

  /** unpublish is "Tirar do ar" after its confirmation; tracking links keep working. */
  async function unpublish(): Promise<boolean> {
    return write((version) => unpublishStorefront(api, { version }), 'Página fora do ar.', true)
  }

  /** copyAddress is "Copiar" on the store's address. */
  async function copyAddress(): Promise<void> {
    copied.value = await copyText(current().address)
  }

  /** dismissMessages forgets the last message, as a tab change does. */
  function dismissMessages(): void {
    clearMessages()
  }

  /** previewData is the preview over the unsaved form, or null until both are read. */
  const previewData = computed(() => {
    if (preview.value === null || storefront.value === null || draft.value === null) return null
    return mergePreview(preview.value, { draft: draft.value, storefront: storefront.value, attributes: attributes.value, words: words.words })
  })

  return {
    storefront,
    templates,
    attributes,
    whatsappPhone,
    draft,
    loadError,
    previewError,
    previewData,
    busy,
    notice,
    error,
    issues,
    conflict,
    nothingPublished,
    suggested,
    uploading,
    photoError,
    copied,
    open,
    reload,
    stop,
    useTemplate,
    saveLook,
    uploadPhoto,
    removePhoto,
    saveSections,
    saveInfo,
    savePix,
    publish,
    unpublish,
    copyAddress,
    refreshPreview,
    dismissMessages,
  }
})
