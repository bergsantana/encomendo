import type { ClientSession, StoreCatalog, StorePage, StorePlacedOrder, StoreQuote, StoreShippingQuote } from '@encomendo/api'
import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { http, HttpResponse } from 'msw'
import type { SetupServer } from 'msw/node'
import { createPinia, setActivePinia } from 'pinia'
import { createMemoryHistory } from 'vue-router'
import { expect } from 'vitest'

import App from '../App.vue'
import type { Arrival } from '../features/medicao/arrival'
import { useMeasurementStore } from '../features/medicao/store'
import { createStoreRouter } from '../router'
import type { Site } from '../site'
import { clientSession } from '../api'
import { clientSessionOf, storeCatalog, storePage } from './fixtures'
import { waitFor } from './waits'

/** Seen is one request a test server answered. */
export interface Seen {
  url: URL
  body: unknown
  key: string | null
}

/** problem answers with a closed problem+json, as the store routes do. */
export function problem(status: number, code: string, extra: Record<string, unknown> = {}, headers: Record<string, string> = {}): Response {
  return HttpResponse.json({ type: 'about:blank', title: 'Problema', status, code, ...extra }, { status, headers: { 'Content-Type': 'application/problem+json', ...headers } })
}

/**
 * serveStore answers the page, the catalog and the quote of a store, and
 * records what each call carried. A test replaces a route with `server.use`.
 */
export function serveStore(
  server: SetupServer,
  options: {
    page?: StorePage
    catalog?: StoreCatalog
    quote?: StoreQuote | ((body: unknown) => StoreQuote)
    /** shipping answers "Calcular frete"; left out, the store has no option at all ("Frete a combinar com a loja"). */
    shipping?: StoreShippingQuote | ((body: unknown) => StoreShippingQuote)
  } = {},
): { catalog: Seen[]; quotes: Seen[]; orders: Seen[]; shippings: Seen[] } {
  const seen = { catalog: [] as Seen[], quotes: [] as Seen[], orders: [] as Seen[], shippings: [] as Seen[] }
  const record = async (list: Seen[], request: Request): Promise<unknown> => {
    const text = await request.clone().text()
    const body: unknown = text === '' ? undefined : JSON.parse(text)
    list.push({ url: new URL(request.url), body, key: request.headers.get('Idempotency-Key') })
    return body
  }
  server.use(
    http.get('*/api/v1/store/page', () => HttpResponse.json(options.page ?? storePage())),
    http.get('*/api/v1/store/catalog', async ({ request }) => {
      await record(seen.catalog, request)
      return HttpResponse.json(options.catalog ?? storeCatalog())
    }),
    // Online payments are off unless a test serves the block: the store page keeps the PIX key (ADR 0039 section 12).
    http.get('*/api/v1/store/track/:token/payment', () => problem(404, 'store_not_found')),
    http.post('*/api/v1/store/shipping/quote', async ({ request }) => {
      const body = await record(seen.shippings, request)
      const shipping = options.shipping
      return HttpResponse.json(typeof shipping === 'function' ? shipping(body) : (shipping ?? { options: [], carrierFailed: false, toAgree: true }))
    }),
    http.post('*/api/v1/store/quote', async ({ request }) => {
      const body = await record(seen.quotes, request)
      const quote = options.quote
      return HttpResponse.json(typeof quote === 'function' ? quote(body) : (quote ?? { lines: [], total: { cents: 0, currency: 'BRL' }, deposit: { cents: 0, currency: 'BRL' }, depositPercent: 50, readyBy: '2026-12-12', freightToAgree: false }))
    }),
  )
  return seen
}

/**
 * openStore loads the store app at a path, as a reload or a pasted link does.
 * `arrival` is what `main.ts` read from the address before anything else
 * (ADR 0043): the click id and the utm_* of an ad's link.
 */
