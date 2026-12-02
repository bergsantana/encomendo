import type {
  Attribute,
  CartDisplay,
  CatalogDisplay,
  CoverFocalPoint,
  FooterImageMode,
  HeaderBrand,
  HeroCta,
  PaletteColour,
  PixKind,
  PortalInfoRequest,
  PortalLookRequest,
  PortalPixRequest,
  PortalSectionsRequest,
  SectionTarget,
  SocialNetwork,
  StoreCatalog,
  StoreFilter,
  StoreFooterRequest,
  StoreHeaderRequest,
  StoreHero,
  StoreHeroRequest,
  StorePage,
  StorePageFooter,
  StorePageHeader,
  StorePreview,
  Storefront,
  StoreStripItem,
  StoreStripRequest,
  StoreTheme,
  StoreThemeColours,
  StoreWords,
  StripIcon,
  StripItemKind,
  TemplateApplied,
  ThemePreset,
} from '@encomendo/api'
import {
  contrastIssues,
  defaultCartLabel,
  externalUrlProblem,
  infoHasContent,
  presetFor,
  type SectionState,
  targetAvailable,
  type ThemeRole,
} from '@encomendo/storefront'


/**
 * Drafts and checks of Página da loja. The server is the authority on every
 * rule; the checks here only spare a round trip for the ones a person can
 * fix at once, with the design document's words
 * (docs/product/design-document.md, "Página da loja (portal builder, admin)"
 * and "Aparência da página (ADR 0037)").
 */

/** SuggestedWorkflow is the status list a template suggests, when it differs from the store's. */
export type SuggestedWorkflow = NonNullable<TemplateApplied['suggestedWorkflow']>

/** PortalTab is a group of the builder. */
export type PortalTab = 'modelo' | 'identidade' | 'cabecalho' | 'banner' | 'faixa' | 'catalogo' | 'rodape' | 'informacoes' | 'pagamento'

/** EditGroup is a group the owner can open by clicking its part of the preview (`data-edit-group` on the store page). */
export type EditGroup = 'cabecalho' | 'banner' | 'faixa' | 'catalogo' | 'rodape'

/** editGroups are the values of `data-edit-group`, with the words the preview's hover names them by. */
export const editGroups: Record<EditGroup, string> = {
  cabecalho: 'Cabeçalho',
  banner: 'Banner principal',
  faixa: 'Faixa',
  catalogo: 'Catálogo',
  rodape: 'Rodapé',
}

/** isEditGroup narrows the value read from `data-edit-group`, which is page markup and so not trusted to be a group. */
export function isEditGroup(value: string | undefined): value is EditGroup {
  return value !== undefined && Object.hasOwn(editGroups, value)
}

