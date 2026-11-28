import type { StockCountRequest, StockItem } from '@encomendo/api'

import { countBelowReservedMessage, stockName, wholeNumberMessage } from './labels'

/** maxCounted is the largest quantity the API takes for one item (`counted`, `onHand`). */
export const maxCounted = 1_000_000

const wholeNumber = /^\d{1,7}$/

/**
 * parseWhole reads what a person typed as a whole number from 0 to 1000000,
 * or null when it is empty, has anything but digits, or is out of range.
 */
export function parseWhole(text: string): number | null {
  const typed = text.trim()
  if (!wholeNumber.test(typed)) return null
  const value = Number(typed)
  return value > maxCounted ? null : value
}

/**
 * countedValue is the quantity typed for an item: null when nothing was typed
 * (the row is left out of the count), NaN when what was typed is not a whole
 * number in range (the row is wrong).
 */
export function countedValue(text: string | undefined): number | null {
  if (text === undefined || text.trim() === '') return null
  return parseWhole(text) ?? Number.NaN
}

/** difference is counted less what the system has, or null when the row was not counted (or is wrong). */
export function difference(item: Pick<StockItem, 'onHand'>, text: string | undefined): number | null {
  const counted = countedValue(text)
  if (counted === null || Number.isNaN(counted)) return null
  return counted - item.onHand
}

/** differences are the rows whose counted quantity is not what the system has; only they become adjustments. */
export function differences(items: readonly StockItem[], typed: Readonly<Record<string, string>>): { item: StockItem; delta: number }[] {
  const found: { item: StockItem; delta: number }[] = []
  for (const item of items) {
    const delta = difference(item, typed[item.id])
    if (delta !== null && delta !== 0) found.push({ item, delta })
  }
  return found
}

/**
 * rowProblems checks every counted row before anything is sent: a typed value
 * must be a whole number, and not below what paid orders hold (the API checks
 * it again, `400 invalid` on `lines[i].counted`). The answer is by stock item id.
 */
export function rowProblems(items: readonly StockItem[], typed: Readonly<Record<string, string>>): Record<string, string> {
  const problems: Record<string, string> = {}
  for (const item of items) {
    const counted = countedValue(typed[item.id])
    if (counted === null) continue
    if (Number.isNaN(counted)) problems[item.id] = wholeNumberMessage
    else if (counted < item.reserved) problems[item.id] = countBelowReservedMessage(stockName(item), item.reserved)
  }
  return problems
}

/**
 * countRequest is the body of "Salvar contagem": a line for every row that
 * was counted, each with the version it was read at. Rows that match what the
 * system has are sent too, so an item that moved meanwhile is noticed
 * (`stock_moved`) instead of being trusted; the server adjusts only the
 * differences. Rows left empty are not sent.
 */
export function countRequest(items: readonly StockItem[], typed: Readonly<Record<string, string>>): StockCountRequest {
  const lines: StockCountRequest['lines'] = []
  for (const item of items) {
    const counted = countedValue(typed[item.id])
    if (counted !== null && !Number.isNaN(counted)) lines.push({ stockItemId: item.id, counted, version: item.version })
  }
  return { lines }
}
