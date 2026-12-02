import type { SectionTarget } from '@encomendo/api'
import { fitAnchor, sectionAnchors } from '@encomendo/storefront'
import { nextTick } from 'vue'
import { useRoute, useRouter, type RouteLocationRaw } from 'vue-router'

/** prefersReducedMotion says the client asked for no animation, so a scroll jumps. */
export function prefersReducedMotion(): boolean {
  return typeof window.matchMedia === 'function' && window.matchMedia('(prefers-reduced-motion: reduce)').matches
}

/**
 * focusAnchor scrolls the home section with this id into view and moves focus
 * to it, so a keyboard or screen reader client lands where the link said. The
 * block is not a control, so it is made focusable with `tabindex="-1"` (never
 * a tab stop). It returns false when the page has no such block.
 */
export function focusAnchor(id: string): boolean {
  const element = document.getElementById(id)
  if (element === null) return false
  if (!element.hasAttribute('tabindex')) element.setAttribute('tabindex', '-1')
  element.scrollIntoView({ behavior: prefersReducedMotion() ? 'auto' : 'smooth', block: 'start' })
  element.focus({ preventScroll: true })
  return true
}

/**
 * focusMainHeading moves focus to the first heading of the screen's `main`, so
 * a keyboard client who followed a link to another screen (Monte o seu) lands
 * at its start, not on the link they left. The heading may not be drawn yet
 * (the catalog is still loading): it waits for it, for up to `waitMs`, and
 * gives up when the client has already moved focus elsewhere on the page. It
 * returns a function that stops the wait.
 */
export function focusMainHeading(waitMs = 3000): () => void {
  const main = document.querySelector('main')
  if (main === null) return () => undefined
  const stillFree = (): boolean => {
    const active = document.activeElement
    return active === null || active === document.body || !main.contains(active)
  }
  const focusIt = (): boolean => {
    const heading = main.querySelector<HTMLElement>('h1, h2')
    if (heading === null) return false
    if (!heading.hasAttribute('tabindex')) heading.setAttribute('tabindex', '-1')
    heading.focus({ preventScroll: true })
    return true
  }
  if (focusIt()) return () => undefined
  const observer = new MutationObserver(() => {
    if (!stillFree() || focusIt()) stop()
  })
  const timer = window.setTimeout(() => stop(), waitMs)
  function stop(): void {
    observer.disconnect()
    window.clearTimeout(timer)
  }
  observer.observe(main, { childList: true, subtree: true })
  return stop
}

/**
 * useSectionNavigation is how the header's links, the hero's button and the
 * strip reach a section of the store page (ADR 0037). "Kits prontos" and
 * "Monte o seu" are routes; "Acompanhar pedido", "Sobre a loja" and the
 * footer are anchors on the home page: from the home the page scrolls to
 * the block and focuses it, from any other screen it goes home with the hash
 * and the router's hash scroll does the rest. `hrefs` keep every link a real
 * link, so a new tab opens the same place.
 */
export function useSectionNavigation() {
  const router = useRouter()
  const route = useRoute()

  const locations: Record<SectionTarget, RouteLocationRaw> = {
    kits: { name: 'home', query: { secao: 'kits' } },
    build: { name: 'monte' },
    tracking: { name: 'home', hash: `#${sectionAnchors.tracking}` },
    about: { name: 'home', hash: `#${sectionAnchors.about}` },
    footer: { name: 'home', hash: `#${sectionAnchors.footer}` },
  }

  /** hrefs are the address of each section target. The footer is on every page, so its link is the anchor itself. */
  function hrefs(): Record<SectionTarget, string> {
    return {
      kits: router.resolve(locations.kits).href,
      build: router.resolve(locations.build).href,
      tracking: router.resolve(locations.tracking).href,
      about: router.resolve(locations.about).href,
      footer: `#${sectionAnchors.footer}`,
    }
  }

  /**
   * go opens the section: its route, or the anchor on the home page. Kits
   * prontos is the home's kits view: the page lands on the kits, or on the
   * fit question while it is unanswered, since the kits come only after it.
   * The router keeps the scroll position for that query-only change
   * (`storeScrollBehavior`), so this scroll is the last one. Monte o seu is
   * another screen: focus moves to its heading.
   */
  async function go(target: SectionTarget): Promise<void> {
    if (target === 'build') {
      await router.push(locations.build)
      await nextTick()
      focusMainHeading()
      return
    }
    if (target === 'kits') {
      await router.push(locations.kits)
      await nextTick()
      if (!focusAnchor(sectionAnchors.kits)) focusAnchor(fitAnchor)
      return
    }
    const anchor = sectionAnchors[target]
    // The footer is drawn on every page, so it never needs the home.
    if (target === 'footer' || route.name === 'home') {
      focusAnchor(anchor)
      return
    }
    await router.push(locations[target])
    await nextTick()
    focusAnchor(anchor)
  }

  return { hrefs, go }
}
