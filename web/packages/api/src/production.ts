import type { HttpClient } from './http'
import { queryString } from './query'
import type { components } from './types/schema'

type Schemas = components['schemas']

/** ProductionBoard is "Quadro": the stages, and the jobs queued (Na fila), in a stage, and done (Pronto). */
export type ProductionBoard = Schemas['ProductionBoard']
/** ProductionJob is one card of the board: an in-house order item, its state, stage, responsável and dates. */
export type ProductionJob = Schemas['ProductionJob']
/** ProductionJobState is where a job is and who has it: what a move, a take or a drop answers, and what the order screen reads. The card (name, dates, alerts) is `ProductionJob`, on the board. */
export type ProductionJobState = Schemas['ProductionJobState']
/** ProductionJobList is the states of one order's jobs, for the order screen. */
export type ProductionJobList = Schemas['ProductionJobList']
/** JobState is where a job is: `queued` (Na fila), `in_stage` or `done` (Pronto). */
export type JobState = Schemas['JobState']
/** ProductionStage is one column of the board; the store names them. */
export type ProductionStage = Schemas['ProductionStage']
/** ProductionStageList is the store's "Etapas da produção" with the version to send back. */
export type ProductionStageList = Schemas['ProductionStageList']
/** ProductionStagesRequest is the body of "Salvar" on the stage list: every stage in order, a kept one with its `id`. */
export type ProductionStagesRequest = Schemas['ProductionStagesRequest']
/** ProductionWeeks is "Semanas": the capacity and the next six weeks. */
export type ProductionWeeks = Schemas['ProductionWeeks']
/** ProductionWeek is one week of "Semanas", Monday to Sunday, with the units used and its jobs. */
export type ProductionWeek = Schemas['ProductionWeek']
/** ProductionToday is Hoje's "Produção desta semana" card. */
export type ProductionToday = Schemas['ProductionToday']
/** JobVersionRequest is the body of a move: the job's `version`, 0 for an item that has no job yet. */
export type JobVersionRequest = Schemas['JobVersionRequest']
/** FinishJobRequest is the body of "Tudo certo" or "Com defeito" at the last stage. */
export type FinishJobRequest = Schemas['FinishJobRequest']
/** AssignJobRequest is the body of "Escolher responsável" or "Tirar responsável" (`userId` null). */
export type AssignJobRequest = Schemas['AssignJobRequest']

// Every role reads Produção (`order:read`); `production:write` (owner, admin,
// staff) moves and takes jobs, and `production:assign` (owner, admin) chooses
// the responsável. Produção off answers `production_disabled` to the board,
// the weeks and every move, but not to the stage list, `productionToday`
// (`enabled: false`) or `orderProductionJobs` (an empty list).

const production = '/api/v1/admin/production'

function jobPath(orderItemId: string, rest: string): string {
  return `${production}/jobs/${encodeURIComponent(orderItemId)}${rest}`
}

/**
 * productionBoard calls GET /api/v1/admin/production/board: the in-house jobs
 * of open orders, as "Na fila", by stage and "Pronto". `mine` keeps only the
 * caller's jobs ("Minhas"). Produção off throws `production_disabled`; past
 * 500 active orders `truncated` is true.
 */
export function productionBoard(client: HttpClient, mine = false): Promise<ProductionBoard> {
  return client.get<ProductionBoard>(`${production}/board${queryString({ mine: mine ? true : undefined })}`)
}

/** productionWeeks calls GET …/weeks: "Semanas", this week first; with no capacity set, `capacity` is null. */
export function productionWeeks(client: HttpClient): Promise<ProductionWeeks> {
  return client.get<ProductionWeeks>(`${production}/weeks`)
}

/**
 * startJob calls POST …/jobs/{orderItemId}/start ("Iniciar"): from Na fila to
 * the first stage. Send the job's `version`, 0 when it has none yet. A job
 * someone moved first throws `version_conflict`.
 */