export async function openStore(
  path: string,
  site: Site = { kind: 'store', slug: 'altarpm' },
  arrival: Arrival | null = null,
): Promise<{ wrapper: VueWrapper; router: ReturnType<typeof createStoreRouter> }> {
  // jsdom has no scrolling; the router's scroll behaviour would only log it.
  window.scrollTo = () => undefined
  const pinia = createPinia()
  setActivePinia(pinia)
  if (site.kind === 'store') useMeasurementStore(pinia).open(site.slug, arrival)
  const router = createStoreRouter(site, createMemoryHistory())
  await router.push(path)
  const wrapper = mount(App, { props: { site }, global: { plugins: [pinia, router] }, attachTo: document.body })
  await flushPromises()
  if (site.kind === 'store') await waitFor(() => expect(wrapper.text()).not.toContain('Carregando a loja…'))
  return { wrapper, router }
}

/**
 * serveSession answers the refresh at load: a session when the client's cookie
 * is alive, a refusal when it is not. It counts the refreshes asked.
 */
export function serveSession(server: SetupServer, session: ClientSession | null = clientSessionOf()): { refreshes: number } {
  const seen = { refreshes: 0 }
  server.use(
    http.post('*/auth/client/refresh', () => {
      seen.refreshes += 1
      return session === null ? problem(401, 'unauthenticated') : HttpResponse.json(session)
    }),
  )
  return seen
}

/** placedOrderKept saves a confirmation in this tab, as "Fazer pedido" leaves it. */
export function placedOrderKept(placed: StorePlacedOrder, extra: { email?: string; signedIn?: boolean; name?: string; orderDocument?: boolean } = {}): void {
  sessionStorage.setItem(
    'encomendo:store:altarpm:confirmation',
    JSON.stringify({ placed, email: extra.email ?? 'ana@example.com', signedIn: extra.signedIn ?? false, ...(extra.name === undefined ? {} : { name: extra.name }), ...(extra.orderDocument === undefined ? {} : { orderDocument: extra.orderDocument }) }),
  )
}

/** signOutEverywhere drops the page's one session holder, which lives as long as the test file does. */
export function signOutEverywhere(): void {
  clientSession.clear()
}

/** settle lets the calls in flight finish: MSW answers on a later turn than flushPromises reaches. */
export async function settle(): Promise<void> {
  await new Promise((resolve) => setTimeout(resolve, 20))
  await flushPromises()
}

/** button finds a button by its visible text. */
export function button(wrapper: VueWrapper, name: string) {
  const found = wrapper.findAll('button').find((candidate) => candidate.text() === name)
  if (found === undefined) throw new Error(`no button ${name}`)
  return found
}

/** buttonNamed finds a button by its accessible name (its aria-label, else its text). */
export function buttonNamed(wrapper: VueWrapper, name: string) {
  const found = wrapper.findAll('button').find((candidate) => (candidate.attributes('aria-label') ?? candidate.text()) === name)
  if (found === undefined) throw new Error(`no button named ${name}`)
  return found
}

/** field finds an input by its visible label. */
export function field(wrapper: VueWrapper, label: string) {
  const found = wrapper.findAll('label').find((candidate) => candidate.text() === label)
  if (found === undefined) throw new Error(`no field labelled ${label}`)
  const id = found.attributes('for')
  return id === undefined ? found.get('input') : wrapper.get(`#${id}`)
}

/**
 * typeDocument fills "CPF ou CNPJ" of Finalizar: it chooses the kind (CPF unless
 * told) and types the value into the field of the chosen kind. The two choices
 * and the field share the label words "CPF" / "CNPJ", so it works inside the pair.
 */
export async function typeDocument(wrapper: VueWrapper, value: string, kind: 'cpf' | 'cnpj' = 'cpf'): Promise<void> {
  const pair = wrapper.findAll('fieldset').find((candidate) => candidate.find('legend').text() === 'CPF ou CNPJ')
  if (pair === undefined) throw new Error('no field "CPF ou CNPJ"')
  const radio = pair.findAll('input[type="radio"]')[kind === 'cpf' ? 0 : 1]
  await radio?.setValue(true)
  await pair.get('input[type="text"]').setValue(value)
}

/** link finds a link by its visible text. */
export function link(wrapper: VueWrapper, name: string) {
  const found = wrapper.findAll('a').find((candidate) => candidate.text() === name)
  if (found === undefined) throw new Error(`no link ${name}`)
  return found
}

/** say is what a person reads in the wrapper: its text, with the no-break spaces of "R$ 80,00" as plain spaces. */
export function say(wrapper: { text(): string }): string {
  return wrapper.text().replace(/\u00a0/g, ' ')
}
