import './style.css'

import { loadBarlowCondensed } from '../fonts'
import type { StyleEntry } from '../registry'
import Home from './Home.vue'

/**
 * custom is the Custom style (`motos_cruiser_1`): a graphite header with the
 * owner's colour as the accent, a photo hero and photo category tiles, and
 * Barlow Condensed for short headings (ADR 0036).
 */
export const custom: StyleEntry = { key: 'motos_cruiser_1', home: Home, header: 'graphite', loadFont: loadBarlowCondensed }
