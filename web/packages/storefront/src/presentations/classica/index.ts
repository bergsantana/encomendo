import './style.css'

import { loadLibreBaskerville } from '../fonts'
import type { StyleEntry } from '../registry'
import Home from './Home.vue'

/**
 * classica is the Clássica style (`motos_cruiser_2`): the owner's colour on
 * the header, an ivory ground, a catalog rail beside the hero and Libre
 * Baskerville for headings (ADR 0036).
 */
export const classica: StyleEntry = { key: 'motos_cruiser_2', home: Home, header: 'brand', loadFont: loadLibreBaskerville }
