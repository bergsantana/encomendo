import type {
  CatalogDisplay,
  PaletteColour,
  SectionTarget,
  SocialNetwork,
  StoreFooterRequest,
  StoreHeaderRequest,
  StoreHeroRequest,
  StoreStripRequest,
  StoreTheme,
  StoreThemeColours,
  StripIcon,
  ThemePreset,
} from '@encomendo/api'
import { normalizeHex, paletteColours, sectionTargets, socialNetworks, stripIcons, themePresets, themeRoles } from '@encomendo/storefront'

import {
  catalogDisplayRequest,
  checkFooter,
  checkHeader,
  checkHero,
  checkStrip,
  checkTheme,
  defaultCatalogDisplay,
  defaultFooter,
  defaultHeader,
  type Draft,
  type FooterDraft,
  footerRequest,
  groupOfField,
  type HeaderDraft,
  headerRequest,
  type HeroDraft,
  heroRequest,
  type Issues,
  type PortalTab,
  portalTabs,
  type StripDraft,
  type StripItemDraft,
  stripRequest,
  themeRequest,
} from './form'

/**
 * The style file of Página da loja ("Importar estilo" and "Exportar estilo",
 * ADR 0037 section 10): a versioned JSON document whose groups are the very
 * bodies the look and sections requests take, so a store can reuse its look
 * on another store or keep a copy. This module is pure: it reads text, checks
 * every value with the editor's own validators and answers either a style to
 * apply to the draft or the list of reasons it was refused. A file with a
 * single problem applies nothing. Nothing in it is ever HTML, CSS or code: the
 * values only fill the form's draft, as typing would, and the server judges
 * them again on "Salvar".
 */

/** styleFormat is the `format` of every style file. */
export const styleFormat = 'encomendo/store-style'
/** styleVersion is the only version of the format this app writes and reads. */
export const styleVersion = 1
/** maxStyleFileBytes is the largest style file the app opens: 64 KB, refused before it is read. */
export const maxStyleFileBytes = 64 * 1024

/**
 * StyleFile is the file as written. Every group is always present on export
 * (null is the group's default); on import every group is optional.
 */
export interface StyleFile {
  format: typeof styleFormat
  version: typeof styleVersion
  /** presentationKey is the "Estilo da página"; null is Padrão. */
  presentationKey: string | null
  colour: PaletteColour
  /** theme is "Cores da loja"; null is "Automática". */
  theme: StoreTheme | null
  header: StoreHeaderRequest | null
  hero: StoreHeroRequest | null
  strip: StoreStripRequest | null
  catalogDisplay: CatalogDisplay | null
  footer: StoreFooterRequest | null
}

/**
 * ParsedStyle is a file that passed every check, as form drafts: only the
 * groups the file had are present, and a group the file set to null already
 * holds its default. `theme` null is "Automática".
 */
export interface ParsedStyle {
  presentationKey?: string
  colour?: PaletteColour
  theme?: StoreTheme | null
  header?: HeaderDraft
  hero?: HeroDraft
  strip?: StripDraft
  catalogDisplay?: CatalogDisplay
  footer?: FooterDraft
}

/** StyleProblem is one value the file has wrong: where, and what to do. */
export interface StyleProblem {
  /** path is the field in the file ("header.links[0].label"). */
  path: string
  message: string
}

/** StyleResult is a style to apply, or why the file was refused. A refusal always applies nothing. */
export type StyleResult = { ok: true; style: ParsedStyle } | { ok: false; message: string; problems: StyleProblem[] }

const notJson = 'Este arquivo não é um JSON válido.'
const notAStyle = 'Este arquivo não é um estilo do Encomendo.'
const badVersion = 'Esta versão do arquivo de estilo não é suportada.'
const tooBig = 'Este arquivo é grande demais. O limite é 64 KB.'
const nothingToApply = 'Este arquivo de estilo não tem nenhum grupo para aplicar.'
const hasProblems = 'O arquivo tem valores que não podem ser usados. Nada foi importado.'

