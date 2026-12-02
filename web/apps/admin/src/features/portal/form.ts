import type {
  Attribute,
  CoverFocalPoint,
  HeroCta,
  PaletteColour,
  PixKind,
  PortalInfoRequest,
  PortalLookRequest,
  PortalPixRequest,
  PortalSectionsRequest,
  StoreCatalog,
  StoreFilter,
  StoreHero,
  StorePage,
  StoreHeroRequest,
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

/** conflictMessage is what a save over someone else's change says; "Recarregar" goes with it. */
export const conflictMessage = 'Outra pessoa alterou esta página. Recarregue para ver a versão atual.'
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

/**
 * HeroDraft is the "Capa" as typed: an empty `title` or `text` is the store's
 * own name or description, an empty `cta` is "Sem botão", and a null `focal`
 * is the centre of the cover photo.
 */
export interface HeroDraft {
  title: string
  text: string
  cta: '' | HeroCta
  focal: CoverFocalPoint | null
}

/** Draft is everything the builder lets a person edit before saving. */
export interface Draft {
  colour: PaletteColour
  /** presentationKey is the "Estilo da página" chosen; empty is Padrão. */
  presentationKey: string
  hero: HeroDraft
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

/** heroDraft is the "Capa" as saved; the stored hero is kept even on Padrão, so it is read whatever the style. */
export function heroDraft(page: Storefront): HeroDraft {
  const hero = page.hero
  return {
    title: hero?.title ?? '',
    text: hero?.text ?? '',
    cta: hero?.cta ?? '',
    focal: hero?.focalPoint === undefined ? null : { x: hero.focalPoint.x, y: hero.focalPoint.y },
  }
}

/** draftFrom starts every tab from the page as saved. */
export function draftFrom(page: Storefront): Draft {
  return {
    colour: page.colour,
    presentationKey: page.presentationKey ?? '',
    hero: heroDraft(page),
    sections: sectionsDraft(page),
    info: infoDraft(page),
    pix: pixDraft(page),
  }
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

/**
 * heroRequest is the hero as the server takes it: trimmed, empty parts left
 * out, and null when nothing is left (which clears the stored hero).
 */
export function heroRequest(draft: HeroDraft): StoreHeroRequest | null {
  const title = draft.title.trim()
  const text = draft.text.trim()
  if (title === '' && text === '' && draft.cta === '' && draft.focal === null) return null
  return {
    ...(title === '' ? {} : { title }),
    ...(text === '' ? {} : { text }),
    ...(draft.cta === '' ? {} : { cta: draft.cta }),
    ...(draft.focal === null ? {} : { focalPoint: { x: draft.focal.x, y: draft.focal.y } }),
  }
}

/**
 * lookRequest is the "Aparência" body. The colour always goes. The style and
 * the hero go only when they differ from the saved page, so saving a colour
 * never rewrites them (an absent field keeps the stored value); Padrão is
 * sent as null and a hero with nothing left as null (ADR 0036).
 */
export function lookRequest(draft: Draft, saved: Storefront, version: number): PortalLookRequest {
  const request: PortalLookRequest = { colour: draft.colour, version }
  if (draft.presentationKey !== (saved.presentationKey ?? '')) {
    request.presentationKey = draft.presentationKey === '' ? null : draft.presentationKey
  }
  const hero = heroRequest(draft.hero)
  if (JSON.stringify(hero) !== JSON.stringify(heroRequest(heroDraft(saved)))) request.hero = hero
  return request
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

/** tooManyCharacters counts characters as the server does (code points, after trimming), so an emoji or an accent is one. */
const tooManyCharacters = (text: string, max: number): boolean => [...text.trim()].length > max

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

/** checkHero finds what is wrong in "Capa" before the call; the choice of button and the point are the server's to judge. */
export function checkHero(draft: HeroDraft): Issues {
  const issues: Issues = {}
  if (tooManyCharacters(draft.title, 60)) issues['hero.title'] = 'Use um título de até 60 caracteres.'
  if (tooManyCharacters(draft.text, 160)) issues['hero.text'] = 'Use um texto de até 160 caracteres.'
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

const sameJson = (left: unknown, right: unknown): boolean => JSON.stringify(left) === JSON.stringify(right)

/**
 * dirtyGroups lists the tabs whose form differs from the page as saved. It
 * compares the requests each tab would send, so what the server would
 * normalise anyway (trimming, an empty hero) does not count as a change.
 * Modelo is never listed: it saves on its own button.
 */
export function dirtyGroups(draft: Draft, saved: Storefront): PortalTab[] {
  const groups: PortalTab[] = []
  const look = lookRequest(draft, saved, 1)
  if (look.colour !== saved.colour || look.presentationKey !== undefined || look.hero !== undefined) groups.push('aparencia')
  if (!sameJson(sectionsRequest(draft.sections, 1), sectionsRequest(sectionsDraft(saved), 1))) groups.push('secoes')
  if (!sameJson(infoRequest(draft.info, 1), infoRequest(infoDraft(saved), 1))) groups.push('informacoes')
  if (!sameJson(pixRequest(draft.pix, 1), pixRequest(pixDraft(saved), 1))) groups.push('pagamento')
  return groups
}

/** PreviewParts is what the preview shows over the published page: the unsaved form and the photos as saved. */
export interface PreviewParts {
  draft: Draft
  storefront: Storefront
  attributes: readonly Attribute[]
  words: StoreWords
}

/**
 * fitQuestionFor is the question the page asks for the field it filters by:
 * the Modelo's own question for its field ("Qual a sua moto?"), else "Qual
 * {campo}?". The preview and the "Botão da capa" option share it.
 */
export function fitQuestionFor(attribute: Attribute, words: StoreWords): string {
  return attribute.name === words.fits && words.fitsQuestion !== null ? words.fitsQuestion : `Qual ${attribute.name}?`
}

/** previewFilter is the "Filtro da página" the draft chose, as the page would ask it. */
function previewFilter(parts: PreviewParts): StoreFilter | undefined {
  const attribute = parts.attributes.find((candidate) => candidate.id === parts.draft.sections.filterAttributeId)
  if (attribute === undefined) return undefined
  return { attributeId: attribute.id, name: attribute.name, question: fitQuestionFor(attribute, parts.words), values: attribute.values.map((value) => ({ id: value.id, label: value.label })) }
}

/**
 * previewHero is the hero the page would show for the draft: trimmed title
 * and text (an empty one is left out, so the store's own name or description
 * fills it), the point, and the button only when its target is on in the
 * draft: kits and build need their section, fit needs a filter. It mirrors
 * `withAvailableCTA` on the server, which drops the same button.
 */
function previewHero(draft: Draft, filter: StoreFilter | undefined): StoreHero {
  const request = heroRequest(draft.hero) ?? {}
  const hero: StoreHero = {}
  if (request.title !== undefined) hero.title = request.title
  if (request.text !== undefined) hero.text = request.text
  if (request.focalPoint !== undefined) hero.focalPoint = request.focalPoint
  const cta = draft.hero.cta
  const available = (cta === 'kits' && draft.sections.kits) || (cta === 'build' && draft.sections.build) || (cta === 'fit' && filter !== undefined)
  if (cta !== '' && available) hero.cta = cta
  return hero
}

/**
 * mergePreview puts the unsaved form over what `GET /portal/preview` sent:
 * colour, style, hero, sections, information, filter, words and the photos as
 * saved. The catalog stays the published one, and its photos are dropped:
 * their addresses belong to the store's own host, which the admin is not on.
 *
 * The style is the drafted one (undefined for Padrão), and a hero comes with
 * any drafted style. Unlike the public page, which carries the hero only once
 * the page is published (`pageFacts`), the preview always shows it: the owner
 * is designing it. The "Serve em" answer is "Ver tudo", so the whole catalog
 * shows under the question.
 */
export function mergePreview(preview: StorePreview, parts: PreviewParts): { page: StorePage; catalog: StoreCatalog } {
  const info = infoRequest(parts.draft.info, 1).info
  const filter = previewFilter(parts)
  const presentationKey = parts.draft.presentationKey === '' ? undefined : parts.draft.presentationKey
  const page: StorePage = {
    ...preview.page,
    words: parts.words,
    colour: parts.draft.colour,
    sections: { ...parts.draft.sections },
    info,
    logo: parts.storefront.logo === undefined ? undefined : { url: parts.storefront.logo.url },
    cover: parts.storefront.cover === undefined ? undefined : { url: parts.storefront.cover.url },
    filter,
    presentationKey,
    hero: presentationKey === undefined ? undefined : previewHero(parts.draft, filter),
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
