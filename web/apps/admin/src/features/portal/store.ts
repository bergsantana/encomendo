import {
  type Attribute,
  ApiError,
  getSettings,
  getStorefront,
  listAttributes,
  listTemplates,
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
  type TemplatePresentation,
  unpublishStorefront,
  uploadPortalPhoto,
  useTemplate as applyTemplate,
} from '@encomendo/api'
import type { SectionState } from '@encomendo/storefront'
import { defineStore } from 'pinia'
import { computed, ref, shallowRef } from 'vue'

import { api } from '../../api'
import { copyText } from '../../clipboard'
import { errorMessage, issuesByField } from '../../errorMessage'
import { useWordsStore } from '../../words'
import { photoMessage } from '../catalogo/photoMessage'
import {
  catalogDisplayDraft,
  checkInfo,
  checkLook,
  checkPix,
  checkSections,
  conflictMessage,
  dirtyGroups,
  type Draft,
  draftFrom,
  firstGroupWithIssue,
  fixTheFields,
  footerDraft,
  headerDraft,
  heroDraft,
  infoDraft,
  infoRequest,
  type Issues,
  lookRequest,
  mergePreview,
  nothingPublishedMessage,
  pixDraft,
  pixRequest,
  type PortalTab,
  sameValue,
  savedMessage,
  sectionsDraft,
  sectionsRequest,
  sectionState,
  stripDraft,
  type SuggestedWorkflow,
  themeDraft,
  themeRequest,
} from './form'
import { type ParsedStyle, styleChanges, styleFileName, styleFileText, styleGroups } from './styleFile'

/** SaveState is what the toolbar says about the form, apart from whether the page is live (ADR 0036). */
export type SaveState = 'clean' | 'dirty' | 'saving' | 'saved' | 'conflict'

/** padraoName is the name of the layout every Modelo has; no key is Padrão. */
export const padraoName = 'Padrão'

/** portalPhotoLimitMb is the largest logo or cover (`uploadPortalPhoto` checks it before any request). */
const portalPhotoLimitMb = 5

/**
 * photoRefusal is what a failed logo or cover upload says, or null when the
 * person cancelled it: Catálogo's wording with the portal's 5 MB limit, and
 * the page's own words for a version conflict.
 */
