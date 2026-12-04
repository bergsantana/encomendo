import type { AdIssue, AdKind, AdSchedule, AdStatus, AdSummary, AdTarget } from '@encomendo/api'

import { formatCivilDate, formatMoney } from '../../format'

/** statusWord is the word of each ad status, the six of "Anúncios" (ADR 0043). */
export const statusWord: Record<AdStatus, string> = {
  draft: 'Rascunho',
  in_review: 'Em análise',
  active: 'Ativo',
  paused: 'Pausado',
  ended: 'Encerrado',
  rejected: 'Recusado',
}

/** kindWord is the word of each kind of ad. */
export const kindWord: Record<AdKind, string> = {
  traffic: 'Visitar a página',
  whatsapp: 'Conversar no WhatsApp',
  lead_form: 'Formulário',
}

/** kindHint is the sentence under each kind in step 2 of "Novo anúncio". */
export const kindHint: Record<AdKind, string> = {
  traffic: 'Leva para a página do item na sua loja.',
  whatsapp: 'Abre uma conversa com a loja no WhatsApp.',
  lead_form: 'A pessoa deixa nome e WhatsApp sem sair do Facebook ou do Instagram. Os contatos chegam em Interessados.',
}

/** kinds lists the kinds in the order step 2 offers them. */
export const kinds: readonly AdKind[] = ['traffic', 'whatsapp', 'lead_form']

/** statusFilters are the choices of "Mostrar": the value is the API's status, '' is "Todos". */
export const statusFilters: readonly { value: AdStatus | ''; label: string }[] = [
  { value: '', label: 'Todos' },
  { value: 'active', label: 'Ativos' },
  { value: 'in_review', label: 'Em análise' },
  { value: 'paused', label: 'Pausados' },
  { value: 'ended', label: 'Encerrados' },
  { value: 'rejected', label: 'Recusados' },
  { value: 'draft', label: 'Rascunhos' },
]

/** isAdStatus narrows a value of a select back to a status the API accepts. */
export function isAdStatus(value: string): value is AdStatus {
  return Object.hasOwn(statusWord, value)
}

/** issueMessage is what the screen says when Meta does not deliver an approved ad. */
export const issueMessage: Record<AdIssue, string> = {
  billing: 'A Meta não está mostrando o anúncio: confira a forma de pagamento da conta de anúncios na Meta.',
  account_disabled: 'A conta de anúncios está desativada na Meta.',
}

/** targetWord says what an ad shows: the item's or kit's name, "Monte o seu" or "Página da loja". */
export function targetWord(target: AdTarget): string {
  if (target.kind === 'build') return 'Monte o seu'
  if (target.kind === 'page') return 'Página da loja'
  return target.name ?? (target.kind === 'kit' ? 'Kit' : 'Item')
}

/** datesWord is "{início} a {fim}", or "Desde {início}" without an end. */
export function datesWord(schedule: AdSchedule): string {
  const start = formatCivilDate(schedule.start)
  return schedule.end === undefined ? `Desde ${start}` : `${start} a ${formatCivilDate(schedule.end)}`
}

const number = new Intl.NumberFormat('pt-BR')

/** formatCount shows a count with the thousands separator of pt-BR. */
export function formatCount(count: number): string {
  return number.format(count)
}

const resultWords = {
  clicks: ['clique', 'cliques'],
  conversations: ['conversa', 'conversas'],
  leads: ['contato', 'contatos'],
} as const

/** keyResultWord is the kind's main result as the list shows it: "12 cliques", "1 conversa", "0 contatos". */
export function keyResultWord(result: AdSummary['keyResult']): string {
  const [one, many] = resultWords[result.metric]
  return `${formatCount(result.count)} ${result.count === 1 ? one : many}`
}

/** ordersCount is "1 pedido" or "12 pedidos": the orders of an ad, counted from the store's own orders (ADR 0043, phase 4). */
export function ordersCount(count: number): string {
  return `${formatCount(count)} ${count === 1 ? 'pedido' : 'pedidos'}`
}

/** ordersWord is the list's "{n} pedidos · R$ {valor}", or "Nenhum pedido ainda" when there is none. */
export function ordersWord(count: number, value: AdSummary['ordersValue']): string {
  if (count === 0) return 'Nenhum pedido ainda'
  return `${ordersCount(count)} · ${formatMoney(value.cents, value.currency)}`
}
