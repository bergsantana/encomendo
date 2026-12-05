<script setup lang="ts">
/**
 * CheckoutView is Finalizar at `/finalizar`: who the client is, how they
 * receive the order, a note for the store, the summary again and "Fazer
 * pedido". A delivery asks the CEP first and shows its frete options to
 * choose from (ADR 0038). It asks the client's CPF or CNPJ, required, and
 * never shows it back once the order is placed (ADR 0042). No login is needed.
 * The page sends the total and the date the client saw; when the server says
 * they moved, the summary shows the new ones and the client sends again.
 *
 * Every cart has a minimum, and "Fazer pedido e pagar" waits for it (ADR
 * 0046). Every store page order is paid when it is made (ADR 0048), so the
 * page says what to pay above the button. While the store takes no order
 * through the site (its Asaas account is not approved, or the server refused
 * the order for it) the same sentence as the notice under the header stands
 * above the button, which is off; the fields can still be filled.
 */
import { checkoutThing, formatMoney, minimumWords, OrderSummary, ShippingCalculator } from '@encomendo/storefront'
import { BaseButton, BaseInput, BaseSelect, DocumentField } from '@encomendo/ui'
import { computed, nextTick, onMounted, useId, useTemplateRef, watch } from 'vue'
import { useRouter } from 'vue-router'

import BackLink from '../../../components/BackLink.vue'
import { notTakingOrdersWords } from '../../../errors'
import { useCartStore } from '../../../stores/cart'
import { usePageStore } from '../../../stores/page'
import { isUF, ufs } from '../checkoutForm'
import { useCartShipping } from '../../shipping/useCartShipping'
import { useCheckoutStore } from '../store'

const cart = useCartStore()
const page = usePageStore()
const checkout = useCheckoutStore()
const router = useRouter()
// The CEP of Entrega is the one "Calcular frete" asked for: typing it here asks the options again (ADR 0038).
const shipping = useCartShipping({ auto: true })
const form = useTemplateRef<HTMLFormElement>('form')
const noteId = useId()
const noteErrorId = `${noteId}-error`
const newsHintId = `${noteId}-news`
const notTakingId = `${noteId}-not-taking`
const notTaking = useTemplateRef<HTMLElement>('notTaking')

const draft = computed(() => checkout.draft)
const errors = computed(() => checkout.errors)
const pickupAddress = computed(() => page.page?.info?.pickupAddress)
const ufOptions = [{ value: '', label: 'Escolha' }, ...ufs.map((uf) => ({ value: uf, label: uf }))]
/** checkoutDue is what "Fazer pedido e pagar" asks at once (ADR 0046, ADR 0048). */
const checkoutDue = computed(() => cart.quote?.checkout)
const belowMinimum = computed(() => minimumWords(cart.quote) !== null)
const takesOrders = computed(() => page.takesOrders)
const blocked = computed(() => !takesOrders.value || cart.submitting || cart.quoting || cart.quote === null || cart.unavailable.length > 0 || shipping.view.value.loading || belowMinimum.value)

const shippingShown = computed(() => {
  const view = shipping.view.value
  return view.result !== null || view.loading || view.error !== null || view.notice !== null
})
const shippingError = computed(() => errors.value.shipping ?? errors.value.shippingOptionId)

watch(
  () => checkout.draft.cep,
  (typed) => {
    if (cart.handover === 'delivery') shipping.setCep(typed)
  },
)

onMounted(() => {
  checkout.prefill()
  if (checkout.draft.cep === '' && shipping.view.value.cep !== '') checkout.draft.cep = shipping.view.value.cep
  // Finalizar of an empty order has nothing to send: the summary says so.
  if (cart.empty) void router.replace('/pedido')
})

function setState(value: string): void {
  checkout.draft.state = isUF(value) ? value : ''
}

async function send(): Promise<void> {
  const placed = await checkout.submit()
  if (placed) {
    await router.push('/pedido-feito')
    return
  }
  await nextTick()
  // A refusal because the store stopped taking orders is explained by its sentence, so the focus goes there (and the button is off).
  if (page.orderRefused) {
    notTaking.value?.focus()
    return
  }
  form.value?.querySelector<HTMLElement>('[aria-invalid="true"]')?.focus()
}
</script>

