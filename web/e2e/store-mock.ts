import type { Page, Route } from '@playwright/test'

// The store page's API for the specs that run against `vite preview`, with no
// backend (store-order.mock.spec.ts). The answers are written from
// docs/api/openapi.yaml, tag `store`. The quote is computed here the way the
// server would: the page itself never adds a price up. The real server is
// covered by the real-stack store specs of step 7.20.

const id = (n: number) => `0190f3c4-5e1a-7b2c-8d3e-${String(n).padStart(12, '0')}`
const money = (cents: number) => ({ cents, currency: 'BRL' })

export const ids = { kit: id(0xa1), seat: id(0xb1), seatAlt: id(0xb2), grip: id(0xb3), mirror: id(0xc1), cape: id(0xc2), option: id(0xe1), red: id(0xe2), cg: id(0xf2), xre: id(0xf3) }

const words = { item: 'peça', items: 'Peças', assembly: 'Montagem', fits: 'Moto', fitsQuestion: 'Qual a sua moto?' }

const kit = {
  id: ids.kit,
  name: 'Kit Banco Touring',
  description: 'Banco e manopla para viagem.',
  price: money(90000),
  singleItemsTotal: money(100000),
  discount: money(10000),
  swapDiscount: 'lose',
  totalDays: 10,
  fitsValueIds: [ids.cg],
  photos: [],
  items: [
    {
      itemId: ids.seat,
      name: 'Banco Touring',
      quantity: 1,
      unitPrice: money(70000),
      readyDays: 8,
      swappable: true,
      alternatives: [{ itemId: ids.seatAlt, name: 'Banco Sport', unitPrice: money(82000), readyDays: 12, kitPrice: money(102000), kitTotalDays: 14 }],
      options: [
        {
          id: ids.option,
          name: 'Cor da costura',
          required: true,
          choices: [
            { id: ids.red, label: 'Vermelha', extraPrice: money(0), extraDays: 0 },
            { id: id(0xe3), label: 'Azul', extraPrice: money(2000), extraDays: 2 },
          ],
        },
      ],
    },
    { itemId: ids.grip, name: 'Manopla', quantity: 2, unitPrice: money(15000), readyDays: 5, swappable: false, alternatives: [], options: [] },
  ],
}

const mirror = {
  id: ids.mirror,
  name: 'Espelho retrovisor',
  description: 'Par de espelhos retrovisores.\nAcabamento preto fosco, com haste curta.',
  categoryId: id(0xd1),
  price: money(8000),
  readyDays: 4,
  fitsValueIds: [ids.cg],
  options: [],
  photos: [],
}
const bar = {
  id: id(0xc3),
  name: 'Escapamento sob medida',
  description: 'Feito para a sua moto, depois de uma conversa com a loja.',
  categoryId: id(0xd1),
  priceOnRequest: true,
  inquiryUrl: 'https://wa.me/5592991234567?text=Ol%C3%A1!%20Quero%20consultar%20o%20pre%C3%A7o%20de%20Escapamento%20sob%20medida.',
  readyDays: 15,
  fitsValueIds: [],
  options: [],
  photos: [],
}
const cape = {
  id: ids.cape,
  name: 'Capa de banco',
  categoryId: id(0xd2),
  price: money(12000),
  readyDays: 6,
  fitsValueIds: [],
  options: [{ id: ids.option, name: 'Cor da capa', required: true, choices: [{ id: ids.red, label: 'Vermelha', extraPrice: money(500), extraDays: 1 }] }],
  photos: [],
}

interface Line {
  kitId?: string
  itemId?: string
  quantity?: number
  swaps?: unknown[]
}

/** priceOf is what the server would quote: the kit's price, a swapped kit's price, or the item's price times its quantity. */
function priceOf(line: Line): { price: ReturnType<typeof money>; name: string } {
  if (line.kitId !== undefined) return line.swaps && line.swaps.length > 0 ? { price: money(102000), name: 'Banco Sport' } : { price: money(90000), name: 'Banco Touring' }
  const found = line.itemId === ids.cape ? cape : mirror
  return { price: money(found.price.cents * (line.quantity ?? 1)), name: found.name }
}

function quote(lines: Line[], handover: string) {
  const priced = lines.map(priceOf)
  const total = priced.reduce((sum, line) => sum + line.price.cents, 0)
  return {
    lines: priced.map((line, index) => ({
      price: line.price,
      items: [{ name: line.name, quantity: lines[index]?.quantity ?? 1, unitPrice: line.price, options: [], readyNow: false }],
    })),
    total: money(total),
    deposit: money(total / 2),
    depositPercent: 50,
    noDepositDue: false,
    // Every store page order is paid when it is made (ADR 0048): the server always asks a payment at once.
    checkout: { kind: 'deposit', amount: money(total / 2) },
    readyBy: '2026-12-12',
    freightToAgree: handover === 'delivery',
  }
}

