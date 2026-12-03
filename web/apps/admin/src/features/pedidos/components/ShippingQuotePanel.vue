<script setup lang="ts">
/**
 * ShippingQuotePanel is "Calcular frete" under "Endereço" in Novo pedido and
 * Alterar pedido (ADR 0038): the button, the options cheapest first (name,
 * price or "Grátis", and the carrier's days as their own line), "Frete por
 * {opção}" once one is taken, and "Frete ajustado: a cotação era R$ {valor}."
 * when staff typed another value. One line says why Melhor Envio gave none.
 * When the lines or the address changed after the quote it asks "Os itens
 * mudaram. Recalcular frete?": the frete stays until someone recalculates.
 * Nothing is priced here; every figure is the API's.
 */
import type { ShippingQuote } from '@encomendo/api'
import { BaseButton } from '@encomendo/ui'

import { formatMoney } from '../../../format'
import { daysLine, noOptionMessage, optionName, providerMessage } from '../../../shippingLabels'

const props = defineProps<{
  quote: ShippingQuote | null
  calculating: boolean
  /** error is the refusal of "Calcular frete", or "Escolha o endereço de entrega para calcular o frete.". */
  error: string | null
  /** canCalculate is false while the form has no priceable items. */
  canCalculate: boolean
  /** pickedId is the option taken in this form, or null. */
  pickedId: string | null
  /** chosenName is the option the frete came from, taken now or earlier on the order. */
  chosenName: string | null
  /** adjustedFrom is the quoted price in cents when Frete was typed over, or null. */
  adjustedFrom: number | null
  stale: boolean
  /** freightText is Frete as typed, for "Manter R$ {valor}". */
  freightText: string
  currency: string
  /** owner is the Dono, who alone connects Melhor Envio: the lines about the connection differ for the others. */
  owner: boolean
}>()

const emit = defineEmits<{
  calculate: []
  choose: [optionId: string]
  keep: []
}>()

const money = (cents: number) => formatMoney(cents, props.currency)

/** why is the line beside the options when Melhor Envio gave none; it only shows once a quote came back. */
const why = (): string | null => (props.quote === null ? null : providerMessage(props.quote, props.owner))
</script>

<template>
  <div
    class="quote"
    role="group"
    aria-label="Calcular frete"
  >
    <div class="head">
      <BaseButton
        :disabled="calculating || !canCalculate"
        @click="emit('calculate')"
      >
        Calcular frete
      </BaseButton>
      <!-- The live region is in the page before its text, or a screen reader may not announce it. -->
      <div aria-live="polite">
        <p
          v-if="calculating"
          class="muted"
        >
          Calculando o frete…
        </p>
      </div>
    </div>

    <p
      v-if="error"
      role="alert"
      class="error"
    >
      {{ error }}
    </p>

    <template v-if="quote && !calculating">
      <fieldset
        v-if="quote.options.length > 0"
        class="options"
      >
        <legend class="enc-visually-hidden">
          Opções de frete
        </legend>
        <label
          v-for="option in quote.options"
          :key="option.id"
          class="option"
          :class="{ 'option--picked': option.id === pickedId }"
        >
          <input
            type="radio"
            name="shipping-option"
            :value="option.id"
            :checked="option.id === pickedId"
            @change="emit('choose', option.id)"
          >
          <span class="text">
            <span class="top">
              <span class="name">{{ optionName(option) }}</span>
              <span class="price enc-number">{{ option.free ? 'Grátis' : money(option.price.cents) }}</span>
            </span>
            <span class="muted">{{ daysLine(option.days) }}</span>
          </span>
        </label>
      </fieldset>
      <p
        v-else
        class="muted"
      >
        {{ noOptionMessage }}
      </p>
      <p
        v-if="why()"
        class="muted"
      >
        {{ why() }}
      </p>
    </template>

    <p
      v-if="chosenName"
      class="chosen"
    >
      Frete por {{ chosenName }}
    </p>
    <p
      v-if="adjustedFrom !== null"
      class="muted"
    >
      Frete ajustado: a cotação era {{ money(adjustedFrom) }}.
    </p>

    <div
      v-if="stale"
      class="stale"
      role="status"
    >
      <p>Os itens mudaram. Recalcular frete?</p>
      <div class="buttons">
        <BaseButton
          :disabled="calculating || !canCalculate"
          @click="emit('calculate')"
        >
          Recalcular frete
        </BaseButton>
        <BaseButton
          variant="quiet"
          @click="emit('keep')"
        >
          Manter R$ {{ freightText === '' ? '0,00' : freightText }}
        </BaseButton>
      </div>
    </div>
  </div>
</template>

<style scoped>
.quote {
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-2);
}
p {
  margin: 0;
}
.head {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--enc-space-2) var(--enc-space-3);
}
.muted {
  color: var(--enc-ink-secondary);
}
.error {
  color: var(--enc-status-alert-text);
  font-weight: 600;
}
.chosen {
  font-weight: 600;
}
.options {
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-2);
  min-width: 0;
  margin: 0;
  padding: 0;
  border: 0;
}
.option {
  display: flex;
  align-items: flex-start;
  gap: var(--enc-space-3);
  min-height: var(--enc-control-height);
  padding: var(--enc-space-2) var(--enc-space-3);
  border: 1px solid var(--enc-hairline);
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
  cursor: pointer;
}
.option--picked {
  border-color: var(--enc-ink);
}
.option input {
  flex: none;
  margin: 3px 0 0;
}
.text {
  display: flex;
  flex: 1;
  flex-direction: column;
  min-width: 0;
}
.top {
  display: flex;
  flex-wrap: wrap;
  justify-content: space-between;
  gap: 0 var(--enc-space-3);
  font-weight: 600;
}
.stale {
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-2);
  padding: var(--enc-space-2) var(--enc-space-3);
  border: 1px solid var(--enc-status-waiting-text);
  border-radius: var(--enc-radius-card);
  background: var(--enc-status-waiting-fill);
  color: var(--enc-status-waiting-text);
  font-weight: 600;
}
.buttons {
  display: flex;
  flex-wrap: wrap;
  gap: var(--enc-space-2);
}

@media (max-width: 640px) {
  .option input {
    width: 24px;
    height: 24px;
  }
  .buttons {
    flex-direction: column;
  }
}
</style>
