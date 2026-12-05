import type { AuditEntry } from '@encomendo/api'
import { describe, expect, it } from 'vitest'

import { areaLabels, areaOrder } from './areas'
import { entrySentence } from './sentences'

function entry(overrides: Partial<AuditEntry>): AuditEntry {
  return {
    id: 'e1',
    at: '2026-11-29T17:32:00Z',
    actor: { kind: 'member', userId: 'u1', name: 'Ana' },
    action: 'changed',
    area: 'pedidos',
    subject: { kind: 'order', id: 'o1', label: 'P-0231' },
    changes: [{ row: 'update', field: 'status', label: 'Situação', kind: 'text', from: 'A', to: 'B' }],
    ...overrides,
  }
}

describe('the sentence of an entry', () => {
  it.each([
    ['order', 'P-0231', 'o pedido P-0231'],
    ['customer', 'Rafael Lima', 'o cliente Rafael Lima'],
    ['item', 'Guidão', 'o item Guidão'],
    ['kit', 'Kit Scrambler', 'o kit Kit Scrambler'],
    ['category', 'Bancos', 'a categoria Bancos'],
    ['attribute', 'Serve em', 'o campo Serve em'],
    ['supplier', 'MotoPeças', 'o fornecedor MotoPeças'],
    ['supplier_order', 'C-0012', 'o pedido de compra C-0012'],
    ['stock_item', 'Pastilha', 'o item de estoque Pastilha'],
    ['production_job', 'Banco (P-0231)', 'o trabalho de Banco (P-0231)'],
    ['invitation', 'bruno@example.com', 'o convite para bruno@example.com'],
    ['membership', 'Bruno', 'a participação de Bruno na equipe'],
    ['purchase_line', 'Guidão', 'a linha de compra Guidão'],
    ['ad', 'Banco Scrambler', 'o anúncio Banco Scrambler'],
    ['lead', undefined, 'um interessado'],
    ['message_template', 'Promo de julho', 'o modelo de mensagem Promo de julho'],
    ['campaign', 'Volta às aulas', 'a campanha Volta às aulas'],
    ['news_consent', undefined, 'um aceite de novidades'],
    ['payment_account', undefined, 'a conta do Asaas'],
  ] as const)('names %s with its fixed article', (kind, label, phrase) => {
    expect(entrySentence(entry({ subject: { kind, label } }))).toBe(`Ana alterou ${phrase}`)
  })

  it.each([
    ['production_stages', 'as etapas da produção'],
    ['settings', 'as configurações'],
    ['storefront', 'a página da loja'],
  ] as const)('writes %s with no label', (kind, phrase) => {
    expect(entrySentence(entry({ subject: { kind } }))).toBe(`Ana alterou ${phrase}`)
  })

  it('falls back to the kind\'s own word when the reader may not read the label', () => {
    expect(entrySentence(entry({ subject: { kind: 'order', id: 'o1' } }))).toBe('Ana alterou o pedido')
    expect(entrySentence(entry({ subject: { kind: 'membership' } }))).toBe('Ana alterou a participação na equipe')
    expect(entrySentence(entry({ subject: { kind: 'invitation' } }))).toBe('Ana alterou o convite')
    expect(entrySentence(entry({ subject: { kind: 'production_job' } }))).toBe('Ana alterou o trabalho de produção')
  })

  it.each([
    ['created', 'criou'],
    ['changed', 'alterou'],
    ['deleted', 'excluiu'],
  ] as const)('says %s as %s', (action, verb) => {
    expect(entrySentence(entry({ action, subject: { kind: 'customer', label: 'Rafael' } }))).toBe(`Ana ${verb} o cliente Rafael`)
  })

  it('words the Asaas account\'s three actions, unlinking as "desvinculou" and never "excluiu"', () => {
    const subject = { kind: 'payment_account' } as const
    expect(entrySentence(entry({ action: 'created', area: 'configuracoes', subject }))).toBe('Ana criou a conta do Asaas')
    expect(entrySentence(entry({ action: 'changed', area: 'configuracoes', subject }))).toBe('Ana alterou a conta do Asaas')
    expect(entrySentence(entry({ action: 'deleted', area: 'configuracoes', subject }))).toBe('Ana desvinculou a conta do Asaas')
  })

  it.each([
    ['system', 'O sistema'],
    ['store', 'A página da loja'],
    ['client', 'O cliente'],
  ] as const)('names the %s actor', (kind, who) => {
    expect(entrySentence(entry({ actor: { kind } }))).toBe(`${who} alterou o pedido P-0231`)
  })

  it('names a member who left as the API sent it, or "Ex-membro" when blank', () => {
    expect(entrySentence(entry({ actor: { kind: 'member', userId: 'u9', name: 'Ex-membro' } }))).toBe('Ex-membro alterou o pedido P-0231')
    expect(entrySentence(entry({ actor: { kind: 'member', userId: 'u9', name: '' } }))).toBe('Ex-membro alterou o pedido P-0231')
  })

  it('names no one when no one was signed in', () => {
    const anonymous = { kind: 'anonymous' } as const
    expect(entrySentence(entry({ actor: anonymous, action: 'created', subject: { kind: 'membership', label: 'Bruno' } }))).toBe('Bruno entrou na equipe pelo convite.')
    expect(entrySentence(entry({ actor: anonymous, action: 'created', subject: { kind: 'settings' } }))).toBe('A loja foi criada.')
    expect(entrySentence(entry({ actor: anonymous, action: 'changed', subject: { kind: 'invitation', label: 'bruno@example.com' } }))).toBe('O convite para bruno@example.com foi alterado.')
  })

  it('makes the participle agree with the subject', () => {
    const anonymous = { kind: 'anonymous' } as const
    expect(entrySentence(entry({ actor: anonymous, action: 'created', subject: { kind: 'category', label: 'Bancos' } }))).toBe('A categoria Bancos foi criada.')
    expect(entrySentence(entry({ actor: anonymous, action: 'deleted', subject: { kind: 'category', label: 'Bancos' } }))).toBe('A categoria Bancos foi excluída.')
    expect(entrySentence(entry({ actor: anonymous, action: 'changed', subject: { kind: 'settings' } }))).toBe('As configurações foram alteradas.')
    expect(entrySentence(entry({ actor: anonymous, action: 'deleted', subject: { kind: 'order', label: 'P-0231' } }))).toBe('O pedido P-0231 foi excluído.')
    expect(entrySentence(entry({ actor: anonymous, action: 'deleted', subject: { kind: 'payment_account' } }))).toBe('A conta do Asaas foi desvinculada.')
  })

  it('shows text a client typed as text, untouched', () => {
    const label = '<img src=x onerror=alert(1)>'
    expect(entrySentence(entry({ subject: { kind: 'customer', label } }))).toBe(`Ana alterou o cliente ${label}`)
  })

  it('has a name for every area of the filter', () => {
    expect(areaOrder.map((area) => areaLabels[area])).toEqual([
      'Pedidos',
      'Clientes',
      'Catálogo',
      'Fornecedores',
      'Compras',
      'Estoque',
      'Produção',
      'Página da loja',
      'Anúncios',
      'Equipe',
      'Configurações',
    ])
  })
})
