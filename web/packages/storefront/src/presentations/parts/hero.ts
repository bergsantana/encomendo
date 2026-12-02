import type { CoverFocalPoint, StorePage } from '@encomendo/api'

/** HeroAction is the hero's one button: where it leads and its fixed label (ADR 0036). */
export interface HeroAction {
  target: 'kits' | 'build' | 'fit'
  label: string
}

/** percent keeps one axis of the focal point inside the photo: 0 to 100, the centre when it is not a number. */
function percent(value: number | undefined): number {
  if (value === undefined || !Number.isFinite(value)) return 50
  return Math.min(100, Math.max(0, Math.round(value)))
}

/**
 * focalPosition is the cover's `object-position` for the saved point, each
 * axis clamped to 0–100 %, the centre when there is no point. The value is
 * built from two numbers only, so a server string never reaches the style.
 */
export function focalPosition(point: CoverFocalPoint | undefined): string {
  return `${percent(point?.x)}% ${percent(point?.y)}%`
}

/**
 * heroAction is the hero's button, or undefined for none. The label is fixed
 * per target: "Ver kits prontos", "Monte o seu" or the store's own fit
 * question. The server already drops a target that is off; the page drops it
 * again when its section or filter is missing, so a stale page never shows a
 * button that leads nowhere.
 */
export function heroAction(page: StorePage): HeroAction | undefined {
  switch (page.hero?.cta) {
    case 'kits':
      return page.sections?.kits === true ? { target: 'kits', label: 'Ver kits prontos' } : undefined
    case 'build':
      return page.sections?.build === true ? { target: 'build', label: 'Monte o seu' } : undefined
    case 'fit':
      return page.filter === undefined ? undefined : { target: 'fit', label: page.filter.question }
    default:
      return undefined
  }
}