export function startJob(client: HttpClient, orderItemId: string, version: number): Promise<ProductionJobState> {
  return client.post<ProductionJobState>(jobPath(orderItemId, '/start'), { version } satisfies JobVersionRequest)
}

/** nextStage calls POST …/next-stage ("Mover para {etapa}"). At the last stage it throws `last_stage`: finish the job instead. */
export function nextStage(client: HttpClient, orderItemId: string, version: number): Promise<ProductionJobState> {
  return client.post<ProductionJobState>(jobPath(orderItemId, '/next-stage'), { version } satisfies JobVersionRequest)
}

/** previousStage calls POST …/previous-stage ("Voltar para {etapa}"); from the first stage the job goes back to Na fila. */
export function previousStage(client: HttpClient, orderItemId: string, version: number): Promise<ProductionJobState> {
  return client.post<ProductionJobState>(jobPath(orderItemId, '/previous-stage'), { version } satisfies JobVersionRequest)
}

/**
 * finishJob calls POST …/finish at the last stage: `ok` ("Tudo certo") moves
 * the job to Pronto; `defective` ("Com defeito") needs a `note` and puts it
 * back in the first stage. Before the last stage it throws `not_last_stage`.
 */
export function finishJob(client: HttpClient, orderItemId: string, body: FinishJobRequest): Promise<ProductionJobState> {
  return client.post<ProductionJobState>(jobPath(orderItemId, '/finish'), body)
}

/**
 * assignJob calls PUT …/assignee ("Escolher responsável" or, with a null
 * `userId`, "Tirar responsável"); it needs `production:assign`.
 */
export function assignJob(client: HttpClient, orderItemId: string, userId: string | null, version: number): Promise<ProductionJobState> {
  return client.put<ProductionJobState>(jobPath(orderItemId, '/assignee'), { userId, version } satisfies AssignJobRequest)
}

/** takeJob calls POST …/take ("Pegar"): a job with someone already throws `already_assigned`. */
export function takeJob(client: HttpClient, orderItemId: string, version: number): Promise<ProductionJobState> {
  return client.post<ProductionJobState>(jobPath(orderItemId, '/take'), { version } satisfies JobVersionRequest)
}

/** dropJob calls POST …/drop ("Largar"): only the responsável drops a job, else `not_assignee`. */
export function dropJob(client: HttpClient, orderItemId: string, version: number): Promise<ProductionJobState> {
  return client.post<ProductionJobState>(jobPath(orderItemId, '/drop'), { version } satisfies JobVersionRequest)
}

/** productionStages calls GET …/stages: the store's "Etapas da produção"; a store that never saved a list has one, "Em produção" (version 0). */
export function productionStages(client: HttpClient): Promise<ProductionStageList> {
  return client.get<ProductionStageList>(`${production}/stages`)
}

/**
 * setProductionStages calls PUT …/stages (owner): replaces the list. Send
 * every stage in order, a kept one with its `id`. Removing a stage that holds
 * a job throws `stage_in_use`; a stale `version` throws `version_conflict`;
 * a bad name or count throws `invalid` with field issues on `stages[i].name`.
 */
export function setProductionStages(client: HttpClient, body: ProductionStagesRequest): Promise<ProductionStageList> {
  return client.put<ProductionStageList>(`${production}/stages`, body)
}

/** productionToday calls GET …/today: Hoje's "Produção desta semana"; with Produção off `enabled` is false and nothing else is set. */
export function productionToday(client: HttpClient): Promise<ProductionToday> {
  return client.get<ProductionToday>(`${production}/today`)
}

/** orderProductionJobs calls GET …/orders/{orderId}/jobs: the jobs of one order's in-house items, for the order screen; empty with Produção off. */
export function orderProductionJobs(client: HttpClient, orderId: string): Promise<ProductionJobList> {
  return client.get<ProductionJobList>(`${production}/orders/${encodeURIComponent(orderId)}/jobs`)
}
