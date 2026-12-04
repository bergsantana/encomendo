import type { Page, Route } from '@playwright/test'

// The API of Configurações › Anúncios (ADR 0043) for the specs that run against
// `vite preview`, with no backend (anuncios.mock.spec.ts and
// phone-anuncios.mock.spec.ts). The answers are written from
// docs/api/openapi.yaml, tag `ads`. The connection is kept in memory, so a save
// shows on the next read, and every write is recorded for the spec to look at.

const id = (n: number) => `0190f3c4-5e1a-7b2c-8d3e-${String(n).padStart(12, '0')}`
const store = { id: id(0), name: 'Alta RPM', slug: 'altarpm' }
const ana = { id: id(0x9e), name: 'Ana Souza', email: 'ana@altarpm.com.br' }

/** assets is what Meta offers: two Pages, an ad account in reais and one in dollars, and a dataset. */
export const assets = {
  pages: [
    { id: '1001', name: 'Alta RPM Acessórios' },
    { id: '1002', name: 'Alta RPM Oficina' },
  ],
  adAccounts: [
    { id: 'act_55', name: 'Conta Alta RPM', currency: 'BRL' },
    { id: 'act_77', name: 'Conta Internacional', currency: 'USD' },
  ],
  datasets: [{ id: '9001', name: 'Dataset Alta RPM' }],
}

/** Connection is the state the mock holds between calls. */
export type Connection = { state: 'none' | 'choosing' | 'connected' | 'needs_reconnect'; page?: unknown; adAccount?: unknown; dataset?: unknown; connectedAt?: string }

/** Mock is what a spec can look at after the screen called the API. */
export interface Mock {
  /** connects counts "Conectar a Meta" calls; disconnects, "Desconectar". */
  connects: number
  disconnects: number
  /** choices holds the body of every "Salvar" on the pickers. */
  choices: Record<string, unknown>[]
  /** connection is the stored state, which a spec may change to reach another state. */
  connection: Connection
}

/** Options changes what the mock starts with. */
export interface Options {
  connection?: Connection['state']
  /** role signs in as the Dono (the default), the Admin or the Funcionário, who read Anúncios without buttons. */
  role?: 'owner' | 'admin' | 'staff'
  /** metaEnabled false answers 404 to every Meta route, as a server with `META_ENABLED` off does. */
  metaEnabled?: boolean
}

/** authorizeUrl is where "Conectar a Meta" sends the browser; a spec stubs the host. */
export const authorizeUrl = 'https://www.facebook.test/dialog/oauth?state=e2e'

const problem = (route: Route, status: number, code: string, title: string, errors?: { field: string; message: string }[]) =>
  route.fulfill({ status, contentType: 'application/problem+json', body: JSON.stringify({ type: 'about:blank', title, status, code, ...(errors ? { errors } : {}) }) })

const chosen = (): Connection => ({ state: 'connected', page: assets.pages[0], adAccount: assets.adAccounts[0], dataset: assets.datasets[0], connectedAt: '2026-12-04T15:00:00Z' })

/** mockAnuncios answers the API for the signed-in Dono (or the Admin, or the Funcionário): the session, Configurações and the Meta routes. */
export async function mockAnuncios(page: Page, options: Options = {}): Promise<Mock> {
  const role = options.role ?? 'owner'
  const enabled = options.metaEnabled ?? true
  const state = options.connection ?? 'none'
  const mock: Mock = { connects: 0, disconnects: 0, choices: [], connection: state === 'connected' ? chosen() : { state } }
  const permissions = {
    owner: ['order:read', 'settings:read', 'settings:write', 'ads:read', 'ads:connect', 'ads:manage'],
    admin: ['order:read', 'settings:read', 'shipping:fee', 'ads:read', 'ads:manage'],
    staff: ['order:read', 'ads:read'],
  }[role]
  const session = { accessToken: 'e2e-access', tokenType: 'Bearer', expiresIn: 900, user: ana, tenant: store, role, permissions, memberships: [{ tenant: store, role, status: 'active' }] }
  const fee = { postingFee: { basisPoints: 0, fixed: { cents: 0, currency: 'BRL' } }, version: 1 }

  await page.route('**/auth/refresh', (route) => route.fulfill({ json: session }))
  await page.route('**/api/v1/admin/**', async (route) => {
    const request = route.request()
    const path = new URL(request.url()).pathname.replace('/api/v1/admin', '')
    const method = request.method()

    if (path.startsWith('/ads/meta') && !enabled) return problem(route, 404, 'not_found', 'Não encontrado')
    if (path === '/ads/meta/connection' && method === 'GET') return route.fulfill({ json: mock.connection })
    if (path === '/ads/meta/connect') {
      mock.connects += 1
      return route.fulfill({ json: { url: authorizeUrl } })
    }
    if (path === '/ads/meta/assets') return route.fulfill({ json: assets })
    if (path === '/ads/meta/connection' && method === 'PUT') {
      const sent = JSON.parse(request.postData() ?? '{}') as Record<string, unknown>
      mock.choices.push(sent)
      if (sent.adAccountId === 'act_77') return problem(route, 400, 'invalid', 'Dados inválidos', [{ field: 'adAccountId', message: 'A conta de anúncios precisa estar em reais (BRL).' }])
      mock.connection = chosen()
      return route.fulfill({ json: mock.connection })
    }
    if (path === '/ads/meta/connection' && method === 'DELETE') {
      mock.disconnects += 1
      mock.connection = { state: 'none' }
      return route.fulfill({ status: 204 })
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
          whatsappPhone: null,
          timeZone: 'America/Sao_Paulo',
          currency: 'BRL',
          statusWorkflow: { id: id(1), version: 1, name: 'Encomenda com montagem', statuses: [] },
          version: 1,
        },
      })
    }
    if (path === '/store-words') return route.fulfill({ json: { item: 'item', items: 'Itens', assembly: 'Montagem', fits: null, fitsQuestion: null } })
    if (path === '/status-workflows') return route.fulfill({ json: { items: [] } })
    if (path === '/production/stages') return route.fulfill({ json: { stages: [], version: 0 } })
    if (path === '/payments/account') return problem(route, 404, 'not_found', 'Não encontrado')
    if (path === '/shipping/settings') return route.fulfill({ json: { origin: null, declareValue: true, ...fee, rules: [], melhorEnvioEnabled: false, connection: { state: 'none' } } })
    if (path === '/shipping/posting-fee') return route.fulfill({ json: fee })
    return problem(route, 404, 'not_found', 'Não encontrado')
  })
  // Meta's own dialog is not part of the spec: the browser lands on a plain page.
  await page.route('https://www.facebook.test/**', (route) => route.fulfill({ contentType: 'text/html', body: '<!doctype html><title>Meta</title><h1>Meta</h1>' }))

  return mock
}
