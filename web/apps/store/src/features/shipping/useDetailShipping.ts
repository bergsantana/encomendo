import type { LineRequest } from '@encomendo/api'
import type { ShippingView } from '@encomendo/storefront'
import { computed, watch } from 'vue'

import { useShippingStore } from '../../stores/shipping'

/**
 * DetailSource is what a detail page offers to quote: the line it would add,
 * or null with the reason it cannot yet ("Escolha {opção} para calcular o frete.").
 */
export interface DetailSource {
  line: LineRequest | null
  blocked: string | null
}

/** chooseWords is the sentence of a detail page that needs a choice before its frete can be quoted. */
export function chooseWords(names: string[]): string | null {
  return names.length === 0 ? null : `Escolha ${names.join(', ')} para calcular o frete.`
}

/**
 * useDetailShipping is "Calcular frete" of an item or kit detail: the one line
 * being looked at, to the CEP the client typed (the same route, cache and
 * limit as the cart, ADR 0038). It forgets the options when the line changes,
 * since they were asked for another one.
 */
export function useDetailShipping(source: () => DetailSource) {
  const shipping = useShippingStore()
  const view = computed<ShippingView>(() => shipping.view('detail', source().blocked))

  async function calculate(): Promise<void> {
    const { line } = source()
    if (line === null) return
    await shipping.calculate('detail', [line])
  }

  watch(
    () => JSON.stringify(source().line),
    () => shipping.resetDetail(),
  )

  return { view, calculate, setCep: shipping.setCep }
}
