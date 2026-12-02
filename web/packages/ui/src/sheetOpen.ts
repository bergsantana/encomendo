/**
 * sheetOpen is the one signal that something covers the bottom of a phone
 * screen: a full-screen sheet (BaseDialog) or a workshop screen with its own
 * sticky bottom bar (Estoque "Contagem"). The admin's bottom navigation bar
 * reads it and steps aside, so two bars never stack.
 *
 * It is a counter, not a flag: two sheets can be open at once, and the bar
 * comes back only when the last one goes.
 */
import { computed, type ComputedRef, onBeforeUnmount, ref, toValue, type MaybeRefOrGetter, watch } from 'vue'

const holds = ref(0)

/** useSheetOpen is true while any component holds the bottom of the screen with `useHoldSheet`. */
export function useSheetOpen(): ComputedRef<boolean> {
  return computed(() => holds.value > 0)
}

/**
 * useHoldSheet counts the calling component as covering the bottom of the
 * screen while `active` is true, and always lets go when the component
 * unmounts, so a screen closed in the middle of a sheet cannot leave the bar
 * hidden for good. Call it from `setup`.
 */
export function useHoldSheet(active: MaybeRefOrGetter<boolean>): void {
  let held = false
  const hold = (on: boolean): void => {
    if (on === held) return
    held = on
    holds.value += on ? 1 : -1
  }
  watch(() => toValue(active), hold, { immediate: true })
  onBeforeUnmount(() => hold(false))
}
