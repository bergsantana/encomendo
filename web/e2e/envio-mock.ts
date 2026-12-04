import type { Locator, Page, Route } from '@playwright/test'

// The API of Configurações › Envio and the "Peso e medidas" of Catálogo for the
// specs that run against `vite preview`, with no backend (envio.mock.spec.ts and
// phone-envio.mock.spec.ts). The answers are written from docs/api/openapi.yaml,
// tag `shipping` and the catalog's `package`. The settings are kept in memory,
// so a save shows on the next read, and every write is recorded for the spec to
// look at. The real server is covered by milestone 11's real-stack flow
// (m11-*.ts, step 11.14).

const id = (n: number) => `0190f3c4-5e1a-7b2c-8d3e-${String(n).padStart(12, '0')}`
const store = { id: id(0), name: 'Alta RPM', slug: 'altarpm' }
const ana = { id: id(0x9e), name: 'Ana Souza', email: 'ana@altarpm.com.br' }
const brl = (cents: number) => ({ cents, currency: 'BRL' })

const origin = {
  name: 'Alta RPM Acessórios',
  document: '52998224725',
  phone: '92991234567',
  email: 'envio@altarpm.com.br',
  postalCode: '69050000',
  street: 'Avenida Djalma Batista',
  number: '1000',
  district: 'Chapada',
  city: 'Manaus',
  state: 'AM',
}

const bancoId = id(0x101)
const couros = { id: id(0xf1), name: 'Couros Paulista', whatsappPhone: '5511999990000', version: 1 }

/** State is what the mock holds between calls. */
interface State {
  origin: typeof origin | null
  declareValue: boolean
  /** postingFee is "Remuneração por postagem" as the API answers it (ADR 0040). */
  postingFee: { basisPoints: number; fixed: { cents: number; currency: string } }
  rules: Record<string, unknown>[]
  version: number
  connection: 'none' | 'connected' | 'needs_reconnect'
  banco: Record<string, unknown>
}

/** Mock is what a spec can look at after the screen called the API. */
export interface Mock {
  /** settings holds the body of every save of "Endereço de envio". */
  settings: Record<string, unknown>[]
  /** postingFees holds the body of every "Salvar remuneração" (ADR 0040). */
  postingFees: Record<string, unknown>[]
  /** rules holds the body of every "Salvar tabela". */
  rules: Record<string, unknown>[]
  /** items holds the body of every save of a catalog item. */
  items: Record<string, unknown>[]
  /** connects counts "Conectar Melhor Envio" calls; disconnects, "Desconectar". */
  connects: number
  disconnects: number
  /** state is the stored settings, which a spec may change to reach another state. */
  state: State
}

/** Options changes what the mock starts with. */
export interface Options {
  connection?: State['connection']
  melhorEnvioEnabled?: boolean
  origin?: boolean
  rules?: Record<string, unknown>[]
  /** role signs in as the Dono (the default) or the Admin, who opens Configurações for "Remuneração por postagem" alone. */
  role?: 'owner' | 'admin'
}

/** rulesOf finds the rule rows of "Tabela de frete" in the Envio section, by position: the fee form's fieldset comes before them. */
export function rulesOf(envio: Locator): Locator {
  return envio.locator('form').filter({ has: envio.page().getByRole('heading', { name: 'Tabela de frete' }) }).locator('fieldset')
}

const problem = (route: Route, status: number, code: string, title: string) =>
  route.fulfill({ status, contentType: 'application/problem+json', body: JSON.stringify({ type: 'about:blank', title, status, code }) })

/** localRule is a saved rule: the store's own delivery by CEP range. */
export const localRule = {
  id: id(0x901),
  label: 'Entrega local',
  region: 'cep_ranges',
  states: [],
  cepRanges: [{ from: '69000000', to: '69099999' }],
  price: brl(1500),
  days: 1,
  freeAbove: brl(30000),
}

/** authorizeHost is where "Conectar Melhor Envio" sends the browser; a spec stubs it. */
export const authorizeUrl = 'https://sandbox.melhorenvio.test/oauth/authorize?state=e2e'

