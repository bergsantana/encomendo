import type {
  Attribute,
  PaletteColour,
  PixKind,
  PortalInfoRequest,
  PortalPixRequest,
  PortalSectionsRequest,
  StoreCatalog,
  StoreFilter,
  StorePage,
  StorePreview,
  Storefront,
  StoreWords,
  TemplateApplied,
} from '@encomendo/api'

/**
 * Drafts and checks of Página da loja. The server is the authority on every
 * rule; the checks here only spare a round trip for the ones a person can
 * fix at once, with the design document's words
 * (docs/product/design-document.md, "Página da loja (portal builder, admin)").
 */

/** SuggestedWorkflow is the status list a template suggests, when it differs from the store's. */
export type SuggestedWorkflow = NonNullable<TemplateApplied['suggestedWorkflow']>

/** PortalTab is a tab of the builder. */
export type PortalTab = 'modelo' | 'aparencia' | 'secoes' | 'informacoes' | 'pagamento'

/** portalTabs are the tabs in order, with their words. */
export const portalTabs: readonly { id: PortalTab; label: string }[] = [
  { id: 'modelo', label: 'Modelo' },
  { id: 'aparencia', label: 'Aparência' },
  { id: 'secoes', label: 'Seções' },
  { id: 'informacoes', label: 'Informações' },
  { id: 'pagamento', label: 'Pagamento' },
]

export const conflictMessage = 'Outra pessoa alterou a página da loja. Recarregue para ver a versão atual.'
export const nothingPublishedMessage = 'Marque ao menos um item ou kit No portal antes de publicar.'
export const sectionsNeedOneMessage = 'Deixe Kits prontos ou Monte o seu ligado.'
export const fixTheFields = 'Confira os campos destacados.'
export const savedMessage = 'Página da loja salva.'

/** pixKinds are the key types of "Tipo", in the design document's order. */
export const pixKinds: readonly { id: PixKind; label: string }[] = [
  { id: 'cpf', label: 'CPF' },
  { id: 'cnpj', label: 'CNPJ' },
  { id: 'email', label: 'E-mail' },
  { id: 'phone', label: 'Telefone' },
  { id: 'random', label: 'Chave aleatória' },
]

/** maxExtra is how many "Mais informações" a store may have. */
export const maxExtra = 5

/** InfoDraft is the "Informações" tab as typed. */
export interface InfoDraft {
  description: string
  hours: string
  pickupAddress: string
  extra: { title: string; text: string }[]
}

/** PixDraft is the "Pagamento" tab as typed. */
export interface PixDraft {
  kind: PixKind
  key: string
  receiver: string
}

/** SectionsDraft is the "Seções" tab as chosen; an empty `filterAttributeId` is "Nenhum". */
export interface SectionsDraft {
  kits: boolean
  build: boolean
  tracking: boolean
  filterAttributeId: string
}

/** Draft is everything the builder lets a person edit before saving. */
export interface Draft {
  colour: PaletteColour
  sections: SectionsDraft
  info: InfoDraft
  pix: PixDraft
}

export function infoDraft(page: Storefront): InfoDraft {
  return {
    description: page.info.description ?? '',
    hours: page.info.hours ?? '',
    pickupAddress: page.info.pickupAddress ?? '',
    extra: page.info.extra.map((field) => ({ ...field })),
  }
}

export function pixDraft(page: Storefront): PixDraft {
  return { kind: page.pix?.kind ?? 'random', key: page.pix?.key ?? '', receiver: page.pix?.receiver ?? '' }
}

export function sectionsDraft(page: Storefront): SectionsDraft {
  return { ...page.sections, filterAttributeId: page.filterAttributeId ?? '' }
}

/** draftFrom starts every tab from the page as saved. */
export function draftFrom(page: Storefront): Draft {
  return { colour: page.colour, sections: sectionsDraft(page), info: infoDraft(page), pix: pixDraft(page) }
}

const orNothing = (text: string): string | undefined => {
  const trimmed = text.trim()
  return trimmed === '' ? undefined : trimmed
}

/** infoRequest is the "Informações" body: empty fields are left out, text trimmed. */
export function infoRequest(draft: InfoDraft, version: number): PortalInfoRequest {
  return {
    info: {
      description: orNothing(draft.description),
      hours: orNothing(draft.hours),
      pickupAddress: orNothing(draft.pickupAddress),
      extra: draft.extra.map((field) => ({ title: field.title.trim(), text: field.text.trim() })),
    },
    version,
  }
}

