import type { Page, Route } from '@playwright/test'

// The API of Interessados (ADR 0043, phase 3) for the specs that run against
// `vite preview`, with no backend (interessados.mock.spec.ts and
// phone-interessados.mock.spec.ts). The answers are written from
// docs/api/openapi.yaml, tag `leads`, plus the pieces of Novo pedido that
// "Criar pedido" needs. The Interessados are kept in memory, so a status change
// shows on the page and an order made with `leadId` turns its Interessado into
// "Virou pedido"; every write is recorded for the spec to look at.

const id = (n: number) => `0190f3c4-5e1a-7b2c-8d3e-${String(n).padStart(12, '0')}`
const brl = (cents: number) => ({ cents, currency: 'BRL' })
const store = { id: id(0), name: 'Alta RPM', slug: 'altarpm' }
const ana = { id: id(0x9e), name: 'Ana Souza', email: 'ana@altarpm.com.br' }
const adId = id(0xa001)
const farolId = id(504)
const farol = { id: farolId, name: 'Farol LED', description: '', categoryId: null, sourcingMode: 'to_order', price: brl(12000), priceOnRequest: false, productionDays: null, readyDays: 10, mainSupplier: null, backupSupplier: null, attributeValueIds: [], options: [], photos: [], published: true, archived: false, version: 1, asksDeposit: true }

/** leadIds are the Interessados the mock starts with. */
export const leadIds = { ana: id(0xb001), bruno: id(0xb002), carla: id(0xb003) }

type Row = {
  id: string
  status: string
  name?: string
  phone?: string
  email?: string
  anonymized: boolean
  source: Record<string, unknown>
  entries: Record<string, unknown>[]
  order?: { orderId: string; orderNumber: string }
  lastActivityAt: string
  createdAt: string
  version: number
}

/** Mock is what a spec can look at after the screen called the API. */
export interface Mock {
  leads: Row[]
  /** creates are the bodies of "Novo interessado". */
  creates: Record<string, unknown>[]
  /** moves are the bodies of every status change. */
  moves: Record<string, unknown>[]
  /** notes are the bodies of every "Adicionar observação". */
  notes: Record<string, unknown>[]
  /** orders are the bodies of every order saved, to see its `leadId`. */
  orders: Record<string, unknown>[]
  /** erased is how many "Apagar dados" the screen asked. */
  erased: number
}

/** Options changes what the mock starts with. */
export interface Options {
  /** role signs in as the Dono (the default), the Admin, the Funcionário or the Visualizador. */
  role?: 'owner' | 'admin' | 'staff' | 'viewer'
}

const permissions = {
  owner: ['order:read', 'order:write', 'order:manage', 'catalog:read', 'settings:read', 'settings:write', 'ads:read', 'ads:manage', 'ads:connect', 'customer:write'],
  admin: ['order:read', 'order:write', 'order:manage', 'catalog:read', 'settings:read', 'ads:read', 'ads:manage', 'customer:write'],
  staff: ['order:read', 'order:write', 'catalog:read', 'settings:read', 'ads:read'],
  viewer: ['order:read', 'ads:read'],
}

const problem = (route: Route, status: number, code: string, title: string, extra: Record<string, unknown> = {}) =>
  route.fulfill({ status, contentType: 'application/problem+json', body: JSON.stringify({ type: 'about:blank', title, status, code, ...extra }) })

const whatsapp = (digits: string) => `https://wa.me/${digits}?text=Ol%C3%A1!%20Aqui%20%C3%A9%20da%20Alta%20RPM.`

function summary(row: Row): Record<string, unknown> {
  const { id: leadId, status, name, phone, source, lastActivityAt, createdAt, version } = row
  return { id: leadId, status, anonymized: row.anonymized, name, phone, ...(phone === undefined ? {} : { whatsappUrl: whatsapp(phone) }), source, lastActivityAt, createdAt, version }
}

function full(row: Row): Record<string, unknown> {
  return {
    ...summary(row),
    email: row.email,
    order: row.order,
    ...(row.anonymized || row.status === 'converted' ? {} : { anonymizesOn: '2027-12-04' }),
    ...(row.anonymized ? { anonymizedAt: '2026-12-10T10:00:00Z' } : {}),
    entries: row.entries,
    entriesTruncated: false,
  }
}

const formEntry = { kind: 'form', at: '2026-12-04T15:00:00Z', ad: { id: adId, name: 'Banco Scrambler' }, answers: [{ key: 'qual_a_sua_moto', label: 'Qual a sua moto?', value: 'Scrambler 400' }], optIn: true }