/** mockEnvio answers the API for the signed-in Dono (or the Admin): the session, Configurações, the shipping settings, the fee and a one-item catalog. */
export async function mockEnvio(page: Page, options: Options = {}): Promise<Mock> {
  const state: State = {
    origin: options.origin === true ? origin : null,
    declareValue: true,
    postingFee: { basisPoints: 0, fixed: brl(0) },
    rules: options.rules ?? [],
    version: 1,
    connection: options.connection ?? 'none',
    banco: {
      id: bancoId,
      name: 'Banco de couro Scrambler',
      description: '',
      categoryId: null,
      sourcingMode: 'to_order',
      price: brl(45000),
      priceOnRequest: false,
      productionDays: null,
      readyDays: 15,
      mainSupplier: { supplierId: couros.id, supplierName: couros.name, leadDays: 15 },
      backupSupplier: null,
      attributeValueIds: [],
      options: [],
      photos: [],
      published: true,
      archived: false,
      version: 3,
      asksDeposit: true,
    },
  }
  const mock: Mock = { settings: [], postingFees: [], rules: [], items: [], connects: 0, disconnects: 0, state }
  const enabled = options.melhorEnvioEnabled ?? true
  const role = options.role ?? 'owner'
  const session = {
    accessToken: 'e2e-access',
    tokenType: 'Bearer',
    expiresIn: 900,
    user: ana,
    tenant: store,
    role,
    permissions:
      role === 'owner'
        ? ['order:read', 'settings:read', 'settings:write', 'catalog:read', 'catalog:write', 'shipping:connect', 'shipping:buy', 'shipping:fee']
        : ['order:read', 'settings:read', 'catalog:read', 'catalog:write', 'shipping:buy', 'shipping:fee'],
    memberships: [{ tenant: store, role, status: 'active' }],
  }
  // What the Admin may not read answers 403, as the server would.
  const ownerOnly = ['/status-workflows', '/production/stages', '/payments/account', '/shipping/settings', '/shipping/rules', '/shipping/connection']
  const settings = () => ({ origin: state.origin, declareValue: state.declareValue, postingFee: state.postingFee, rules: state.rules, version: state.version, melhorEnvioEnabled: enabled, connection: { state: state.connection } })

  await page.route('**/auth/refresh', (route) => route.fulfill({ json: session }))
  await page.route('**/api/v1/admin/**', async (route) => {
    const request = route.request()
    const path = new URL(request.url()).pathname.replace('/api/v1/admin', '')
    const method = request.method()
    const body = () => JSON.parse(request.postData() ?? '{}') as Record<string, unknown>

    if (role === 'admin' && ownerOnly.includes(path)) return problem(route, 403, 'forbidden', 'Sem permissão')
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
    if (path === '/shipping/settings' && method === 'GET') return route.fulfill({ json: settings() })
    if (path === '/shipping/settings' && method === 'PUT') {
      const sent = body()
      mock.settings.push(sent)
      state.origin = sent.origin as State['origin']
      state.declareValue = sent.declareValue === true
      state.version += 1
      return route.fulfill({ json: settings() })
    }
    if (path === '/shipping/posting-fee' && method === 'GET') return route.fulfill({ json: { postingFee: state.postingFee, version: state.version } })
    if (path === '/shipping/posting-fee' && method === 'PUT') {
      const sent = body()
      mock.postingFees.push(sent)
      if (sent.version !== state.version) return problem(route, 409, 'version_conflict', 'Conflito de versão')
      const fee = sent.postingFee as { basisPoints: number; fixedCents: number }
      state.postingFee = { basisPoints: fee.basisPoints, fixed: brl(fee.fixedCents) }
      state.version += 1
      return route.fulfill({ json: { postingFee: state.postingFee, version: state.version } })
    }
    if (path === '/shipping/rules' && method === 'PUT') {
      const sent = body()
      mock.rules.push(sent)
      const rules = (sent.rules as Record<string, unknown>[]).map((rule, index) => ({
        id: typeof rule.id === 'string' ? rule.id : id(0x950 + index),
        label: rule.label,
        region: rule.region,
        states: rule.states ?? [],
        cepRanges: rule.cepRanges ?? [],
        price: brl(Number(rule.priceCents)),
        days: rule.days,
        ...(typeof rule.freeAboveCents === 'number' ? { freeAbove: brl(rule.freeAboveCents) } : {}),
      }))
      state.rules = rules
      state.version += 1
      return route.fulfill({ json: settings() })
    }
    if (path === '/shipping/connection') {
      return route.fulfill({ json: { state: state.connection, accountName: 'Ana Souza', accountEmail: 'ana@altarpm.com.br', connectedBy: { id: ana.id, name: ana.name }, connectedAt: '2026-12-01T15:00:00Z', balance: brl(12550) } })
    }
    if (path === '/shipping/melhor-envio/connect') {
      mock.connects += 1
      return route.fulfill({ json: { authorizeUrl } })
    }
    if (path === '/shipping/melhor-envio/connection' && method === 'DELETE') {
      mock.disconnects += 1
      state.connection = 'none'
      return route.fulfill({ status: 204 })
    }
    if (path === '/catalog/categories') return route.fulfill({ json: { items: [] } })
    if (path === '/catalog/attributes') return route.fulfill({ json: { items: [] } })
    if (path === '/suppliers') return route.fulfill({ json: { items: [couros] } })
    if (path === '/catalog/items' && method === 'GET') {
      return route.fulfill({
        json: { items: [{ id: bancoId, name: state.banco.name, categoryId: null, sourcingMode: 'to_order', price: brl(45000), priceOnRequest: false, readyDays: 15, mainSupplierName: couros.name, published: true, archived: false, cover: null, version: 3 }] },
      })
    }
    if (path === `/catalog/items/${bancoId}` && method === 'GET') return route.fulfill({ json: state.banco })
    if (path === `/catalog/items/${bancoId}` && method === 'PUT') {
      const sent = body()
      mock.items.push(sent)
      state.banco = { ...state.banco, ...(sent.package === null ? { package: undefined } : { package: sent.package }), version: 4 }
      return route.fulfill({ json: state.banco })
    }
    return problem(route, 404, 'not_found', 'Não encontrado')
  })
  // Melhor Envio's own page is not part of the spec: the browser lands on a plain page.
  await page.route('https://sandbox.melhorenvio.test/**', (route) => route.fulfill({ contentType: 'text/html', body: '<!doctype html><title>Melhor Envio</title><h1>Melhor Envio</h1>' }))

  return mock
}
