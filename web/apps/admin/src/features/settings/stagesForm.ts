import type { ProductionStageList, ProductionStagesRequest } from '@encomendo/api'

/**
 * StageDraft is one row of "Etapas da produção" as the person edits it. `key`
 * is the row's own identity for the screen; `id` is the stage's, absent on a
 * stage added now.
 */
export interface StageDraft {
  key: number
  id?: string
  name: string
}

/** StageIssues are the messages to show on the list: one for the whole list and one per row (by position). */
export interface StageIssues {
  general: string | null
  rows: Readonly<Record<number, string>>
}

/** noIssues is a list with nothing to fix. */
export const noIssues: StageIssues = { general: null, rows: {} }

const minStages = 1
const maxStages = 10
const maxNameLength = 40

let nextKey = 1

/** newKey gives a row an identity of its own, so a move or a removal keeps what each row shows. */
export function newKey(): number {
  nextKey += 1
  return nextKey
}

/** stagesFromList fills the rows from the list the API sent. */
export function stagesFromList(list: ProductionStageList): StageDraft[] {
  return list.stages.map((stage) => ({ key: newKey(), id: stage.id, name: stage.name }))
}

function fold(name: string): string {
  return name.trim().toLowerCase()
}

/**
 * checkStages is what the form checks before the call, with the wording of
 * docs/product/design-document.md (Configurações, "Etapas da produção"). The
 * API checks the same limits again. Names are compared without case or
 * surrounding spaces.
 */
export function checkStages(stages: readonly StageDraft[]): StageIssues {
  const rows: Record<number, string> = {}
  const seen = new Set<string>()
  stages.forEach((stage, index) => {
    const name = stage.name.trim()
    if (name === '') rows[index] = 'Informe o nome da etapa.'
    else if ([...name].length > maxNameLength) rows[index] = 'Use um nome de até 40 caracteres.'
    else if (seen.has(fold(name))) rows[index] = 'Já existe uma etapa com este nome.'
    seen.add(fold(name))
  })
  const general = stages.length < minStages || stages.length > maxStages ? 'Use de 1 a 10 etapas.' : null
  return general === null && Object.keys(rows).length === 0 ? noIssues : { general, rows }
}

/** hasIssues says whether a list has something to fix. */
export function hasIssues(issues: StageIssues): boolean {
  return issues.general !== null || Object.keys(issues.rows).length > 0
}

/** stagesChanged says whether the rows differ from the saved list in order, names or number; a list that did not change is not sent. */
export function stagesChanged(stages: readonly StageDraft[], saved: ProductionStageList): boolean {
  if (stages.length !== saved.stages.length) return true
  return stages.some((stage, index) => stage.id !== saved.stages[index]?.id || stage.name.trim() !== saved.stages[index]?.name)
}

/** toStagesRequest builds the body of the save: every stage in order, a kept one with its `id`, and the version read. */
export function toStagesRequest(stages: readonly StageDraft[], version: number): ProductionStagesRequest {
  return {
    stages: stages.map((stage) => ({ ...(stage.id === undefined ? {} : { id: stage.id }), name: stage.name.trim() })),
    version,
  }
}

/** removedStages are the stages of the saved list that the rows no longer hold. */
export function removedStages(stages: readonly StageDraft[], saved: ProductionStageList): ProductionStageList['stages'] {
  const kept = new Set(stages.map((stage) => stage.id))
  return saved.stages.filter((stage) => !kept.has(stage.id))
}

/** stageInUseMessage is the refusal of removing a stage that has work in it (`stage_in_use`). */
export function stageInUseMessage(name: string): string {
  return `A etapa ${name} tem trabalhos. Mova-os antes de remover a etapa.`
}

/** issuesFromFields reads the server's field issues (`stages[2].name`, `stages`) as list issues. */
export function issuesFromFields(fields: Readonly<Record<string, string>>): StageIssues {
  const rows: Record<number, string> = {}
  let general: string | null = null
  for (const [field, message] of Object.entries(fields)) {
    const row = /^stages\[(\d+)\]/.exec(field)
    if (row !== null) rows[Number(row[1])] ??= message
    else if (field === 'stages') general = message
  }
  return general === null && Object.keys(rows).length === 0 ? noIssues : { general, rows }
}
