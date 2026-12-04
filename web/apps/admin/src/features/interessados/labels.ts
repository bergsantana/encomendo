import type { LeadEntry, LeadStatus, LeadSummary } from '@encomendo/api'

/** statusWord is the word of each Interessado status (docs/product/design-document.md, Interessados). */
export const statusWord: Record<LeadStatus, string> = {
  new: 'Novo',
  talking: 'Em conversa',
  converted: 'Virou pedido',
  lost: 'Perdido',
}

/** statusFilters are the choices of "Status" on the list: '' is "Todos". */
export const statusFilters: readonly { value: LeadStatus | ''; label: string }[] = [
  { value: '', label: 'Todos' },
  { value: 'new', label: 'Novos' },
  { value: 'talking', label: 'Em conversa' },
  { value: 'converted', label: 'Viraram pedido' },
  { value: 'lost', label: 'Perdidos' },
]

/** isLeadStatus narrows a value of a select or of the address back to a status the API accepts. */
export function isLeadStatus(value: unknown): value is LeadStatus {
  return typeof value === 'string' && Object.hasOwn(statusWord, value)
}

/** allowedMoves are the moves staff may make from each status (the server decides again); "Novo" is never chosen by hand. */
export const allowedMoves: Record<LeadStatus, readonly Exclude<LeadStatus, 'new'>[]> = {
  new: ['talking', 'converted', 'lost'],
  talking: ['converted', 'lost'],
  lost: ['talking'],
  converted: [],
}

/** sourceWord is where the Interessado came from: "Formulário do anúncio {nome}", "Formulário da Meta" or "Cadastrado pela equipe". */
export function sourceWord(source: LeadSummary['source']): string {
  if (source.kind === 'staff') return 'Cadastrado pela equipe'
  return source.ad === undefined ? 'Formulário da Meta' : `Formulário do anúncio ${source.ad.name}`
}

/** entryWord is one line of "Histórico". The answers of a form are listed apart; a note's text is part of its line, and once the data are erased the note keeps only who added it. */
export function entryWord(entry: LeadEntry): string {
  const by = entry.by?.name ?? ''
  switch (entry.kind) {
    case 'form':
      return entry.ad === undefined ? 'Preencheu um formulário da Meta' : `Preencheu o formulário do anúncio ${entry.ad.name}`
    case 'created':
      return `${by} cadastrou o interessado`
    case 'status':
      if (entry.order !== undefined) return `Virou pedido ${entry.order.orderNumber}`
      if (entry.by === undefined) return 'Voltou para Novo: preencheu o formulário de novo'
      return `${by} mudou para ${entry.to === undefined ? '' : statusWord[entry.to]}`
    case 'note':
      return entry.text === undefined ? `${by} adicionou uma observação` : `${by}: ${entry.text}`
    case 'edited':
      return `${by} corrigiu os dados`
    case 'anonymized':
      return entry.by === undefined ? 'Os dados foram apagados' : `${by} apagou os dados`
  }
}

/** optInWord is the answer to the form's opt-in question, as the history shows it. */
export function optInWord(optIn: boolean): string {
  return `Quer receber novidades pelo WhatsApp: ${optIn ? 'Sim' : 'Não'}`
}