/** fileTooBig says whether a file is over the limit; the dialog asks it before reading the file. */
export function fileTooBig(bytes: number): boolean {
  return bytes > maxStyleFileBytes
}

/** refusalTooBig is the sentence for a file over `maxStyleFileBytes`. */
export const refusalTooBig = tooBig

// ---- Reading ----

type Obj = Record<string, unknown>

interface Reading {
  unknown: string[]
  problems: StyleProblem[]
}

const at = (path: string, key: string): string => (path === '' ? key : `${path}.${key}`)

function bad(read: Reading, path: string, message: string): void {
  read.problems.push({ path, message })
}

/** asObject accepts a plain JSON object, and records the keys it may not have. */
function asObject(value: unknown, path: string, keys: readonly string[], read: Reading): Obj | null {
  if (typeof value !== 'object' || value === null || Array.isArray(value)) {
    bad(read, path, 'Use um objeto.')
    return null
  }
  for (const key of Object.keys(value)) {
    if (!keys.includes(key)) read.unknown.push(at(path, key))
  }
  return value as Obj
}

function field(obj: Obj, key: string, path: string, read: Reading, required: boolean): unknown {
  if (!Object.hasOwn(obj, key)) {
    if (required) bad(read, at(path, key), 'Campo obrigatório.')
    return undefined
  }
  return obj[key]
}

function readText(obj: Obj, key: string, path: string, read: Reading, required = false): string | undefined {
  const value = field(obj, key, path, read, required)
  if (value === undefined) return undefined
  if (typeof value === 'string') return value
  bad(read, at(path, key), 'Use um texto.')
  return undefined
}

function readBool(obj: Obj, key: string, path: string, read: Reading, required = false): boolean | undefined {
  const value = field(obj, key, path, read, required)
  if (value === undefined) return undefined
  if (typeof value === 'boolean') return value
  bad(read, at(path, key), 'Use verdadeiro ou falso (true ou false).')
  return undefined
}

function readInt(obj: Obj, key: string, path: string, read: Reading, range: { min: number; max: number }): number | undefined {
  const value = field(obj, key, path, read, false)
  if (value === undefined) return undefined
  if (typeof value === 'number' && Number.isInteger(value) && value >= range.min && value <= range.max) return value
  bad(read, at(path, key), `Use um número inteiro de ${range.min} a ${range.max}.`)
  return undefined
}

/** readChoice accepts one of the listed words; the message names them so the file can be fixed without a manual. */
function readChoice<T extends string>(obj: Obj, key: string, path: string, read: Reading, values: readonly T[], required = false): T | undefined {
  const value = field(obj, key, path, read, required)
  if (value === undefined) return undefined
  const found = values.find((candidate) => candidate === value)
  if (found !== undefined) return found
  bad(read, at(path, key), `Use um destes valores: ${values.map((word) => (word === '' ? '""' : word)).join(', ')}.`)
  return undefined
}

function readList(obj: Obj, key: string, path: string, read: Reading, required: boolean): unknown[] | undefined {
  const value = field(obj, key, path, read, required)
  if (value === undefined) return undefined
  if (Array.isArray(value)) return value
  bad(read, at(path, key), 'Use uma lista.')
  return undefined
}

function readFocal(obj: Obj, key: string, path: string, read: Reading): { x: number; y: number } | null {
  const value = field(obj, key, path, read, false)
  if (value === undefined) return null
  const own = at(path, key)
  const point = asObject(value, own, ['x', 'y'], read)
  if (point === null) return null
  const x = field(point, 'x', own, read, true) === undefined ? undefined : readInt(point, 'x', own, read, { min: 0, max: 100 })
  const y = field(point, 'y', own, read, true) === undefined ? undefined : readInt(point, 'y', own, read, { min: 0, max: 100 })
  return x === undefined || y === undefined ? null : { x, y }
}

// ---- Groups ----

const sectionKeys: readonly SectionTarget[] = sectionTargets.map((entry) => entry.target)
const heroTargets = ['', ...sectionKeys, 'fit'] as const
const presetKeys: readonly ThemePreset[] = themePresets.map((entry) => entry.key)
const iconKeys: readonly StripIcon[] = stripIcons.map((entry) => entry.icon)
const networkKeys: readonly SocialNetwork[] = socialNetworks.map((entry) => entry.network)

