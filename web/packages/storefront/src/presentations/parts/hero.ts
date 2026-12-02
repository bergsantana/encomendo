import type { CoverFocalPoint, HeroCta, StorePage } from '@encomendo/api'

import { defaultHeroLabel, infoHasContent, targetAvailable, type SectionState } from '../../appearance/targets'

/** HeroAction is the hero's one button: where it leads and its words (ADR 0036, ADR 0037). */
export interface HeroAction {
  target: HeroCta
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
 * heroAction is the hero's button, or undefined for none. The label is the
 * owner's (`hero.label`), or ADR 0036's words for the target ("Ver kits
 * prontos", "Monte o seu", the store's own fit question, "Acompanhar pedido",
 * "Conheça a loja", "Fale com a loja"). The server already drops a target that
 * is off; the page drops it again when its section, filter, about block or
 * footer is missing, so a stale page never shows a button that leads nowhere.
 */
export function heroAction(page: StorePage): HeroAction | undefined {
  const target = page.hero?.cta
  if (target === undefined) return undefined
  const state: SectionState = {
    sections: page.sections ?? { kits: false, build: false, tracking: false },
    about: infoHasContent(page.info),
    footer: page.footer !== undefined,
    fit: page.filter !== undefined,
  }
  if (!targetAvailable(target, state)) return undefined
  const label = page.hero?.label?.trim() || defaultHeroLabel(target, page.filter?.question)
  return { target, label }
}
