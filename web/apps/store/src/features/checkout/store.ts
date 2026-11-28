import { defineStore } from 'pinia'
import { computed, ref } from 'vue'

import { clientSession } from '../../api'
import { useCartStore } from '../../stores/cart'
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
  const localErrors = ref<Record<string, string>>({})
  /** accountEmail is the signed-in client's e-mail: the confirmation goes there and the field is not asked. */
  const accountEmail = ref('')

  const cart = useCartStore()

  /** errors are the messages next to the fields: the checks first, then what the API said. */
  const errors = computed(() => ({ ...cart.fieldErrors, ...localErrors.value }))

  /** prefill fills the name and the e-mail from the signed-in account; the WhatsApp is always typed. */
  function prefill(): void {
    const account = clientSession.current()?.account
    accountEmail.value = account?.emails[0] ?? ''
    if (draft.value.name === '' && account?.name !== undefined) draft.value.name = account.name
  }

  /** submit checks the form and sends the order; it resolves true when the order was placed. */
  async function submit(): Promise<boolean> {
    localErrors.value = checkoutErrors(draft.value, cart.handover, accountEmail.value === '')
    if (Object.keys(localErrors.value).length > 0) {
      cart.fieldErrors = {}
      cart.placeError = 'Confira os campos destacados.'
      return false
    }
    const email = accountEmail.value === '' ? draft.value.email.trim() : accountEmail.value
    const placed = await cart.place(toPlaceInput(draft.value, cart.handover, email, website.value))
    if (placed) draft.value = emptyDraft()
    return placed
  }

  return { draft, website, errors, accountEmail, prefill, submit }
})
