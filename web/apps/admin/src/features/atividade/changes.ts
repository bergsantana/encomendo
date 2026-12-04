import type { AuditChange, AuditValue } from '@encomendo/api'

import { formatCivilDate, formatDate, formatMoney } from '../../format'
import { formatTime } from './days'

const empty = 'vazio'

/**
 * formatValue writes one side of a change as a person reads it: "vazio" for
 * an absent, null or blank value, "Sim" or "Não" for a yes-or-no, money from
 * integer cents with the row's currency (BRL when none), dates as dd/mm/aaaa,
 * date and time as dd/mm/aaaa hh:mm in the store's time zone, a percent from
 * hundredths of a percent ("12,5%"), a list joined with commas. Anything
 * else is shown as plain text: it can be what a client typed on the store
 * page, so it is never read as HTML.
 */
export function formatValue(change: Pick<AuditChange, 'kind' | 'currency'>, value: AuditValue | undefined, timeZone?: string): string {
  if (value === undefined || value === null || value === '') return empty
  if (Array.isArray(value)) return value.length === 0 ? empty : value.join(', ')
  switch (change.kind) {
    case 'bool':
      return value === true || value === 'true' ? 'Sim' : 'Não'
    case 'money':
      return typeof value === 'number' ? formatMoney(value, change.currency ?? 'BRL') : String(value)
    case 'date':
      return typeof value === 'string' ? formatCivilDate(value.slice(0, 10)) : String(value)
    case 'datetime':
      return typeof value === 'string' ? formatInstant(value, timeZone) : String(value)
    case 'number':
      return typeof value === 'number' ? new Intl.NumberFormat('pt-BR').format(value) : String(value)
    case 'percent':
      return typeof value === 'number' && Number.isInteger(value) ? formatBasisPoints(value) : String(value)
    default:
      return String(value)
  }
}

/** formatBasisPoints writes hundredths of a percent as pt-BR, from integers only: 1250 is "12,5%", 1000 is "10%". */
function formatBasisPoints(bp: number): string {
  const sign = bp < 0 ? '-' : ''
  const abs = Math.abs(bp)
  const whole = Math.trunc(abs / 100)
  const hundredths = String(abs % 100).padStart(2, '0').replace(/0+$/, '')
  return hundredths === '' ? `${sign}${whole}%` : `${sign}${whole},${hundredths}%`
}

function formatInstant(iso: string, timeZone: string | undefined): string {
  if (Number.isNaN(new Date(iso).getTime())) return iso
  try {
    return `${formatDate(iso, timeZone)} ${formatTime(iso, timeZone)}`
  } catch (failure) {
    if (!(failure instanceof RangeError)) throw failure
    return `${formatDate(iso)} ${formatTime(iso, undefined)}`
  }
}

/**
 * labelText is a field's name for this store: the token `{Montagem}` in a
 * label is the store's own word for its last step (Montagem, Instalação …),
 * as Configurações words "Dias de {Montagem}".
 */
export function labelText(label: string, assembly: string): string {
  return label.replaceAll('{Montagem}', assembly)
}

/**
 * changeText writes one change as the design document words it: "{campo}:
 * {de} → {para}"; an insert is "{campo}: {para}" and a delete "{campo}: {de}".
 * A change to a child of the subject says whose first: "Item Guidão: Situação:
 * A comprar → Comprado".
 */
export function changeText(change: AuditChange, words: { assembly: string }, timeZone?: string): string {
  const field = labelText(change.label, words.assembly)
  const part = change.part === undefined || change.part === '' ? '' : `${change.part}: `
  const from = formatValue(change, change.from, timeZone)
  const to = formatValue(change, change.to, timeZone)
  if (change.row === 'insert') return `${part}${field}: ${to}`
  if (change.row === 'delete') return `${part}${field}: ${from}`
  return `${part}${field}: ${from} → ${to}`
}
