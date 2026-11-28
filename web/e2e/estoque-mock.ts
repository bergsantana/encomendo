import type { Page, Route } from '@playwright/test'

// The API of Estoque for the specs that run against `vite preview`, with no
// backend (estoque.mock.spec.ts and phone-estoque.mock.spec.ts). The answers
// are written from docs/api/openapi.yaml, tag `inventory`. A small stock is
// kept in memory so a write shows in the next read. The real server is covered
// by estoque.spec.ts and phone-estoque-producao.spec.ts.

const id = (n: number) => `0190f3c4-5e1a-7b2c-8d3e-${String(n).padStart(12, '0')}`
const store = { id: id(0), name: 'Alta RPM', slug: 'altarpm' }
const ana = { id: id(0x9e), name: 'Ana Souza', email: 'ana@altarpm.com.br' }

export const camisetaId = id(0x201)
export const canecaId = id(0x202)
const tamanhoId = id(0x101)
const sizes = { P: id(0x111), M: id(0x112), G: id(0x113) }

interface StockRow {
  id: string
  catalogItemId: string
  name: string
  choices: { optionId: string; choiceId: string; name: string; label: string }[]
  onHand: number
  reserved: number
  available: number
  minQuantity: number | null
  low: boolean
  version: number
}

function row(n: number, name: string, catalogItemId: string, size: 'M' | 'G' | null, onHand: number, reserved: number, minQuantity: number | null): StockRow {
  const available = onHand - reserved
  return {
    id: id(0x300 + n),
    catalogItemId,
    name,
    choices: size === null ? [] : [{ optionId: tamanhoId, choiceId: sizes[size], name: 'Tamanho', label: size }],
    onHand,
    reserved,
    available,
    minQuantity,
    low: minQuantity !== null && available < minQuantity,
    version: 3,
  }
}

/** Mock is what a spec can look at after the screen called the API. */
export interface Mock {
  stock: StockRow[]
  entries: unknown[]
  adjustments: unknown[]
  counts: unknown[]
  restocks: unknown[]
}

const problem = (route: Route, status: number, code: string, title: string) =>
  route.fulfill({ status, contentType: 'application/problem+json', body: JSON.stringify({ type: 'about:blank', title, status, code }) })

const summary = (idValue: string, name: string, sourcingMode: string) => ({
  id: idValue,
  name,
  categoryId: null,
  sourcingMode,
  price: { cents: 5900, currency: 'BRL' },
  readyDays: 5,
  mainSupplierName: 'Couros Paulista',
  published: true,
  archived: false,
  cover: null,
  version: 1,
})

const detail = (idValue: string, name: string, options: unknown[]) => ({
  ...summary(idValue, name, 'stock'),
  description: '',
  productionDays: null,
  mainSupplier: { supplierId: id(0x701), supplierName: 'Couros Paulista', leadDays: 5 },
  backupSupplier: null,
  attributeValueIds: [],
  options,
  photos: [],
})

const movements = [
  { id: id(0x401), kind: 'consumption', quantity: -1, ref: 'P-0231', at: '2026-11-27T15:00:00Z', by: null },
  { id: id(0x402), kind: 'receipt', quantity: 6, ref: 'C-0012', at: '2026-11-26T15:00:00Z', by: { id: ana.id, name: ana.name } },
  { id: id(0x403), kind: 'adjustment', quantity: -2, reason: 'loss', at: '2026-11-25T15:00:00Z', by: { id: ana.id, name: ana.name } },
]

/**
 * mockEstoque answers the API for one signed-in role: the session, the
 * settings with Estoque on, the stock and the catalog it searches. An admin
 * has `inventory:adjust`; a Funcionário only reads.
 */
