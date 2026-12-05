import type { Page, Route } from '@playwright/test'

// The API of Página da loja for the specs that run against `vite preview`,
// with no backend (portal.mock.spec.ts and phone-portal.mock.spec.ts). The
// answers are written from docs/api/openapi.yaml, tag `portal`. The page is
// kept in memory so a save shows in the next read. The real server is covered
// by the real-stack specs of milestone 7.

const id = (n: number) => `0190f3c4-5e1a-7b2c-8d3e-${String(n).padStart(12, '0')}`
const store = { id: id(0), name: 'Alta RPM', slug: 'altarpm' }
const ana = { id: id(0x9e), name: 'Ana Souza', email: 'ana@altarpm.com.br' }

const genericWords = { item: 'item', items: 'Itens', assembly: 'Montagem', fits: null, fitsQuestion: null }
const motoWords = { item: 'peça', items: 'Peças', assembly: 'Instalação', fits: 'Moto', fitsQuestion: 'Qual a sua moto?' }
const coverUrl = 'https://photos.e2e.test/cover.svg'
const coverSvg = '<svg xmlns="http://www.w3.org/2000/svg" width="1200" height="400"><rect width="1200" height="400" fill="#556"/><circle cx="600" cy="200" r="90" fill="#aab"/></svg>'
const money = (cents: number) => ({ cents, currency: 'BRL' })

interface PageState {
  template: { key: string; name: string }
  colour: string
  sections: { kits: boolean; build: boolean; tracking: boolean }
  info: { description?: string; hours?: string; pickupAddress?: string; extra: { title: string; text: string }[] }
  /** onlinePaymentApproved is the store's Asaas account being approved: without it the page takes no orders (ADR 0048). */
  onlinePaymentApproved: boolean
  presentationKey?: string
  hero?: Record<string, unknown>
  theme?: Record<string, unknown>
  header?: Record<string, unknown>
  strip?: Record<string, unknown>
  footer?: Record<string, unknown>
  catalogDisplay?: Record<string, unknown>
  cover?: { id: string; url: string; expiresAt: string; position: number }
  published: boolean
  address: string
  version: number
}

/** Mock is what a spec can look at after the screen called the API. */
export interface Mock {
  page: PageState
  writes: { name: string; body: Record<string, unknown> }[]
  /** conflict makes the next save answer `version_conflict`, as when someone else saved first; it clears itself. */
  conflict: boolean
}

const problem = (route: Route, status: number, code: string, title: string, extra: Record<string, unknown> = {}) =>
  route.fulfill({ status, contentType: 'application/problem+json', body: JSON.stringify({ type: 'about:blank', title, status, code, ...extra }) })

/** Options changes what the mock refuses, to reach the error messages. */
export interface Options {
  /** nothingPublished makes "Publicar" answer `nothing_published`. */
  nothingPublished?: boolean
  /** motos starts the page on the Motos template, which has styles, with this one saved (empty for Padrão). */
  motos?: string
  /** cover gives the page a cover photo (an inline image), so the framing control and the hero photo show. */
  cover?: boolean
  /** approved gives the store an approved Asaas account; by default it has none, so its page takes no orders. */
  approved?: boolean
  /** published starts the page No ar. */
  published?: boolean
  /** role is who is signed in; the Admin has no Configurações › Pagamento to be sent to. */
  role?: 'owner' | 'admin'
}

/**
 * mockPortal answers the API for one signed-in owner: the session, the page
 * (unpublished, Genérico), the templates, the store's fields, the preview and
 * the saves.
 */
