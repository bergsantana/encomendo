import { describe, expect, it } from 'vitest'

import { alertOf, choicesText, columnsOf, isEmpty, planOf } from './board'
import { acabamento, banco, cadeira, corte, estante, mesa, stages } from './testkit'

describe('columnsOf', () => {
  it('puts Na fila first, one column per stage in the store\'s order, and Pronto last', () => {
    const columns = columnsOf({ stages, queued: [mesa], inStage: [estante, cadeira], done: [banco], truncated: false })

    expect(columns.map((column) => [column.title, column.kind, column.jobs.map((job) => job.name)])).toEqual([
      ['Na fila', 'queued', ['Mesa de jantar']],
      ['Corte', 'stage', ['Cadeira']],
      ['Acabamento', 'stage', ['Estante']],
      ['Pronto', 'done', ['Banco']],
    ])
  })

  it('keeps an empty stage as a column', () => {
    const columns = columnsOf({ stages, queued: [], inStage: [], done: [], truncated: false })

    expect(columns.map((column) => column.jobs.length)).toEqual([0, 0, 0, 0])
    expect(isEmpty({ stages, queued: [], inStage: [], done: [], truncated: false })).toBe(true)
    expect(isEmpty({ stages, queued: [], inStage: [], done: [banco], truncated: false })).toBe(false)
  })
})

describe('planOf', () => {
  it('starts a queued job in the first stage', () => {
    expect(planOf(mesa, stages)).toEqual({ kind: 'queued', first: 'Corte' })
  })

  it('goes back to Na fila from the first stage, and forward to the second', () => {
    expect(planOf(cadeira, stages)).toEqual({ kind: 'stage', next: 'Acabamento', previous: 'Na fila', first: 'Corte' })
  })

  it('has no next stage at the last one, where the job is finished instead', () => {
    expect(planOf(estante, stages)).toEqual({ kind: 'stage', next: null, previous: 'Corte', first: 'Corte' })
  })

  it('offers nothing to a job that is done', () => {
    expect(planOf(banco, stages)).toEqual({ kind: 'done' })
  })

  it('follows a one-stage list, where the first stage is also the last', () => {
    expect(planOf({ ...cadeira, stage: corte }, [corte])).toEqual({ kind: 'stage', next: null, previous: 'Na fila', first: 'Corte' })
    expect(planOf({ ...cadeira, stage: acabamento }, [acabamento])).toMatchObject({ next: null })
  })
})

describe('alertOf and choicesText', () => {
  it('takes "Atrasada" over "Pode atrasar", and nothing for none', () => {
    expect(alertOf({ alerts: ['at_risk', 'late'] })).toBe('late')
    expect(alertOf({ alerts: ['at_risk'] })).toBe('at_risk')
    expect(alertOf({ alerts: [] })).toBeNull()
  })

  it('writes the choices on one line', () => {
    expect(choicesText(mesa)).toBe('Cor: Nogueira · Tampo: Vidro')
    expect(choicesText(banco)).toBe('')
  })
})
