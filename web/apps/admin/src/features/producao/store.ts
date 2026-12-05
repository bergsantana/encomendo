import {
  ApiError,
  assignJob,
  dropJob,
  finishJob,
  listMembers,
  type Member,
  nextStage,
  previousStage,
  type ProductionBoard,
  type ProductionJob,
  type ProductionJobState,
  type ProductionWeeks,
  productionBoard,
  productionWeeks,
  startJob,
  takeJob,
} from '@encomendo/api'
import { defineStore } from 'pinia'
import { computed, ref, shallowRef } from 'vue'

import { api } from '../../api'
import { errorMessage } from '../../errorMessage'
import { useSessionStore } from '../../stores/session'
import { useStoreFeaturesStore } from '../../stores/storeFeatures'
import {
  alreadyAssignedMessage,
  assignedMessage,
  backMessage,
  conflictMessage,
  defectNoteMessage,
  droppedMessage,
  movedElsewhereMessage,
  movedMessage,
  notAssigneeMessage,
  orderClosedMessage,
  tookMessage,
  unassignedMessage,
} from './labels'

/** ProducaoTab is a tab of Produção; `?tab=` carries it. */
export type ProducaoTab = 'quadro' | 'semanas'

/** JobFilter is the "Todos" / "Minhas" filter of the board. */
export type JobFilter = 'all' | 'mine'

/** Problem is why the last move was refused. `stale` means the board is out of date, so "Recarregar" goes with it. */
export interface Problem {
  text: string
  stale: boolean
}

/** Members who can be made responsável: a Visualizador cannot make jobs. */
const canMake = new Set(['owner', 'admin', 'staff'])

const teamPageSize = 100
// Teams are small; a bound keeps a misbehaving cursor from looping.
const maxTeamPages = 10

/** failureOf narrows a thrown value to the API's refusal; a programming error is thrown on. */
function failureOf(error: unknown): ApiError {
  if (!(error instanceof ApiError)) throw error
  return error
}

/**
 * useProducaoStore backs Produção: "Quadro" (the board, its "Todos" /
 * "Minhas" filter and every move of a card), "Semanas" and the team that
 * "Escolher responsável" offers. The board, the dates, the alerts and the
 * weeks are what the API sent; after every move the board is read again, so
 * its order and columns are always the server's. Every move sends the job's
 * `version` (0 when it has no job yet) and a job someone moved first says so
 * and offers "Recarregar". Only `production:write` moves a job and only
 * `production:assign` chooses the responsável; the API checks both again.
 */