export async function mockPortal(page: Page, options: Options = {}): Promise<Mock> {
  const mock: Mock = {
    page: {
      template: options.motos === undefined ? { key: 'generico', name: 'Genérico' } : { key: 'motos', name: 'Motos' },
      ...(options.motos ? { presentationKey: options.motos } : {}),
      colour: 'grafite',
      sections: { kits: true, build: true, tracking: true },
      info: { extra: [] },
      ...(options.cover === true ? { cover: { id: id(0x701), url: coverUrl, expiresAt: '2030-01-01T00:00:00Z', position: 0 } } : {}),
      onlinePaymentApproved: options.approved === true,
      published: options.published === true,
      address: 'https://altarpm.encomendo.com.br',
      version: 1,
    },
    writes: [],
    conflict: false,
  }
  const session = {
    accessToken: 'e2e-access',
    tokenType: 'Bearer',
    expiresIn: 900,
    user: ana,
    tenant: store,
    role: options.role ?? 'owner',
    permissions: options.role === 'admin' ? ['order:read', 'catalog:read', 'portal:write', 'settings:read'] : ['order:read', 'catalog:read', 'portal:write', 'settings:read', 'settings:write', 'payment:account'],
    memberships: [{ tenant: store, role: options.role ?? 'owner', status: 'active' }],
  }
  const templates: { key: string; name: string; words: unknown; categories: string[]; presentations?: { key: string; name: string }[]; field?: unknown }[] = [
    { key: 'generico', name: 'Genérico', words: genericWords, categories: [] },
    { key: 'motos', name: 'Motos', words: motoWords, categories: ['Bancos'], presentations: [
        { key: 'motos_cruiser_1', name: 'Custom' },
        { key: 'motos_cruiser_2', name: 'Clássica' },
        { key: 'motos_sport', name: 'Esportiva' },
      ], field: { name: 'Moto', values: ['CB 500X'] } },
  ]
  const preview = () => ({
    page: { published: mock.page.published, name: 'Alta RPM', words: mock.page.template.key === 'motos' ? motoWords : genericWords, colour: mock.page.colour },
    catalog: {
      categories: [],
      items: [{ id: id(0x501), name: 'Guidão baixo com um nome bem comprido de proposito', price: money(30000), readyDays: 7, fitsValueIds: [], options: [], photos: [], priceOnRequest: false }],
      kits: [{ id: id(0x601), name: 'Kit Scrambler', price: money(90000), singleItemsTotal: money(95000), discount: money(5000), swapDiscount: 'keep', totalDays: 12, items: [], fitsValueIds: [], photos: [], priceOnRequest: false }],
    },
  })

  await page.route(coverUrl, (route) => route.fulfill({ contentType: 'image/svg+xml', body: coverSvg }))
  await page.route('**/auth/refresh', (route) => route.fulfill({ json: session }))
  await page.route('**/api/v1/admin/**', async (route) => {
    const request = route.request()
    const path = new URL(request.url()).pathname.replace('/api/v1/admin', '')
    const method = request.method()
    const body = request.postData() === null ? {} : (JSON.parse(request.postData() ?? '{}') as Record<string, unknown>)
    /** save records a write and answers the page with the version moved on. */
    const save = (name: string, change: Partial<PageState>) => {
      if (mock.conflict) {
        mock.conflict = false
        return problem(route, 409, 'version_conflict', 'A página mudou')
      }
      mock.writes.push({ name, body })
      Object.assign(mock.page, change, { version: mock.page.version + 1 })
      return route.fulfill({ json: mock.page })
    }

    if (path === '/settings') {
      return route.fulfill({
        json: {
          stockEnabled: false,
          productionEnabled: false,
          purchaseBeforeDeposit: false,
          depositPercent: 50,
          assemblyDays: 3,
          safetyMarginDays: 2,
          whatsappPhone: '5592991234567',
          timeZone: 'America/Sao_Paulo',
          currency: 'BRL',
          statusWorkflow: { id: id(1), version: 1, name: 'Encomenda com montagem', statuses: [] },
          version: 1,
        },
      })
    }
    if (path === '/store-words') return route.fulfill({ json: mock.page.template.key === 'motos' ? motoWords : genericWords })
    if (path === '/portal' && method === 'GET') return route.fulfill({ json: mock.page })
    if (path === '/portal/templates') return route.fulfill({ json: { items: templates } })
    if (path === '/catalog/attributes') return route.fulfill({ json: { items: [] } })
    if (path === '/portal/preview') return route.fulfill({ json: preview() })
    if (path === '/portal/template') {
      const chosen = templates.find((template) => template.key === body.key) ?? templates[0]
      mock.writes.push({ name: 'template', body })
      // A style the new Modelo lacks goes back to Padrão on the server; the hero stays.
      const resets = mock.page.presentationKey !== undefined && !(chosen?.presentations ?? []).some((style) => style.key === mock.page.presentationKey)
      Object.assign(mock.page, { template: { key: chosen?.key ?? 'generico', name: chosen?.name ?? 'Genérico' }, version: mock.page.version + 1 })
      if (resets) delete mock.page.presentationKey
      return route.fulfill({ json: { storefront: mock.page, ...(resets ? { presentationReset: true } : {}) } })
    }
    if (path === '/portal/look') {
      const key = body.presentationKey
      const style = key === undefined ? {} : { presentationKey: key === null || key === '' ? undefined : String(key) }
      // Absent keeps, null clears: each look part is stored as sent.
      const parts: Partial<PageState> = {}
      for (const part of ['hero', 'theme', 'header', 'strip', 'footer'] as const) {
        if (body[part] !== undefined) parts[part] = (body[part] as Record<string, unknown> | null) ?? undefined
      }
      // The server stores the header with its cart label filled ("Carrinho" when the owner wrote none).
      if (parts.header !== undefined) parts.header = { cartLabel: 'Carrinho', ...parts.header }
      return save('look', { colour: String(body.colour), ...style, ...parts })
    }
    if (path === '/portal/sections') {
      const display = body.catalogDisplay === undefined ? {} : { catalogDisplay: (body.catalogDisplay as Record<string, unknown> | null) ?? undefined }
      return save('sections', { sections: body.sections as PageState['sections'], ...display })
    }
    if (path === '/portal/info') return save('info', { info: body.info as PageState['info'] })
    if (path === '/portal/publish') {
      if (options.nothingPublished === true) return problem(route, 409, 'nothing_published', 'Nada publicado')
      return save('publish', { published: true })
    }
    if (path === '/portal/unpublish') return save('unpublish', { published: false })
    return problem(route, 404, 'not_found', 'Não achei')
  })
  return mock
}
