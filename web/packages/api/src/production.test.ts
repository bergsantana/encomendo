import { http, HttpResponse } from 'msw'
import { setupServer } from 'msw/node'
import { afterAll, afterEach, beforeAll, describe, expect, it } from 'vitest'

import { ApiError, createHttpClient } from './http'
import {
  assignJob,
  dropJob,
  finishJob,
  nextStage,
  orderProductionJobs,
  previousStage,
  productionBoard,
  productionStages,
  productionToday,
  productionWeeks,
  setProductionStages,
  startJob,
  takeJob,
} from './production'

/** at reads a recorded call, failing the test with a clear message when it never happened. */
function at<T>(list: readonly T[], index = 0): T {
  const found = list[index]
  if (found === undefined) throw new Error(`call ${index} never happened`)
  return found
}

const base = 'http://api.test'
const admin = `${base}/api/v1/admin`
const server = setupServer()

beforeAll(() => server.listen({ onUnhandledFrame: 'error' }))
afterEach(() => server.resetHandlers())
afterAll(() => server.close())

const client = createHttpClient({ baseUrl: base, session: { accessToken: () => 'access-1', refresh: async () => false, scope: () => 'ana@alta' } })

const orderItemId = '0190f3c4-5e1a-7b2c-8d3e-0000000000a1'
const orderId = '0190f3c4-5e1a-7b2c-8d3e-0000000000a2'
const stageId = '0190f3c4-5e1a-7b2c-8d3e-0000000000a3'
const userId = '0190f3c4-5e1a-7b2c-8d3e-0000000000a4'

const job = {
  orderItemId,
  orderId,
  orderNumber: 'P-0231',
  name: 'Mesa de jantar',
  quantity: 2,
  choices: [{ name: 'Cor', label: 'Nogueira' }],
  state: 'in_stage' as const,
  stage: { id: stageId, name: 'Corte' },
  assignee: null,
  arrivalLimit: '2026-12-10',
  expectedDate: '2026-12-08',
  alerts: [],
  version: 4,
}

/** jobState is what a move answers: where the job is and who has it, without the card. */
const jobState = { orderItemId, orderId, state: 'in_stage' as const, stage: { id: stageId, name: 'Corte' }, assignee: null, version: 5 }

function problem(status: number, code: string): Response {
  return HttpResponse.json({ status, code, title: 'Problema' }, { status, headers: { 'Content-Type': 'application/problem+json' } })
}

/** record answers a route and keeps what the call sent: the URL, the body and the token. */
function record(method: 'get' | 'post' | 'put', path: string, answer: unknown) {
  const seen: { url: URL; body: unknown; authorization: string | null }[] = []
  server.use(
    http[method](`${admin}${path}`, async ({ request }) => {
      const text = await request.text()
      seen.push({ url: new URL(request.url), body: text === '' ? undefined : JSON.parse(text), authorization: request.headers.get('Authorization') })
      return HttpResponse.json(answer as Record<string, unknown>)
    }),
  )
  return seen
}

describe('productionBoard', () => {
  const board = { stages: [{ id: stageId, name: 'Corte' }], queued: [], inStage: [job], done: [], truncated: false }

  it('reads the board with the token and no query', async () => {
    const seen = record('get', '/production/board', board)

    await expect(productionBoard(client)).resolves.toEqual(board)
    expect(at(seen)).toMatchObject({ authorization: 'Bearer access-1' })
    expect(at(seen).url.search).toBe('')
  })

  it('asks for only the caller\'s jobs with mine=true', async () => {
    const seen = record('get', '/production/board', board)

    await productionBoard(client, true)

    expect(Object.fromEntries(at(seen).url.searchParams)).toEqual({ mine: 'true' })
  })

  it('throws production_disabled when the store has Produção off', async () => {
    server.use(http.get(`${admin}/production/board`, () => problem(409, 'production_disabled')))
    const failure = await productionBoard(client).catch((error: unknown) => error)
    expect(failure).toBeInstanceOf(ApiError)
    expect(failure).toMatchObject({ status: 409, code: 'production_disabled' })
  })
})

describe('productionWeeks', () => {
  it('reads the weeks', async () => {
    const answer = { capacity: 40, weeks: [{ start: '2026-11-30', end: '2026-12-06', used: 12, jobs: [{ orderItemId, orderNumber: 'P-0231', name: 'Mesa', units: 12 }] }] }
    const seen = record('get', '/production/weeks', answer)

    await expect(productionWeeks(client)).resolves.toEqual(answer)
    expect(at(seen).authorization).toBe('Bearer access-1')
  })
})