export function photoRefusal(failure: unknown): string | null {
  if (failure instanceof ApiError && failure.code === 'version_conflict') return conflictMessage
  return photoMessage(failure, 'item', portalPhotoLimitMb)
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
  /** saving is true only while a save of a tab is going; Publicar, Tirar do ar, photos and Usar modelo never set it. */
  const saving = ref(false)
  const notice = ref<string | null>(null)
  const error = ref<string | null>(null)
  const issues = ref<Issues>({})
  const conflict = ref(false)
  const nothingPublished = ref(false)
  /** suggested is the status list the last template suggests, when it differs from the store's. */
  const suggested = shallowRef<SuggestedWorkflow | null>(null)
  /** uploading is the photo slot being sent. */
  const uploading = ref<PortalPhotoSlot | null>(null)
  /** photoError is why the last photo change was refused. */
  const photoError = ref<string | null>(null)
  /** copied is the answer of "Copiar": true, false (the browser refused) or null. */
  const copied = ref<boolean | null>(null)
  /**
   * groupToFix is the group of the first field a refused save names, so the
   * screen opens it; the screen clears it once it has. Each refusal sets it
   * again, so fixing and failing twice still opens the group twice.
   */
  const groupToFix = ref<PortalTab | null>(null)
  let uploads: AbortController | null = null

  function clearMessages(): void {
    notice.value = null
    error.value = null
    issues.value = {}
    conflict.value = false
    nothingPublished.value = false
    photoError.value = null
    copied.value = null
    groupToFix.value = null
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
    groupToFix.value = firstGroupWithIssue(issues.value)
  }

  /** refuse stops a save before the call, with the messages of the fields and the group that holds the first one. */
  function refuse(wrong: Issues): void {
    clearMessages()
    issues.value = wrong
    error.value = fixTheFields
    groupToFix.value = firstGroupWithIssue(wrong)
  }

  /**
   * write runs one call that changes the page; it resolves whether it worked,
   * and the answer becomes the page. `refresh` reads the preview again, and
   * `save` marks the call as a save of a tab, which the save state shows.
   */
  async function write(call: (version: number) => Promise<Storefront>, done: string | null, options: { refresh?: boolean; save?: boolean } = {}): Promise<boolean> {
    clearMessages()
    busy.value = true
    saving.value = options.save === true
    try {
      storefront.value = await call(current().version)
      notice.value = done
      if (options.refresh === true) await refreshPreview()
      return true
    } catch (failure) {
      fail(failure)
      return false
    } finally {
      busy.value = false
      saving.value = false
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
      dropStyleOfAnotherTemplate(template, answer.presentationReset === true)
      await Promise.all([refreshPreview(), refreshAttributes()])
      return true
    } catch (failure) {
      fail(failure)
      return false
    } finally {
      busy.value = false
    }
  }

  /**
   * dropStyleOfAnotherTemplate sends the drafted style back to Padrão when the
   * new Modelo has no such style: the server did so to the saved one
   * (`presentationReset`), and a style only drafted would be refused on save.
   * Every other unsaved value stays.
   */
  function dropStyleOfAnotherTemplate(template: Template, reset: boolean): void {
    const chosen = currentDraft()
    const offered = (template.presentations ?? []).some((style) => style.key === chosen.presentationKey)
    if (reset || !offered) chosen.presentationKey = ''
  }

  async function refreshAttributes(): Promise<void> {
    try {
      attributes.value = (await listAttributes(api)).items
    } catch (failure) {
      if (!(failure instanceof ApiError)) throw failure
    }
  }

  // ---- Identidade e cores, Cabeçalho, Banner principal, Faixa, Rodapé ----

  /**
   * saveLook is the "Salvar" of every look group: one versioned write holds
   * the colour, style, colours, header, banner, strip and footer that differ
   * from the page as saved. A group with a wrong field stops the save before
   * the call, and the screen opens that group. What the server kept comes
   * back into the form.
   */
  async function saveLook(): Promise<boolean> {
    const chosen = currentDraft()
    const wrong = checkLook(chosen)
    if (Object.keys(wrong).length > 0) {
      refuse(wrong)
      return false
    }
    const saved = current()
    const done = await write((version) => saveStorefrontLook(api, lookRequest(chosen, saved, version)), savedMessage, { save: true })
    if (done) takeLookFromServer(chosen)
    return done
  }

  /** takeLookFromServer reads the look groups back from the saved page; the colours keep the roles the owner set by hand. */
  function takeLookFromServer(chosen: Draft): void {
    const page = current()
    chosen.presentationKey = page.presentationKey ?? ''
    chosen.hero = heroDraft(page)
    chosen.header = headerDraft(page)
    chosen.strip = stripDraft(page)
    chosen.footer = footerDraft(page)
    const theme = themeDraft(page)
    if (!sameValue(themeRequest(theme), themeRequest(chosen.theme))) chosen.theme = theme
  }

  /** followCover takes the focal point the server kept after a cover or footer photo change (it clears it); the rest of the form stays as typed. */
  function followCover(slot: PortalPhotoSlot): void {
    if (slot === 'cover') currentDraft().hero.focal = heroDraft(current()).focal
    if (slot === 'footer') currentDraft().footer.imageFocal = footerDraft(current()).imageFocal
  }

  /** uploadPhoto sends the logo, the cover or the footer photo and confirms it. */
  async function uploadPhoto(slot: PortalPhotoSlot, file: File): Promise<void> {
    clearMessages()
    uploading.value = slot
    uploads = new AbortController()
    try {
      storefront.value = await uploadPortalPhoto(api, { slot, file, version: current().version, signal: uploads.signal })
      followCover(slot)
    } catch (failure) {
      const message = photoRefusal(failure)
      photoError.value = message
      conflict.value = failure instanceof ApiError && failure.code === 'version_conflict'
    } finally {
      uploading.value = null
    }
  }

  /** removePhoto is "Remover" on the logo, the cover or the footer photo. */
  async function removePhoto(slot: PortalPhotoSlot): Promise<void> {
    clearMessages()
    uploading.value = slot
    try {
      storefront.value = await setPortalPhoto(api, slot, { key: null, version: current().version })
      followCover(slot)
    } catch (failure) {
      photoError.value = photoRefusal(failure)
      conflict.value = failure instanceof ApiError && failure.code === 'version_conflict'
    } finally {
      uploading.value = null
    }
  }

  // ---- Importar e Exportar estilo ----

  /** importedMessage is what the page says after "Importar estilo": nothing is saved, and the price display saves with Catálogo. */
  function importedMessage(style: ParsedStyle): string {
    const withCatalog = styleGroups(style).some((group) => group.id === 'catalogo')
    return `Estilo importado. Confira a prévia e clique em Salvar.${withCatalog ? ' O Catálogo tem o seu próprio Salvar.' : ''}`
  }

  /**
   * importStyle puts a checked style file into the form's draft (the groups
   * the file had, each whole). Nothing is sent: the dirty markers and each
   * group's "Salvar" do the saving, and the server judges every value again
   * (the five look groups share one write; Catálogo has its own). The preview
   * follows at once because it is built from the draft.
   */
  function importStyle(style: ParsedStyle): void {
    const chosen = currentDraft()
    clearMessages()
    Object.assign(chosen, styleChanges(style, chosen))
    notice.value = importedMessage(style)
  }

  /** exportedStyle is the draft as the text of a style file, with the name to download it by. */
  function exportedStyle(): { name: string; text: string } {
    const slug = new URL(current().address).hostname.split('.')[0] ?? 'loja'
    return { name: styleFileName(slug), text: styleFileText(currentDraft()) }
  }

  // ---- Catálogo, Informações, Pagamento ----

  /** saveSections saves the switches, the "Filtro da página" and "Exibição de preços". */
  async function saveSections(): Promise<boolean> {
    const chosen = currentDraft()
    const wrong = checkSections(chosen.sections)
    if (Object.keys(wrong).length > 0) {
      clearMessages()
      issues.value = wrong
      return false
    }
    const saved = current()
    const done = await write((version) => saveStorefrontSections(api, sectionsRequest(chosen.sections, version, { draft: chosen.catalogDisplay, saved })), savedMessage, { save: true })
    if (done) {
      chosen.sections = sectionsDraft(current())
      chosen.catalogDisplay = catalogDisplayDraft(current())
    }
    return done
  }

  /** saveInfo saves "Informações"; what the server kept (trimmed, in order) comes back into the form. */
  async function saveInfo(): Promise<boolean> {
    const info = currentDraft().info
    const wrong = checkInfo(info)
    if (Object.keys(wrong).length > 0) {
      refuse(wrong)
      return false
    }
    const done = await write((version) => saveStorefrontInfo(api, infoRequest(info, version)), savedMessage, { save: true })
    if (done) currentDraft().info = infoDraft(current())
    return done
  }

  /** savePix saves "Pagamento"; an empty key removes the PIX key. */
  async function savePix(): Promise<boolean> {
    const pix = currentDraft().pix
    const wrong = checkPix(pix)
    if (Object.keys(wrong).length > 0) {
      refuse(wrong)
      return false
    }
    const done = await write((version) => saveStorefrontPix(api, pixRequest(pix, version)), savedMessage, { save: true })
    if (done) currentDraft().pix = pixDraft(current())
    return done
  }

  // ---- Publicar ----

  /** publish is "Publicar" after its confirmation. */
  async function publish(): Promise<boolean> {
    return write((version) => publishStorefront(api, { version }), 'Página publicada.', { refresh: true })
  }

  /** unpublish is "Tirar do ar" after its confirmation; tracking links keep working. */
  async function unpublish(): Promise<boolean> {
    return write((version) => unpublishStorefront(api, { version }), 'Página fora do ar.', { refresh: true })
  }

  /** copyAddress is "Copiar" on the store's address. */
  async function copyAddress(): Promise<void> {
    copied.value = await copyText(current().address)
  }

  /**
   * dismissMessages forgets the last message, as a tab change does. A version
   * conflict stays, with its message and "Recarregar": the version is still
   * stale on the next tab. Only `open` and `reload` (or a later write) end it.
   */
  function dismissMessages(): void {
    if (conflict.value) return
    clearMessages()
  }

  /** unsaved lists the tabs whose form differs from the page as saved. */
  const unsaved = computed(() => (draft.value === null || storefront.value === null ? [] : dirtyGroups(draft.value, storefront.value)))

  /**
   * saveState is what the toolbar says about the form: a refused save over
   * someone else's change, a save going, edits not saved, the last save, or
   * nothing. It is separate from whether the page is live.
   */
  const saveState = computed<SaveState>(() => {
    if (conflict.value) return 'conflict'
    if (saving.value) return 'saving'
    if (unsaved.value.length > 0) return 'dirty'
    return notice.value === savedMessage ? 'saved' : 'clean'
  })

  /** presentations are the styles of the Modelo in use, Padrão not included, in display order. */
  const presentations = computed<readonly TemplatePresentation[]>(
    () => templates.value.find((template) => template.key === storefront.value?.template.key)?.presentations ?? [],
  )

  /** styleName is the name of the style the page is saved with: "Padrão" when it has none (or the Modelo no longer has it). */
  const styleName = computed(() => presentations.value.find((style) => style.key === storefront.value?.presentationKey)?.name ?? padraoName)

  /** footerFacts are what outside the footer's form decides whether a part of it shows: the store's number and the footer photo. */
  const footerFacts = computed(() => ({ whatsapp: whatsappPhone.value !== null, photo: storefront.value?.footerImage !== undefined }))

  /**
   * availability says which section targets lead somewhere in the draft (ADR
   * 0037): the editor marks a link to another one "Destino oculto". Until the
   * page is read, nothing is available.
   */
  const availability = computed<SectionState>(() => {
    if (draft.value === null) return { sections: { kits: false, build: false, tracking: false }, about: false, footer: false, fit: false }
    const filter = attributes.value.some((attribute) => attribute.id === draft.value?.sections.filterAttributeId)
    return sectionState(draft.value, filter, footerFacts.value)
  })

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
    saving,
    saveState,
    unsaved,
    availability,
    groupToFix,
    presentations,
    styleName,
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
    importStyle,
    exportedStyle,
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