export interface StoreMockOptions {
  published?: boolean
  /** filter turns on the "Serve em" step. */
  filter?: boolean
  /** notFound makes the Host name no store. */
  notFound?: boolean
  /** colour is the page's swatch; azul by default. */
  colour?: string
  /** presentationKey is the page's style (ADR 0036); left out, the page is Padrão. */
  presentationKey?: string
  /** hero is the page's "Capa", sent only with a style and a published page, as the server does. */
  hero?: Record<string, unknown>
  /** cover gives the page a cover photo, served by the mock. */
  cover?: boolean
  /** header is "Cabeçalho" (ADR 0037): brand, links and cart. */
  header?: Record<string, unknown>
  /** theme is "Cores da loja" (ADR 0037). */
  theme?: Record<string, unknown>
  /** strip is "Faixa" under the banner. */
  strip?: Record<string, unknown>
  /** footer is "Rodapé". */
  footer?: Record<string, unknown>
  /** photos gives each item two photos, served by the mock. */
  photos?: boolean
  /** onRequest adds an item "Preço sob consulta" (ADR 0037) to the catalog. */
  onRequest?: boolean
  /** privacyNotice makes the page answer `privacyNotice: true`: the foot links to /privacidade (ADR 0043, phase 4). */
  privacyNotice?: boolean
  /** measuresAds makes the page answer `measuresAds: true`: it asks the measuring notice and sends `measurement` with "Aceitar". */
  measuresAds?: boolean
  /** asksWhatsappNews makes the page answer `asksWhatsappNews: true`: Finalizar shows the unchecked box "Quero receber novidades da loja pelo WhatsApp" (ADR 0043, phase 5). */
  asksWhatsappNews?: boolean
  /** takesOrders is what the page says of ordering through the site (ADR 0048); true by default, false shows the notice and turns "Fazer pedido e pagar" off. */
  takesOrders?: boolean
  /** refuseOrders makes "Fazer pedido e pagar" answer `409 store_not_taking_orders`, as when the store stopped since the page was read. */
  refuseOrders?: boolean
  /** privacy is what `getStorePrivacy` answers (ADR 0043); `failing` makes the call fail until `privacyWorks` is set. */
  privacy?: Record<string, unknown>
}

/** photoSvg is a small generated picture the mock serves for every photo: no real image ships with the specs. */
function photoSvg(seed: string): string {
  const hue = [...seed].reduce((sum, character) => sum + character.charCodeAt(0), 0) % 360
  return `<svg xmlns="http://www.w3.org/2000/svg" width="1200" height="800" viewBox="0 0 1200 800"><rect width="1200" height="800" fill="hsl(${hue} 18% 26%)"/><circle cx="820" cy="430" r="230" fill="hsl(${hue} 22% 52%)"/><rect x="0" y="640" width="1200" height="160" fill="hsl(${hue} 12% 16%)"/></svg>`
}

/** withPhoto gives an item two of the mock's photos, of its own id. */
function withPhoto<T extends { id: string }>(item: T, photos: boolean): T {
  return photos ? { ...item, photos: [{ url: `/api/v1/store/photos/${item.id}` }, { url: `/api/v1/store/photos/${item.id}-2` }] } : item
}

export interface StoreMock {
  /** privacyWorks lets a failing `privacy` answer from now on, for "Tentar de novo". */
  privacyWorks: () => void
  /** orders are the bodies of the orders placed. */
  orders: { body: Record<string, unknown>; key: string | null }[]
  /** catalogReads are the `fits` values the catalog was read with, `null` for none. */
  catalogReads: (string | null)[]
}

function json(route: Route, body: unknown, status = 200): Promise<void> {
  return route.fulfill({ status, contentType: status >= 400 ? 'application/problem+json' : 'application/json', body: JSON.stringify(body) })
}

