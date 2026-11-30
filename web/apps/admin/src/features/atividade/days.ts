import type { AuditEntry } from '@encomendo/api'

import { formatCivilDate, storeDay } from '../../format'

/** DayGroup is the entries of one calendar day, under "Hoje", "Ontem" or the date. */
export interface DayGroup {
  /** day is the store's calendar day, "YYYY-MM-DD". */
  day: string
  title: string
  entries: AuditEntry[]
}

function previous(day: string): string {
  const date = new Date(`${day}T12:00:00Z`)
  date.setUTCDate(date.getUTCDate() - 1)
  return date.toISOString().slice(0, 10)
}

/**
 * groupByDay keeps the entries in the order they came (newest first) and
 * puts them under their day in the store's time zone: "Hoje", "Ontem" or
 * dd/mm/aaaa. `now` is a parameter so a test can fix the clock; the client
 * reads its clock only to name today, as Hoje's timeline does.
 */
export function groupByDay(entries: readonly AuditEntry[], timeZone: string | undefined, now: Date = new Date()): DayGroup[] {
  const today = storeDay(timeZone, now)
  const yesterday = previous(today)
  const groups: DayGroup[] = []
  for (const entry of entries) {
    const day = storeDay(timeZone, new Date(entry.at))
    const last = groups[groups.length - 1]
    if (last?.day === day) {
      last.entries.push(entry)
      continue
    }
    groups.push({ day, title: day === today ? 'Hoje' : day === yesterday ? 'Ontem' : formatCivilDate(day), entries: [entry] })
  }
  return groups
}

/** formatTime shows the time of day of an instant in the store's time zone, such as "14:32". */
export function formatTime(iso: string, timeZone: string | undefined): string {
  const options: Intl.DateTimeFormatOptions = { hour: '2-digit', minute: '2-digit', hourCycle: 'h23' }
  try {
    return new Intl.DateTimeFormat('pt-BR', { ...options, timeZone }).format(new Date(iso))
  } catch (failure) {
    if (!(failure instanceof RangeError)) throw failure
    return new Intl.DateTimeFormat('pt-BR', options).format(new Date(iso))
  }
}
