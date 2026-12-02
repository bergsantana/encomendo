import type { StoreCategory, StoreItem } from '@encomendo/api'

import { safeUrl } from '../../format'

/** CategoryEntry is one category of the page with what a style draws for it. */
export interface CategoryEntry {
  id: string
  name: string
  /** count is how many items of the page the category holds. */
  count: number
  /** photo is the first photo of the first item of the category that passes `safeUrl`, or undefined. */
  photo: string | undefined
}

/**
 * categoryEntries lists the categories that have at least one item on the
 * page, each with its first usable item photo. A category with no photo gets
 * none: a style shows its name as text, never a stock or drawn image
 * (ADR 0036). Photo tiles and the category strip share it.
 */
export function categoryEntries(categories: StoreCategory[], items: StoreItem[]): CategoryEntry[] {
  return categories
    .map((category) => {
      const own = items.filter((item) => item.categoryId === category.id)
      const photo = own.map((item) => safeUrl(item.photos[0]?.url)).find((url) => url !== undefined)
      return { id: category.id, name: category.name, count: own.length, photo }
    })
    .filter((entry) => entry.count > 0)
}
