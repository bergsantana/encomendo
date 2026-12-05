import { describe, expect, it } from 'vitest'

import { legalBlocks, spans } from './legalText'

describe('the markdown of a bundled legal text', () => {
  it('groups list items, nested ones included, and table rows, dropping the separator row', () => {
    expect(
      legalBlocks(['### 6.1. Planos', '6.1.1. Os planos:', '| Plano | Mensal |', '| --- | --- |', '| Básico | 1% |', '- um;', '  - dentro;', '- dois.', 'Fim.']),
    ).toEqual([
      { kind: 'heading', text: '6.1. Planos' },
      { kind: 'paragraph', text: '6.1.1. Os planos:' },
      { kind: 'table', head: ['Plano', 'Mensal'], rows: [['Básico', '1%']] },
      {
        kind: 'list',
        items: [
          { text: 'um;', nested: false },
          { text: 'dentro;', nested: true },
          { text: 'dois.', nested: false },
        ],
      },
      { kind: 'paragraph', text: 'Fim.' },
    ])
  })

  it('splits bold runs and drops the backticks of an address', () => {
    expect(spans('A **Loja** vê `{slug}.encomendo.com.br`.')).toEqual([
      { text: 'A ', strong: false },
      { text: 'Loja', strong: true },
      { text: ' vê {slug}.encomendo.com.br.', strong: false },
    ])
  })
})
