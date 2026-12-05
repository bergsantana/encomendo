import { defineStore } from 'pinia'
import { computed, ref } from 'vue'

import { clientSession } from '../../api'
import { useCartStore } from '../../stores/cart'
import { usePageStore } from '../../stores/page'
import { useShippingStore } from '../../stores/shipping'
import { useMeasurementStore } from '../medicao/store'
import { checkoutErrors, type Draft, emptyDraft, toPlaceInput } from './checkoutForm'

/**
 * useCheckoutStore backs Finalizar: the form as typed, the checks before the
 * call and the send. The form is kept in memory only, so a reload forgets
 * the client's name and WhatsApp; the cart, which holds none of it, is what
 * the tab keeps. The honeypot `website` is bound to a field no person sees:
 * nothing here ever fills it.
 */
export const useCheckoutStore = defineStore('checkout', () => {
  const draft = ref<Draft>(emptyDraft())
  const website = ref('')
  /** whatsappNews is the box "Quero receber novidades da loja pelo WhatsApp": unchecked until the client checks it, kept in memory only like the rest of the form (ADR 0043, phase 5). */
  const whatsappNews = ref(false)
  const localErrors = ref<Record<string, string>>({})
  /** accountEmail is the signed-in client's e-mail: the confirmation goes there and the field is not asked. */
  const accountEmail = ref('')

  const cart = useCartStore()
  const shipping = useShippingStore()
  const page = usePageStore()
  const measurement = useMeasurementStore()

  /** errors are the messages next to the fields: the checks first, then what the API said. */
  const errors = computed(() => ({ ...cart.fieldErrors, ...localErrors.value }))

  /** prefill fills the name and the e-mail from the signed-in account; the WhatsApp is always typed. */
  function prefill(): void {
    const account = clientSession.current()?.account
    accountEmail.value = account?.emails[0] ?? ''
    if (draft.value.name === '' && account?.name !== undefined) draft.value.name = account.name
  }

  /**
   * shippingError is "Escolha uma opção de frete." when the store offers options for the CEP and none is chosen. A store with no
   * option at all has "Frete a combinar com a loja", and nothing to choose (amendment A12 of ADR 0038).
   */
  function shippingError(): string | null {
    if (cart.handover !== 'delivery') return null
    const options = shipping.cart.result?.options ?? []
    return options.length > 0 && shipping.chosenId === null ? 'Escolha uma opção de frete.' : null
  }

  /** submit checks the form and sends the order; it resolves true when the order was placed. */
  async function submit(): Promise<boolean> {
    // The options must be those of the cart and the CEP now: a stale list could hide that the choice is gone.
    if (cart.handover === 'delivery' && shipping.digits.length === 8 && !shipping.fresh('cart', cart.lines)) await shipping.calculate('cart', cart.lines)
    localErrors.value = checkoutErrors(draft.value, cart.handover, accountEmail.value === '')
    const missing = shippingError()
    if (missing !== null) localErrors.value = { ...localErrors.value, shipping: missing }
    if (Object.keys(localErrors.value).length > 0) {
      cart.fieldErrors = {}
      cart.placeError = 'Confira os campos destacados.'
      return false
    }
    const email = accountEmail.value === '' ? draft.value.email.trim() : accountEmail.value
    // Only a client who said "Aceitar" on a store that measures sends anything about the measuring; "Recusar" and no answer send nothing.
    const measured = page.page?.measuresAds === true ? measurement.forOrder() : undefined
    // Only a store that asks has the box, so a box left checked in memory never reaches a store that stopped asking.
    const news = page.page?.asksWhatsappNews === true && whatsappNews.value
    const placed = await cart.place({
      ...toPlaceInput(draft.value, cart.handover, email, website.value),
      ...(measured === undefined ? {} : { measurement: measured }),
      ...(news ? { whatsappNews: true as const } : {}),
    })
    if (placed) {
      draft.value = emptyDraft()
      whatsappNews.value = false
    }
    return placed
  }

  return { draft, website, whatsappNews, errors, accountEmail, prefill, submit }
})
