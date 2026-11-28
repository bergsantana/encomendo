import type { ProductionBoard, ProductionJob, ProductionStage } from '@encomendo/api'

/** Column is one column of the board: "Na fila", a stage or "Pronto", with the jobs in it. */
export interface Column {
  /** id is `queued`, `done` or the stage's id. */
  id: string
  title: string
  kind: 'queued' | 'stage' | 'done'
  jobs: readonly ProductionJob[]
}

/** CardPlan is which moves a card offers, from where its job is. */
export type CardPlan =
  | { kind: 'queued'; first: string }
  | {
      kind: 'stage'
      /** next is the stage "Mover para" goes to; null at the last stage, which offers "Tudo certo" and "Com defeito" instead. */
      next: string | null
      /** previous is the stage "Voltar para" goes to, or "Na fila" from the first stage. */
      previous: string
      /** first is the stage a defective job goes back to. */
      first: string
    }
  | { kind: 'done' }

/** queuedTitle is the name of the first column. */
export const queuedTitle = 'Na fila'

/** doneTitle is the name of the last column. */
export const doneTitle = 'Pronto'

/** columnsOf lays the board out as the document names it: "Na fila", one column per stage, "Pronto". */
export function columnsOf(board: ProductionBoard): Column[] {
  return [
    { id: 'queued', title: queuedTitle, kind: 'queued', jobs: board.queued },
    ...board.stages.map((stage): Column => ({ id: stage.id, title: stage.name, kind: 'stage', jobs: board.inStage.filter((job) => job.stage?.id === stage.id) })),
    { id: 'done', title: doneTitle, kind: 'done', jobs: board.done },
  ]
}

/** isEmpty is a board with no job anywhere. */
export function isEmpty(board: ProductionBoard): boolean {
  return board.queued.length === 0 && board.inStage.length === 0 && board.done.length === 0
}

/** planOf says which moves the card of `job` offers; the API still decides whether a move is allowed. */
export function planOf(job: ProductionJob, stages: readonly ProductionStage[]): CardPlan {
  const first = stages[0]?.name ?? ''
  if (job.state === 'queued') return { kind: 'queued', first }
  if (job.state === 'done') return { kind: 'done' }
  const index = stages.findIndex((stage) => stage.id === job.stage?.id)
  return {
    kind: 'stage',
    next: stages[index + 1]?.name ?? null,
    previous: index > 0 ? (stages[index - 1]?.name ?? '') : queuedTitle,
    first,
  }
}

/** alertOf is the alert a card shows: "Atrasada" over "Pode atrasar", or null. */
export function alertOf(job: Pick<ProductionJob, 'alerts'>): 'late' | 'at_risk' | null {
  if (job.alerts.includes('late')) return 'late'
  return job.alerts.length > 0 ? 'at_risk' : null
}

/** choicesText writes a job's choices on one line: "Cor: Nogueira · Tampo: Vidro", or '' for none. */
export function choicesText(job: Pick<ProductionJob, 'choices'>): string {
  return job.choices.map((choice) => `${choice.name}: ${choice.label}`).join(' · ')
}
