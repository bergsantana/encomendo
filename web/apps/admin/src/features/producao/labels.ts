import type { ProductionWeek } from '@encomendo/api'

import { formatCivilDate } from '../../format'

/*
 * The words of Produção, as docs/product/design-document.md writes them
 * ("Milestone 6 screens", Produção). A sentence the document does not give is
 * marked "not in the design document" and worded in its style.
 */

/** conflictMessage is what a move of a job that someone else moved first says (`version_conflict`); "Recarregar" goes with it. */
export const conflictMessage = 'Outra pessoa mexeu neste trabalho. Recarregue para ver a versão atual.'

/** productionOffMessage is the screen of a store that turned Produção própria off while it was open (`production_disabled`); "Ir para Hoje" goes with it. */
export const productionOffMessage = 'A Produção própria está desligada nesta loja.'

/** loadingMessage is shown while the board is read. */
export const loadingMessage = 'Carregando a produção…'

/** emptyBoardMessage is the board with no job in any column. */
export const emptyBoardMessage = 'Nada para produzir agora.'

/** queueHint is the line under "Na fila". */
export const queueHint = 'Os trabalhos entram na fila quando o cliente paga o sinal.'

/** alreadyAssignedMessage is the refusal of "Pegar" or "Escolher responsável" on a job someone took first (`already_assigned`). */
export const alreadyAssignedMessage = 'Este trabalho já tem responsável.'

/** noCapacityMessage is "Semanas" of a store with no weekly capacity; "Configurações" is a link for the Dono, written after it. */
export const noCapacityMessage = 'Sem limite por semana. Defina a capacidade em'

/** notAssigneeMessage is the refusal of "Largar" by someone who is not the responsável (`not_assignee`); not in the design document. */
export const notAssigneeMessage = 'Só o responsável pode largar este trabalho.'

/** movedElsewhereMessage is a move the job's place no longer allows (`invalid_item_move`, `last_stage`, `not_last_stage`); not in the design document. */
export const movedElsewhereMessage = 'Este trabalho não está mais onde estava. Recarregue para ver a versão atual.'

/** orderClosedMessage is a job of an order handed over or cancelled meanwhile (`order_closed`); not in the design document. */
export const orderClosedMessage = 'O pedido deste trabalho foi entregue ou cancelado. Recarregue para ver a situação atual.'

/** teamLoadingMessage is shown while "Escolher responsável" reads the team; not in the design document. */
export const teamLoadingMessage = 'Carregando a equipe…'

/** noTeamMessage is "Escolher responsável" with nobody who can make jobs; not in the design document. */
export const noTeamMessage = 'Nenhuma pessoa da equipe pode ser responsável.'

/** emptyColumnMessage is a board column with no job; not in the design document. */
export const emptyColumnMessage = 'Nenhum trabalho aqui.'

/** emptyWeekMessage is a week of "Semanas" with no job; not in the design document. */
export const emptyWeekMessage = 'Nenhum trabalho nesta semana.'

/** defectNoteMessage asks for the "O que houve?" of "Com defeito". */
export function defectNoteMessage(name: string): string {
  return `Conte o que houve com ${name}.`
}

/** movedMessage is the notice after "Iniciar" or "Mover para": "Mesa em Corte.", or "Mesa pronto." at Pronto. */
export function movedMessage(name: string, stage: string | null): string {
  return stage === null ? `${name} pronto.` : `${name} em ${stage}.`
}

/** backMessage is the notice after "Voltar para" and after "Com defeito": "Mesa voltou para Corte."; the second is the document's, the first follows it. */
export function backMessage(name: string, stage: string): string {
  return `${name} voltou para ${stage}.`
}

/** assignedMessage is the notice after "Escolher responsável". */
export function assignedMessage(person: string, name: string): string {
  return `${person} é o responsável por ${name}.`
}

/** unassignedMessage is the notice after "Tirar responsável"; not in the design document. */
export function unassignedMessage(name: string): string {
  return `${name} ficou sem responsável.`
}

/** tookMessage is the notice after "Pegar". */
export function tookMessage(name: string): string {
  return `Você pegou ${name}.`
}

/** droppedMessage is the notice after "Largar". */
export function droppedMessage(name: string): string {
  return `Você largou ${name}.`
}

/** weekTitle is "Semana de 30/11/2026 a 06/12/2026". */
export function weekTitle(week: Pick<ProductionWeek, 'start' | 'end'>): string {
  return `Semana de ${formatCivilDate(week.start)} a ${formatCivilDate(week.end)}`
}

/** weekUsed is "12 de 40 unidades"; with no capacity, "12 unidades" (Hoje's wording for a store with no limit). */
export function weekUsed(used: number, capacity: number | null): string {
  return capacity === null ? `${used} unidades` : `${used} de ${capacity} unidades`
}

/** weekJob is one job of a week: "2× Mesa de jantar · P-0231". */
export function weekJob(job: { units: number; name: string; orderNumber: string }): string {
  return `${job.units}× ${job.name} · ${job.orderNumber}`
}