<template>
  <div>
    <BackLink to="/pedido" />
    <h2 class="checkout__title">
      Finalizar
    </h2>
    <form
      ref="form"
      class="checkout"
      novalidate
      @submit.prevent="send"
    >
      <fieldset class="checkout__group">
        <legend>Seus dados</legend>
        <BaseInput
          v-model="draft.name"
          :label="checkout.accountEmail ? 'Seu nome' : 'Nome'"
          autocomplete="name"
          :error="errors.name"
        />
        <BaseInput
          v-model="draft.phone"
          label="WhatsApp"
          autocomplete="tel"
          inputmode="tel"
          hint="Com DDD, como (92) 99123-4567. A loja fala com você por ele."
          :error="errors.phone"
        />
        <DocumentField
          v-model="draft.document"
          legend="CPF ou CNPJ"
          hint="Para a nota, a etiqueta e o pagamento. A loja guarda com segurança."
          :error="errors.document ?? null"
        />
        <p
          v-if="checkout.accountEmail"
          class="checkout__account"
        >
          Confirmação para {{ checkout.accountEmail }}
        </p>
        <BaseInput
          v-else
          v-model="draft.email"
          label="E-mail"
          type="email"
          autocomplete="email"
          hint="Opcional. Enviamos a confirmação e o link do pedido."
          :error="errors.email"
        />
        <div
          v-if="page.page?.asksWhatsappNews"
          class="checkout__news"
        >
          <label class="enc-check">
            <input
              v-model="checkout.whatsappNews"
              type="checkbox"
              :aria-describedby="newsHintId"
            >
            Quero receber novidades da loja pelo WhatsApp
          </label>
          <p
            :id="newsHintId"
            class="checkout__hint"
          >
            {{ page.page.name }} envia ofertas e novidades pelo WhatsApp. Para parar, é só responder Parar.
          </p>
        </div>
      </fieldset>

      <fieldset class="checkout__group">
        <legend>Como você recebe</legend>
        <label class="enc-check">
          <input
            type="radio"
            name="handover"
            value="pickup"
            :checked="cart.handover === 'pickup'"
            @change="cart.setHandover('pickup')"
          >
          Retirar na loja
        </label>
        <p
          v-if="cart.handover === 'pickup' && pickupAddress"
          class="checkout__pickup"
        >
          {{ pickupAddress }}
        </p>
        <label class="enc-check">
          <input
            type="radio"
            name="handover"
            value="delivery"
            :checked="cart.handover === 'delivery'"
            @change="cart.setHandover('delivery')"
          >
          Entrega
        </label>
        <template v-if="cart.handover === 'delivery'">
          <BaseInput
            v-model="draft.cep"
            label="CEP"
            autocomplete="postal-code"
            inputmode="numeric"
            :error="errors['address.cep'] ?? shipping.view.value.cepError"
          />
          <div
            v-if="shippingShown || shippingError"
            class="checkout__shipping"
          >
            <ShippingCalculator
              :view="shipping.view.value"
              heading="Frete"
              selectable
              :form="false"
              @choose="shipping.choose"
            />
            <p
              v-if="shippingError"
              class="checkout__error"
              role="alert"
            >
              {{ shippingError }}
            </p>
          </div>
          <BaseInput
            v-model="draft.street"
            label="Rua"
            autocomplete="address-line1"
            :error="errors['address.street']"
          />
          <BaseInput
            v-model="draft.number"
            label="Número"
            :error="errors['address.number']"
          />
          <BaseInput
            v-model="draft.complement"
            label="Complemento"
            autocomplete="address-line2"
            :error="errors['address.complement']"
          />
          <BaseInput
            v-model="draft.district"
            label="Bairro"
            :error="errors['address.district']"
          />
          <BaseInput
            v-model="draft.city"
            label="Cidade"
            autocomplete="address-level2"
            :error="errors['address.city']"
          />
          <BaseSelect
            :model-value="draft.state"
            label="UF"
            :options="ufOptions"
            :error="errors['address.state']"
            @update:model-value="setState"
          />
        </template>
      </fieldset>

      <div class="checkout__note">
        <label :for="noteId">Observação para a loja</label>
        <textarea
          :id="noteId"
          v-model="draft.note"
          rows="3"
          :aria-invalid="errors.note ? 'true' : undefined"
          :aria-describedby="errors.note ? noteErrorId : undefined"
        />
        <p
          v-if="errors.note"
          :id="noteErrorId"
          class="checkout__error"
        >
          {{ errors.note }}
        </p>
      </div>

      <div
        v-if="cart.quoteError"
        role="alert"
        class="checkout__error"
      >
        <p>{{ cart.quoteError }}</p>
        <BaseButton @click="cart.retryQuote()">
          Tentar de novo
        </BaseButton>
      </div>
      <OrderSummary
        v-if="cart.quote !== null"
        :quote="cart.quote"
        :handover="cart.handover"
        :loading="cart.quoting"
        :changed="cart.changed"
        :unavailable="cart.unavailableNames"
        :editable="false"
        :shipping="shipping.view.value"
      />

      <p
        v-if="cart.placeError"
        class="checkout__error"
        role="alert"
      >
        {{ cart.placeError }}
      </p>
      <BaseButton
        v-if="cart.unavailable.length > 0"
        @click="router.push('/pedido')"
      >
        Voltar ao pedido
      </BaseButton>

      <!-- Honeypot: a field no person sees or reaches (its `name` is neutral on purpose; the JSON key is `website`). Only a program fills it, and the server refuses such an order. -->
      <div
        class="checkout__trap"
        aria-hidden="true"
        inert
      >
        <input
          v-model="checkout.website"
          type="text"
          name="homepage"
          tabindex="-1"
          autocomplete="off"
        >
      </div>

      <p
        v-if="!takesOrders"
        :id="notTakingId"
        ref="notTaking"
        class="checkout__pay-now"
        tabindex="-1"
        :role="page.orderRefused ? 'alert' : undefined"
      >
        {{ notTakingOrdersWords }}
      </p>
      <p
        v-else-if="checkoutDue"
        class="checkout__pay-now"
      >
        Para confirmar, pague {{ checkoutThing(checkoutDue.kind, checkoutDue.wholeOrder) }} de {{ formatMoney(checkoutDue.amount) }} agora, por Pix ou cartão. Você tem 24 horas; sem o pagamento, o pedido é cancelado.
      </p>
      <BaseButton
        type="submit"
        variant="primary"
        :disabled="blocked"
        :aria-describedby="takesOrders ? undefined : notTakingId"
      >
        {{ cart.submitting ? 'Enviando seu pedido…' : 'Fazer pedido e pagar' }}
      </BaseButton>
    </form>
  </div>
