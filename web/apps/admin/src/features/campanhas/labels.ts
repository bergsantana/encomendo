import type { CampaignAudience, CampaignStatus, LeadStatus, MessageTemplateStatus, NewsConsent, WhatsAppAccount } from '@encomendo/api'

import { formatDate } from '../../format'
import { formatTime } from '../atividade/days'

/** templateStatusWord is the word of each template review status (docs/product/design-document.md, Campanhas de WhatsApp). */
export const templateStatusWord: Record<MessageTemplateStatus, string> = {
  pending: 'Em análise',
  approved: 'Aprovado',
  rejected: 'Recusado',
  paused: 'Pausado',
  disabled: 'Desativado',
}

/** templateStatusNote is the sentence under a template's row for the statuses that need one; `rejected` adds Meta's reason apart. */
export const templateStatusNote: Partial<Record<MessageTemplateStatus, string>> = {
  pending: 'A Meta analisa cada modelo, em geral em até 24 horas.',
  rejected: 'Um modelo recusado não pode ser alterado. Crie outro com um texto diferente.',
  paused: 'Pausado pela Meta porque muitas pessoas bloquearam ou ignoraram a mensagem. A Meta pode liberar de novo em algumas horas.',
  disabled: 'Desativado pela Meta por baixa qualidade. Crie outro modelo.',
}

/** campaignStatusWord is the word of each campaign status. */
export const campaignStatusWord: Record<CampaignStatus, string> = {
  draft: 'Rascunho',
  sending: 'Enviando',
  sent: 'Enviada',
  cancelled: 'Cancelada',
}

/** campaignFilters are the choices of "Mostrar" on the list: '' is "Todas". */
export const campaignFilters: readonly { value: CampaignStatus | ''; label: string }[] = [
  { value: '', label: 'Todas' },
  { value: 'draft', label: 'Rascunhos' },
  { value: 'sending', label: 'Enviando' },
  { value: 'sent', label: 'Enviadas' },
  { value: 'cancelled', label: 'Canceladas' },
]

/** isCampaignStatus narrows a value of a select back to a status the API accepts. */
export function isCampaignStatus(value: string): value is CampaignStatus {
  return Object.hasOwn(campaignStatusWord, value)
}

/** leadChoices are the statuses "Interessados" offers as an audience, in the words of the picker. */
export const leadChoices: readonly { value: LeadStatus; label: string }[] = [
  { value: 'new', label: 'Novos' },
  { value: 'talking', label: 'Em conversa' },
  { value: 'converted', label: 'Viraram pedido' },
  { value: 'lost', label: 'Perdidos' },
]

/** isLeadStatus narrows a value of a select back to an Interessado status. */
export function isLeadStatus(value: string): value is LeadStatus {
  return leadChoices.some((choice) => choice.value === value)
}

/** audienceWord says who receives, as the list and the campaign's page do. */
export function audienceWord(audience: CampaignAudience): string {
  if (audience.kind === 'all_consented') return 'Todos que aceitaram'
  if (audience.kind === 'recent_customers') return `Clientes com pedido nos últimos ${audience.days ?? ''} dias`
  const status = leadChoices.find((choice) => choice.value === audience.leadStatus)
  return `Interessados: ${status?.label ?? ''}`
}

const number = new Intl.NumberFormat('pt-BR')

/** formatCount shows a count with the thousands separator of pt-BR. */
export function formatCount(count: number): string {
  return number.format(count)
}

/** peopleWord is "1 pessoa" or "12 pessoas". */
export function peopleWord(count: number): string {
  return `${formatCount(count)} ${count === 1 ? 'pessoa' : 'pessoas'}`
}

/** qualityWord is Meta's quality of the number, in the words of "Qualidade". */
export const qualityWord: Record<NonNullable<WhatsAppAccount['quality']>, string> = {
  high: 'Alta',
  medium: 'Média',
  low: 'Baixa',
  unknown: 'Sem avaliação ainda',
}

/** consentSourceWord is where an aceite was given, as "Ver histórico" and the first line show it. */
export function consentSourceWord(consent: NewsConsent): string {
  if (consent.source === 'finalizar') return consent.order === undefined ? 'Marcou ao fazer o pedido na página da loja' : `Marcou ao fazer o pedido ${consent.order.orderNumber} na página da loja`
  if (consent.source === 'staff') return `Marcado por ${consent.givenBy?.name ?? 'a equipe'} a pedido da pessoa`
  return 'Respondeu sim no formulário do anúncio'
}

/** consentCloseWord is how an aceite ended, after "Parou em {data}:". */
export function consentCloseWord(consent: NewsConsent): string {
  switch (consent.closeSource) {
    case 'reply_stop':
      return 'respondeu Parar no WhatsApp'
    case 'staff':
      return `${consent.closedBy?.name ?? 'a equipe'} parou o envio a pedido da pessoa`
    case 'whatsapp_stop':
      return 'desligou as ofertas da loja no próprio WhatsApp'
    default:
      return 'os dados do interessado foram apagados'
  }
}

/** consentGivenLine is the first line of a receiving person: "Recebe novidades pelo WhatsApp desde {data}." */
export function consentGivenLine(consent: NewsConsent, timeZone: string | undefined): string {
  return `Recebe novidades pelo WhatsApp desde ${formatDate(consent.givenAt, timeZone)}.`
}

/** consentStoppedLine is "Parou em {data}: {como}." for the newest closed aceite. */
export function consentStoppedLine(consent: NewsConsent, timeZone: string | undefined): string {
  return `Parou em ${formatDate(consent.closedAt ?? consent.givenAt, timeZone)}: ${consentCloseWord(consent)}.`
}

/** updatedAtLine is "Atualizado às {hora}." in the store's time zone. */
export function updatedAtLine(instant: string, timeZone: string | undefined): string {
  return `Atualizado às ${formatTime(instant, timeZone)}.`
}

/** firstWord is the first word of a name, as the aceite's questions call the person: "Ana" for "Ana Souza". */
export function firstWord(name: string): string {
  return name.trim().split(/\s+/)[0] ?? ''
}
