import { nextTick, type Ref, ref, watch } from 'vue'

/** RowAction names the control of a row that `focusRow` can put the keyboard on. */
type RowAction = 'up' | 'down' | 'remove'

/**
 * useListRows gives each row of an editable, ordered list a client-side id
 * that follows the row when it moves, and puts the keyboard where the owner
 * expects after a change. A row keyed by its position keeps the focus on the
 * old row's button after "Subir" and loses it after "Remover"; keyed by this
 * id the DOM node travels with the row. The ids live beside the draft, never
 * in it, so they cannot reach the API (it rejects unknown fields).
 *
 * The markup carries the hooks: a row has `data-row-id`, its first field is
 * the first input, select or textarea in it, `RowActions` buttons carry
 * `data-row-action`, and the add button `data-list-add`.
 */
export function useListRows(root: Ref<HTMLElement | null>, count: () => number) {
  let counter = 0
  const fresh = (): number => ++counter
  const ids = ref<number[]>(Array.from({ length: count() }, fresh))

  // The draft can change from outside (a save, "Descartar"): follow its length.
  watch(count, (length) => {
    if (ids.value.length < length) ids.value = [...ids.value, ...Array.from({ length: length - ids.value.length }, fresh)]
    else if (ids.value.length > length) ids.value = ids.value.slice(0, length)
  })

  const rowElement = (id: number | undefined): HTMLElement | null => (id === undefined ? null : (root.value?.querySelector<HTMLElement>(`[data-row-id="${id}"]`) ?? null))

  function focusable(element: Element | null): element is HTMLElement {
    return element instanceof HTMLElement && !(element instanceof HTMLButtonElement && element.disabled)
  }

  function focusField(id: number | undefined): boolean {
    const field = rowElement(id)?.querySelector('input, select, textarea') ?? null
    if (!focusable(field)) return false
    field.focus()
    return true
  }

  function focusAction(id: number, ...actions: RowAction[]): void {
    for (const action of actions) {
      const button = rowElement(id)?.querySelector(`[data-row-action="${action}"]`) ?? null
      if (!focusable(button)) continue
      button.focus()
      return
    }
  }

  /** added makes an id for a row appended to the draft and focuses its first field once drawn. */
  async function added(): Promise<void> {
    const id = fresh()
    ids.value = [...ids.value, id]
    await nextTick()
    focusField(id)
  }

  /** removed drops the id of row `index` and focuses the row that took its place, else the add button, else the row before. */
  async function removed(index: number): Promise<void> {
    ids.value = ids.value.filter((_, position) => position !== index)
    await nextTick()
    if (focusField(ids.value[index])) return
    const add = root.value?.querySelector('[data-list-add]') ?? null
    if (focusable(add)) add.focus()
    else focusField(ids.value[index - 1])
  }

  /** moved swaps the ids of row `index` and its neighbour and keeps the focus on the same button of the row that moved, or on the other one when this one is now disabled. */
  async function moved(index: number, by: -1 | 1): Promise<void> {
    const list = [...ids.value]
    const id = list[index]
    const other = list[index + by]
    if (id === undefined || other === undefined) return
    list[index] = other
    list[index + by] = id
    ids.value = list
    await nextTick()
    if (by === -1) focusAction(id, 'up', 'down')
    else focusAction(id, 'down', 'up')
  }

  return { ids, added, removed, moved }
}