const hexColour = /^#[0-9A-Fa-f]{6}$/

function readTheme(value: unknown, read: Reading): StoreTheme | null {
  const theme = asObject(value, 'theme', ['preset', 'colours'], read)
  if (theme === null) return null
  const preset = readChoice(theme, 'preset', 'theme', read, presetKeys, true)
  const rawColours = field(theme, 'colours', 'theme', read, true)
  if (rawColours === undefined) return null
  const roles = themeRoles.map((entry) => entry.role)
  const colours = asObject(rawColours, 'theme.colours', roles, read)
  if (colours === null) return null
  const result: Partial<StoreThemeColours> = {}
  for (const role of roles) {
    const text = readText(colours, role, 'theme.colours', read, true)
    if (text === undefined) continue
    const hex = hexColour.test(text) ? normalizeHex(text) : null
    if (hex === null) bad(read, `theme.colours.${role}`, 'Use uma cor no formato #RRGGBB.')
    else result[role] = hex
  }
  if (preset === undefined || Object.keys(result).length !== roles.length) return null
  return { preset, colours: result as StoreThemeColours }
}

function readHeader(value: unknown, read: Reading): HeaderDraft {
  const header = asObject(value, 'header', ['brand', 'links', 'cart', 'cartLabel'], read)
  if (header === null) return { ...defaultHeader, links: [] }
  const brand = readChoice(header, 'brand', 'header', read, ['logo_name', 'logo', 'name'] as const, true)
  const cart = readChoice(header, 'cart', 'header', read, ['', 'icon', 'icon_text', 'text'] as const)
  const cartLabel = readText(header, 'cartLabel', 'header', read)
  const links = (readList(header, 'links', 'header', read, true) ?? []).map((raw, index): HeaderDraft['links'][number] => {
    const path = `header.links[${index}]`
    const link = asObject(raw, path, ['label', 'target'], read)
    if (link === null) return { label: '', target: 'kits' }
    const label = readText(link, 'label', path, read, true)
    const target = readChoice(link, 'target', path, read, sectionKeys, true)
    return { label: label ?? '', target: target ?? 'kits' }
  })
  return { brand: brand ?? 'logo_name', links, cart: cart ?? '', cartLabel: cartLabel ?? '' }
}

function readHero(value: unknown, read: Reading): HeroDraft {
  const hero = asObject(value, 'hero', ['title', 'text', 'cta', 'label', 'focalPoint', 'shade', 'panel'], read)
  const empty: HeroDraft = { title: '', text: '', cta: '', label: '', focal: null, shade: null, panel: false }
  if (hero === null) return empty
  return {
    title: readText(hero, 'title', 'hero', read) ?? '',
    text: readText(hero, 'text', 'hero', read) ?? '',
    cta: readChoice(hero, 'cta', 'hero', read, heroTargets) ?? '',
    label: readText(hero, 'label', 'hero', read) ?? '',
    focal: readFocal(hero, 'focalPoint', 'hero', read),
    shade: readInt(hero, 'shade', 'hero', read, { min: 0, max: 80 }) ?? null,
    panel: readBool(hero, 'panel', 'hero', read) ?? false,
  }
}

function readStripItem(raw: unknown, index: number, read: Reading): StripItemDraft {
  const path = `strip.items[${index}]`
  const item = asObject(raw, path, ['text', 'icon', 'kind', 'target', 'url'], read)
  const empty: StripItemDraft = { text: '', icon: '', kind: 'info', target: '', url: '' }
  if (item === null) return empty
  const text = readText(item, 'text', path, read, true)
  const icon = readChoice(item, 'icon', path, read, ['', ...iconKeys] as const)
  const kind = readChoice(item, 'kind', path, read, ['info', 'link', 'button'] as const, true) ?? 'info'
  const target = readChoice(item, 'target', path, read, sectionKeys)
  const url = readText(item, 'url', path, read)
  if (kind === 'info' && (target !== undefined || url !== undefined)) bad(read, path, 'Um item só de texto não leva destino nem endereço.')
  if (target !== undefined && url !== undefined) bad(read, path, 'Use um destino da lista ou um endereço, não os dois.')
  return { text: text ?? '', icon: icon ?? '', kind, target: url !== undefined ? 'external' : (target ?? ''), url: url ?? '' }
}

