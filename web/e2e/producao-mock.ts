import type { Page, Route } from '@playwright/test'

// The API of Produção for the specs that run against `vite preview`, with no
// backend (producao.mock.spec.ts and phone-producao.mock.spec.ts). The
// answers are written from docs/api/openapi.yaml, tag `production`. A small
// board is kept in memory so a move shows in the next read, and a stale
// `version` is refused as the API refuses it. The real server is covered by
// producao.spec.ts and phone-estoque-producao.spec.ts.

const id = (n: number) => `0190f3c4-5e1a-7b2c-8d3e-${String(n).padStart(12, '0')}`
const store = { id: id(0), name: 'Alta RPM', slug: 'altarpm' }
const ana = { id: id(0x9e), name: 'Ana Souza', email: 'ana@altarpm.com.br' }
const bruno = { id: id(0x9f), name: 'Bruno Lima', email: 'bruno@altarpm.com.br' }

const corte = { id: id(0x101), name: 'Corte' }
const acabamento = { id: id(0x102), name: 'Acabamento' }
const stages = [corte, acabamento]

interface Job {
  orderItemId: string
  orderId: string
  orderNumber: string
  name: string
  quantity: number
  choices: { name: string; label: string }[]
  state: 'queued' | 'in_stage' | 'done'
  stage?: { id: string; name: string }
  assignee: { id: string; name: string } | null
  arrivalLimit: string
  expectedDate: string
  alerts: ('at_risk' | 'late')[]
  version: number
}

function job(n: number, name: string, overrides: Partial<Job> = {}): Job {
  return {
    orderItemId: id(0x200 + n),
    orderId: id(0x300 + n),
    orderNumber: `P-${String(230 + n).padStart(4, '0')}`,
    name,
    quantity: 1,
    choices: [],
    state: 'queued',
    assignee: null,
    arrivalLimit: '2026-12-10',
    expectedDate: '2026-12-08',
    alerts: [],
    version: 0,
    ...overrides,
  }
}

export type Role = 'owner' | 'admin' | 'staff' | 'viewer'

/** Mock is what a spec can look at after the screen called the API. */
export interface Mock {
  jobs: Job[]
  moves: { route: string; id: string; body: Record<string, unknown> }[]
  stageSaves: unknown[]
  settingsSaves: unknown[]
}

const problem = (route: Route, status: number, code: string, title: string) =>
  route.fulfill({ status, contentType: 'application/problem+json', body: JSON.stringify({ type: 'about:blank', title, status, code }) })

const permissionsOf: Record<Role, string[]> = {
  owner: ['order:read', 'catalog:read', 'production:write', 'production:assign', 'members:manage', 'settings:read', 'settings:write'],
  admin: ['order:read', 'catalog:read', 'production:write', 'production:assign', 'members:manage', 'settings:read'],
  staff: ['order:read', 'settings:read', 'production:write'],
  viewer: ['order:read', 'settings:read'],
}

/**
 * mockProducao answers the API for one signed-in role: the session, the
 * settings with Produção on, the board, the weeks, the stages and the team.
 */
