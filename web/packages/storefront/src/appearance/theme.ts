import type { StoreTheme, StoreThemeColours, ThemePreset } from '@encomendo/api'

/**
 * "Cores da loja" (ADR 0037): the thirteen colour roles of a store page, the
 * ready-made combinations, the contrast rules and the CSS variables a theme
 * sets on the store frame. The server checks the same rules
 * (`domain/portal/theme.go`) and is the authority; these give the editor its
 * live answer. The two sides read the same cases in
 * `backend/internal/domain/portal/testdata/theme_contrast.json`.
 */

/** ThemeRole is one of the thirteen colours of a theme. */
export type ThemeRole = keyof StoreThemeColours

/** themeRoles are the roles in the order the editor lists them, with their pt-BR names. */
export const themeRoles: readonly { role: ThemeRole; label: string; hint: string }[] = [
  { role: 'ground', label: 'Fundo da loja', hint: 'O fundo da página inteira.' },
  { role: 'section', label: 'Fundo das seções', hint: 'Faixa, blocos e áreas destacadas.' },
  { role: 'surface', label: 'Produtos e formulários', hint: 'Cartões de produto, campos e janelas.' },
  { role: 'text', label: 'Texto principal', hint: 'Títulos, nomes e preços.' },
  { role: 'muted', label: 'Texto secundário', hint: 'Descrições e prazos.' },
  { role: 'accent', label: 'Destaque', hint: 'Detalhes e textos grandes em destaque.' },
  { role: 'button', label: 'Fundo dos botões', hint: 'O botão principal de cada tela.' },
  { role: 'buttonText', label: 'Texto dos botões', hint: 'As palavras sobre o botão.' },
  { role: 'link', label: 'Ícones e links', hint: 'Links e ícones sobre o fundo.' },
  { role: 'header', label: 'Fundo do cabeçalho', hint: 'A faixa do topo.' },
  { role: 'headerText', label: 'Textos e ícones do cabeçalho', hint: 'Nome, links e carrinho no topo.' },
  { role: 'footer', label: 'Fundo do rodapé', hint: 'A faixa do fim da página.' },
  { role: 'footerText', label: 'Textos do rodapé', hint: 'Contato, redes e textos do rodapé.' },
]

/** roleLabel is the pt-BR name of a role. */
export function roleLabel(role: ThemeRole): string {
  return themeRoles.find((entry) => entry.role === role)?.label ?? role
}

/** ThemePresetEntry is one ready-made combination. `dark` says its ground is dark. */
export interface ThemePresetEntry {
  key: ThemePreset
  name: string
  dark: boolean
  colours: StoreThemeColours
}

/**
 * themePresets are the combinations the editor offers first. Every one passes
 * every contrast rule (`theme.test.ts`). Keys equal the backend's
 * `ThemePreset` list. Picking one copies its colours: the store keeps the
 * colours, so a change here never repaints a store by itself.
 */