function readStrip(value: unknown, read: Reading): StripDraft {
  const strip = asObject(value, 'strip', ['visible', 'items'], read)
  if (strip === null) return { visible: true, items: [] }
  const visible = readBool(strip, 'visible', 'strip', read, true)
  const items = (readList(strip, 'items', 'strip', read, true) ?? []).map((raw, index) => readStripItem(raw, index, read))
  return { visible: visible ?? true, items }
}

function readCatalogDisplay(value: unknown, read: Reading): CatalogDisplay {
  const display = asObject(value, 'catalogDisplay', ['priority', 'showCash', 'showInstallments', 'showInstallmentTotal'], read)
  if (display === null) return { ...defaultCatalogDisplay }
  return {
    priority: readChoice(display, 'priority', 'catalogDisplay', read, ['cash', 'installments'] as const, true) ?? 'cash',
    showCash: readBool(display, 'showCash', 'catalogDisplay', read, true) ?? true,
    showInstallments: readBool(display, 'showInstallments', 'catalogDisplay', read, true) ?? true,
    showInstallmentTotal: readBool(display, 'showInstallmentTotal', 'catalogDisplay', read, true) ?? true,
  }
}

const footerKeys = [
  'visible', 'showBrand', 'showAbout', 'showContact', 'showSocial', 'showImage', 'about', 'email', 'phone', 'social',
  'imageMode', 'imageFocalPoint', 'imageShade', 'bannerTitle', 'bannerText', 'showHighlight', 'highlightTitle', 'highlightText', 'highlightNote',
] as const

function readSocial(raw: unknown, index: number, read: Reading): FooterDraft['social'][number] {
  const path = `footer.social[${index}]`
  const link = asObject(raw, path, ['network', 'url'], read)
  if (link === null) return { network: 'site', url: '' }
  return { network: readChoice(link, 'network', path, read, networkKeys, true) ?? 'site', url: readText(link, 'url', path, read, true) ?? '' }
}

function readFooter(value: unknown, read: Reading): FooterDraft {
  const footer = asObject(value, 'footer', footerKeys, read)
  if (footer === null) return { ...defaultFooter, social: [] }
  const flag = (key: 'visible' | 'showBrand' | 'showAbout' | 'showContact' | 'showSocial' | 'showImage'): boolean => readBool(footer, key, 'footer', read, true) ?? defaultFooter[key]
  const text = (key: 'about' | 'email' | 'phone' | 'bannerTitle' | 'bannerText' | 'highlightTitle' | 'highlightText' | 'highlightNote'): string => readText(footer, key, 'footer', read) ?? ''
  return {
    visible: flag('visible'),
    showBrand: flag('showBrand'),
    showAbout: flag('showAbout'),
    showContact: flag('showContact'),
    showSocial: flag('showSocial'),
    showImage: flag('showImage'),
    about: text('about'),
    email: text('email'),
    phone: text('phone'),
    social: (readList(footer, 'social', 'footer', read, true) ?? []).map((raw, index) => readSocial(raw, index, read)),
    imageMode: readChoice(footer, 'imageMode', 'footer', read, ['banner', 'background'] as const, true) ?? defaultFooter.imageMode,
    imageFocal: readFocal(footer, 'imageFocalPoint', 'footer', read),
    imageShade: readInt(footer, 'imageShade', 'footer', read, { min: 30, max: 80 }) ?? defaultFooter.imageShade,
    bannerTitle: text('bannerTitle'),
    bannerText: text('bannerText'),
    showHighlight: readBool(footer, 'showHighlight', 'footer', read) ?? false,
    highlightTitle: text('highlightTitle'),
    highlightText: text('highlightText'),
    highlightNote: text('highlightNote'),
  }
}