/** pixRequest is the "Pagamento" body: an empty key removes the PIX key. */
export function pixRequest(draft: PixDraft, version: number): PortalPixRequest {
  const key = draft.key.trim()
  if (key === '') return { pix: null, version }
  return { pix: { kind: draft.kind, key, receiver: orNothing(draft.receiver) }, version }
}

/** sectionsRequest is the "Seções" body. */
export function sectionsRequest(draft: SectionsDraft, version: number): PortalSectionsRequest {
  return {
    sections: { kits: draft.kits, build: draft.build, tracking: draft.tracking },
    filterAttributeId: draft.filterAttributeId === '' ? null : draft.filterAttributeId,
    version,
  }
}

/** Issues are the messages next to the fields, by the server's field names ("info.extra[0].title"). */
export type Issues = Record<string, string>

const tooLong = (text: string, max: number): boolean => text.trim().length > max

/** checkInfo finds what is wrong in "Informações" before the call. */
export function checkInfo(draft: InfoDraft): Issues {
  const issues: Issues = {}
  if (tooLong(draft.description, 160)) issues['info.description'] = 'Use até 160 caracteres.'
  if (tooLong(draft.hours, 120)) issues['info.hours'] = 'Use até 120 caracteres.'
  if (tooLong(draft.pickupAddress, 200)) issues['info.pickupAddress'] = 'Use um endereço de até 200 caracteres.'
  if (draft.extra.length > maxExtra) issues['info.extra'] = 'Use até 5 informações.'
  draft.extra.forEach((field, index) => {
    if (field.title.trim() === '') issues[`info.extra[${index}].title`] = 'Informe o título.'
    else if (tooLong(field.title, 30)) issues[`info.extra[${index}].title`] = 'Use um título de até 30 caracteres.'
    if (field.text.trim() === '') issues[`info.extra[${index}].text`] = 'Informe o texto.'
    else if (tooLong(field.text, 300)) issues[`info.extra[${index}].text`] = 'Use um texto de até 300 caracteres.'
  })
  return issues
}

/** checkSections finds the one rule of "Seções": Kits prontos or Monte o seu stays on. */
export function checkSections(draft: SectionsDraft): Issues {
  return draft.kits || draft.build ? {} : { sections: sectionsNeedOneMessage }
}

/** checkPix finds the receiver's length; the key is the server's to judge (check digits). */
export function checkPix(draft: PixDraft): Issues {
  return tooLong(draft.receiver, 60) ? { 'pix.receiver': 'Use um nome de até 60 caracteres.' } : {}
}

/** PreviewParts is what the preview shows over the published page: the unsaved form and the photos as saved. */
export interface PreviewParts {
  draft: Draft
  storefront: Storefront
  attributes: readonly Attribute[]
  words: StoreWords
}

/** previewFilter is the "Filtro da página" the draft chose, as the page would ask it. */
function previewFilter(parts: PreviewParts): StoreFilter | undefined {
  const attribute = parts.attributes.find((candidate) => candidate.id === parts.draft.sections.filterAttributeId)
  if (attribute === undefined) return undefined
  const question = attribute.name === parts.words.fits && parts.words.fitsQuestion !== null ? parts.words.fitsQuestion : `Qual ${attribute.name}?`
  return { attributeId: attribute.id, name: attribute.name, question, values: attribute.values.map((value) => ({ id: value.id, label: value.label })) }
}

/**
 * mergePreview puts the unsaved form over what `GET /portal/preview` sent:
 * colour, sections, information, filter, words and the photos as saved. The
 * catalog stays the published one, and its photos are dropped: their
 * addresses belong to the store's own host, which the admin is not on.
 */
export function mergePreview(preview: StorePreview, parts: PreviewParts): { page: StorePage; catalog: StoreCatalog } {
  const info = infoRequest(parts.draft.info, 1).info
  const page: StorePage = {
    ...preview.page,
    words: parts.words,
    colour: parts.draft.colour,
    sections: { ...parts.draft.sections },
    info,
    logo: parts.storefront.logo === undefined ? undefined : { url: parts.storefront.logo.url },
    cover: parts.storefront.cover === undefined ? undefined : { url: parts.storefront.cover.url },
    filter: previewFilter(parts),
  }
  return {
    page,
    catalog: {
      ...preview.catalog,
      items: preview.catalog.items.map((item) => ({ ...item, photos: [] })),
      kits: preview.catalog.kits.map((kit) => ({ ...kit, photos: [] })),
    },
  }
}
