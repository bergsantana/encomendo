import type { SectionTarget, StoreCatalog, StoreItem, StorePage, StoreQuote } from '@encomendo/api'

/**
 * HomeTarget is a place the home page links to: the kits view, "Monte o seu"
 * or the order summary. The app owns the routes; a composition only names the
 * target.
 */
export type HomeTarget = 'kits' | 'build' | 'order'

/** HomeView is what the home shows under its choices: the two choices only, or the kits beside them (`?secao=kits`). */
export type HomeView = 'home' | 'kits'

/** CatalogState is where reading the catalog stands; `error` is the pt-BR text shown with "Tentar de novo". */
export interface CatalogState {
  loading: boolean
  error: string | null
}

/** FitsState is the client's answer to "Serve em": the chosen value's id (null for "Ver tudo") and whether they answered at all. */
export interface FitsState {
  selected: string | null
  answered: boolean
  /** nothingForSelected says the catalog has nothing for the chosen value. */
  nothingForSelected: boolean
}

/**
 * HomeCart is what a composition shows of the cart. Every number in it is the
 * cart's or the server quote's: a composition never adds a price up or works
 * out a date (ADR 0036).
 */
export interface HomeCart {
  /** quantities are how many of each catalog item are in the cart, by item id. */
  quantities: Record<string, number>
  /** readyNow lists the items the quote says are "Pronta entrega", by item id. */
  readyNow: Record<string, boolean>
  /** quote is the server's last quote of the cart, null before the first one. */
  quote: StoreQuote | null
  /** quoting says a new quote is on its way; the last one stays shown. */
  quoting: boolean
  /** count is how many items are in the cart. */
  count: number
}

/** HomeLinks are the hrefs of each HomeTarget, so the choices stay real links that open in a new tab too. */
export type HomeLinks = Record<HomeTarget, string>

/**
 * StoreHomeProps are the props of StoreHome and of every home composition
 * (Padrão and each style's `Home.vue`). They are the whole input of a home:
 * a composition reads no router, no Pinia store and no API client, so the
 * admin preview can render the same composition with a draft page.
 */
export interface StoreHomeProps {
  page: StorePage
  /** catalog is what the page offers for the current "Serve em" answer; null until it is read. */
  catalog: StoreCatalog | null
  catalogState: CatalogState
  fits: FitsState
  view: HomeView
  cart: HomeCart
  links: HomeLinks
  /** trackingHost is the store's host; "Acompanhar pedido" refuses a link of any other host. */
  trackingHost: string
}

/**
 * StoreHomeEmits are the events of StoreHome and of every home composition.
 * The app acts on them (routes, the cart, the "Serve em" store); a composition
 * only reports what the client did.
 */
export interface StoreHomeEmits {
  /** selectFits is a "Serve em" answer: a value's id, or null for "Ver tudo". */
  selectFits: [valueId: string | null]
  openKit: [kitId: string]
  /** add is "Adicionar" on an item; the app opens the options sheet when the item has options. */
  add: [item: StoreItem]
  /** change carries the item's new quantity, 0 to 99. */
  change: [item: StoreItem, quantity: number]
  /** openItem is a click on an item's name or photo: the app shows its detail (ItemDetail) beside the page. */
  openItem: [item: StoreItem]
  /** navigate is a plain click on a link to a HomeTarget; other clicks (new tab, modifier keys) follow the href. */
  navigate: [target: HomeTarget]
  /**
   * section is a plain click on a link to a section of the page (the hero's button or a strip item). The app opens the route of
   * "Kits prontos" and "Monte o seu" and scrolls to the others.
   */
  section: [target: SectionTarget]
  /** track carries the order token read from "Acompanhar pedido". */
  track: [token: string]
  retryCatalog: []
}

/**
 * plainClick says a click on a link should stay in the page: the main button,
 * no modifier key and nothing else took it. Any other click (Ctrl, a middle
 * click, a new tab) is left to the browser, as RouterLink does.
 */
export function plainClick(event: MouseEvent): boolean {
  return !event.defaultPrevented && event.button === 0 && !event.metaKey && !event.ctrlKey && !event.shiftKey && !event.altKey
}
