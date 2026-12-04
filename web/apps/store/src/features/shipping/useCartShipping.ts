import { type ShippingView } from '@encomendo/storefront'
import { computed, onMounted, onScopeDispose, watch } from 'vue'

import { useCartStore } from '../../stores/cart'
import { useShippingStore } from '../../stores/shipping'

/** reaskDelayMs is how long the page waits after the cart's lines change before it asks the options again. */
export const reaskDelayMs = 600

/**
 * useCartShipping is "Calcular frete" of the whole cart, for Seu pedido and
 * Finalizar (ADR 0038). `view` is what the Frete block shows; `calculate`,
 * `setCep` and `choose` are what the client does there. A change of the
 * cart's lines drops the chosen frete (the cart store does it, so an item
 * added on another page counts too); once options were asked, they are asked
 * again here, so the prices on screen are those of the cart. With `auto` (Finalizar, where the CEP is an
 * address field with no "Calcular" button) a complete CEP asks the options at
 * once, on arrival and on every change; the server's cache keeps it cheap.
 */
export function useCartShipping(options: { auto?: boolean } = {}) {
  const cart = useCartStore()
  const shipping = useShippingStore()
  let timer: ReturnType<typeof setTimeout> | undefined

  const delivery = computed(() => cart.handover === 'delivery')
  const view = computed<ShippingView>(() => shipping.view('cart'))

  function calculate(): Promise<boolean> {
    window.clearTimeout(timer)
    return shipping.calculate('cart', cart.lines)
  }

  /** ensure answers once the options are those of the cart and the CEP now; Finalizar waits for it before it sends. */
  async function ensure(): Promise<void> {
    if (!delivery.value || cart.empty || shipping.digits.length !== 8 || shipping.fresh('cart', cart.lines)) return
    await calculate()
  }

  function askLater(): void {
    window.clearTimeout(timer)
    timer = setTimeout(() => void calculate(), reaskDelayMs)
  }

  function ready(): boolean {
    return delivery.value && !cart.empty && shipping.digits.length === 8
  }

  watch(
    () => JSON.stringify(cart.lines),
    () => {
      if (ready() && (shipping.cart.result !== null || shipping.cart.reask)) askLater()
    },
  )
  if (options.auto === true) {
    watch(
      () => [shipping.digits, delivery.value],
      () => {
        if (ready()) askLater()
      },
    )
    onMounted(() => {
      if (ready() && !shipping.fresh('cart', cart.lines)) void calculate()
    })
  } else {
    // Seu pedido asks only on "Calcular", except to replace options the cart's change dropped.
    onMounted(() => {
      if (ready() && shipping.cart.reask) void calculate()
    })
  }
  onScopeDispose(() => window.clearTimeout(timer))

  return { view, delivery, calculate, ensure, setCep: shipping.setCep, choose: shipping.choose, dropChoice: () => shipping.dropChoice() }
}
