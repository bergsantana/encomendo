import type { Page, Route } from '@playwright/test'

// The API of Atividade and Minha conta for the specs that run against `vite
// preview`, with no backend (atividade.mock.spec.ts and
// phone-atividade.mock.spec.ts). The answers are written from
// docs/api/openapi.yaml, tags `audit` and `members`. The log is kept in
// memory and filtered by area and kind of actor the way the server does, so a
// filter shows in the list. The real server is covered by the real-stack
// specs of milestone 8.

const id = (n: number) => `0190f3c4-5e1a-7b2c-8d3e-${String(n).padStart(12, '0')}`
const store = { id: id(0), name: 'Alta RPM', slug: 'altarpm' }
const ana = { id: id(0x9e), name: 'Ana Souza', email: 'ana@altarpm.com.br' }
const bruno = { userId: id(0xbe), name: 'Bruno Lima', email: 'bruno@example.com', role: 'admin', joinedAt: '2026-11-20T12:00:00Z' }

const genericWords = { item: 'item', items: 'Itens', assembly: 'Montagem', fits: null, fitsQuestion: null }

interface Entry {
  id: string
  at: string
  actor: { kind: string; userId?: string; name?: string }
  action: string
  area: string
  subject: { kind: string; id?: string; label?: string }
  changes: Record<string, unknown>[]
}

const member = { kind: 'member', userId: ana.id, name: ana.name }

/**
 * entries is the store's log, newest first, as of 2026-11-29 15:00 in São Paulo (specs fix the browser's clock
 * there with `fixClock`): today, yesterday and two older days, from four kinds of actor.
 */
function entries(): Entry[] {
  return [
    {
      id: 'e1',
      at: '2026-11-29T17:32:00Z',
      actor: member,
      action: 'changed',
      area: 'pedidos',
      subject: { kind: 'order', id: id(0x701), label: 'P-0231' },
      changes: [
        { row: 'update', field: 'status', label: 'Situação', kind: 'text', from: 'A comprar', to: 'Comprado' },
        { row: 'update', part: 'Pagamento de R$ 300,00 (Pix)', field: 'voided', label: 'Anulado', kind: 'bool', from: false, to: true },
      ],
    },
    {
      id: 'e2',
      at: '2026-11-29T17:00:00Z',
      actor: { kind: 'system' },
      action: 'changed',
      area: 'pedidos',
      subject: { kind: 'order', id: id(0x702), label: 'P-0232' },
      changes: [{ row: 'update', field: 'status', label: 'Situação', kind: 'text', from: 'Aguardando o sinal', to: 'Confirmado' }],
    },
    {
      id: 'e3',
      at: '2026-11-28T20:00:00Z',
      actor: member,
      action: 'created',
      area: 'catalogo',
      subject: { kind: 'item', id: id(0x501), label: 'Guidão baixo com um nome bem comprido que precisa quebrar a linha no celular' },
      changes: [
        { row: 'insert', field: 'name', label: 'Nome', kind: 'text', to: 'Guidão baixo' },
        { row: 'insert', field: 'price', label: 'Preço', kind: 'money', to: 30000, currency: 'BRL' },
        { row: 'insert', field: 'note', label: 'Observação', kind: 'text', to: null },
      ],
    },
    {
      id: 'e4',
      at: '2026-11-03T15:00:00Z',
      actor: { kind: 'store' },
      action: 'created',
      area: 'pedidos',
      subject: { kind: 'order', id: id(0x703), label: 'P-0200' },
      changes: [{ row: 'insert', field: 'delivery', label: 'Entrega prevista', kind: 'date', to: '2026-12-02' }],
    },
    {
      id: 'e5',
      at: '2026-11-02T15:00:00Z',
      actor: member,
      action: 'changed',
      area: 'configuracoes',
      subject: { kind: 'settings' },
      changes: [{ row: 'update', field: 'assembly_days', label: 'Dias de {Montagem}', kind: 'number', from: 3, to: 5 }],
    },
  ]
}