/** portalTabs are the groups in order, with their words. */
export const portalTabs: readonly { id: PortalTab; label: string }[] = [
  { id: 'modelo', label: 'Modelo' },
  { id: 'identidade', label: 'Identidade e cores' },
  { id: 'cabecalho', label: 'Cabeçalho' },
  { id: 'banner', label: 'Banner principal' },
  { id: 'faixa', label: 'Faixa' },
  { id: 'catalogo', label: 'Catálogo' },
  { id: 'rodape', label: 'Rodapé' },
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
/** maxHeaderLinks, maxStripItems and maxSocial are the limits of ADR 0037. */
export const maxHeaderLinks = 3
export const maxStripItems = 4
export const maxSocial = 6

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

/** SectionsDraft is the "Catálogo" switches as chosen; an empty `filterAttributeId` is "Nenhum". */
export interface SectionsDraft {
  kits: boolean
  build: boolean
  tracking: boolean
  filterAttributeId: string
}

/**
 * HeroDraft is the "Banner principal" as typed: an empty `title` or `text` is
 * the store's own name or description, an empty `cta` is "Sem botão" and an
 * empty `label` the words of the target, a null `focal` is the centre of the
 * cover photo and a null `shade` is the style's own.
 */
export interface HeroDraft {
  title: string
  text: string
  cta: '' | HeroCta
  label: string
  focal: CoverFocalPoint | null
  shade: number | null
  panel: boolean
}

/**
 * ThemeDraft is "Cores da loja": an empty `preset` is "Automática" (the
 * `colours` are then only what the next combination starts from), else the
 * combination it started from and the thirteen colours as edited. `touched`
 * are the roles the owner set by hand in this visit, which a changed ground
 * never re-picks (`withColour`).
 */
export interface ThemeDraft {
  preset: '' | ThemePreset
  colours: StoreThemeColours
  touched: ThemeRole[]
}

/** HeaderDraft is "Cabeçalho" as typed; an empty `cart` is "Não mostrar no cabeçalho" and an empty `cartLabel` is "Carrinho". */
export interface HeaderDraft {
  brand: HeaderBrand
  links: { label: string; target: SectionTarget }[]
  cart: '' | CartDisplay
  cartLabel: string
}

/** StripItemDraft is one item of "Faixa"; `target` is a section, "external" (then `url` holds the address) or empty (not chosen yet). */
export interface StripItemDraft {
  text: string
  icon: '' | StripIcon
  kind: StripItemKind
  target: '' | SectionTarget | 'external'
  url: string
}

/** StripDraft is "Faixa" as typed. */
export interface StripDraft {
  visible: boolean
  items: StripItemDraft[]
}

/**
 * FooterDraft is "Rodapé" as typed; `phone` is as typed and goes as digits,
 * and `imageShade` only counts for the "background" mode. `bannerTitle` and
 * `bannerText` are the words over the photo and only count for the "banner"
 * mode; the highlight ("Destaque do rodapé") needs no photo.
 */
export interface FooterDraft {
  visible: boolean
  showBrand: boolean
  showAbout: boolean
  showContact: boolean
  showSocial: boolean
  showImage: boolean
  about: string
  email: string
  phone: string
  social: { network: SocialNetwork; url: string }[]
  imageMode: FooterImageMode
  imageFocal: CoverFocalPoint | null
  imageShade: number
  bannerTitle: string
  bannerText: string
  showHighlight: boolean
  highlightTitle: string
  highlightText: string
  highlightNote: string
}

/** Draft is everything the builder lets a person edit before saving. */
export interface Draft {
  colour: PaletteColour
  /** presentationKey is the "Estilo da página" chosen; empty is Padrão. */
  presentationKey: string
  theme: ThemeDraft
  header: HeaderDraft
  hero: HeroDraft
  strip: StripDraft
  sections: SectionsDraft
  catalogDisplay: CatalogDisplay
  footer: FooterDraft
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

/** heroDraft is the "Banner principal" as saved; the stored hero is kept even on Padrão, so it is read whatever the style. */
export function heroDraft(page: Storefront): HeroDraft {
  const hero = page.hero
  return {
    title: hero?.title ?? '',
    text: hero?.text ?? '',
    cta: hero?.cta ?? '',
    label: hero?.label ?? '',
    focal: hero?.focalPoint === undefined ? null : { x: hero.focalPoint.x, y: hero.focalPoint.y },
    shade: hero?.shade ?? null,
    panel: hero?.panel ?? false,
  }
}

/** startingColours are the colours "Personalizar cores" starts from while the page is "Automática": the first combination's. */
function startingColours(): StoreThemeColours {
  const first = presetFor('claro')
  if (first === undefined) throw new Error('the Claro combination is missing')
  return { ...first.colours }
}

/** themeDraft is "Cores da loja" as saved. */
export function themeDraft(page: Storefront): ThemeDraft {
  if (page.theme === undefined) return { preset: '', colours: startingColours(), touched: [] }
  return { preset: page.theme.preset, colours: { ...page.theme.colours }, touched: [] }
}

/** defaultHeader is today's header: the logo and name, no links, no cart. */
export const defaultHeader: HeaderDraft = { brand: 'logo_name', links: [], cart: '', cartLabel: '' }

/** headerDraft is "Cabeçalho" as saved; a page with none reads as today's header. */
export function headerDraft(page: Storefront): HeaderDraft {
  const header = page.header
  if (header === undefined) return { ...defaultHeader, links: [] }
  return {
    brand: header.brand,
    links: header.links.map((link) => ({ ...link })),
    cart: header.cart ?? '',
    cartLabel: header.cartLabel === defaultCartLabel ? '' : header.cartLabel,
  }
}

/** stripDraft is "Faixa" as saved; a page with none starts with the switch on and no items. */
export function stripDraft(page: Storefront): StripDraft {
  if (page.strip === undefined) return { visible: true, items: [] }
  return { visible: page.strip.visible, items: page.strip.items.map(stripItemDraft) }
}

function stripItemDraft(item: StoreStripItem): StripItemDraft {
  const target = item.url !== undefined ? 'external' : (item.target ?? '')
  return { text: item.text, icon: item.icon ?? '', kind: item.kind, target, url: item.url ?? '' }
}

/** defaultCatalogDisplay is "Exibição de preços" when never set: the price, everything on. */
export const defaultCatalogDisplay: CatalogDisplay = { priority: 'cash', showCash: true, showInstallments: true, showInstallmentTotal: true }

export function catalogDisplayDraft(page: Storefront): CatalogDisplay {
  return { ...(page.catalogDisplay ?? defaultCatalogDisplay) }
}

/** defaultFooter is the footer of a page that never set one: hidden, every part on. */
export const defaultFooter: FooterDraft = {
  visible: false,
  showBrand: true,
  showAbout: true,
  showContact: true,
  showSocial: true,
  showImage: true,
  about: '',
  email: '',
  phone: '',
  social: [],
  imageMode: 'banner',
  imageFocal: null,
  imageShade: 60,
  bannerTitle: '',
  bannerText: '',
  showHighlight: false,
  highlightTitle: '',
  highlightText: '',
  highlightNote: '',
}

/** footerDraft is "Rodapé" as saved; a page with none starts hidden with every part on. */
export function footerDraft(page: Storefront): FooterDraft {
  const footer = page.footer
  if (footer === undefined) return { ...defaultFooter, social: [] }
  return {
    visible: footer.visible,
    showBrand: footer.showBrand,
    showAbout: footer.showAbout,
    showContact: footer.showContact,
    showSocial: footer.showSocial,
    showImage: footer.showImage,
    about: footer.about ?? '',
    email: footer.email ?? '',
    phone: footer.phone ?? '',
    social: footer.social.map((link) => ({ ...link })),
    imageMode: footer.imageMode,
    imageFocal: footer.imageFocalPoint === undefined ? null : { ...footer.imageFocalPoint },
    imageShade: footer.imageShade ?? defaultFooter.imageShade,
    bannerTitle: footer.bannerTitle ?? '',
    bannerText: footer.bannerText ?? '',
    showHighlight: footer.showHighlight ?? false,
    highlightTitle: footer.highlightTitle ?? '',
    highlightText: footer.highlightText ?? '',
    highlightNote: footer.highlightNote ?? '',
  }
}

/** draftFrom starts every group from the page as saved. */
export function draftFrom(page: Storefront): Draft {
  return {
    colour: page.colour,
    presentationKey: page.presentationKey ?? '',
    theme: themeDraft(page),
    header: headerDraft(page),
    hero: heroDraft(page),
    strip: stripDraft(page),
    sections: sectionsDraft(page),
    catalogDisplay: catalogDisplayDraft(page),
    footer: footerDraft(page),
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
  const label = draft.label.trim()
  if (title === '' && text === '' && label === '' && draft.cta === '' && draft.focal === null && draft.shade === null && !draft.panel) return null
  return {
    ...(title === '' ? {} : { title }),
    ...(text === '' ? {} : { text }),
    ...(draft.cta === '' ? {} : { cta: draft.cta }),
    ...(label === '' ? {} : { label }),
    ...(draft.focal === null ? {} : { focalPoint: { x: draft.focal.x, y: draft.focal.y } }),
    ...(draft.shade === null ? {} : { shade: draft.shade }),
    ...(draft.panel ? { panel: true } : {}),
  }
}

/** themeRequest is "Cores da loja" as the server takes it, or null for "Automática". */
export function themeRequest(draft: ThemeDraft): StoreTheme | null {
  return draft.preset === '' ? null : { preset: draft.preset, colours: { ...draft.colours } }
}

/** headerRequest is "Cabeçalho" as the server takes it, or null when it is today's header (which clears a stored one). */
export function headerRequest(draft: HeaderDraft): StoreHeaderRequest | null {
  const links = draft.links.map((link) => ({ label: link.label.trim(), target: link.target }))
  const cartLabel = orNothing(draft.cartLabel)
  if (draft.brand === 'logo_name' && links.length === 0 && draft.cart === '') return null
  return {
    brand: draft.brand,
    links,
    ...(draft.cart === '' ? {} : { cart: draft.cart }),
    ...(draft.cart === '' || cartLabel === undefined ? {} : { cartLabel }),
  }
}

/** stripRequest is "Faixa" as the server takes it, or null with no items (which clears a stored strip). */
export function stripRequest(draft: StripDraft): StoreStripRequest | null {
  if (draft.items.length === 0) return null
  return {
    visible: draft.visible,
    items: draft.items.map((item) => ({
      text: item.text.trim(),
      ...(item.icon === '' ? {} : { icon: item.icon }),
      kind: item.kind,
      ...(item.kind === 'info' || item.target === '' ? {} : item.target === 'external' ? { url: item.url.trim() } : { target: item.target }),
    })),
  }
}

/** phoneDigits is the phone as the server keeps it: digits only. */
export const phoneDigits = (phone: string): string => phone.replace(/\D/g, '')

function footerBody(draft: FooterDraft): StoreFooterRequest {
  const about = draft.about.trim()
  const email = draft.email.trim()
  const phone = phoneDigits(draft.phone)
  const words = footerWords(draft)
  return {
    visible: draft.visible,
    showBrand: draft.showBrand,
    showAbout: draft.showAbout,
    showContact: draft.showContact,
    showSocial: draft.showSocial,
    showImage: draft.showImage,
    ...(about === '' ? {} : { about }),
    ...(email === '' ? {} : { email }),
    ...(phone === '' ? {} : { phone }),
    social: draft.social.map((link) => ({ network: link.network, url: link.url.trim() })),
    imageMode: draft.imageMode,
    ...(draft.imageFocal === null ? {} : { imageFocalPoint: { x: draft.imageFocal.x, y: draft.imageFocal.y } }),
    ...(draft.imageMode === 'background' ? { imageShade: draft.imageShade } : {}),
    ...(words.bannerTitle === '' ? {} : { bannerTitle: words.bannerTitle }),
    ...(words.bannerText === '' ? {} : { bannerText: words.bannerText }),
    ...(draft.showHighlight ? { showHighlight: true } : {}),
    ...(words.highlightTitle === '' ? {} : { highlightTitle: words.highlightTitle }),
    ...(words.highlightText === '' ? {} : { highlightText: words.highlightText }),
    ...(words.highlightNote === '' ? {} : { highlightNote: words.highlightNote }),
  }
}

/** footerWords are the footer's banner and highlight words trimmed, line breaks of the banner text as "\n". */
function footerWords(draft: FooterDraft): Pick<FooterDraft, 'bannerTitle' | 'bannerText' | 'highlightTitle' | 'highlightText' | 'highlightNote'> {
  return {
    bannerTitle: draft.bannerTitle.trim(),
    bannerText: draft.bannerText.replace(/\r\n/g, '\n').trim(),
    highlightTitle: draft.highlightTitle.trim(),
    highlightText: draft.highlightText.trim(),
    highlightNote: draft.highlightNote.trim(),
  }
}

/** footerRequest is "Rodapé" as the server takes it, or null while it is the untouched default (which clears a stored footer). */
export function footerRequest(draft: FooterDraft): StoreFooterRequest | null {
  const body = footerBody(draft)
  return sameValue(body, footerBody(defaultFooter)) ? null : body
}

/** catalogDisplayRequest is "Exibição de preços" as the server takes it, or null for the defaults. */
export function catalogDisplayRequest(draft: CatalogDisplay): CatalogDisplay | null {
  return sameValue(draft, defaultCatalogDisplay) ? null : { ...draft }
}

/**
 * lookRequest is the "Identidade e cores", "Cabeçalho", "Banner principal",
 * "Faixa" and "Rodapé" body. The colour always goes. Every other part goes
 * only when it differs from the saved page, so saving one group never
 * rewrites the others (an absent field keeps the stored value); Padrão, the
 * automatic colours, today's header, no strip, no footer and a hero with
 * nothing left are sent as null (ADR 0036, ADR 0037).
 */
export function lookRequest(draft: Draft, saved: Storefront, version: number): PortalLookRequest {
  const request: PortalLookRequest = { colour: draft.colour, version }
  if (draft.presentationKey !== (saved.presentationKey ?? '')) {
    request.presentationKey = draft.presentationKey === '' ? null : draft.presentationKey
  }
  const hero = heroRequest(draft.hero)
  if (!sameValue(hero, heroRequest(heroDraft(saved)))) request.hero = hero
  const theme = themeRequest(draft.theme)
  if (!sameValue(theme, themeRequest(themeDraft(saved)))) request.theme = theme
  const header = headerRequest(draft.header)
  if (!sameValue(header, headerRequest(headerDraft(saved)))) request.header = header
  const strip = stripRequest(draft.strip)
  if (!sameValue(strip, stripRequest(stripDraft(saved)))) request.strip = strip
  const footer = footerRequest(draft.footer)
  if (!sameValue(footer, footerRequest(footerDraft(saved)))) request.footer = footer
  return request
}

/**
 * sectionsRequest is the "Catálogo" body: the switches, the filter and, only
 * when `saved` is given and the price display differs from it, the display
 * (an absent field keeps the stored one; null returns to the defaults).
 */
export function sectionsRequest(draft: SectionsDraft, version: number, display?: { draft: CatalogDisplay; saved: Storefront }): PortalSectionsRequest {
  const request: PortalSectionsRequest = {
    sections: { kits: draft.kits, build: draft.build, tracking: draft.tracking },
    filterAttributeId: draft.filterAttributeId === '' ? null : draft.filterAttributeId,
    version,
  }
  if (display !== undefined && !sameValue(catalogDisplayRequest(display.draft), catalogDisplayRequest(catalogDisplayDraft(display.saved)))) {
    request.catalogDisplay = catalogDisplayRequest(display.draft)
  }
  return request
}

/** Issues are the messages next to the fields, by the server's field names ("info.extra[0].title"). */
export type Issues = Record<string, string>

const tooLong = (text: string, max: number): boolean => text.trim().length > max

/** tooManyCharacters counts characters as the server does (code points, after trimming), so an emoji or an accent is one. */
const tooManyCharacters = (text: string, max: number): boolean => [...text.trim()].length > max

const atMost = (max: number): string => `Use um texto de até ${max} caracteres.`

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

/** checkHero finds what is wrong in "Banner principal" before the call; the choice of button and the point are the server's to judge. */
export function checkHero(draft: HeroDraft): Issues {
  const issues: Issues = {}
  if (tooManyCharacters(draft.title, 60)) issues['hero.title'] = 'Use um título de até 60 caracteres.'
  if (tooManyCharacters(draft.text, 160)) issues['hero.text'] = 'Use um texto de até 160 caracteres.'
  if (tooManyCharacters(draft.label, 30)) issues['hero.label'] = atMost(30)
  return issues
}

/**
 * checkTheme finds the contrast pairs a combination breaks, one message per
 * foreground role on the server's field name (`theme.colours.{role}`), so the
 * save is refused here with the same words the server would use.
 */
export function checkTheme(draft: ThemeDraft): Issues {
  const issues: Issues = {}
  if (draft.preset === '') return issues
  for (const issue of contrastIssues(draft.colours)) {
    const field = `theme.colours.${issue.fg}`
    if (issues[field] === undefined) issues[field] = issue.message
  }
  return issues
}

/** checkHeader finds what is wrong in "Cabeçalho" before the call. */
export function checkHeader(draft: HeaderDraft): Issues {
  const issues: Issues = {}
  if (draft.links.length > maxHeaderLinks) issues['header.links'] = 'Use até 3 links.'
  draft.links.forEach((link, index) => {
    if (link.label.trim() === '') issues[`header.links[${index}].label`] = 'Informe o texto.'
    else if (tooManyCharacters(link.label, 24)) issues[`header.links[${index}].label`] = atMost(24)
  })
  if (draft.cart !== '' && tooManyCharacters(draft.cartLabel, 20)) issues['header.cartLabel'] = atMost(20)
  return issues
}

/** checkStrip finds what is wrong in "Faixa" before the call. */
export function checkStrip(draft: StripDraft): Issues {
  const issues: Issues = {}
  if (draft.items.length > maxStripItems) issues['strip.items'] = 'Use até 4 itens.'
  draft.items.forEach((item, index) => {
    if (item.text.trim() === '') issues[`strip.items[${index}].text`] = 'Informe o texto.'
    else if (tooManyCharacters(item.text, 40)) issues[`strip.items[${index}].text`] = atMost(40)
    if (item.kind === 'info') return
    if (item.target === '') issues[`strip.items[${index}].target`] = 'Escolha um destino da lista.'
    else if (item.target === 'external') {
      const problem = externalUrlProblem(item.url)
      if (problem !== null) issues[`strip.items[${index}].url`] = problem
    }
  })
  return issues
}

const emailShape = /^[^\s@]+@[^\s@]+\.[^\s@]+$/

/** checkFooter finds what is wrong in "Rodapé" before the call. */
export function checkFooter(draft: FooterDraft): Issues {
  const issues: Issues = {}
  if (tooManyCharacters(draft.about, 300)) issues['footer.about'] = atMost(300)
  const email = draft.email.trim()
  if (email !== '' && (email.length > 120 || !emailShape.test(email))) issues['footer.email'] = 'Confira o e-mail.'
  const digits = phoneDigits(draft.phone)
  if (digits !== '' && (digits.length < 10 || digits.length > 11)) issues['footer.phone'] = 'Confira o telefone: use DDD e 8 ou 9 dígitos.'
  if (tooManyCharacters(draft.bannerTitle, 80)) issues['footer.bannerTitle'] = atMost(80)
  if (tooManyCharacters(draft.bannerText, 240)) issues['footer.bannerText'] = atMost(240)
  if (tooManyCharacters(draft.highlightTitle, 40)) issues['footer.highlightTitle'] = atMost(40)
  if (tooManyCharacters(draft.highlightText, 160)) issues['footer.highlightText'] = atMost(160)
  if (tooManyCharacters(draft.highlightNote, 200)) issues['footer.highlightNote'] = atMost(200)
  if (draft.social.length > maxSocial) issues['footer.social'] = 'Use até 6 redes.'
  const seen = new Set<SocialNetwork>()
  draft.social.forEach((link, index) => {
    if (seen.has(link.network)) issues[`footer.social[${index}].network`] = 'Esta rede já está na lista.'
    seen.add(link.network)
    const problem = externalUrlProblem(link.url, link.network)
    if (problem !== null) issues[`footer.social[${index}].url`] = problem
  })
  return issues
}

/** checkSections finds the one rule of "Catálogo": Kits prontos or Monte o seu stays on. */
export function checkSections(draft: SectionsDraft): Issues {
  return draft.kits || draft.build ? {} : { sections: sectionsNeedOneMessage }
}

/** checkPix finds the receiver's length; the key is the server's to judge (check digits). */
export function checkPix(draft: PixDraft): Issues {
  return tooLong(draft.receiver, 60) ? { 'pix.receiver': 'Use um nome de até 60 caracteres.' } : {}
}

/** checkLook runs every check of the groups one "Salvar" of the look writes. */
export function checkLook(draft: Draft): Issues {
  return { ...checkHero(draft.hero), ...checkTheme(draft.theme), ...checkHeader(draft.header), ...checkStrip(draft.strip), ...checkFooter(draft.footer) }
}

/** groupOfField is the group a server field name ("footer.social[0].url") belongs to, so a refusal opens the group to fix. */
export function groupOfField(field: string): PortalTab | null {
  const root = field.split(/[.[]/)[0]
  switch (root) {
    case 'colour':
    case 'presentationKey':
    case 'theme':
      return 'identidade'
    case 'header':
      return 'cabecalho'
    case 'hero':
      return 'banner'
    case 'strip':
      return 'faixa'
    case 'sections':
    case 'filterAttributeId':
    case 'catalogDisplay':
      return 'catalogo'
    case 'footer':
      return 'rodape'
    case 'info':
      return 'informacoes'
    case 'pix':
      return 'pagamento'
    default:
      return null
  }
}

/** firstGroupWithIssue is the group of the first field in `issues`, in the order the groups are listed, or null. */
export function firstGroupWithIssue(issues: Issues): PortalTab | null {
  const groups = new Set(Object.keys(issues).map(groupOfField))
  return portalTabs.find((tab) => groups.has(tab.id))?.id ?? null
}

/** sortedKeys rewrites every object with its keys in order, so two values with the same content write the same JSON. */
function sortedKeys(_key: string, value: unknown): unknown {
  if (typeof value !== 'object' || value === null || Array.isArray(value)) return value
  return Object.fromEntries(Object.entries(value).sort(([left], [right]) => (left < right ? -1 : left > right ? 1 : 0)))
}

/**
 * sameValue compares two request bodies or colour sets by content, whatever
 * the order of their keys: the server answers with its own key order, and a
 * saved combination picked again must not read as a change (so it sends no
 * write). Arrays stay ordered.
 */
export function sameValue(left: unknown, right: unknown): boolean {
  return JSON.stringify(left, sortedKeys) === JSON.stringify(right, sortedKeys)
}

/**
 * dirtyGroups lists the groups whose form differs from the page as saved, in
 * the order of `portalTabs`. It compares the requests each group would send,
 * so what the server would normalise anyway (trimming, an empty hero) does
 * not count as a change. Modelo is never listed: it saves on its own button.
 */
export function dirtyGroups(draft: Draft, saved: Storefront): PortalTab[] {
  const groups: PortalTab[] = []
  const look = lookRequest(draft, saved, 1)
  if (look.colour !== saved.colour || look.presentationKey !== undefined || look.theme !== undefined) groups.push('identidade')
  if (look.header !== undefined) groups.push('cabecalho')
  if (look.hero !== undefined) groups.push('banner')
  if (look.strip !== undefined) groups.push('faixa')
  const sections = sectionsRequest(draft.sections, 1, { draft: draft.catalogDisplay, saved })
  if (!sameValue(sections, sectionsRequest(sectionsDraft(saved), 1)) || sections.catalogDisplay !== undefined) groups.push('catalogo')
  if (look.footer !== undefined) groups.push('rodape')
  if (!sameValue(infoRequest(draft.info, 1), infoRequest(infoDraft(saved), 1))) groups.push('informacoes')
  if (!sameValue(pixRequest(draft.pix, 1), pixRequest(pixDraft(saved), 1))) groups.push('pagamento')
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
 * {campo}?". The preview and the "Leva para" option share it.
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

/** FooterFacts are what outside the footer's own form decides whether a part of it would show. */
export interface FooterFacts {
  /** whatsapp says the store has a number in Configurações. */
  whatsapp: boolean
  /** photo says the footer photo is uploaded. */
  photo: boolean
}

/** footerHasContent says whether the footer would show anything: the server leaves a footer with nothing left out. */
export function footerHasContent(draft: FooterDraft, address: string, facts: FooterFacts): boolean {
  if (!draft.visible) return false
  const contact = draft.email.trim() !== '' || phoneDigits(draft.phone) !== '' || facts.whatsapp || address.trim() !== ''
  return draft.showBrand || (draft.showAbout && draft.about.trim() !== '') || (draft.showContact && contact) || (draft.showSocial && draft.social.length > 0) || (draft.showImage && facts.photo) || highlightShows(draft)
}

/** highlightShows says the "Destaque do rodapé" is on and has a title or a text: a note alone is never drawn. */
function highlightShows(draft: FooterDraft): boolean {
  return draft.showHighlight && (draft.highlightTitle.trim() !== '' || draft.highlightText.trim() !== '')
}

/**
 * sectionState is what makes a section target available in the draft (ADR
 * 0037): the sections that are on, whether "Sobre a loja" has something to
 * show, whether the footer would, and whether the page has a filter. The
 * server drops the same links (`withAvailableTargets`); the editor marks
 * them "Destino oculto" and the preview leaves them out.
 */
export function sectionState(draft: Draft, hasFilter: boolean, facts: FooterFacts): SectionState {
  return {
    sections: { kits: draft.sections.kits, build: draft.sections.build, tracking: draft.sections.tracking },
    about: infoHasContent(infoRequest(draft.info, 1).info),
    footer: footerHasContent(draft.footer, draft.info.pickupAddress, facts),
    fit: hasFilter,
  }
}

/**
 * previewHero is the hero the page would show for the draft: trimmed title
 * and text (an empty one is left out, so the store's own name or description
 * fills it), the point, the legibility settings, and the button only when its
 * target is available in the draft. It mirrors `withAvailableTargets` on the
 * server, which drops the same button.
 */
function previewHero(draft: Draft, state: SectionState): StoreHero {
  const request = heroRequest(draft.hero) ?? {}
  const hero: StoreHero = {}
  if (request.title !== undefined) hero.title = request.title
  if (request.text !== undefined) hero.text = request.text
  if (request.focalPoint !== undefined) hero.focalPoint = request.focalPoint
  if (request.shade !== undefined) hero.shade = request.shade
  if (request.panel !== undefined) hero.panel = request.panel
  const cta = draft.hero.cta
  if (cta !== '' && targetAvailable(cta, state)) {
    hero.cta = cta
    if (request.label !== undefined) hero.label = request.label
  }
  return hero
}

function previewHeader(draft: HeaderDraft, state: SectionState): StorePageHeader | undefined {
  if (headerRequest(draft) === null) return undefined
  return {
    brand: draft.brand,
    links: draft.links.map((link) => ({ label: link.label.trim(), target: link.target })).filter((link) => link.label !== '' && targetAvailable(link.target, state)),
    ...(draft.cart === '' ? {} : { cart: draft.cart }),
    cartLabel: orNothing(draft.cartLabel) ?? defaultCartLabel,
  }
}

/** previewStrip keeps what is whole: an item with words, and a link or button with a destination; one whose section is off is plain text. */
function previewStrip(draft: StripDraft, state: SectionState): { items: StoreStripItem[] } | undefined {
  if (!draft.visible) return undefined
  const items: StoreStripItem[] = []
  for (const item of draft.items) {
    const text = item.text.trim()
    if (text === '') continue
    const base = { text, ...(item.icon === '' ? {} : { icon: item.icon }) }
    if (item.kind === 'info' || item.target === '') {
      items.push({ ...base, kind: 'info' })
    } else if (item.target === 'external') {
      items.push(externalUrlProblem(item.url) === null ? { ...base, kind: item.kind, url: item.url.trim() } : { ...base, kind: 'info' })
    } else {
      items.push(targetAvailable(item.target, state) ? { ...base, kind: item.kind, target: item.target } : { ...base, kind: 'info' })
    }
  }
  return items.length === 0 ? undefined : { items }
}

/** previewFooter is the footer as the page would carry it: only the parts that are on and not empty. */
function previewFooter(parts: PreviewParts, whatsappUrl: string | undefined): StorePageFooter | undefined {
  const draft = parts.draft.footer
  const photo = parts.storefront.footerImage
  const address = parts.draft.info.pickupAddress.trim()
  if (!footerHasContent(draft, address, { whatsapp: whatsappUrl !== undefined, photo: photo !== undefined })) return undefined
  const footer: StorePageFooter = { brand: draft.showBrand, social: [] }
  const words = footerWords(draft)
  const about = draft.about.trim()
  if (draft.showAbout && about !== '') footer.about = about
  if (draft.showContact) {
    const email = draft.email.trim()
    const phone = phoneDigits(draft.phone)
    const contact: NonNullable<StorePageFooter['contact']> = {
      ...(email === '' ? {} : { email }),
      ...(phone === '' ? {} : { phone }),
      ...(whatsappUrl === undefined ? {} : { whatsappUrl }),
      ...(address === '' ? {} : { address }),
    }
    if (Object.keys(contact).length > 0) footer.contact = contact
  }
  if (draft.showSocial) footer.social = draft.social.filter((link) => externalUrlProblem(link.url, link.network) === null).map((link) => ({ network: link.network, url: link.url.trim() }))
  if (draft.showImage && photo !== undefined) {
    footer.image = {
      url: photo.url,
      mode: draft.imageMode,
      ...(draft.imageFocal === null ? {} : { focalPoint: { ...draft.imageFocal } }),
      ...(draft.imageMode === 'background' ? { shade: draft.imageShade } : {}),
      ...(draft.imageMode === 'banner' && words.bannerTitle !== '' ? { title: words.bannerTitle } : {}),
      ...(draft.imageMode === 'banner' && words.bannerText !== '' ? { text: words.bannerText } : {}),
    }
  }
  if (highlightShows(draft)) {
    footer.highlight = {
      ...(words.highlightTitle === '' ? {} : { title: words.highlightTitle }),
      ...(words.highlightText === '' ? {} : { text: words.highlightText }),
      ...(words.highlightNote === '' ? {} : { fineprint: words.highlightNote }),
    }
  }
  return footer
}

/**
 * mergePreview puts the unsaved form over what `GET /portal/preview` sent:
 * colour, style, hero, colours, header, strip, price display, footer,
 * sections, information, filter, words and the photos as saved. The catalog
 * stays the published one; the server sends its photos as signed read
 * URLs, since the store page's photo paths work only on a store host.
 *
 * The style is the drafted one (undefined for Padrão), and a hero comes with
 * any drafted style. Unlike the public page, which carries the hero, the
 * strip and the footer only once the page is published (`pageFacts`), the
 * preview always shows them: the owner is designing them. Section targets
 * follow the draft's availability, so the preview equals what the page will
 * be once saved. The "Serve em" answer is "Ver tudo", so the whole catalog
 * shows under the question.
 */
export function mergePreview(preview: StorePreview, parts: PreviewParts): { page: StorePage; catalog: StoreCatalog } {
  const info = infoRequest(parts.draft.info, 1).info
  const filter = previewFilter(parts)
  const presentationKey = parts.draft.presentationKey === '' ? undefined : parts.draft.presentationKey
  const state = sectionState(parts.draft, filter !== undefined, { whatsapp: preview.page.whatsappUrl !== undefined, photo: parts.storefront.footerImage !== undefined })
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
    hero: presentationKey === undefined ? undefined : previewHero(parts.draft, state),
    theme: themeRequest(parts.draft.theme) ?? undefined,
    header: previewHeader(parts.draft.header, state),
    strip: previewStrip(parts.draft.strip, state),
    catalogDisplay: catalogDisplayRequest(parts.draft.catalogDisplay) ?? undefined,
    footer: previewFooter(parts, preview.page.whatsappUrl),
  }
  return {
    page,
    catalog: {
      ...preview.catalog,
      items: preview.catalog.items,
      kits: preview.catalog.kits,
    },
  }
}
