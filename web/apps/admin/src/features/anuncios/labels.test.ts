import { describe, expect, it } from 'vitest'

import { datesWord, isAdStatus, keyResultWord, statusFilters, statusWord, targetWord } from './labels'

describe('the words of Anúncios', () => {
  it('names the six statuses as the product document does', () => {
    expect(Object.values(statusWord)).toEqual(['Rascunho', 'Em análise', 'Ativo', 'Pausado', 'Encerrado', 'Recusado'])
  })

  it('has a filter for "Todos" and one for each status, and every filter value is a status or empty', () => {
    expect(statusFilters.map((filter) => filter.label)).toEqual(['Todos', 'Ativos', 'Em análise', 'Pausados', 'Encerrados', 'Recusados', 'Rascunhos'])
    for (const filter of statusFilters) expect(filter.value === '' || isAdStatus(filter.value)).toBe(true)
    expect(isAdStatus('deleted')).toBe(false)
  })

  it('says what an ad shows', () => {
    expect(targetWord({ kind: 'item', id: 'x', name: 'Banco' })).toBe('Banco')
    expect(targetWord({ kind: 'kit', id: 'x', name: 'Kit Scrambler' })).toBe('Kit Scrambler')
    expect(targetWord({ kind: 'build' })).toBe('Monte o seu')
    expect(targetWord({ kind: 'page' })).toBe('Página da loja')
  })

  it('writes the dates as "{início} a {fim}", or "Desde {início}"', () => {
    expect(datesWord({ start: '2026-12-01', end: '2026-12-20' })).toBe('01/12/2026 a 20/12/2026')
    expect(datesWord({ start: '2026-12-01' })).toBe('Desde 01/12/2026')
  })

  it('writes the key result with its own noun and the pt-BR thousands dot', () => {
    expect(keyResultWord({ metric: 'clicks', count: 1234 })).toBe('1.234 cliques')
    expect(keyResultWord({ metric: 'clicks', count: 1 })).toBe('1 clique')
    expect(keyResultWord({ metric: 'conversations', count: 0 })).toBe('0 conversas')
    expect(keyResultWord({ metric: 'leads', count: 2 })).toBe('2 contatos')
  })
})