export const themePresets: readonly ThemePresetEntry[] = [
  {
    key: 'claro',
    name: 'Claro',
    dark: false,
    colours: {
      ground: '#F5F4F0', section: '#FFFFFF', surface: '#FFFFFF', text: '#1B1D20', muted: '#55595F',
      accent: '#1B1D20', button: '#1B1D20', buttonText: '#FFFFFF', link: '#1F4E8C',
      header: '#1B1D20', headerText: '#FFFFFF', footer: '#1B1D20', footerText: '#F5F4F0',
    },
  },
  {
    key: 'areia',
    name: 'Areia',
    dark: false,
    colours: {
      ground: '#F7F3EA', section: '#FFFCF5', surface: '#FFFFFF', text: '#2B2118', muted: '#5E5245',
      accent: '#8A4B12', button: '#6B4423', buttonText: '#FFFFFF', link: '#7A3E0C',
      header: '#3B2A1C', headerText: '#FFF8EC', footer: '#3B2A1C', footerText: '#F3E9D8',
    },
  },
  {
    key: 'oceano',
    name: 'Oceano',
    dark: false,
    colours: {
      ground: '#EEF3F8', section: '#FFFFFF', surface: '#FFFFFF', text: '#10243A', muted: '#4A5B6E',
      accent: '#1F4E8C', button: '#1F4E8C', buttonText: '#FFFFFF', link: '#1F4E8C',
      header: '#0F2C4C', headerText: '#FFFFFF', footer: '#0F2C4C', footerText: '#E6EEF6',
    },
  },
  {
    key: 'noite',
    name: 'Noite',
    dark: true,
    colours: {
      ground: '#12161C', section: '#1A2029', surface: '#222A35', text: '#EEF2F6', muted: '#A9B4C2',
      accent: '#3FB68B', button: '#3FB68B', buttonText: '#0B1210', link: '#7CD3B0',
      header: '#0B0E13', headerText: '#EEF2F6', footer: '#0B0E13', footerText: '#C9D2DC',
    },
  },
  {
    key: 'garagem',
    name: 'Garagem',
    dark: true,
    colours: {
      ground: '#0B0B0C', section: '#141416', surface: '#1E1F22', text: '#F5F5F5', muted: '#B8BBC2',
      accent: '#E53935', button: '#D32F2F', buttonText: '#FFFFFF', link: '#FF8A80',
      header: '#000000', headerText: '#FFFFFF', footer: '#0B0B0C', footerText: '#E6E6E6',
    },
  },
]

/** presetFor returns the combination with this key, or undefined. */
export function presetFor(key: string | undefined): ThemePresetEntry | undefined {
  return themePresets.find((entry) => entry.key === key)
}

const hexPattern = /^#[0-9A-F]{6}$/

