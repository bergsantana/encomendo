import type { Today } from '@encomendo/api'

/** Need is one order entry of "Precisa de você", as the server sent it. */
export type Need = Today['needsYou'][number]

/** GroupedNeed is a Need plus how many server entries it stands for: more than 1 only for late and at-risk items of one order. */
export type GroupedNeed = Need & { count: number }

/**
 * groupAlertNeeds gives one row per order for the items that are late and one
 * for the items that may be late: an order with three late items is one thing
 * to resolve, not three. The row sits where its first entry was, so the
 * server's urgency order holds; every other kind passes through untouched.
 * The server's entries are not changed.
 */
export function groupAlertNeeds(needs: readonly Need[]): GroupedNeed[] {
  const rows: GroupedNeed[] = []
  const firstOfGroup = new Map<string, GroupedNeed>()
  for (const need of needs) {
    const row: GroupedNeed = { ...need, count: 1 }
    if (need.kind !== 'late' && need.kind !== 'at_risk') {
      rows.push(row)
      continue
    }
    const key = `${need.kind}:${need.order.id}`
    const first = firstOfGroup.get(key)
    if (first === undefined) {
      firstOfGroup.set(key, row)
      rows.push(row)
    } else {
      first.count += 1
    }
  }
  return rows
}
