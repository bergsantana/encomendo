import type { HeroCta, SectionTarget, SocialNetwork, StorePage, StripIcon } from '@encomendo/api'

/**
 * The words and lists of the appearance settings (ADR 0037) that both the
 * store page and the editor read: section targets, the strip's icons, social
 * networks and the checks of an external link. The server holds the same
 * lists (`domain/portal`) and checks them again.
 */

/** sectionTargets are the sections a link may lead to, in the order the editor lists them. */
export const sectionTargets: readonly { target: SectionTarget; label: string }[] = [
  { target: 'kits', label: 'Kits prontos' },
  { target: 'build', label: 'Monte o seu' },
  { target: 'tracking', label: 'Acompanhar pedido' },
  { target: 'about', label: 'Sobre a loja' },
  { target: 'footer', label: 'Rodapé e contato' },
]

/** sectionLabel is the pt-BR name of a section target. */
export function sectionLabel(target: SectionTarget): string {
  return sectionTargets.find((entry) => entry.target === target)?.label ?? target
}

/**
 * sectionAnchors are the ids of the home sections a link scrolls to. Kits
 * prontos and Monte o seu are routes of the store app, not anchors: their
 * entry is the id of the block on the home page that shows them.
 */
/**
 * fitAnchor is the id of the fit question ("Qual a sua moto?") on the home
 * page. A link to Kits prontos lands there while the question is unanswered,
 * because the kits are drawn only after it.
 */
export const fitAnchor = 'sua-escolha'

export const sectionAnchors: Record<SectionTarget, string> = {
  kits: 'kits',
  build: 'monte-o-seu',
  tracking: 'acompanhar',
  about: 'sobre',
  footer: 'rodape',
}

/** SectionState is what decides whether a section is on the page. */
export interface SectionState {
  sections: { kits: boolean; build: boolean; tracking: boolean }
  /** about says "Sobre a loja" has something to show. */
  about: boolean
  /** footer says the footer is shown with something in it. */
  footer: boolean
  /** fit says the page asks its fit question (a "Filtro da página"). */
  fit: boolean
}

/**
 * targetAvailable says whether a link to `target` would land on something.
 * The server drops what is not (`withAvailableTargets`); the editor uses this
 * to mark a link "Destino oculto" before saving.
 */
export function targetAvailable(target: SectionTarget | HeroCta, state: SectionState): boolean {
  switch (target) {
    case 'kits':
      return state.sections.kits
    case 'build':
      return state.sections.build
    case 'tracking':
      return state.sections.tracking
    case 'about':
      return state.about
    case 'footer':
      return state.footer
    case 'fit':
      return state.fit
  }
}

/** infoHasContent says whether "Sobre a loja" would show anything. */
export function infoHasContent(info: StorePage['info']): boolean {
  if (info === undefined) return false
  return [info.description, info.hours, info.pickupAddress].some((text) => (text ?? '').trim() !== '') || info.extra.length > 0
}

/** defaultHeroLabel is the button's words when the owner wrote none: ADR 0036's label per target, `fit` being the store's question. */
export function defaultHeroLabel(target: HeroCta, fitQuestion: string | undefined): string {
  switch (target) {
    case 'kits':
      return 'Ver kits prontos'
    case 'build':
      return 'Monte o seu'
    case 'fit':
      return fitQuestion ?? 'Escolher'
    case 'tracking':
      return 'Acompanhar pedido'
    case 'about':
      return 'Conheça a loja'
    case 'footer':
      return 'Fale com a loja'
  }
}

/** defaultCartLabel is the header cart's words when the owner wrote none. */
export const defaultCartLabel = 'Carrinho'

/** stripIcons are the icons a strip item may carry, with the pt-BR name the editor shows. Keep equal to `StripIcon` in Go. */
export const stripIcons: readonly { icon: StripIcon; label: string }[] = [
  { icon: 'video', label: 'Vídeo' },
  { icon: 'headset', label: 'Atendimento' },
  { icon: 'users', label: 'Comunidade' },
  { icon: 'calendar', label: 'Calendário' },
  { icon: 'truck', label: 'Entrega' },
  { icon: 'shield', label: 'Garantia' },
  { icon: 'tool', label: 'Ferramenta' },
  { icon: 'clock', label: 'Prazo' },
  { icon: 'star', label: 'Estrela' },
  { icon: 'whatsapp', label: 'WhatsApp' },
  { icon: 'package', label: 'Pacote' },
  { icon: 'heart', label: 'Coração' },
]

/** socialNetworks are the networks of the footer, with their pt-BR names and the hosts a link may have (`site`: any). */
export const socialNetworks: readonly { network: SocialNetwork; label: string; hosts: readonly string[] }[] = [
  { network: 'instagram', label: 'Instagram', hosts: ['instagram.com'] },
  { network: 'facebook', label: 'Facebook', hosts: ['facebook.com', 'fb.com'] },
  { network: 'tiktok', label: 'TikTok', hosts: ['tiktok.com'] },
  { network: 'youtube', label: 'YouTube', hosts: ['youtube.com', 'youtu.be'] },
  { network: 'x', label: 'X (Twitter)', hosts: ['x.com', 'twitter.com'] },
  { network: 'linkedin', label: 'LinkedIn', hosts: ['linkedin.com'] },
  { network: 'pinterest', label: 'Pinterest', hosts: ['pinterest.com', 'pin.it'] },
  { network: 'site', label: 'Site', hosts: [] },
]

/** socialLabel is the pt-BR name of a network. */
export function socialLabel(network: SocialNetwork): string {
  return socialNetworks.find((entry) => entry.network === network)?.label ?? network
}

/**
 * externalUrlProblem says what is wrong with an external link, in pt-BR, or
 * null when it may be saved: `https` only, at most 200 characters, a host
 * with a dot, no user or password, no spaces. `network`, when given, also
 * requires the host to be the network's (or a subdomain of it).
 */
export function externalUrlProblem(input: string, network?: SocialNetwork): string | null {
  const text = input.trim()
  if (text === '') return 'Informe o endereço.'
  if (text.length > 200) return 'Use um endereço de até 200 caracteres.'
  if (/\s/.test(text) || !text.toLowerCase().startsWith('https://')) return 'Use um endereço que comece com https://.'
  let url: URL
  try {
    url = new URL(text)
  } catch {
    return 'Confira o endereço.'
  }
  if (url.username !== '' || url.password !== '' || !url.hostname.includes('.')) return 'Confira o endereço.'
  const hosts = socialNetworks.find((entry) => entry.network === network)?.hosts ?? []
  if (hosts.length > 0 && !hosts.some((host) => url.hostname === host || url.hostname.endsWith(`.${host}`))) {
    return `Use um endereço do ${socialLabel(network as SocialNetwork)}.`
  }
  return null
}