/** mockInteressados answers the API for the signed-in member: the session, the store's settings, Hoje, Meta, the Interessados and what Novo pedido reads. */
export async function mockInteressados(page: Page, options: Options = {}): Promise<Mock> {
  const role = options.role ?? 'owner'
  const mock: Mock = {
    leads: [
      { id: leadIds.ana, status: 'new', name: 'Ana Souza', phone: '5592991234567', email: 'ana.souza@example.com', anonymized: false, source: { kind: 'meta_form', ad: { id: adId, name: 'Banco Scrambler' } }, entries: [formEntry], lastActivityAt: '2026-12-04T15:00:00Z', createdAt: '2026-12-04T15:00:00Z', version: 1 },
      { id: leadIds.bruno, status: 'talking', name: 'Bruno Lima', phone: '5592988887777', anonymized: false, source: { kind: 'staff' }, entries: [{ kind: 'created', at: '2026-12-02T11:00:00Z', by: ana }], lastActivityAt: '2026-12-02T11:00:00Z', createdAt: '2026-12-02T11:00:00Z', version: 2 },
      { id: leadIds.carla, status: 'lost', name: 'Carla Dias', phone: '5592977776666', anonymized: false, source: { kind: 'meta_form' }, entries: [{ kind: 'form', at: '2026-11-20T11:00:00Z' }], lastActivityAt: '2026-11-20T11:00:00Z', createdAt: '2026-11-20T11:00:00Z', version: 3 },
    ],
    creates: [],
    moves: [],
    notes: [],
    orders: [],
    erased: 0,
  }
  const session = { accessToken: 'e2e-access', tokenType: 'Bearer', expiresIn: 900, user: ana, tenant: store, role, permissions: permissions[role], memberships: [{ tenant: store, role, status: 'active' }] }
  const find = (leadId: string) => mock.leads.find((row) => row.id === leadId)
  const touch = (row: Row) => {
    row.version += 1
    row.lastActivityAt = '2026-12-05T09:00:00Z'
  }

  await page.route('**/auth/refresh', (route) => route.fulfill({ json: session }))
  await page.route('**/api/v1/admin/**', async (route) => {
    const request = route.request()
    const url = new URL(request.url())
    const path = url.pathname.replace('/api/v1/admin', '')
    const method = request.method()
    const search = url.searchParams
    const body = (): Record<string, unknown> => JSON.parse(request.postData() ?? '{}') as Record<string, unknown>

    if (path === '/settings') return route.fulfill({ json: { stockEnabled: false, productionEnabled: false, purchaseBeforeDeposit: false, asksDeposit: true, depositPercent: 50, assemblyDays: 3, safetyMarginDays: 2, whatsappPhone: null, timeZone: 'America/Manaus', currency: 'BRL', statusWorkflow: { id: id(1), version: 1, name: 'Encomenda com montagem', statuses: [] }, version: 1 } })
    if (path === '/store-words') return route.fulfill({ json: { item: 'item', items: 'Itens', assembly: 'Montagem', fits: null, fitsQuestion: null } })
    if (path === '/today') return route.fulfill({ json: { today: '2026-12-04', counts: { active: 0, awaitingDeposit: 0, withAlert: 0, dueIn7Days: 0 }, needsYou: [], upcoming: [], truncated: false } })
    if (path === '/leads/today') return route.fulfill({ json: { newCount: mock.leads.filter((row) => row.status === 'new' && !row.anonymized).length } })
    if (path === '/ads/meta/connection') return route.fulfill({ json: { state: 'connected', page: { id: '1001', name: 'Alta RPM Acessórios' }, adAccount: { id: 'act_55', name: 'Conta Alta RPM', currency: 'BRL' }, dataset: { id: '9001', name: 'Dataset' } } })

    if (path === '/leads' && method === 'GET') {
      const status = search.get('status')
      const q = (search.get('q') ?? '').toLowerCase()
      const items = mock.leads.filter((row) => !row.anonymized && (status === null || row.status === status) && (q === '' || (row.name ?? '').toLowerCase().includes(q) || (row.phone ?? '').includes(q)))
      return route.fulfill({ json: { items: items.map(summary) } })
    }
    if (path === '/leads' && method === 'POST') {
      const sent = body()
      mock.creates.push(sent)
      const digits = `55${String(sent.phone ?? '').replace(/\D/g, '')}`
      const taken = mock.leads.find((row) => row.phone === digits)
      if (taken !== undefined) return problem(route, 409, 'phone_taken', 'Já existe um interessado com este WhatsApp.', { references: [{ id: taken.id, name: taken.name ?? '' }] })
      const row: Row = { id: id(0xb100 + mock.leads.length), status: 'new', name: String(sent.name), phone: digits, anonymized: false, source: { kind: 'staff' }, entries: [{ kind: 'created', at: '2026-12-05T09:00:00Z', by: ana }], lastActivityAt: '2026-12-05T09:00:00Z', createdAt: '2026-12-05T09:00:00Z', version: 1 }
      mock.leads.unshift(row)
      return route.fulfill({ status: 201, json: full(row) })
    }
    const match = /^\/leads\/([^/]+)(?:\/(status|notes|anonymize))?$/.exec(path)
    if (match !== null) {
      const row = find(match[1] ?? '')
      if (row === undefined) return problem(route, 404, 'not_found', 'Não encontrado')
      const action = match[2]
      if (action === undefined && method === 'GET') return route.fulfill({ json: full(row) })
      const sent = body()
      if (row.anonymized) return problem(route, 409, 'lead_anonymized', 'Os dados deste interessado foram apagados.')
      if (action === 'status') {
        mock.moves.push(sent)
        row.entries.unshift({ kind: 'status', at: '2026-12-05T09:00:00Z', by: ana, from: row.status, to: sent.status })
        row.status = String(sent.status)
        touch(row)
      } else if (action === 'notes') {
        mock.notes.push(sent)
        row.entries.unshift({ kind: 'note', at: '2026-12-05T09:00:00Z', by: ana, text: sent.text })
        touch(row)
        return route.fulfill({ status: 201, json: full(row) })
      } else if (action === 'anonymize') {
        mock.erased += 1
        row.anonymized = true
        delete row.name
        delete row.phone
        delete row.email
        row.entries = [{ kind: 'anonymized', at: '2026-12-10T10:00:00Z', by: ana }, ...row.entries.map(({ kind, at, by, ad, from, to, order }) => ({ kind, at, by, ad, from, to, order }))]
        touch(row)
      } else {
        row.name = String(sent.name)
        if (sent.email === null) delete row.email
        else row.email = String(sent.email)
        row.entries.unshift({ kind: 'edited', at: '2026-12-05T09:00:00Z', by: ana })
        touch(row)
      }
      return route.fulfill({ json: full(row) })
    }

    // Novo pedido, as far as "Criar pedido" goes: no customer yet, one item, a fixed quote, and the order made with the leadId.
    if (path === '/customers') return route.fulfill({ json: { items: [] } })
    if (path === '/catalog/items') return route.fulfill({ json: { items: [{ id: farolId, name: farol.name, categoryId: null, sourcingMode: 'to_order', price: brl(12000), priceOnRequest: false, readyDays: 10, mainSupplierName: null, published: true, archived: false, cover: null, version: 1 }] } })
    if (path === `/catalog/items/${farolId}`) return route.fulfill({ json: farol })
    if (path === '/catalog/kits') return route.fulfill({ json: { items: [] } })
    if (path === '/orders/quote') {
      return route.fulfill({
        json: { lines: [], subtotal: brl(12000), freight: brl(0), discount: brl(0), total: brl(12000), refundDue: brl(0), depositPercent: 50, depositDue: brl(6000), noDepositDue: false, assemblyDays: 3, safetyMarginDays: 2, deliveryDate: '2026-12-20', daysAfterDeposit: 8, arrivalLimit: '2026-12-17' },
      })
    }
    if (path === '/orders' && method === 'POST') {
      const sent = body()
      mock.orders.push(sent)
      const row = typeof sent.leadId === 'string' ? find(sent.leadId) : undefined
      if (row !== undefined && row.status !== 'converted') {
        row.order = { orderId: id(201), orderNumber: 'P-0231' }
        row.entries.unshift({ kind: 'status', at: '2026-12-05T09:00:00Z', by: ana, from: row.status, to: 'converted', order: row.order })
        row.status = 'converted'
        touch(row)
      }
      return route.fulfill({ status: 201, json: { order: { id: id(201), number: 'P-0231', status: { key: 'rascunho', label: 'Rascunho', clientLabel: 'Pedido recebido', phase: 'draft' } }, trackingUrl: 'https://altarpm.encomendo.com.br/p/t' } })
    }
    return problem(route, 404, 'not_found', 'Não encontrado')
  })
  return mock
}
