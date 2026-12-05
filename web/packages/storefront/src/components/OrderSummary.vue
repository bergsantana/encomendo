<script setup lang="ts">
/**
 * OrderSummary is "Seu pedido": the lines of the cart, the total, the sinal and
 * "Pronto até", all from the server's quote. It adds nothing up: a total, a
 * deposit and a date come from `quote`. It shows "Atualizando o total…" while
 * the quote recalculates, and the warnings for a changed price or date and for
 * an item no longer offered. In the checkout it is shown again without
 * "Remover" and "Continuar".
 *
 * With `shipping` (ADR 0038) it shows the "Frete" block: the CEP and the
 * options to choose from ("Calcular frete" while the order is a pickup, where
 * choosing an option is the client asking for a delivery, which the app does),
 * and once one is chosen "Frete ({opção}): R$ {valor}" with "Trocar". The frete and the total with it are the server's; the sinal
 * never counts it ("O frete não entra no sinal."). Read only (the checkout,
 * which has its own Frete block) it shows the chosen frete and nothing to
 * choose. Without `shipping` a delivery with no frete says "Frete a combinar
 * com a loja".
 *
 * Every store page cart has a minimum (ADR 0046): below it the summary says
 * "O pedido mínimo é R$ 5,00. Faltam R$ …" and "Continuar" is off. With
 * `quote.checkout` the store takes the payment at once: "Pagar agora" says how
 * much and why, and the date waits for the payment.
 */
import type { StoreQuote, StoreSections } from '@encomendo/api'
import { BaseButton } from '@encomendo/ui'
import { computed, useId } from 'vue'

import { checkoutKindWords, minimumWords } from '../checkout'
import { formatMoney, formatWeekdayDate } from '../format'
import { daysLine, type ShippingView } from '../shipping'
import ShippingCalculator from './ShippingCalculator.vue'

const props = withDefaults(
  defineProps<{
    /** quote is the latest quote, or null before there is one. */
    quote: StoreQuote | null
    handover: 'pickup' | 'delivery'
    loading?: boolean
    /** changed says the price or the date moved since the client last saw them. */
    changed?: boolean
    /** unavailable names the items the store no longer offers. */
    unavailable?: string[]
    /** editable shows "Remover" on each line and "Continuar". */
    editable?: boolean
    /** sections decide which of "Ver kits" and "Monte o seu" an empty summary offers. */
    sections?: StoreSections
    /** shipping is the "Frete" block of a delivery: the CEP, the options and the choice. Left out, the block is not drawn. */
    shipping?: ShippingView
  }>(),
  { loading: false, changed: false, unavailable: () => [], editable: true, sections: () => ({ kits: true, build: true, tracking: false }), shipping: undefined },
)

defineEmits<{
  remove: [lineIndex: number]
  continue: []
  showKits: []
  showBuild: []
  shippingCep: [cep: string]
  calculateShipping: []
  chooseShipping: [optionId: string]
  changeShipping: []
}>()

const lines = computed(() => props.quote?.lines ?? [])
const empty = computed(() => lines.value.length === 0)
/** chosenFreight is the frete the server priced for the option the client chose; null until the quote with it arrives. */
const chosenFreight = computed(() => {
  const current = props.quote
  if (props.handover !== 'delivery' || props.shipping?.chosenId == null || current === null || current.shipping === undefined || current.freight === undefined) return null
  return { name: current.shipping.name, days: current.shipping.days, price: current.freight }
})
/** minimum is "O pedido mínimo é R$ 5,00. Faltam R$ …" while the items are below it (ADR 0046); "Continuar" waits for the cart to reach it. */
const minimum = computed(() => minimumWords(props.quote))
const blocked = computed(() => props.loading || props.unavailable.length > 0 || empty.value || minimum.value !== null)