</template>

<style scoped>
.checkout__title {
  margin: 0 0 12px;
  font-size: 1.5rem;
}
.checkout {
  display: flex;
  flex-direction: column;
  gap: 16px;
}
.checkout__group {
  display: flex;
  flex-direction: column;
  gap: 12px;
  margin: 0;
  padding: 12px;
  border: 1px solid var(--enc-hairline);
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
}
.checkout__group legend {
  padding: 0 4px;
  font-weight: 600;
}
/* The store page's targets are 48 px at every width, radios included; :deep reaches the pair inside DocumentField. */
.checkout :deep(.enc-check) {
  min-height: var(--enc-control-height);
}
.checkout :deep(.enc-check input) {
  width: 24px;
  height: 24px;
}
.checkout__pickup,
.checkout__account {
  margin: 0;
}
.checkout__news {
  display: flex;
  flex-direction: column;
  gap: 4px;
}
.checkout__hint {
  margin: 0;
  color: var(--enc-ink-secondary);
}
.checkout__shipping {
  display: grid;
  gap: 8px;
  min-width: 0;
}
.checkout__note {
  display: flex;
  flex-direction: column;
  gap: 4px;
}
.checkout__note label {
  font-weight: 600;
}
.checkout__note textarea {
  padding: 10px;
  border: 1px solid var(--enc-secondary-border);
  border-radius: var(--enc-radius-card);
  font: inherit;
}
.checkout__error {
  margin: 0;
  color: var(--enc-status-alert-text);
  font-weight: 600;
}
.checkout__pay-now {
  margin: 0;
  font-weight: 600;
}
.checkout__trap {
  position: absolute;
  left: -10000px;
  width: 1px;
  height: 1px;
  overflow: hidden;
}
</style>