/** fixClock puts the browser's clock at 15:00 on 2026-11-29 in São Paulo, so "Hoje" and "Ontem" name the same days on every run. */
export async function fixClock(page: Page): Promise<void> {
  await page.clock.setFixedTime(new Date('2026-11-29T18:00:00Z'))
}

/** Mock is what a spec can look at after the screen called the API. */
export interface Mock {
  /** audit holds the query of every read of the log. */
  audit: URLSearchParams[]
  /** notices holds the body of every change of the e-mail notice switch. */
  notices: { storeOrders: boolean; version: number }[]
}

/** Options changes what the mock answers, to reach the other states. */
export interface Options {
  /** permissions the signed-in member holds; with none of `audit:read` the screen is hidden. */
  permissions?: string[]
  role?: string
  /** pageSize splits the log into pages of this size, to reach "Carregar mais". */
  pageSize?: number
  /** noticeFails makes the switch's save answer 503. */
  noticeFails?: boolean
  /** noticeConflicts makes the switch's save answer 409 `version_conflict`. */
  noticeConflicts?: boolean
}

const problem = (route: Route, status: number, code: string, title: string) =>
  route.fulfill({ status, contentType: 'application/problem+json', body: JSON.stringify({ type: 'about:blank', title, status, code }) })

/** mockActivity answers the API for one signed-in member: the session, the log, the team and the membership. */
export async function mockActivity(page: Page, options: Options = {}): Promise<Mock> {
  const mock: Mock = { audit: [], notices: [] }
  const permissions = options.permissions ?? ['order:read', 'members:manage', 'audit:read', 'settings:read']
  const membership = { storeId: store.id, storeName: store.name, role: options.role ?? 'owner', notifyStoreOrders: true, version: 1 }
  const session = {
    accessToken: 'e2e-access',
    tokenType: 'Bearer',
    expiresIn: 900,
    user: ana,
    tenant: store,
    role: options.role ?? 'owner',
    permissions,
    memberships: [{ tenant: store, role: options.role ?? 'owner', status: 'active' }],
  }

  await page.route('**/auth/refresh', (route) => route.fulfill({ json: session }))
  await page.route('**/api/v1/admin/**', async (route) => {
    const request = route.request()
    const url = new URL(request.url())
    const path = url.pathname.replace('/api/v1/admin', '')
    const method = request.method()

    if (path === '/settings') {
      return route.fulfill({
        json: {
          stockEnabled: false,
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
    if (path === '/store-words') return route.fulfill({ json: genericWords })
    if (path === '/members') return route.fulfill({ json: { items: [{ ...bruno, userId: ana.id, name: ana.name, role: 'owner' }, bruno] } })
    if (path === '/membership' && method === 'GET') return route.fulfill({ json: membership })
    if (path === '/membership/notifications') {
      const body = JSON.parse(request.postData() ?? '{}') as { storeOrders: boolean; version: number }
      mock.notices.push(body)
      if (options.noticeFails) return problem(route, 503, 'unavailable', 'Fora do ar')
      if (options.noticeConflicts) return problem(route, 409, 'version_conflict', 'Conflito')
      membership.notifyStoreOrders = body.storeOrders
      membership.version += 1
      return route.fulfill({ json: membership })
    }
    if (path === '/audit') {
      mock.audit.push(url.searchParams)
      const area = url.searchParams.get('area')
      const kind = url.searchParams.get('actorKind')
      const memberId = url.searchParams.get('memberId')
      const matching = entries().filter(
        (entry) => (area === null || entry.area === area) && (kind === null || entry.actor.kind === kind) && (memberId === null || entry.actor.userId === memberId),
      )
      const size = options.pageSize ?? 50
      const start = Number(url.searchParams.get('cursor') ?? 0)
      const items = matching.slice(start, start + size)
      const more = start + size < matching.length
      return route.fulfill({ json: more ? { items, nextCursor: String(start + size) } : { items } })
    }
    return problem(route, 404, 'not_found', 'Não encontrado')
  })

  return mock
}