/** normalizeHex returns `#RRGGBB` upper case for `#rgb`, `#rrggbb` or the same without `#`, or null when it is not a colour. */
export function normalizeHex(input: string): string | null {
  let text = input.trim().toUpperCase()
  if (!text.startsWith('#')) text = `#${text}`
  if (/^#[0-9A-F]{3}$/.test(text)) text = `#${[...text.slice(1)].map((c) => c + c).join('')}`
  return hexPattern.test(text) ? text : null
}

function channel(hex: string, start: number): number {
  const value = Number.parseInt(hex.slice(start, start + 2), 16) / 255
  return value <= 0.04045 ? value / 12.92 : ((value + 0.055) / 1.055) ** 2.4
}

/** luminance is the WCAG relative luminance of a `#RRGGBB` colour, 0 to 1. */
export function luminance(hex: string): number {
  return 0.2126 * channel(hex, 1) + 0.7152 * channel(hex, 3) + 0.0722 * channel(hex, 5)
}

/** contrast is the WCAG contrast ratio of two colours, 1 to 21, whatever their order. */
export function contrast(first: string, second: string): number {
  const [light, dark] = [luminance(first), luminance(second)].sort((a, b) => b - a) as [number, number]
  return (light + 0.05) / (dark + 0.05)
}

/** ContrastRule is one pair a theme must keep apart: the foreground role on the background role, at least `min`. */
export interface ContrastRule {
  fg: ThemeRole
  bg: ThemeRole
  /** min is 4.5 for normal text and 3 for controls, rules and large text. */
  min: 4.5 | 3
}

/**
 * contrastRules are ADR 0037's pairs, in the order the editor reports them.
 * Keep them equal to `contrastRules` in `domain/portal/theme.go`.
 */
export const contrastRules: readonly ContrastRule[] = [
  ...(['text', 'muted', 'link'] as const).flatMap((fg) => (['ground', 'section', 'surface'] as const).map((bg) => ({ fg, bg, min: 4.5 as const }))),
  { fg: 'buttonText', bg: 'button', min: 4.5 },
  { fg: 'headerText', bg: 'header', min: 4.5 },
  { fg: 'footerText', bg: 'footer', min: 4.5 },
  ...(['button', 'accent'] as const).flatMap((fg) => (['ground', 'surface'] as const).map((bg) => ({ fg, bg, min: 3 as const }))),
]

/** ContrastIssue is a rule a set of colours breaks, with the ratio it has. */
export interface ContrastIssue extends ContrastRule {
  ratio: number
  /** message is the pt-BR sentence the editor shows: which pair, the ratio and the minimum. */
  message: string
}

const ratioFormat = new Intl.NumberFormat('pt-BR', { minimumFractionDigits: 1, maximumFractionDigits: 1 })

/** formatRatio writes a ratio as "4,5:1". Ratios are cut, never rounded up, so 4,49 never reads as passing. */
export function formatRatio(ratio: number): string {
  return `${ratioFormat.format(Math.floor(ratio * 10) / 10)}:1`
}

/** contrastIssues lists every rule `colours` breaks; an empty list means the set may be saved. */
export function contrastIssues(colours: StoreThemeColours): ContrastIssue[] {
  return contrastRules.flatMap((rule) => {
    const ratio = contrast(colours[rule.fg], colours[rule.bg])
    if (ratio >= rule.min) return []
    const message = `${roleLabel(rule.fg)} sobre ${roleLabel(rule.bg)}: ${formatRatio(ratio)} (mínimo ${formatRatio(rule.min)}).`
    return [{ ...rule, ratio, message }]
  })
}

function mix(from: string, to: string, share: number): string {
  const part = (start: number): string => {
    const a = Number.parseInt(from.slice(start, start + 2), 16)
    const b = Number.parseInt(to.slice(start, start + 2), 16)
    return Math.round(a + (b - a) * share).toString(16).padStart(2, '0')
  }
  return `#${part(1)}${part(3)}${part(5)}`.toUpperCase()
}

/** readableOn is white or near-black, whichever reads better on `background`. */
export function readableOn(background: string): string {
  return contrast('#FFFFFF', background) >= contrast('#1B1D20', background) ? '#FFFFFF' : '#1B1D20'
}

/** failures counts the backgrounds `colour` does not reach `min` on, and `worst` is its lowest ratio. */
function score(colour: string, backgrounds: readonly string[], min: number): { failures: number; worst: number } {
  const ratios = backgrounds.map((background) => contrast(colour, background))
  return { failures: ratios.filter((ratio) => ratio < min).length, worst: Math.min(...ratios) }
}

/** searchTowards walks from `foreground` to `towards` and returns the first colour that passes every background, or null. */
function searchTowards(foreground: string, towards: string, backgrounds: readonly string[], min: number, steps: number): string | null {
  for (let step = 0; step <= steps; step++) {
    const candidate = mix(foreground, towards, step / steps)
    if (backgrounds.every((background) => contrast(candidate, background) >= min)) return candidate
  }
  return null
}

/**
 * fixPair moves `foreground` towards white or black, in 5 % steps, and
 * returns the first colour that reaches `min` against every background
 * given. It tries both directions, because backgrounds that are far apart
 * (a black ground under white cards) can only be served by a mid grey the
 * way the first background does not point to; it keeps the hue as long as
 * it can. When no colour passes, it returns the candidate with the fewest
 * failing backgrounds, and never one worse than `foreground` itself.
 * `primary`, when given, is the background that matters most (the one the
 * owner just changed): a candidate that passes it beats one that passes more
 * of the others.
 */
export function fixPair(foreground: string, backgrounds: readonly string[], min: number, primary?: string): string {
  const directions = ['#FFFFFF', '#000000'] as const
  const found: string[] = []
  for (const steps of [20, 200]) {
    for (const towards of directions) {
      const candidate = searchTowards(foreground, towards, backgrounds, min, steps)
      if (candidate !== null) found.push(candidate)
    }
    if (found.length > 0) break
  }
  if (found.length > 0) {
    // The nearest to the original keeps the most of the owner's colour.
    return found.reduce((best, candidate) => (distance(candidate, foreground) < distance(best, foreground) ? candidate : best))
  }
  const ends: string[] = [...directions, foreground]
  const primaryFails = (colour: string): number => (primary !== undefined && contrast(colour, primary) < min ? 1 : 0)
  return ends.reduce((best, candidate) => {
    if (primaryFails(candidate) !== primaryFails(best)) return primaryFails(candidate) < primaryFails(best) ? candidate : best
    const a = score(candidate, backgrounds, min)
    const b = score(best, backgrounds, min)
    if (a.failures !== b.failures) return a.failures < b.failures ? candidate : best
    return a.worst > b.worst ? candidate : best
  })
}

function distance(a: string, b: string): number {
  return [1, 3, 5].reduce((sum, start) => sum + Math.abs(Number.parseInt(a.slice(start, start + 2), 16) - Number.parseInt(b.slice(start, start + 2), 16)), 0)
}

/**
 * adjustContrast is "Ajustar contraste": every foreground of a broken rule
 * moves just enough to pass all of its own rules, and the backgrounds stay.
 * A set no foreground can fix (two backgrounds too far apart for one text
 * colour) keeps an issue, which `contrastIssues` still reports.
 */
export function adjustContrast(colours: StoreThemeColours): StoreThemeColours {
  const out = { ...colours }
  for (const fg of new Set(contrastIssues(colours).map((issue) => issue.fg))) {
    const rules = contrastRules.filter((rule) => rule.fg === fg)
    const min = Math.max(...rules.map((rule) => rule.min))
    out[fg] = fixPair(out[fg], rules.map((rule) => out[rule.bg]), min)
  }
  return out
}

/** dependents are the foreground roles that sit on each background role. */
const dependents: Partial<Record<ThemeRole, readonly ThemeRole[]>> = {
  ground: ['text', 'muted', 'link', 'accent', 'button'],
  section: ['text', 'muted', 'link'],
  surface: ['text', 'muted', 'link', 'accent', 'button'],
  button: ['buttonText'],
  header: ['headerText'],
  footer: ['footerText'],
}

/**
 * withColour sets one role. When it is a background, the foregrounds on it
 * that the owner has not set by hand (`touched`) and that no longer pass are
 * adjusted at once, so changing a ground never leaves white on white. A
 * foreground the owner set stays, and its issue is reported instead.
 */
export function withColour(colours: StoreThemeColours, role: ThemeRole, hex: string, touched: ReadonlySet<ThemeRole>): StoreThemeColours {
  const next = { ...colours, [role]: hex }
  const followers = (dependents[role] ?? []).filter((fg) => !touched.has(fg))
  for (const fg of followers) {
    const rules = contrastRules.filter((rule) => rule.fg === fg)
    if (rules.every((rule) => contrast(next[fg], next[rule.bg]) >= rule.min)) continue
    next[fg] = fixPair(next[fg], rules.map((rule) => next[rule.bg]), Math.max(...rules.map((rule) => rule.min)), hex)
  }
  return next
}

/** isDark says a ground is dark enough that the page should use dark form controls. */
export function isDark(hex: string): boolean {
  return luminance(hex) < 0.18
}

/** statusTokens are the status colours the store page reads outside a badge (form errors, tracking steps), with their root values from `tokens.css`. */
const statusTokens = [
  { text: '--enc-status-alert-text', fill: '--enc-status-alert-fill', rootText: '#981418' },
  { text: '--enc-status-ready-text', fill: '--enc-status-ready-fill', rootText: '#145226' },
] as const

/**
 * statusVariables keeps the status text tokens readable on the page's own
 * backgrounds. The root values are dark reds and greens made for a light
 * page; on a dark ground they fall under 2:1. A token that already reaches
 * 4.5:1 on the ground, the section and the surface is left alone; otherwise
 * it is moved the way `fixPair` does, and its fill follows with a dark tint
 * of the same hue, because the same tokens draw badges (text on its fill)
 * too. The neutral status is the theme's own secondary text on its ground.
 */
function statusVariables(c: StoreThemeColours): Record<string, string> {
  const backgrounds = [c.ground, c.section, c.surface]
  const out: Record<string, string> = {
    '--enc-status-neutral-text': c.muted,
    '--enc-status-neutral-fill': c.ground,
  }
  for (const token of statusTokens) {
    if (backgrounds.every((background) => contrast(token.rootText, background) >= 4.5)) continue
    const text = fixPair(token.rootText, backgrounds, 4.5)
    const tint = mix(c.ground, text, 0.18)
    out[token.text] = text
    out[token.fill] = contrast(text, tint) >= 4.5 ? tint : c.ground
  }
  return out
}

/** yellow is the design system's focus ring colour (`--enc-accent` in `tokens.css`). */
const yellow = '#FFC800'

/**
 * focusColour is the focus ring and selection outline: the design system's
 * yellow while it reaches 3:1 on the page's backgrounds, the theme's text
 * colour (which reaches 4.5:1 on them) when it does not, as on a light ground.
 */
function focusColour(c: StoreThemeColours): string {
  const backgrounds = [c.ground, c.section, c.surface]
  return backgrounds.every((background) => contrast(yellow, background) >= 3) ? yellow : c.text
}

/**
 * borderShare is how much of the text colour a control border mixes into the
 * surface: 45 %, raised in 5 % steps until the border reaches 3:1 on the
 * surface and the ground, so a field never fades into its card.
 */
function borderShare(c: StoreThemeColours): number {
  for (let share = 45; share < 100; share += 5) {
    const border = mix(c.surface, c.text, share / 100)
    if (contrast(border, c.surface) >= 3 && contrast(border, c.ground) >= 3) return share
  }
  return 100
}

/**
 * themeVariables are the custom properties a theme sets on the store frame,
 * mapped onto the tokens the shared components already read, so no
 * component holds a colour of its own. Only `#RRGGBB` values reach here
 * (the API's pattern, and `normalizeHex` in the editor); anything else makes
 * the whole theme read as "Automática", so a stray string never reaches a
 * style attribute.
 */
export function themeVariables(theme: StoreTheme | undefined): Record<string, string> {
  if (theme === undefined) return {}
  const c = theme.colours
  if (!Object.values(c).every((value) => typeof value === 'string' && hexPattern.test(value))) return {}
  return {
    'color-scheme': isDark(c.ground) ? 'dark' : 'light',
    '--enc-ground': c.ground,
    '--enc-surface': c.surface,
    '--enc-ink': c.text,
    '--enc-ink-secondary': c.muted,
    '--enc-hairline': `color-mix(in srgb, ${c.text} 16%, ${c.surface})`,
    '--enc-secondary-border': `color-mix(in srgb, ${c.text} ${borderShare(c)}%, ${c.surface})`,
    '--enc-accent': focusColour(c),
    '--enc-hover': `color-mix(in srgb, ${c.text} 8%, ${c.surface})`,
    '--enc-pressed': `color-mix(in srgb, ${c.text} 14%, ${c.surface})`,
    '--enc-primary': c.button,
    '--enc-primary-text': c.buttonText,
    '--enc-primary-hover': `color-mix(in srgb, ${c.button} 82%, ${c.buttonText})`,
    '--enc-brand': c.accent,
    '--store-ground': c.ground,
    '--store-section': c.section,
    '--store-surface': c.surface,
    '--store-accent': c.accent,
    '--store-link': c.link,
    '--store-header-bg': c.header,
    '--store-header-ink': c.headerText,
    '--store-footer-bg': c.footer,
    '--store-footer-ink': c.footerText,
    ...statusVariables(c),
  }
}
