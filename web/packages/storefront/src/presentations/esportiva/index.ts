import './style.css'

import { loadSairaCondensed } from '../fonts'
import type { StyleEntry } from '../registry'
import Home from './Home.vue'

/**
 * esportiva is the Esportiva style (`motos_sport`): a graphite header with the
 * owner's colour as the accent, a short hero with the fit question as a
 * select, a category strip, a filter column or sheet, and Saira Condensed for
 * short headings. It suggests the swatch Vinho in the editor, never applies it
 * (ADR 0036).
 */
export const esportiva: StyleEntry = { key: 'motos_sport', home: Home, header: 'graphite', loadFont: loadSairaCondensed, suggestedColour: 'vinho' }