/** mockStore answers every call of the store page; the client session never exists, so the refresh at load is refused. */
export async function mockStore(page: Page, options: StoreMockOptions = {}): Promise<StoreMock> {
  let privacyFails = options.privacy?.failing === true
  const seen: StoreMock = { orders: [], catalogReads: [], privacyWorks: () => (privacyFails = false) }
  let owed = 0
  await page.route('**/auth/client/refresh', (route) => json(route, { type: 'about:blank', title: 'Sessão encerrada', status: 401, code: 'unauthorized' }, 401))
  await page.route('**/api/v1/store/**', async (route) => {
    const request = route.request()
    const url = new URL(request.url())
    const path = url.pathname.replace('/api/v1/store', '')
    if (options.notFound === true) return json(route, { type: 'about:blank', title: 'Loja não encontrada', status: 404, code: 'store_not_found' }, 404)
    if (path.startsWith('/photos/')) return route.fulfill({ status: 200, contentType: 'image/svg+xml', body: photoSvg(path) })
    if (path === '/privacy') {
      if (privacyFails) return json(route, { type: 'about:blank', title: 'Indisponível', status: 503, code: 'unavailable' }, 503)
      // `failing` only drives the mock; what the page gets is the store's data, with the fields the spec gave.
      return json(route, { storeName: 'Alta RPM', cnpj: '12345678000195', whatsapp: '5592991234567', whatsappUrl: 'https://wa.me/5592991234567', email: 'contato@altarpm.com.br', updatedOn: '2026-12-04', retentionMonths: 12, ...options.privacy, failing: undefined })
    }
    if (path === '/page') {
      const published = options.published !== false
      return json(route, {
        published,
        name: 'Alta RPM',
        words,
        colour: options.colour ?? 'azul',
        ...(options.presentationKey === undefined ? {} : { presentationKey: options.presentationKey }),
        ...(published && options.presentationKey !== undefined && options.hero !== undefined ? { hero: options.hero } : {}),
        ...(options.header === undefined ? {} : { header: options.header }),
        ...(options.theme === undefined ? {} : { theme: options.theme }),
        ...(options.strip === undefined ? {} : { strip: options.strip }),
        ...(options.footer === undefined ? {} : { footer: options.footer }),
        ...(published && options.privacyNotice === true ? { privacyNotice: true } : {}),
        ...(published && options.measuresAds === true ? { measuresAds: true } : {}),
        ...(published && options.asksWhatsappNews === true ? { asksWhatsappNews: true } : {}),
        ...(options.cover === true ? { cover: { url: '/api/v1/store/photos/cover' } } : {}),
        ...(published ? { sections: { kits: true, build: true, tracking: true }, info: { description: 'Peças e kits para a sua moto.', hours: 'Seg a sex, 9h às 18h', pickupAddress: 'Rua das Flores, 10', extra: [] } } : {}),
        ...(options.filter === true
          ? { filter: { attributeId: id(0xf1), name: 'Moto', question: 'Qual a sua moto?', values: [{ id: ids.cg, label: 'CG 160' }, { id: ids.xre, label: 'XRE 300' }] } }
          : {}),
        whatsappUrl: 'https://wa.me/5592991234567?text=Ol%C3%A1',
        takesOrders: options.takesOrders !== false,
      })
    }
    if (path === '/catalog') {
      const fits = url.searchParams.get('fits')
      seen.catalogReads.push(fits)
      const photos = options.photos === true
      // The mock narrows the way the page expects: an entry with no "Serve em" values fits everything.
      const serves = (entry: { fitsValueIds: string[] }) => fits === null || entry.fitsValueIds.length === 0 || entry.fitsValueIds.includes(fits)
      return json(route, {
        categories: [{ id: id(0xd1), name: 'Retrovisores' }, { id: id(0xd2), name: 'Capas' }],
        items: [mirror, cape, ...(options.onRequest === true ? [bar] : [])].filter(serves).map((item) => withPhoto(item, photos)),
        kits: [kit].filter(serves),
      })
    }
    if (path.startsWith('/kits/')) return json(route, kit)
    // No way to ship is configured here, so "Calcular frete" has nothing to offer (store-frete-mock.ts offers some).
    if (path === '/shipping/quote') return json(route, { options: [], carrierFailed: false, toAgree: true })
    if (path === '/quote') {
      const body = request.postDataJSON() as { lines: Line[]; handover: string }
      return json(route, quote(body.lines, body.handover))
    }
    // The payment block of the order just placed: the sinal, through Asaas, with Pix and a card in 1x to 3x (ADR 0039, ADR 0048).
    // Before an order is placed there is nothing to pay: the tracking specs see the amounts only.
    if (/^\/track\/[^/]+\/payment$/.test(path) && owed > 0) {
      const three = Math.ceil(owed / 3)
      return json(route, {
        enabled: true,
        number: 'P-0231',
        due: { kind: 'deposit', amount: money(owed) },
        minimum: money(500),
        belowMinimum: false,
        installments: [
          { count: 1, installment: money(owed), first: money(owed), total: money(owed), cardSurcharge: money(0) },
          { count: 3, installment: money(three), first: money(owed - three * 2), total: money(owed), cardSurcharge: money(0) },
        ],
        clientPaysInterest: false,
        pix: null,
        card: null,
      })
    }
    if (path === '/orders') {
      const body = request.postDataJSON() as Record<string, unknown>
      seen.orders.push({ body, key: request.headers()['idempotency-key'] ?? null })
      if (options.refuseOrders === true) return json(route, { type: 'about:blank', title: 'Esta loja ainda não recebe pedidos pelo site.', status: 409, code: 'store_not_taking_orders' }, 409)
      const placed = body.expected as { totalCents: number; readyBy: string }
      owed = placed.totalCents / 2
      return json(
        route,
        {
          number: 'P-0231',
          total: money(placed.totalCents),
          deposit: money(placed.totalCents / 2),
          noDepositDue: false,
          checkout: { kind: 'deposit', amount: money(placed.totalCents / 2), expiresAt: new Date(Date.now() + 24 * 3_600_000).toISOString() },
          readyBy: placed.readyBy,
          trackingUrl: 'https://altarpm.encomendo.com.br/p/tok_abc123',
          replayed: false,
          whatsappUrl: 'https://wa.me/5592991234567?text=Ol%C3%A1!%20Sobre%20o%20pedido%20P-0231',
          confirmationEmail: true,
        },
        201,
      )
    }
    return json(route, { type: 'about:blank', title: 'Não encontrado', status: 404, code: 'not_found' }, 404)
  })
  return seen
}