export async function mockEstoque(page: Page, role: 'admin' | 'staff'): Promise<Mock> {
  const mock: Mock = {
    stock: [
      row(1, 'Camiseta com um nome bem comprido de proposito', camisetaId, 'M', 10, 2, 5),
      row(2, 'Camiseta com um nome bem comprido de proposito', camisetaId, 'G', 3, 1, 4),
      row(3, 'Caneca branca', canecaId, null, 20, 0, null),
    ],
    entries: [],
    adjustments: [],
    counts: [],
    restocks: [],
  }
  const permissions = role === 'admin' ? ['order:read', 'catalog:read', 'inventory:adjust', 'purchase:write', 'settings:read'] : ['order:read', 'settings:read']
  const session = { accessToken: 'e2e-access', tokenType: 'Bearer', expiresIn: 900, user: ana, tenant: store, role, permissions, memberships: [{ tenant: store, role, status: 'active' }] }
  const options = [
    {
      id: tamanhoId,
      name: 'Tamanho',
      required: true,
      splitsStock: true,
      choices: (['P', 'M', 'G'] as const).map((label) => ({ id: sizes[label], label, extraPrice: { cents: 0, currency: 'BRL' }, extraDays: 0 })),
    },
  ]

  await page.route('**/auth/refresh', (route) => route.fulfill({ json: session }))
  await page.route('**/api/v1/admin/**', async (route) => {
    const request = route.request()
    const url = new URL(request.url())
    const path = url.pathname.replace('/api/v1/admin', '')
    const method = request.method()
    const body = request.postData() === null ? {} : (JSON.parse(request.postData() ?? '{}') as Record<string, unknown>)

    if (path === '/settings') {
      return route.fulfill({
        json: {
          stockEnabled: true,
          productionEnabled: false,
          purchaseBeforeDeposit: false,
          depositPercent: 50,
          assemblyDays: 3,
          safetyMarginDays: 2,
          whatsappPhone: null,
          timeZone: 'America/Sao_Paulo',
          currency: 'BRL',
          statusWorkflow: { id: id(1), version: 1, name: 'Encomenda com montagem', statuses: [] },
          version: 1,
        },
      })
    }
    if (path === '/inventory/stock' && method === 'GET') {
      const q = url.searchParams.get('q')?.toLowerCase()
      const low = url.searchParams.get('low') === 'true'
      return route.fulfill({ json: { items: mock.stock.filter((item) => (q === undefined || item.name.toLowerCase().includes(q)) && (!low || item.low)), review: [] } })
    }
    const movementsOf = /^\/inventory\/stock\/([^/]+)\/movements$/.exec(path)
    if (movementsOf !== null) return route.fulfill({ json: { items: movements } })
    if (path === '/inventory/entries') {
      mock.entries.push(body)
      const target = mock.stock.find((item) => item.catalogItemId === body.catalogItemId)
      if (target === undefined) return problem(route, 404, 'not_found', 'Item não encontrado.')
      const quantity = Number(body.quantity)
      Object.assign(target, { onHand: target.onHand + quantity, available: target.available + quantity, version: target.version + 1 })
      return route.fulfill({ status: 201, json: target })
    }
    const adjustment = /^\/inventory\/stock\/([^/]+)\/adjustments$/.exec(path)
    if (adjustment !== null) {
      mock.adjustments.push(body)
      const target = mock.stock.find((item) => item.id === adjustment[1])
      if (target === undefined) return problem(route, 404, 'not_found', 'Item não encontrado.')
      const onHand = Number(body.onHand)
      Object.assign(target, { onHand, available: onHand - target.reserved, version: target.version + 1 })
      return route.fulfill({ json: target })
    }
    if (path === '/inventory/counts') {
      mock.counts.push(body)
      const adjusted: StockRow[] = []
      for (const line of (body.lines ?? []) as { stockItemId: string; counted: number }[]) {
        const target = mock.stock.find((item) => item.id === line.stockItemId)
        if (target === undefined || target.onHand === line.counted) continue
        Object.assign(target, { onHand: line.counted, available: line.counted - target.reserved, version: target.version + 1 })
        adjusted.push(target)
      }
      return route.fulfill({ json: { adjusted } })
    }
    if (path === '/catalog/items') {
      return route.fulfill({ json: { items: [summary(camisetaId, 'Camiseta com um nome bem comprido de proposito', 'stock'), summary(canecaId, 'Caneca branca', 'stock'), summary(id(0x203), 'Banco de couro', 'to_order')] } })
    }
    if (path === `/catalog/items/${camisetaId}`) return route.fulfill({ json: detail(camisetaId, 'Camiseta com um nome bem comprido de proposito', options) })
    if (path === `/catalog/items/${canecaId}`) return route.fulfill({ json: detail(canecaId, 'Caneca branca', []) })
    if (path === '/purchasing/restock-lines') {
      mock.restocks.push(body)
      return route.fulfill({
        status: 201,
        json: { lineId: id(0x501), stockItemId: body.stockItemId, catalogItemId: canecaId, name: 'Caneca branca', quantity: body.quantity, choices: [], supplierId: id(0x701), supplierName: 'Couros Paulista', version: 1 },
      })
    }
    return problem(route, 404, 'not_found', 'Não achei')
  })
  return mock
}