describe('the moves', () => {
  it.each([
    ['startJob', startJob, 'start'],
    ['nextStage', nextStage, 'next-stage'],
    ['previousStage', previousStage, 'previous-stage'],
    ['takeJob', takeJob, 'take'],
    ['dropJob', dropJob, 'drop'],
  ] as const)('%s posts the job version to its own route and returns the job', async (_name, call, route) => {
    const seen = record('post', `/production/jobs/${orderItemId}/${route}`, jobState)

    await expect(call(client, orderItemId, 4)).resolves.toEqual(jobState)
    expect(at(seen)).toMatchObject({ body: { version: 4 }, authorization: 'Bearer access-1' })
  })

  it('sends version 0 for an item that has no job yet', async () => {
    const seen = record('post', `/production/jobs/${orderItemId}/start`, jobState)
    await startJob(client, orderItemId, 0)
    expect(at(seen).body).toEqual({ version: 0 })
  })

  it.each(['version_conflict', 'invalid_item_move', 'last_stage', 'already_assigned', 'not_assignee', 'order_closed', 'production_disabled'])('throws %s as the API sent it', async (code) => {
    server.use(http.post(`${admin}/production/jobs/${orderItemId}/next-stage`, () => problem(409, code)))
    await expect(nextStage(client, orderItemId, 4)).rejects.toMatchObject({ status: 409, code })
  })
})

describe('finishJob', () => {
  it('sends the check, the note and the version', async () => {
    const seen = record('post', `/production/jobs/${orderItemId}/finish`, jobState)

    await finishJob(client, orderItemId, { check: 'defective', note: 'Rachou na lixa', version: 4 })
    await finishJob(client, orderItemId, { check: 'ok', version: 4 })

    expect(at(seen, 0).body).toEqual({ check: 'defective', note: 'Rachou na lixa', version: 4 })
    expect(at(seen, 1).body).toEqual({ check: 'ok', version: 4 })
  })

  it('throws not_last_stage before the last stage', async () => {
    server.use(http.post(`${admin}/production/jobs/${orderItemId}/finish`, () => problem(409, 'not_last_stage')))
    await expect(finishJob(client, orderItemId, { check: 'ok', version: 1 })).rejects.toMatchObject({ code: 'not_last_stage' })
  })
})

describe('assignJob', () => {
  it('puts the chosen member, or null to take the responsável away', async () => {
    const seen = record('put', `/production/jobs/${orderItemId}/assignee`, jobState)

    await assignJob(client, orderItemId, userId, 4)
    await assignJob(client, orderItemId, null, 5)

    expect(at(seen, 0).body).toEqual({ userId, version: 4 })
    expect(at(seen, 1).body).toEqual({ userId: null, version: 5 })
  })
})

describe('the stages', () => {
  const list = { stages: [{ id: stageId, name: 'Corte' }], version: 2 }

  it('reads the list', async () => {
    record('get', '/production/stages', list)
    await expect(productionStages(client)).resolves.toEqual(list)
  })

  it('replaces the list, a kept stage with its id and a new one without', async () => {
    const seen = record('put', '/production/stages', list)
    const body = { stages: [{ id: stageId, name: 'Corte' }, { name: 'Pintura' }], version: 2 }

    await expect(setProductionStages(client, body)).resolves.toEqual(list)
    expect(at(seen).body).toEqual(body)
  })

  it('throws stage_in_use and version_conflict', async () => {
    server.use(http.put(`${admin}/production/stages`, () => problem(409, 'stage_in_use')))
    await expect(setProductionStages(client, { stages: [{ name: 'A' }], version: 0 })).rejects.toMatchObject({ code: 'stage_in_use' })
    server.use(http.put(`${admin}/production/stages`, () => problem(409, 'version_conflict')))
    await expect(setProductionStages(client, { stages: [{ name: 'A' }], version: 0 })).rejects.toMatchObject({ code: 'version_conflict' })
  })
})

describe('productionToday and orderProductionJobs', () => {
  it('reads Hoje\'s card, which says only enabled: false with Produção off', async () => {
    record('get', '/production/today', { enabled: false })
    await expect(productionToday(client)).resolves.toEqual({ enabled: false })
  })

  it('reads the jobs of one order', async () => {
    const seen = record('get', `/production/orders/${orderId}/jobs`, { jobs: [jobState] })
    await expect(orderProductionJobs(client, orderId)).resolves.toEqual({ jobs: [jobState] })
    expect(at(seen).url.pathname).toBe(`/api/v1/admin/production/orders/${orderId}/jobs`)
  })
})