export const useProducaoStore = defineStore('producao', () => {
  const session = useSessionStore()
  const features = useStoreFeaturesStore()

  /** canWrite is whether the role moves and takes jobs (owner, admin, staff); it only hides UI. */
  const canWrite = computed(() => session.can('production:write'))
  /** canAssign is whether the role chooses the responsável (owner, admin); it only hides UI. */
  const canAssign = computed(() => session.can('production:assign'))
  /** canConfigure is whether the role opens Configurações, where the capacity is set (the Dono). */
  const canConfigure = computed(() => session.can('settings:write'))
  /** myId is the signed-in person, whose own jobs "Largar" is offered on. */
  const myId = computed(() => session.user?.id ?? null)

  /** disabled is true once a call answered `production_disabled`: the store turned Produção off while the screen was open. */
  const disabled = ref(false)
  /** notice is what the last move did, kept on the screen until the next one. */
  const notice = shallowRef<string | null>(null)
  const problem = shallowRef<Problem | null>(null)
  /** busy holds the order items whose move is on its way, so their buttons wait. */
  const busy = ref<readonly string[]>([])

  function productionOff(): void {
    disabled.value = true
    features.productionTurnedOff()
  }

  // ---- Quadro ----

  const board = shallowRef<ProductionBoard | null>(null)
  const loaded = ref(false)
  const loading = ref(false)
  const loadError = ref<string | null>(null)
  const filter = ref<JobFilter>('all')
  let boardRead = 0

  /** load reads the board again with the filter, forgetting a refusal of the last read; a notice and a refused move stay. */
  async function load(): Promise<void> {
    const read = ++boardRead
    loading.value = true
    loadError.value = null
    try {
      const answer = await productionBoard(api, filter.value === 'mine')
      // A newer read started meanwhile: its answer is the one to show.
      if (read !== boardRead) return
      board.value = answer
      loaded.value = true
      disabled.value = false
    } catch (failure) {
      if (read !== boardRead) return
      const refusal = failureOf(failure)
      if (refusal.code === 'production_disabled') productionOff()
      else loadError.value = errorMessage(refusal)
    } finally {
      if (read === boardRead) loading.value = false
    }
  }

  /** open is the first read of a visit to Quadro; what the last visit left on screen is dropped. */
  async function open(): Promise<void> {
    notice.value = null
    problem.value = null
    await load()
  }

  /** setFilter picks "Todos" or "Minhas" and reads the board again. */
  async function setFilter(next: JobFilter): Promise<void> {
    filter.value = next
    await load()
  }

  /** reload is "Recarregar": the job changed under the person, so the board is read again and the refusal forgotten. */
  async function reload(): Promise<void> {
    problem.value = null
    await load()
  }

  /** clearProblem forgets a refusal, such as when a sheet that showed it is closed. */
  function clearProblem(): void {
    problem.value = null
  }

  // ---- Moves ----

  /** refused turns a refusal of a move into what the screen says; other codes get the general wording. */
  function refused(failure: unknown): void {
    const refusal = failureOf(failure)
    const stale = (text: string): Problem => ({ text, stale: true })
    const byCode: Partial<Record<string, Problem>> = {
      version_conflict: stale(conflictMessage),
      invalid_item_move: stale(movedElsewhereMessage),
      last_stage: stale(movedElsewhereMessage),
      not_last_stage: stale(movedElsewhereMessage),
      order_closed: stale(orderClosedMessage),
      already_assigned: { text: alreadyAssignedMessage, stale: false },
      not_assignee: { text: notAssigneeMessage, stale: false },
    }
    if (refusal.code === 'production_disabled') {
      productionOff()
      return
    }
    problem.value = byCode[refusal.code] ?? { text: errorMessage(refusal), stale: false }
    // Someone else took or dropped it: show who has it now.
    if (refusal.code === 'already_assigned' || refusal.code === 'not_assignee') void load()
  }

  /**
   * move runs one write on a job, then reads the board again and says what it
   * did. It resolves whether the write went through.
   */
  async function move(job: ProductionJob, call: () => Promise<ProductionJobState>, done: (result: ProductionJobState) => string): Promise<boolean> {
    busy.value = [...busy.value, job.orderItemId]
    problem.value = null
    try {
      const result = await call()
      notice.value = done(result)
      await load()
      return true
    } catch (failure) {
      refused(failure)
      return false
    } finally {
      busy.value = busy.value.filter((id) => id !== job.orderItemId)
    }
  }

  /** firstStage is the first stage of the board, which "Iniciar" and a defect lead to when the answer does not say. */
  function firstStage(): string {
    return board.value?.stages[0]?.name ?? ''
  }

  /** start is "Iniciar": from Na fila to the first stage. */
  function start(job: ProductionJob): Promise<boolean> {
    return move(job, () => startJob(api, job.orderItemId, job.version), (result) => movedMessage(job.name, result.stage?.name ?? firstStage()))
  }

  /** next is "Mover para {próxima etapa}". */
  function next(job: ProductionJob): Promise<boolean> {
    return move(job, () => nextStage(api, job.orderItemId, job.version), (result) => movedMessage(job.name, result.stage?.name ?? firstStage()))
  }

  /** previous is "Voltar para {etapa anterior}", or "Voltar para Na fila" from the first stage. */
  function previous(job: ProductionJob): Promise<boolean> {
    return move(job, () => previousStage(api, job.orderItemId, job.version), (result) => backMessage(job.name, result.stage?.name ?? 'Na fila'))
  }

  /** finishOk is "Tudo certo": the job goes to Pronto. */
  function finishOk(job: ProductionJob): Promise<boolean> {
    return move(job, () => finishJob(api, job.orderItemId, { check: 'ok', version: job.version }), () => movedMessage(job.name, null))
  }

  /** defectError is the message under "O que houve?" when "Voltar para {primeira etapa}" was pressed with no note. */
  const defectError = ref<string | null>(null)

  /** clearDefect forgets the note's message, when the sheet opens. */
  function clearDefect(): void {
    defectError.value = null
    problem.value = null
  }

  /** reportDefect is "Com defeito": the note is required, and the job goes back to the first stage. */
  async function reportDefect(job: ProductionJob, note: string): Promise<boolean> {
    defectError.value = null
    const text = note.trim()
    if (text === '') {
      defectError.value = defectNoteMessage(job.name)
      return false
    }
    return move(job, () => finishJob(api, job.orderItemId, { check: 'defective', note: text, version: job.version }), (result) => backMessage(job.name, result.stage?.name ?? firstStage()))
  }

  // ---- Responsável ----

  /** assign is "Escolher responsável"; a null member is "Tirar responsável". */
  function assign(job: ProductionJob, member: Pick<Member, 'userId' | 'name'> | null): Promise<boolean> {
    return move(
      job,
      () => assignJob(api, job.orderItemId, member?.userId ?? null, job.version),
      () => (member === null ? unassignedMessage(job.name) : assignedMessage(member.name, job.name)),
    )
  }

  /** take is "Pegar", for a Funcionário. */
  function take(job: ProductionJob): Promise<boolean> {
    return move(job, () => takeJob(api, job.orderItemId, job.version), () => tookMessage(job.name))
  }

  /** drop is "Largar", for the responsável. */
  function drop(job: ProductionJob): Promise<boolean> {
    return move(job, () => dropJob(api, job.orderItemId, job.version), () => droppedMessage(job.name))
  }

  const team = shallowRef<Member[]>([])
  const teamLoaded = ref(false)
  const teamLoading = ref(false)
  const teamError = ref<string | null>(null)

  /** loadTeam reads the store's team for "Escolher responsável", every page of it, keeping the roles that make jobs. */
  async function loadTeam(): Promise<void> {
    teamLoading.value = true
    teamError.value = null
    try {
      const everyone: Member[] = []
      let cursor: string | undefined
      for (let page = 0; page < maxTeamPages; page += 1) {
        const answer = await listMembers(api, { cursor, limit: teamPageSize })
        everyone.push(...answer.items)
        cursor = answer.nextCursor
        if (cursor === undefined) break
      }
      team.value = everyone.filter((member) => canMake.has(member.role))
      teamLoaded.value = true
    } catch (failure) {
      teamError.value = errorMessage(failureOf(failure))
    } finally {
      teamLoading.value = false
    }
  }

  // ---- Semanas ----

  const weeks = shallowRef<ProductionWeeks | null>(null)
  const weeksLoading = ref(false)
  const weeksError = ref<string | null>(null)
  let weeksRead = 0

  /**
   * loadWeeks reads the next six weeks against the capacity. "Semanas" shows
   * their loading and failure; with `quiet` (the capacity panel of "Quadro")
   * a failure says nothing and a good answer never turns Produção back on
   * over a move that just found it off.
   */
  async function loadWeeks(quiet = false): Promise<void> {
    const read = ++weeksRead
    if (!quiet) {
      weeksLoading.value = true
      weeksError.value = null
    }
    try {
      const answer = await productionWeeks(api)
      if (read !== weeksRead) return
      weeks.value = answer
      if (!quiet) disabled.value = false
    } catch (failure) {
      if (read !== weeksRead) return
      const refusal = failureOf(failure)
      if (refusal.code === 'production_disabled') productionOff()
      else if (!quiet) weeksError.value = errorMessage(refusal)
    } finally {
      if (read === weeksRead) weeksLoading.value = false
    }
  }

  /** openWeeks is the first read of a visit to Semanas. */
  async function openWeeks(): Promise<void> {
    notice.value = null
    problem.value = null
    await loadWeeks()
  }

  return {
    canWrite,
    canAssign,
    canConfigure,
    myId,
    disabled,
    notice,
    problem,
    busy,
    board,
    loaded,
    loading,
    loadError,
    filter,
    defectError,
    team,
    teamLoaded,
    teamLoading,
    teamError,
    weeks,
    weeksLoading,
    weeksError,
    load,
    open,
    setFilter,
    reload,
    clearProblem,
    start,
    next,
    previous,
    finishOk,
    clearDefect,
    reportDefect,
    assign,
    take,
    drop,
    loadTeam,
    loadWeeks,
    openWeeks,
  }
})
