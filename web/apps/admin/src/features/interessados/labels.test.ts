import type { LeadEntry } from '@encomendo/api'
import { describe, expect, it } from 'vitest'

import { allowedMoves, entryWord, isLeadStatus, optInWord, sourceWord, statusFilters, statusWord } from './labels'

describe('the words of Interessados', () => {
  it('names the four statuses and the five filters', () => {
    expect(statusWord).toEqual({ new: 'Novo', talking: 'Em conversa', converted: 'Virou pedido', lost: 'Perdido' })
    expect(statusFilters.map((filter) => filter.label)).toEqual(['Todos', 'Novos', 'Em conversa', 'Viraram pedido', 'Perdidos'])
  })

  it('knows a status from any other text', () => {
    expect(isLeadStatus('talking')).toBe(true)
    expect(isLeadStatus('toString')).toBe(false)
    expect(isLeadStatus(undefined)).toBe(false)
  })

  it('never offers "Novo" as a move, and nothing from "Virou pedido"', () => {
    for (const moves of Object.values(allowedMoves)) expect(moves as readonly string[]).not.toContain('new')
    expect(allowedMoves.converted).toEqual([])
    expect(allowedMoves.lost).toEqual(['talking'])
  })

  it('says where each Interessado came from', () => {
    expect(sourceWord({ kind: 'staff' })).toBe('Cadastrado pela equipe')
    expect(sourceWord({ kind: 'meta_form' })).toBe('Formulário da Meta')
    expect(sourceWord({ kind: 'meta_form', ad: { id: 'a', name: 'Banco' } })).toBe('Formulário do anúncio Banco')
  })

  it('words the opt-in answer', () => {
    expect(optInWord(true)).toBe('Quer receber novidades pelo WhatsApp: Sim')
    expect(optInWord(false)).toBe('Quer receber novidades pelo WhatsApp: Não')
  })

  it.each([
    [{ kind: 'status', at: 'x', to: 'lost', by: { id: 'u', name: 'Marta' } }, 'Marta mudou para Perdido'],
    [{ kind: 'status', at: 'x', to: 'new' }, 'Voltou para Novo: preencheu o formulário de novo'],
    [{ kind: 'anonymized', at: 'x', by: { id: 'u', name: 'Marta' } }, 'Marta apagou os dados'],
    [{ kind: 'anonymized', at: 'x' }, 'Os dados foram apagados'],
    [{ kind: 'note', at: 'x', by: { id: 'u', name: 'Marta' } }, 'Marta adicionou uma observação'],
  ] as [LeadEntry, string][])('words %j', (entry, words) => {
    expect(entryWord(entry)).toBe(words)
  })
})
