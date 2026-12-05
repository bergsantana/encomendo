import type { Page, Route } from '@playwright/test'

// The API of Campanhas de WhatsApp (ADR 0043, phase 5) for the specs that run
// against `vite preview`, with no backend (campanhas.mock.spec.ts and
// phone-campanhas.mock.spec.ts). The answers are written from
// docs/api/openapi.yaml, tag `campaigns`. The account, the templates and the
// campaigns are kept in memory, so a template made shows in the list, Meta's
// review is a call of the spec (`approve`), a send fixes the people and a
// cancel leaves the rest "Não enviadas". Meta's own SDK is faked as well: the
// script comes from the mock, and `FB.login` answers the way the spec says. Every
// write is recorded for the spec to look at.

const id = (n: number) => `0190f3c4-5e1a-7b2c-8d3e-${String(n).padStart(12, '0')}`
const store = { id: id(0), name: 'Alta RPM', slug: 'altarpm' }
const ana = { id: id(0x9e), name: 'Ana Souza', email: 'ana@altarpm.com.br' }
const money = (cents: number) => ({ cents, currency: 'BRL' })
const kitId = id(201)

type Row = Record<string, unknown> & { id: string }

/** Mock is what a spec can look at, and change, after the screen called the API. */
export interface Mock {
  /** account is the store's WhatsApp account; `connected` once the popup finished. */
  account: Record<string, unknown>
  templates: Row[]
  campaigns: Row[]
  /** creates are the bodies and keys of every "Enviar para análise". */
  templateCreates: { key: string | null; body: Record<string, unknown> }[]
  /** signups counts "Conectar o WhatsApp" calls; completes are what the popup answered. */
  signups: number
  completes: Record<string, unknown>[]
  /** sends are the bodies and keys of every "Enviar campanha". */
  sends: { key: string | null; body: Record<string, unknown> }[]
  cancels: number
  disconnects: number
  /** people is how many people the audience reaches now; a spec changes it to make `audience_changed`. */
  people: number
  /** news is the aceite de novidades of the one customer the mock has; `newsWrites` are the bodies of every change. */
  news: { subscribed: boolean; history: Record<string, unknown>[] }
  newsWrites: Record<string, unknown>[]
  /** approve is Meta's review: every template in review becomes `approved`. */
  approve: () => void
}

/** Options changes what the mock starts with. */
export interface Options {
  /** role signs in as the Dono (the default), the Admin or the Funcionário, who read without buttons. */
  role?: 'owner' | 'admin' | 'staff'
  /** connected starts with the WhatsApp already connected. */
  connected?: boolean
  /** off makes the server answer 404 to every campaigns route: WhatsApp campaigns are off. */
  off?: boolean
}

const permissions = {
  owner: ['order:read', 'order:write', 'customer:write', 'settings:read', 'settings:write', 'catalog:read', 'portal:write', 'ads:read', 'ads:manage', 'ads:connect'],
  admin: ['order:read', 'order:write', 'customer:write', 'settings:read', 'catalog:read', 'portal:write', 'ads:read', 'ads:manage'],
  staff: ['order:read', 'catalog:read', 'ads:read'],
}

const problem = (route: Route, status: number, code: string, title: string, extra: Record<string, unknown> = {}) =>
  route.fulfill({ status, contentType: 'application/problem+json', body: JSON.stringify({ type: 'about:blank', title, status, code, ...extra }) })

const notConnected = { state: 'none', costPerMessage: money(32) }
const connectedAccount = {
  state: 'connected',
  phone: '5592991234567',
  displayName: 'Alta RPM',
  nameStatus: 'approved',
  quality: 'high',
  messagingLimit: 250,
  billingReady: true,
  coexistence: true,
  costPerMessage: money(32),
  connectedAt: '2026-12-04T12:00:00Z',
  checkedAt: '2026-12-04T15:00:00Z',
}

function previewOf(people: number): Record<string, unknown> {
  return {
    inAudience: people + 1,
    skippedRecent: 1,
    skippedNoName: 0,
    recipients: people,
    costPerMessage: money(32),
    estimatedCost: money(32 * people),
    messagingLimit: 250,
    sendingDays: 1,
  }
}

