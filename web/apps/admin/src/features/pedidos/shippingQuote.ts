import type { LineRequest, ShippingOption, TermsInput } from '@encomendo/api'

import { optionName } from '../../shippingLabels'

/**
 * ShippingPick is the frete option the form took from "Calcular frete": what
 * the save sends back (the id and the price the screen showed) and what the
 * screen says about it. The price is the API's; the form never works one out.
 */
export interface ShippingPick {
  optionId: string
  /** priceCents is the option's price when it was quoted. */
  priceCents: number
  /** name is "{Transportadora} {serviço}" or the store's rule name. */
  name: string
  days: number
}

/** pickOf makes the form's pick from a quoted option. */
export function pickOf(option: ShippingOption): ShippingPick {
  return { optionId: option.id, priceCents: option.price.cents, name: optionName(option), days: option.days }
}

/**
 * quoteFingerprint says what a frete was quoted for: the lines and the
 * destination CEP. When it differs from the one the frete was taken at, the
 * items or the address changed since, and the form offers "Os itens mudaram.
 * Recalcular frete?" (ADR 0038). The frete itself stays until someone
 * recalculates.
 */
export function quoteFingerprint(lines: readonly LineRequest[], cep: string): string {
  return JSON.stringify([lines, cep.replace(/\D/g, '')])
}

/**
 * withShipping puts the chosen option in the terms of a save: its id and the
 * price the screen showed, which the server checks against a fresh quote. With
 * no pick it leaves the terms as they are, which on a change keeps the order's
 * own choice; `removeShipping` drops it, for an order switched to pickup.
 */
export function withShipping(terms: TermsInput, pick: ShippingPick | null, removeShipping: boolean): TermsInput {
  if (pick !== null) return { ...terms, shippingOptionId: pick.optionId, shippingPriceCents: pick.priceCents }
  return removeShipping ? { ...terms, removeShipping: true } : terms
}
