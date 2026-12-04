import { type ComponentPublicInstance, onBeforeUnmount, ref, type Ref, watch } from 'vue'

/**
 * useElementHeight follows the height of an element, or of a component's root
 * element, in pixels: 0 while there is none. The store page uses it to leave
 * room above its fixed cart bar for the measuring notice, and under the notice
 * at the end of the page. Without `ResizeObserver` (jsdom) it stays 0.
 */
export function useElementHeight(target: Ref<ComponentPublicInstance | HTMLElement | null>): Ref<number> {
  const height = ref(0)
  if (typeof ResizeObserver === 'undefined') return height
  const observer = new ResizeObserver(() => {
    const found = target.value
    const element = found instanceof HTMLElement ? found : (found?.$el as unknown)
    height.value = element instanceof HTMLElement ? element.offsetHeight : 0
  })
  let watched: Element | null = null
  watch(
    target,
    (found) => {
      const element = found instanceof HTMLElement ? found : (found?.$el as unknown)
      const next = element instanceof HTMLElement ? element : null
      if (watched !== null) observer.unobserve(watched)
      watched = next
      if (next === null) height.value = 0
      else observer.observe(next)
    },
    { immediate: true, flush: 'post' },
  )
  onBeforeUnmount(() => observer.disconnect())
  return height
}

/** clearanceGap is the air, in pixels, kept between a focused field and the bar. */
const clearanceGap = 8

/**
 * useScrollClearance keeps what is fixed over the foot of the page from hiding a
 * focused field: it sets `scroll-padding-bottom` on the page's scroller to the
 * height given (plus a small gap), so the browser's own scroll to a focused input
 * or a Tab stop stops above the measuring notice (a phone's keyboard shrinks the
 * visible page, and the bar can be most of what is left). It lets go on unmount.
 */
export function useScrollClearance(height: Ref<number>): void {
  const root = document.documentElement
  watch(
    height,
    (pixels) => {
      if (pixels > 0) root.style.scrollPaddingBottom = `${pixels + clearanceGap}px`
      else root.style.removeProperty('scroll-padding-bottom')
    },
    { immediate: true },
  )
  onBeforeUnmount(() => root.style.removeProperty('scroll-padding-bottom'))
}
