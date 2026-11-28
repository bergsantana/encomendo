import type { Member, ProductionBoard, ProductionJob, ProductionJobState, ProductionStage, ProductionWeeks } from '@encomendo/api'
import { http, HttpResponse } from 'msw'

import { problem, settings } from '../catalogo/testkit'

/**
 * Fixtures and MSW handlers for Produção, written from the contract
 * (docs/api/openapi.yaml, tag `production`): the answers are what the API
 * will send, and the handlers keep a small board in memory so a move shows in
 * the next read, as it will on the real server (a stale `version` is
 * `409 version_conflict`, a move out of place is the code the contract
 * names). A test overrides one answer by putting its own handler first.
 */

const id = (n: number) => `0190f3c4-5e1a-7b2c-8d3e-${String(n).padStart(12, '0')}`

/** meId is the signed-in person of `authSession` in testing/fixtures.ts. */
export const meId = '0190f3c4-5e1a-7b2c-8d3e-4f5a6b7c8d9e'

export const corte: ProductionStage = { id: id(9001), name: 'Corte' }
export const acabamento: ProductionStage = { id: id(9002), name: 'Acabamento' }
export const stages: ProductionStage[] = [corte, acabamento]

/** job is one card of the board; the dates are written out, as the API sends them. */
export function job(overrides: Partial<ProductionJob> & Pick<ProductionJob, 'orderItemId' | 'name'>): ProductionJob {
  return {
    orderId: id(8001),
    orderNumber: 'P-0231',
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

export const mesa = job({
  orderItemId: id(7001),
  name: 'Mesa de jantar',
  quantity: 2,
  choices: [
    { name: 'Cor', label: 'Nogueira' },
    { name: 'Tampo', label: 'Vidro' },
  ],
  alerts: ['at_risk'],
})
export const cadeira = job({
  orderItemId: id(7002),
  orderId: id(8002),
  orderNumber: 'P-0232',
  name: 'Cadeira',
  state: 'in_stage',
  stage: corte,
  assignee: { id: meId, name: 'Ana Souza' },
  version: 3,
})
export const estante = job({
  orderItemId: id(7003),
  orderId: id(8003),
  orderNumber: 'P-0233',
  name: 'Estante',
  state: 'in_stage',
  stage: acabamento,
  alerts: ['late'],
  version: 2,
})
export const banco = job({ orderItemId: id(7004), orderId: id(8004), orderNumber: 'P-0234', name: 'Banco', state: 'done', version: 5 })

/** stateOf is what a move answers: where the job is and who has it, without the card (ADR 0032). */
export function stateOf(each: ProductionJob): ProductionJobState {
  return { orderItemId: each.orderItemId, orderId: each.orderId, state: each.state, ...(each.stage === undefined ? {} : { stage: each.stage }), assignee: each.assignee ?? null, version: each.version }
}

export const team: Member[] = [
  { userId: meId, name: 'Ana Souza', email: 'ana@altarpm.com.br', role: 'owner', joinedAt: '2026-01-01T10:00:00Z' },
  { userId: id(6002), name: 'Bruno Lima', email: 'bruno@altarpm.com.br', role: 'staff', joinedAt: '2026-01-02T10:00:00Z' },
  { userId: id(6003), name: 'Carla Dias', email: 'carla@altarpm.com.br', role: 'viewer', joinedAt: '2026-01-03T10:00:00Z' },
  { userId: id(6004), name: 'Dora Reis', email: 'dora@altarpm.com.br', role: 'admin', joinedAt: '2026-01-04T10:00:00Z' },
]

/** weeksOf is six weeks from Monday 2026-11-30, the first with the given jobs. */
export function weeksOf(capacity: number | null): ProductionWeeks {
  const starts = ['2026-11-30', '2026-12-07', '2026-12-14', '2026-12-21', '2026-12-28', '2027-01-04']
  const ends = ['2026-12-06', '2026-12-13', '2026-12-20', '2026-12-27', '2027-01-03', '2027-01-10']
  return {
    capacity,
    weeks: starts.map((start, index) => ({
      start,
      end: ends[index] ?? start,
      used: index === 0 ? 12 : index === 1 ? 4 : 0,
      jobs:
        index === 0
          ? [
              { orderItemId: mesa.orderItemId, orderNumber: 'P-0231', name: 'Mesa de jantar', units: 8 },
              { orderItemId: cadeira.orderItemId, orderNumber: 'P-0232', name: 'Cadeira', units: 4 },
            ]
          : index === 1
            ? [{ orderItemId: estante.orderItemId, orderNumber: 'P-0233', name: 'Estante', units: 4 }]
            : [],
    })),
  }
}

/** Seen is what a test can look at after the screen called the API. */
export interface Seen {
  boards: URLSearchParams[]
  /** moves are the writes, in order: the route's name, the order item and the body. */
  moves: { route: string; id: string; body: Record<string, unknown> }[]
  weeks: number
}

/** Backend says what the handlers serve; `jobs` are changed in place by the writes. */
export interface Backend {
  jobs?: ProductionJob[]
  stages?: ProductionStage[]
  productionEnabled?: boolean
  capacity?: number | null
  members?: Member[]
}

/** serve answers the reads and writes of Produção from a small board kept in memory. */
export function serve(backend: Backend = {}) {
  const jobs = backend.jobs ?? [mesa, cadeira, estante, banco].map((each) => ({ ...each }))
  const columns = backend.stages ?? stages
  const seen: Seen = { boards: [], moves: [], weeks: 0 }
  const find = (orderItemId: unknown): ProductionJob | undefined => jobs.find((each) => each.orderItemId === orderItemId)
  const stageIndex = (each: ProductionJob): number => columns.findIndex((stage) => stage.id === each.stage?.id)

  /** act runs one move: it checks the version, records the call and applies the change; `change` may answer a refusal. */
  function act(route: string, change: (target: ProductionJob, body: Record<string, unknown>) => Response | null) {
    return http.all(`*/api/v1/admin/production/jobs/:id/${route}`, async ({ request, params }) => {
      const body = (await request.json()) as Record<string, unknown>
      seen.moves.push({ route, id: String(params.id), body })
      const target = find(params.id)
      if (target === undefined) return problem(404, 'not_found', 'Trabalho não encontrado.')
      if (body.version !== target.version) return problem(409, 'version_conflict', 'Outra pessoa mexeu neste trabalho.')
      const refusal = change(target, body)
      if (refusal !== null) return refusal
      target.version += 1
      return HttpResponse.json(stateOf(target))
    })
  }

  const handlers = [
    http.get('*/api/v1/admin/settings', () => HttpResponse.json(settings({ productionEnabled: backend.productionEnabled ?? true, weeklyCapacity: backend.capacity ?? null }))),
    http.get('*/api/v1/admin/production/board', ({ request }) => {
      const query = new URL(request.url).searchParams
      seen.boards.push(query)
      const own = (each: ProductionJob) => query.get('mine') !== 'true' || each.assignee?.id === meId
      const board: ProductionBoard = {
        stages: columns,
        queued: jobs.filter((each) => each.state === 'queued' && own(each)),
        inStage: jobs.filter((each) => each.state === 'in_stage' && own(each)),
        done: jobs.filter((each) => each.state === 'done' && own(each)),
        truncated: false,
      }
      return HttpResponse.json(board)
    }),
    http.get('*/api/v1/admin/production/weeks', () => {
      seen.weeks += 1
      return HttpResponse.json(weeksOf(backend.capacity === undefined ? 40 : backend.capacity))
    }),
    act('start', (target) => {
      if (target.state !== 'queued') return problem(409, 'invalid_item_move', 'Este trabalho não está na fila.')
      Object.assign(target, { state: 'in_stage', stage: columns[0] })
      return null
    }),
    act('next-stage', (target) => {
      const index = stageIndex(target)
      if (target.state !== 'in_stage') return problem(409, 'invalid_item_move', 'Este trabalho não está em uma etapa.')
      if (index === columns.length - 1) return problem(409, 'last_stage', 'Este trabalho está na última etapa.')
      Object.assign(target, { stage: columns[index + 1] })
      return null
    }),
    act('previous-stage', (target) => {
      const index = stageIndex(target)
      if (target.state !== 'in_stage') return problem(409, 'invalid_item_move', 'Este trabalho não está em uma etapa.')
      if (index === 0) Object.assign(target, { state: 'queued', stage: undefined })
      else Object.assign(target, { stage: columns[index - 1] })
      return null
    }),
    act('finish', (target, body) => {
      if (target.state !== 'in_stage' || stageIndex(target) !== columns.length - 1) return problem(409, 'not_last_stage', 'Só a última etapa pode ser concluída.')
      if (body.check === 'defective') {
        if (typeof body.note !== 'string' || body.note.trim() === '') return problem(400, 'invalid', 'Dados inválidos.', { errors: [{ field: 'note', message: 'Conte o que houve.' }] })
        Object.assign(target, { stage: columns[0] })
      } else {
        Object.assign(target, { state: 'done', stage: undefined })
      }
      return null
    }),
    act('assignee', (target, body) => {
      const person = (backend.members ?? team).find((member) => member.userId === body.userId)
      target.assignee = person === undefined ? null : { id: person.userId, name: person.name }
      return null
    }),
    act('take', (target) => {
      if (target.assignee) return problem(409, 'already_assigned', 'Este trabalho já tem responsável.')
      target.assignee = { id: meId, name: 'Ana Souza' }
      return null
    }),
    act('drop', (target) => {
      if (target.assignee?.id !== meId) return problem(409, 'not_assignee', 'Só o responsável pode largar.')
      target.assignee = null
      return null
    }),
    http.get('*/api/v1/admin/members', () => HttpResponse.json({ items: backend.members ?? team })),
  ]
  return { handlers, seen, jobs }
}