function templateRef(row: Row): Record<string, unknown> {
  return { id: row.id, name: row.name, status: row.status, preview: row.preview }
}

/**
 * facebookScript is Meta's SDK as the page loads it from connect.facebook.net.
 * What `FB.login` does is the spec's: `window.__facebook` is `finish` (Meta's
 * message, then the code), `cancel`, `blocked` (an answer at once with nothing) or
 * `foreign` (the message from another origin, which the page must not believe).
 */
const facebookScript = `
window.FB = {
  init: function (options) { window.__facebookInit = options },
  login: function (callback, options) {
    window.__facebookLogin = options
    var mode = window.__facebook || 'finish'
    var say = function (origin, data) { window.dispatchEvent(new MessageEvent('message', { origin: origin, data: JSON.stringify(data) })) }
    if (mode === 'blocked') return callback({ authResponse: null })
    setTimeout(function () {
      if (mode === 'cancel') return say('https://www.facebook.com', { type: 'WA_EMBEDDED_SIGNUP', event: 'CANCEL', data: { current_step: 'Phone' } })
      var origin = mode === 'foreign' ? 'https://evil.example' : 'https://www.facebook.com'
      say(origin, { type: 'WA_EMBEDDED_SIGNUP', event: 'FINISH', data: { waba_id: 'waba-1', phone_number_id: 'phone-1' } })
      callback({ authResponse: { code: 'code-1' } })
    }, 200)
  }
}
`