const topKeys = ['format', 'version', 'presentationKey', 'colour', 'theme', 'header', 'hero', 'strip', 'catalogDisplay', 'footer'] as const

/** readGroups reads every group the file has; a group set to null is that group's default. */
function readGroups(file: Obj, styleKeys: readonly string[], read: Reading): ParsedStyle {
  const style: ParsedStyle = {}
  const has = (key: string): boolean => Object.hasOwn(file, key)
  if (has('presentationKey')) {
    const key = file.presentationKey
    if (key === null || key === '') style.presentationKey = ''
    else if (typeof key !== 'string') bad(read, 'presentationKey', 'Use um texto, ou null para o estilo Padrão.')
    else if (!styleKeys.includes(key)) bad(read, 'presentationKey', 'Este estilo de página não existe no Modelo da loja.')
    else style.presentationKey = key
  }
  if (has('colour')) {
    const found = paletteColours.find((colour) => colour === file.colour)
    if (found === undefined) bad(read, 'colour', `Use uma destas cores: ${paletteColours.join(', ')}.`)
    else style.colour = found
  }
  if (has('theme')) style.theme = file.theme === null ? null : readTheme(file.theme, read)
  if (has('header')) style.header = file.header === null ? { ...defaultHeader, links: [] } : readHeader(file.header, read)
  if (has('hero')) style.hero = file.hero === null ? { title: '', text: '', cta: '', label: '', focal: null, shade: null, panel: false } : readHero(file.hero, read)
  if (has('strip')) style.strip = file.strip === null ? { visible: true, items: [] } : readStrip(file.strip, read)
  if (has('catalogDisplay')) style.catalogDisplay = file.catalogDisplay === null ? { ...defaultCatalogDisplay } : readCatalogDisplay(file.catalogDisplay, read)
  if (has('footer')) style.footer = file.footer === null ? { ...defaultFooter, social: [] } : readFooter(file.footer, read)
  return style
}

/** valueIssues runs the editor's own checks over what the file holds, so a value is refused for the reason typing it would be. */
function valueIssues(style: ParsedStyle): Issues {
  const issues: Issues = {}
  if (style.theme !== undefined && style.theme !== null) Object.assign(issues, checkTheme({ preset: style.theme.preset, colours: style.theme.colours, touched: [] }))
  if (style.header !== undefined) Object.assign(issues, checkHeader(style.header))
  if (style.hero !== undefined) Object.assign(issues, checkHero(style.hero))
  if (style.strip !== undefined) Object.assign(issues, checkStrip(style.strip))
  if (style.footer !== undefined) Object.assign(issues, checkFooter(style.footer))
  return issues
}

const maxListed = 5

function refuse(message: string, problems: StyleProblem[] = []): StyleResult {
  return { ok: false, message, problems }
}

/**
 * parseStyleFile reads the text of a style file. `styleKeys` are the page
 * styles of the store's Modelo, which a `presentationKey` must be one of (the
 * server refuses any other). The result is all or nothing: one wrong value,
 * unknown field or wrong version refuses the whole file.
 */
export function parseStyleFile(text: string, options: { styleKeys: readonly string[] }): StyleResult {
  if (new TextEncoder().encode(text).length > maxStyleFileBytes) return refuse(tooBig)
  let parsed: unknown
  try {
    parsed = JSON.parse(text)
  } catch {
    return refuse(notJson)
  }
  if (typeof parsed !== 'object' || parsed === null || Array.isArray(parsed)) return refuse(notAStyle)
  const file = parsed as Obj
  if (file.format !== styleFormat) return refuse(notAStyle)
  if (file.version !== styleVersion) return refuse(badVersion)

  const read: Reading = { unknown: [], problems: [] }
  for (const key of Object.keys(file)) {
    if (!(topKeys as readonly string[]).includes(key)) read.unknown.push(key)
  }
  const style = readGroups(file, options.styleKeys, read)
  if (read.unknown.length > 0) return refuse(unknownFields(read.unknown))
  if (read.problems.length > 0) return refuse(hasProblems, read.problems)

  const issues = valueIssues(style)
  if (Object.keys(issues).length > 0) return refuse(hasProblems, Object.entries(issues).map(([path, message]) => ({ path, message })))
  if (styleGroups(style).length === 0) return refuse(nothingToApply)
  return { ok: true, style }
}