/** readyHint says what the "Pronto até" date hangs on: the order's payment, the sinal, or the order itself. */
const readyHint = computed(() => {
  const current = props.quote
  if (current === null) return ''
  if (current.checkout) return 'Se o pedido for pago hoje. A data é confirmada com o pagamento.'
  return current.noDepositDue ? 'Se o pedido for feito hoje.' : 'Se o sinal for pago hoje. A data é confirmada quando a loja recebe o sinal.'
})

const titleId = useId()
</script>

<template>
  <section
    class="summary"
    :aria-labelledby="titleId"
  >
    <h2
      :id="titleId"
      class="summary__title"
    >
      Seu pedido
    </h2>

    <p
      v-if="empty && loading"
      class="summary__loading"
      role="status"
    >
      Atualizando o total…
    </p>
    <template v-else-if="empty">
      <p>Seu pedido está vazio.</p>
      <div class="summary__empty-actions">
        <BaseButton
          v-if="sections.kits"
          @click="$emit('showKits')"
        >
          Ver kits
        </BaseButton>
        <BaseButton
          v-if="sections.build"
          @click="$emit('showBuild')"
        >
          Monte o seu
        </BaseButton>
      </div>
    </template>

    <template v-else-if="quote">
      <p
        v-if="loading"
        class="summary__loading"
        role="status"
      >
        Atualizando o total…
      </p>
      <p
        v-if="changed"
        class="summary__warning"
        role="alert"
      >
        O preço ou o prazo mudou. Confira antes de continuar.
      </p>
      <p
        v-for="name in unavailable"
        :key="name"
        class="summary__warning"
        role="alert"
      >
        {{ name }} não está mais disponível. Remova para continuar.
      </p>

      <ul class="summary__lines">
        <li
          v-for="(line, index) in quote.lines"
          :key="index"
          class="summary__line"
        >
          <div class="summary__line-head">
            <strong class="summary__line-name">{{ line.kit?.name ?? line.items[0]?.name }}</strong>
            <span class="enc-number">{{ formatMoney(line.price) }}</span>
          </div>
          <ul class="summary__parts">
            <li
              v-for="(part, partIndex) in line.items"
              :key="partIndex"
            >
              {{ part.quantity }}× {{ part.name }}
              <span
                v-if="part.options.length > 0"
                class="summary__options"
              >({{ part.options.join(', ') }})</span>
            </li>
          </ul>
          <BaseButton
            v-if="editable"
            :aria-label="`Remover ${line.kit?.name ?? line.items[0]?.name ?? 'item'}`"
            @click="$emit('remove', index)"
          >
            Remover
          </BaseButton>
        </li>
      </ul>

      <section
        v-if="shipping && (chosenFreight || editable)"
        class="summary__shipping"
      >
        <template v-if="chosenFreight">
          <h3 class="summary__shipping-title">
            Frete
          </h3>
          <p class="summary__shipping-line">
            Frete ({{ chosenFreight.name }}): <span class="enc-number">{{ formatMoney(chosenFreight.price) }}</span>
          </p>
          <p class="summary__hint">
            {{ daysLine(chosenFreight.days) }}
          </p>
          <BaseButton
            v-if="editable"
            @click="$emit('changeShipping')"
          >
            Trocar
          </BaseButton>
        </template>
        <ShippingCalculator
          v-else
          :view="shipping"
          :heading="handover === 'delivery' ? 'Frete' : 'Calcular frete'"
          selectable
          @update:cep="$emit('shippingCep', $event)"
          @calculate="$emit('calculateShipping')"
          @choose="$emit('chooseShipping', $event)"
        />
      </section>

      <dl class="summary__totals">
        <div class="summary__row">
          <dt>Total</dt>
          <dd class="enc-number">
            {{ formatMoney(quote.total) }}
          </dd>
        </div>
        <div
          v-if="quote.checkout"
          class="summary__row"
        >
          <dt>Pagar agora</dt>
          <dd class="enc-number">
            {{ formatMoney(quote.checkout.amount) }}
          </dd>
        </div>
        <div
          v-else-if="!quote.noDepositDue"
          class="summary__row"
        >
          <dt>Sinal para confirmar</dt>
          <dd class="enc-number">
            {{ formatMoney(quote.deposit) }} ({{ quote.depositPercent }}%)
          </dd>
        </div>
      </dl>
      <template v-if="quote.checkout">
        <p class="summary__hint">
          {{ checkoutKindWords(quote, quote.checkout) }}
        </p>
        <p class="summary__hint">
          Pagamento ao fazer o pedido, por Pix ou cartão.
        </p>
        <p
          v-if="handover === 'delivery' && quote.checkout.kind === 'deposit' && quote.checkout.wholeOrder !== true"
          class="summary__hint"
        >
          O frete não entra no sinal.
        </p>
        <p
          v-else-if="handover === 'delivery' && quote.freightToAgree"
          class="summary__hint"
        >
          O frete é combinado com a loja e pago depois.
        </p>
      </template>
      <template v-else>
        <p
          v-if="handover === 'delivery' && !quote.noDepositDue"
          class="summary__hint"
        >
          O frete não entra no sinal.
        </p>
        <!-- Nothing is awaited: the server says so, and the page never infers it from a zero sinal. -->
        <p
          v-if="quote.noDepositDue"
          class="summary__no-deposit"
        >
          Sem sinal: o pedido é confirmado ao ser feito.
        </p>
      </template>
      <p
        v-if="minimum"
        class="summary__minimum"
        role="status"
      >
        {{ minimum }}
      </p>
      <p class="summary__ready">
        Pronto até {{ formatWeekdayDate(quote.readyBy) }}
      </p>
      <p class="summary__hint">
        {{ readyHint }}
      </p>
      <p
        v-if="handover === 'delivery' && !shipping && quote.freightToAgree"
        class="summary__freight"
      >
        Frete a combinar com a loja
      </p>

      <BaseButton
        v-if="editable"
        variant="primary"
        :disabled="blocked"
        @click="$emit('continue')"
      >
        Continuar
      </BaseButton>
    </template>
  </section>
