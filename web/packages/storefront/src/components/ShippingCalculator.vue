<script setup lang="ts">
/**
 * ShippingCalculator is "Calcular frete": the CEP field with "Calcular", the
 * link "Não sei meu CEP", and the server's answer under it. It serves the
 * item and kit detail, "Seu pedido" and Finalizar, with the same words. The
 * answer is one of: the options (cheapest first, with "Não foi possível
 * calcular o frete por transportadora agora." above them when the carriers
 * failed and the store's own options still show), "Frete a combinar com a
 * loja" when there is no option at all, or a failure. It never says why
 * Melhor Envio gave nothing. With `form` off (Finalizar, where the CEP is an
 * address field) only the answer shows. It reads a ShippingView and emits
 * what the client did; the app asks the API.
 */
import { BaseButton, BaseInput } from '@encomendo/ui'
import { computed, useId } from 'vue'

import { correiosCepSearch, type ShippingView } from '../shipping'
import ShippingOptions from './ShippingOptions.vue'

const props = withDefaults(
  defineProps<{
    view: ShippingView
    /** selectable turns the options into a radio group (the cart and Finalizar). */
    selectable?: boolean
    /** heading is the block's title; null draws none. */
    heading?: string | null
    /** form shows the CEP field and "Calcular". */
    form?: boolean
  }>(),
  { selectable: false, heading: 'Calcular frete', form: true },
)

const emit = defineEmits<{
  'update:cep': [value: string]
  calculate: []
  choose: [optionId: string]
}>()

const cep = computed({
  get: () => props.view.cep,
  set: (value: string) => emit('update:cep', value),
})
const options = computed(() => props.view.result?.options ?? [])
const asked = computed(() => props.view.result !== null)
const titleId = useId()
</script>

<template>
  <section
    class="ship-calc"
    :aria-labelledby="heading ? titleId : undefined"
  >
    <h3
      v-if="heading"
      :id="titleId"
      class="ship-calc__title"
    >
      {{ heading }}
    </h3>
    <form
      v-if="form"
      class="ship-calc__form"
      novalidate
      @submit.prevent="emit('calculate')"
    >
      <BaseInput
        v-model="cep"
        label="CEP"
        autocomplete="postal-code"
        inputmode="numeric"
        hint="Só números, como 69050000."
        :error="view.cepError"
      />
      <div class="ship-calc__actions">
        <BaseButton
          type="submit"
          :disabled="view.loading || view.blocked !== null"
        >
          Calcular
        </BaseButton>
        <a
          class="ship-calc__find"
          :href="correiosCepSearch"
          target="_blank"
          rel="noopener noreferrer"
        >Não sei meu CEP</a>
      </div>
    </form>
    <p
      v-if="view.blocked"
      class="ship-calc__blocked"
    >
      {{ view.blocked }}
    </p>

    <!-- Live regions are in the page before their text, or a screen reader may not announce it. -->
    <div
      class="ship-calc__alert"
      role="alert"
    >
      <p
        v-if="!view.loading && view.error"
        class="ship-calc__error"
      >
        {{ view.error }}
      </p>
    </div>
    <div
      class="ship-calc__live"
      aria-live="polite"
    >
      <p
        v-if="view.loading"
        class="ship-calc__loading"
      >
        Calculando o frete…
      </p>
      <p
        v-else-if="!view.error && asked && view.result?.carrierFailed"
        class="ship-calc__carrier-failed"
      >
        Não foi possível calcular o frete por transportadora agora.
      </p>
    </div>
    <template v-if="!view.loading && !view.error && asked">
      <ShippingOptions
        v-if="options.length > 0"
        :options="options"
        :chosen-id="view.chosenId"
        :selectable="selectable"
        @choose="emit('choose', $event)"
      />
      <div
        v-else-if="view.result?.toAgree"
        class="ship-calc__agree"
      >
        <p class="ship-calc__agree-title">
          Frete a combinar com a loja
        </p>
        <p>A loja combina o frete com você pelo WhatsApp.</p>
      </div>
    </template>
    <div
      class="ship-calc__live"
      aria-live="polite"
    >
      <p
        v-if="view.notice"
        class="ship-calc__notice"
      >
        {{ view.notice }}
      </p>
    </div>
  </section>
</template>

<style scoped>
.ship-calc {
  display: grid;
  gap: 12px;
  min-width: 0;
}
.ship-calc > * {
  margin: 0;
}
/* An empty live region keeps its place in the page for the screen reader but no room in the grid. */
.ship-calc__alert:empty,
.ship-calc__live:empty {
  margin-top: -12px;
}
.ship-calc__alert,
.ship-calc__live {
  display: grid;
  gap: 12px;
}
.ship-calc__title {
  font-size: 18px;
}
.ship-calc__form {
  display: grid;
  gap: 8px;
}
.ship-calc__actions {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px 16px;
}
.ship-calc__find {
  display: inline-flex;
  align-items: center;
  min-height: var(--enc-control-height, 48px);
  color: var(--enc-ink);
}
.ship-calc__blocked,
.ship-calc__loading {
  color: var(--enc-ink-secondary);
}
.ship-calc__error {
  color: var(--enc-status-alert-text);
  font-weight: 600;
}
.ship-calc__carrier-failed,
.ship-calc__notice {
  padding: 8px 12px;
  border: 1px solid var(--enc-secondary-border);
  border-radius: var(--enc-radius-card);
  background: var(--enc-ground);
  color: var(--enc-ink);
  font-weight: 600;
}
.ship-calc__agree {
  display: grid;
  gap: 4px;
}
.ship-calc__agree p {
  margin: 0;
}
.ship-calc__agree-title {
  font-weight: 600;
}
</style>