/** unknownFields is the sentence for fields the format does not have: the first five paths, then how many more. */
function unknownFields(paths: readonly string[]): string {
  const rest = paths.length - maxListed
  return `Campos desconhecidos: ${paths.slice(0, maxListed).join(', ')}${rest > 0 ? ` e mais ${rest}` : ''}.`
}

/** ProblemGroup is the problems of one group of the editor, under its name. */
export interface ProblemGroup {
  label: string
  problems: StyleProblem[]
}

/** groupProblems puts the problems under the name of the editor's group they belong to, in the order of the groups. */
export function groupProblems(problems: readonly StyleProblem[]): ProblemGroup[] {
  return portalTabs.flatMap((tab) => {
    const own = problems.filter((problem) => groupOfField(problem.path) === tab.id)
    return own.length === 0 ? [] : [{ label: tab.label, problems: own }]
  })
}

/** styleGroups lists, in the editor's order, the groups the style replaces in the form. */
export function styleGroups(style: ParsedStyle): { id: PortalTab; label: string }[] {
  const touched = new Set<PortalTab>()
  if (style.presentationKey !== undefined || style.colour !== undefined || style.theme !== undefined) touched.add('identidade')
  if (style.header !== undefined) touched.add('cabecalho')
  if (style.hero !== undefined) touched.add('banner')
  if (style.strip !== undefined) touched.add('faixa')
  if (style.catalogDisplay !== undefined) touched.add('catalogo')
  if (style.footer !== undefined) touched.add('rodape')
  return portalTabs.filter((tab) => touched.has(tab.id))
}

/**
 * styleChanges is what the style sets in a draft: only the groups the file
 * had, each whole. A file that sets the theme to null leaves the thirteen
 * colours as they are (they are only where "Personalizar cores" starts from)
 * and returns to "Automática". Photos, the switches of Seções, the filter,
 * Informações and Pagamento are never in it.
 */
export function styleChanges(style: ParsedStyle, current: Draft): Partial<Draft> {
  const changes: Partial<Draft> = {}
  if (style.presentationKey !== undefined) changes.presentationKey = style.presentationKey
  if (style.colour !== undefined) changes.colour = style.colour
  if (style.theme !== undefined) {
    changes.theme = style.theme === null ? { preset: '', colours: { ...current.theme.colours }, touched: [] } : { preset: style.theme.preset, colours: { ...style.theme.colours }, touched: [] }
  }
  if (style.header !== undefined) changes.header = style.header
  if (style.hero !== undefined) changes.hero = style.hero
  if (style.strip !== undefined) changes.strip = style.strip
  if (style.catalogDisplay !== undefined) changes.catalogDisplay = style.catalogDisplay
  if (style.footer !== undefined) changes.footer = style.footer
  return changes
}

// ---- Writing ----

/** exportStyle is the draft as a style file: the same bodies the saves send, with null for a group at its default. */
export function exportStyle(draft: Draft): StyleFile {
  return {
    format: styleFormat,
    version: styleVersion,
    presentationKey: draft.presentationKey === '' ? null : draft.presentationKey,
    colour: draft.colour,
    theme: themeRequest(draft.theme),
    header: headerRequest(draft.header),
    hero: heroRequest(draft.hero),
    strip: stripRequest(draft.strip),
    catalogDisplay: catalogDisplayRequest(draft.catalogDisplay),
    footer: footerRequest(draft.footer),
  }
}

/** styleFileText is the file's text: two-space JSON with a final line break, so it reads and diffs well. */
export function styleFileText(draft: Draft): string {
  return `${JSON.stringify(exportStyle(draft), null, 2)}\n`
}

/** styleFileName is the name the download has: the store's slug and "-estilo.json". */
export function styleFileName(slug: string): string {
  return `${slug}-estilo.json`
}