/** mockCampanhas answers the API for the signed-in Dono (or the Admin, or the Funcionário): the session, the store's settings, Meta, the WhatsApp account, the templates and the campaigns. */
export async function mockCampanhas(page: Page, options: Options = {}): Promise<Mock> {
  const role = options.role ?? 'owner'
  const mock: Mock = {
    account: options.connected === false ? { ...notConnected } : { ...connectedAccount },
    templates: [
      { id: id(0xd001), name: 'Kits de verão', status: 'approved', body: 'Oi, {{1}}! Chegaram os kits de verão.', preview: 'Oi, Maria! Chegaram os kits de verão.', footer: 'Para não receber mais, responda Parar.', usesName: true, otherAccount: false, createdBy: ana, createdAt: '2026-12-03T12:00:00Z', updatedAt: '2026-12-03T15:00:00Z', metaName: 'kits_de_verao_d001' },
    ],
    campaigns: [],
    templateCreates: [],
    signups: 0,
    completes: [],
    sends: [],
    cancels: 0,
    disconnects: 0,
    people: 11,
    news: { subscribed: true, history: [{ source: 'finalizar', givenAt: '2026-12-01T12:00:00Z', order: { orderId: id(0xf001), orderNumber: 'P-0231' } }] },
    newsWrites: [],
    approve: () => {
      for (const row of mock.templates) if (row.status === 'pending') row.status = 'approved'
    },
  }
  const session = { accessToken: 'e2e-access', tokenType: 'Bearer', expiresIn: 900, user: ana, tenant: store, role, permissions: permissions[role], memberships: [{ tenant: store, role, status: 'active' }] }
  let version = 1

  await page.addInitScript(() => {
    ;(window as unknown as { __facebook?: string }).__facebook ??= 'finish'
  })
  await page.route('https://connect.facebook.net/**', (route) => route.fulfill({ status: 200, contentType: 'application/javascript', body: facebookScript }))
  await page.route('**/auth/refresh', (route) => route.fulfill({ json: session }))
  await page.route('**/api/v1/admin/**', async (route) => {
    const request = route.request()
    const path = new URL(request.url()).pathname.replace('/api/v1/admin', '')
    const method = request.method()
    const body = (): Record<string, unknown> => (request.postData() === null ? {} : (JSON.parse(request.postData() ?? '{}') as Record<string, unknown>))

    if (path === '/settings') {
      return route.fulfill({
        json: { stockEnabled: false, productionEnabled: false, purchaseBeforeDeposit: false, asksDeposit: true, depositPercent: 50, assemblyDays: 3, safetyMarginDays: 2, whatsappPhone: null, timeZone: 'America/Manaus', currency: 'BRL', statusWorkflow: { id: id(1), version: 1, name: 'Encomenda com montagem', statuses: [] }, version: 1 },
      })
    }
    if (path === '/store-words') return route.fulfill({ json: { item: 'item', items: 'Itens', assembly: 'Montagem', fits: null, fitsQuestion: null } })
    if (path === '/today') return route.fulfill({ json: { today: '2026-12-04', counts: { active: 0, awaitingDeposit: 0, withAlert: 0, dueIn7Days: 0 }, needsYou: [], upcoming: [], truncated: false } })
    if (path === '/status-workflows') return route.fulfill({ json: { items: [] } })
    if (path === '/production/stages') return route.fulfill({ json: { stages: [], version: 0 } })
    if (path === '/shipping/settings') return route.fulfill({ json: { origin: null, declareValue: true, postingFee: { basisPoints: 0, fixed: money(0) }, rules: [], version: 1, melhorEnvioEnabled: false, connection: { state: 'none' } } })
    if (path === '/shipping/posting-fee') return route.fulfill({ json: { postingFee: { basisPoints: 0, fixed: money(0) }, version: 1 } })
    if (path === '/ads/meta/connection') return route.fulfill({ json: { state: 'connected', page: { id: '1001', name: 'Alta RPM Acessórios' }, adAccount: { id: 'act_55', name: 'Conta Alta RPM', currency: 'BRL' }, dataset: { id: '9001', name: 'Dataset' } } })
    if (path === '/ads/settings') return route.fulfill({ json: { privacyPageUrl: 'https://altarpm.encomendo.com.br/privacidade', formPrivacyUrl: 'https://altarpm.encomendo.com.br/privacidade', privacyPageNeedsWhatsapp: false, version: 0 } })
    if (path === '/ads' && method === 'GET') return route.fulfill({ json: { items: [] } })
    if (path === '/catalog/kits' && method === 'GET') {
      return route.fulfill({ json: { items: [{ id: kitId, name: 'Kit Verão', itemCount: 3, price: money(90000), priceOnRequest: false, singleItemsTotal: money(100000), totalDays: 15, published: true, archived: false, cover: null, version: 1 }] } })
    }

    const customer = { id: id(301), name: 'Ana Souza', phone: '5592991234567', email: null, notes: '', addresses: [], version: 1 }
    if (path === '/customers' && method === 'GET') return route.fulfill({ json: { items: [{ id: customer.id, name: customer.name, phone: customer.phone, orders: 1, lastOrderAt: '2026-12-01T12:00:00Z' }] } })
    if (path === `/customers/${customer.id}` && method === 'GET') return route.fulfill({ json: customer })
    if (path === '/orders' && method === 'GET') return route.fulfill({ json: { items: [] } })
    if (path === `/customers/${customer.id}/whatsapp-news`) {
      if (options.off === true) return problem(route, 404, 'not_found', 'Não encontrado')
      if (method === 'PUT') {
        const asked = body()
        mock.newsWrites.push(asked)
        mock.news = asked.subscribed === true ? { subscribed: true, history: [{ source: 'staff', givenAt: '2026-12-04T15:00:00Z', givenBy: ana }, ...mock.news.history] } : { subscribed: false, history: [{ ...mock.news.history[0], closedAt: '2026-12-04T15:00:00Z', closeSource: 'staff', closedBy: ana }] }
      }
      return route.fulfill({ json: mock.news })
    }

    const campaigns = path.startsWith('/campaigns') || path.startsWith('/message-templates')
    if (campaigns && options.off === true) return problem(route, 404, 'not_found', 'Não encontrado')

    if (path === '/campaigns/whatsapp/account' && method === 'GET') return route.fulfill({ json: mock.account })
    if (path === '/campaigns/whatsapp/signup') {
      mock.signups += 1
      return route.fulfill({ json: { appId: 'app-1', configId: 'cfg-1', apiVersion: 'v27.0', state: 'state-1', sessionInfoVersion: '3' } })
    }
    if (path === '/campaigns/whatsapp/account' && method === 'POST') {
      mock.completes.push(body())
      mock.account = { ...connectedAccount }
      return route.fulfill({ json: mock.account })
    }
    if (path === '/campaigns/whatsapp/account' && method === 'DELETE') {
      mock.disconnects += 1
      mock.account = { ...notConnected }
      return route.fulfill({ status: 204 })
    }

    if (path === '/message-templates' && method === 'GET') return route.fulfill({ json: { items: mock.templates } })
    if (path === '/message-templates' && method === 'POST') {
      const made = body()
      mock.templateCreates.push({ key: request.headers()['idempotency-key'] ?? null, body: made })
      const text = String(made.body)
      const row: Row = { id: id(0xd100 + mock.templates.length), name: made.name, status: 'pending', body: text, preview: text.replaceAll('{{1}}', 'Maria'), footer: 'Para não receber mais, responda Parar.', usesName: text.includes('{{1}}'), otherAccount: false, createdBy: ana, createdAt: '2026-12-04T15:00:00Z', updatedAt: '2026-12-04T15:00:00Z', metaName: 'novo_modelo', ...(made.button === undefined ? {} : { button: { ...(made.button as object), url: 'https://altarpm.encomendo.com.br/' } }) }
      mock.templates.unshift(row)
      return route.fulfill({ status: 201, json: row })
    }

    if (path === '/campaigns' && method === 'GET') return route.fulfill({ json: { items: mock.campaigns.map((row) => ({ ...row, preview: undefined })) } })
    if (path === '/campaigns/audience') return route.fulfill({ json: previewOf(mock.people) })
    if (path === '/campaigns' && method === 'POST') {
      const made = body()
      const template = mock.templates.find((row) => row.id === made.templateId)
      const row: Row = { id: id(0xe001 + mock.campaigns.length), name: made.name, status: 'draft', template: template === undefined ? undefined : templateRef(template), audience: made.audience, preview: previewOf(mock.people), createdBy: ana, createdAt: '2026-12-04T15:00:00Z', version: version++ }
      mock.campaigns.unshift(row)
      return route.fulfill({ status: 201, json: row })
    }

    const match = /^\/campaigns\/([^/]+)(?:\/(send|cancel))?$/.exec(path)
    if (match !== null) {
      const row = mock.campaigns.find((one) => one.id === match[1])
      if (row === undefined) return problem(route, 404, 'not_found', 'Não encontrado')
      if (match[2] === undefined && method === 'GET') return route.fulfill({ json: row.status === 'draft' ? { ...row, preview: previewOf(mock.people) } : row })
      if (match[2] === undefined && method === 'PUT') {
        const made = body()
        const picked = mock.templates.find((one) => one.id === made.templateId)
        Object.assign(row, { name: made.name, template: picked === undefined ? row.template : templateRef(picked), audience: made.audience, version: version++ })
        return route.fulfill({ json: row })
      }
      if (match[2] === 'send') {
        const sent = body()
        mock.sends.push({ key: request.headers()['idempotency-key'] ?? null, body: sent })
        if (sent.expectedRecipients !== mock.people) return problem(route, 409, 'audience_changed', 'O número de pessoas mudou.', { audiencePreview: previewOf(mock.people) })
        const results = { recipients: mock.people, skippedRecent: 1, skippedNoName: 0, waiting: mock.people - 4, sent: 4, delivered: 3, read: 2, failed: 0, notSent: 0, stops: 0, costPerMessage: money(32), estimatedCost: money(96), failures: { notOnWhatsapp: 0, stoppedOffers: 0, metaLimit: 0, other: 0 }, updatedAt: '2026-12-04T15:30:00Z' }
        Object.assign(row, { status: 'sending', sentSoFar: 4, nextSendAt: '2026-12-05T13:00:00Z', waitReason: 'window', preview: undefined, results, startedAt: '2026-12-04T15:00:00Z', startedBy: ana, version: version++ })
        return route.fulfill({ json: row })
      }
      if (match[2] === 'cancel') {
        mock.cancels += 1
        const before = row.results as Record<string, number>
        Object.assign(row, { status: 'cancelled', cancelReason: 'staff', cancelledBy: ana, finishedAt: '2026-12-04T16:00:00Z', results: { ...before, notSent: before.waiting, waiting: 0 }, version: version++ })
        return route.fulfill({ json: row })
      }
    }
    return problem(route, 404, 'not_found', 'Não encontrado')
  })
  return mock
}
