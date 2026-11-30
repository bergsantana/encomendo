import type { AuditEntry } from '@encomendo/api'
import { describe, expect, it } from 'vitest'

import { formatTime, groupByDay } from './days'

function at(iso: string, id = iso): AuditEntry {
  return {
    id,
    at: iso,
    actor: { kind: 'system' },
    action: 'changed',
    area: 'pedidos',
    subject: { kind: 'order', label: 'P-0231' },
    changes: [{ row: 'update', field: 'f', label: 'Campo', kind: 'text', from: 'a', to: 'b' }],
  }
}

// 2026-11-29 15:00 in São Paulo (UTC-3).
const now = new Date('2026-11-29T18:00:00Z')
const zone = 'America/Sao_Paulo'

describe('grouping by day in the store\'s time zone', () => {
  it('names today, yesterday and older days by date, keeping the order', () => {
    const groups = groupByDay([at('2026-11-29T17:32:00Z', 'a'), at('2026-11-29T12:00:00Z', 'b'), at('2026-11-28T20:00:00Z', 'c'), at('2026-11-20T20:00:00Z', 'd')], zone, now)

    expect(groups.map((group) => [group.title, group.entries.map((entry) => entry.id)])).toEqual([
      ['Hoje', ['a', 'b']],
      ['Ontem', ['c']],
      ['20/11/2026', ['d']],
    ])
  })

  it('uses the store\'s day, not the viewer\'s or UTC', () => {
    // 01:30 UTC on the 29th is still the 28th at 22:30 in São Paulo: yesterday.
    const [group] = groupByDay([at('2026-11-29T01:30:00Z')], zone, now)

    expect(group?.title).toBe('Ontem')
    expect(group?.day).toBe('2026-11-28')
  })

  it('finds yesterday across a month end', () => {
    const [group] = groupByDay([at('2026-11-30T12:00:00Z')], zone, new Date('2026-12-01T12:00:00Z'))

    expect(group?.title).toBe('Ontem')
  })

  it('has no groups for no entries', () => {
    expect(groupByDay([], zone, now)).toEqual([])
  })
})

describe('the time of an entry', () => {
  it('is the store\'s clock, as "14:32"', () => {
    expect(formatTime('2026-11-29T17:32:00Z', zone)).toBe('14:32')
    expect(formatTime('2026-11-29T03:05:00Z', zone)).toBe('00:05')
  })
})