</template>

<style scoped>
.summary {
  display: grid;
  gap: 12px;
  padding: 16px;
  border: 1px solid var(--enc-hairline);
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
}
.summary > * {
  margin: 0;
}
.summary__title {
  font-size: 20px;
}
.summary__empty-actions {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}
.summary__loading,
.summary__hint,
.summary__options {
  color: var(--enc-ink-secondary);
}
.summary__warning {
  padding: 8px 12px;
  border-radius: var(--enc-radius-card);
  border: 1px solid var(--enc-secondary-border);
  background: var(--enc-ground);
  color: var(--enc-ink);
  font-weight: 600;
}
.summary__lines,
.summary__parts {
  display: grid;
  gap: 8px;
  padding: 0;
  list-style: none;
}
.summary__lines {
  gap: 12px;
}
.summary__line {
  display: grid;
  gap: 4px;
  padding-bottom: 12px;
  border-bottom: 1px solid var(--enc-hairline);
}
.summary__line-head,
.summary__row {
  display: flex;
  justify-content: space-between;
  gap: 12px;
}
.summary__line-name {
  overflow-wrap: anywhere;
}
.summary__parts {
  margin: 0;
  gap: 2px;
}
.summary__shipping {
  display: grid;
  gap: 8px;
  padding: 12px 0;
  border-top: 1px solid var(--enc-hairline);
  border-bottom: 1px solid var(--enc-hairline);
}
.summary__shipping > * {
  margin: 0;
}
.summary__shipping-title {
  font-size: 18px;
}
.summary__shipping-line {
  font-weight: 600;
}
.summary__totals {
  display: grid;
  gap: 4px;
  margin: 0;
}
.summary__totals dd {
  margin: 0;
}
.summary__no-deposit,
.summary__minimum,
.summary__ready {
  font-weight: 600;
}
</style>