export async function mockProducao(page: Page, role: Role, options: { capacity?: number | null } = {}): Promise<Mock> {
  const capacity = options.capacity === undefined ? 40 : options.capacity
  const mock: Mock = {
    jobs: [
      job(1, 'Mesa de jantar com um nome bem comprido de proposito', {
        quantity: 2,
        choices: [
          { name: 'Cor', label: 'Nogueira' },
          { name: 'Tampo', label: 'Vidro temperado' },
        ],
        alerts: ['at_risk'],
      }),
      job(2, 'Cadeira', { state: 'in_stage', stage: corte, assignee: { id: ana.id, name: ana.name }, version: 3 }),
      job(3, 'Estante', { state: 'in_stage', stage: acabamento, alerts: ['late'], version: 2 }),
      job(4, 'Banco', { state: 'done', version: 5 }),
    ],
    moves: [],
    stageSaves: [],
    settingsSaves: [],
  }
  let stageList = { stages, version: 2 }
  const session = { accessToken: 'e2e-access', tokenType: 'Bearer', expiresIn: 900, user: ana, tenant: store, role, permissions: permissionsOf[role], memberships: [{ tenant: store, role, status: 'active' }] }
  const settings = (): Record<string, unknown> => ({
    stockEnabled: false,
    productionEnabled: true,
    weeklyCapacity: capacity,
    purchaseBeforeDeposit: false,
    depositPercent: 50,
    assemblyDays: 3,
    safetyMarginDays: 2,
    whatsappPhone: null,
    timeZone: 'America/Sao_Paulo',
    currency: 'BRL',
    statusWorkflow: { id: id(1), version: 1, name: 'Encomenda com montagem', statuses: [] },
    version: 1,
  })
  const team = [
    { userId: ana.id, name: ana.name, email: ana.email, role: 'owner', joinedAt: '2026-01-01T10:00:00Z' },
    { userId: bruno.id, name: bruno.name, email: bruno.email, role: 'staff', joinedAt: '2026-01-02T10:00:00Z' },
  ]
  const indexOf = (target: Job) => stageList.stages.findIndex((stage) => stage.id === target.stage?.id)

  await page.route('**/auth/refresh', (route) => route.fulfill({ json: session }))
  await page.route('**/api/v1/admin/**', async (route) => {
    const request = route.request()
    const url = new URL(request.url())
    const path = url.pathname.replace('/api/v1/admin', '')
    const method = request.method()
    const body = request.postData() === null ? {} : (JSON.parse(request.postData() ?? '{}') as Record<string, unknown>)

    if (path === '/settings' && method === 'GET') return route.fulfill({ json: settings() })
    if (path === '/settings' && method === 'PUT') {
      mock.settingsSaves.push(body)
      return route.fulfill({ json: { ...settings(), ...body, version: 2 } })
    }
    if (path === '/status-workflows') return route.fulfill({ json: { items: [] } })
    if (path === '/members') return route.fulfill({ json: { items: team } })
    if (path === '/production/stages' && method === 'GET') return route.fulfill({ json: stageList })
    if (path === '/production/stages') {
      mock.stageSaves.push(body)
      const saved = (body.stages as { id?: string; name: string }[]).map((stage, index) => ({ id: stage.id ?? id(0x400 + index), name: stage.name }))
      stageList = { stages: saved, version: stageList.version + 1 }
      return route.fulfill({ json: stageList })
    }
    if (path === '/production/board') {
      const mine = url.searchParams.get('mine') === 'true'
      const own = (each: Job) => !mine || each.assignee?.id === ana.id
      return route.fulfill({
        json: {
          stages: stageList.stages,
          queued: mock.jobs.filter((each) => each.state === 'queued' && own(each)),
          inStage: mock.jobs.filter((each) => each.state === 'in_stage' && own(each)),
          done: mock.jobs.filter((each) => each.state === 'done' && own(each)),
          truncated: false,
        },
      })
    }
    if (path === '/production/weeks') {
      const starts = ['2026-11-30', '2026-12-07', '2026-12-14', '2026-12-21', '2026-12-28', '2027-01-04']
      const ends = ['2026-12-06', '2026-12-13', '2026-12-20', '2026-12-27', '2027-01-03', '2027-01-10']
      return route.fulfill({
        json: {
          capacity,
          weeks: starts.map((start, index) => ({
            start,
            end: ends[index],
            used: index === 0 ? 12 : 0,
            jobs: index === 0 ? [{ orderItemId: mock.jobs[0]?.orderItemId, orderNumber: 'P-0231', name: 'Mesa de jantar com um nome bem comprido de proposito', units: 12 }] : [],
          })),
        },
      })
    }
    const move = /^\/production\/jobs\/([^/]+)\/([a-z-]+)$/.exec(path)
    if (move !== null) {
      const [, itemId = '', action = ''] = move
      mock.moves.push({ route: action, id: itemId, body })
      const target = mock.jobs.find((each) => each.orderItemId === itemId)
      if (target === undefined) return problem(route, 404, 'not_found', 'Trabalho não encontrado.')
      if (body.version !== target.version) return problem(route, 409, 'version_conflict', 'Outra pessoa mexeu neste trabalho.')
      const last = stageList.stages.length - 1
      if (action === 'start') Object.assign(target, { state: 'in_stage', stage: stageList.stages[0] })
      else if (action === 'next-stage') {
        if (indexOf(target) === last) return problem(route, 409, 'last_stage', 'Este trabalho está na última etapa.')
        Object.assign(target, { stage: stageList.stages[indexOf(target) + 1] })
      } else if (action === 'previous-stage') {
        if (indexOf(target) === 0) Object.assign(target, { state: 'queued', stage: undefined })
        else Object.assign(target, { stage: stageList.stages[indexOf(target) - 1] })
      } else if (action === 'finish') {
        if (body.check === 'defective') Object.assign(target, { stage: stageList.stages[0] })
        else Object.assign(target, { state: 'done', stage: undefined })
      } else if (action === 'assignee') {
        const person = team.find((member) => member.userId === body.userId)
        target.assignee = person === undefined ? null : { id: person.userId, name: person.name }
      } else if (action === 'take') {
        if (target.assignee !== null) return problem(route, 409, 'already_assigned', 'Este trabalho já tem responsável.')
        target.assignee = { id: ana.id, name: ana.name }
      } else if (action === 'drop') {
        target.assignee = null
      }
      target.version += 1
      // A move answers where the job is and who has it; the card is the board's.
      return route.fulfill({ json: { orderItemId: target.orderItemId, orderId: target.orderId, state: target.state, ...(target.stage === undefined ? {} : { stage: target.stage }), assignee: target.assignee, version: target.version } })
    }
    return problem(route, 404, 'not_found', 'Não achei')
  })
  return mock
}
