<script setup lang="ts">
/**
 * PaymentBlock is the money of an order for its client: "Total", "Pago" and
 * "Falta", and the frete the order took. It takes no payment and names no
 * key: since ADR 0048 a client pays only through Asaas, in the payment panel
 * the page draws beside it while the store takes online payments, and an
 * order the store cannot take online shows only these amounts, with "Falar
 * com a loja" under them, and, for an order made before ADR 0048 that still
 * waits for its sinal, "Sinal: R$ …" so the client knows what to settle. With `payViaLink` (Minhas encomendas of a store
 * that takes online payment, ADR 0039) it says to pay on the link the store
 * sent: that page has the Pix and the card. The amounts come from the API.
 */
import type { StoreShippingChoice } from '@encomendo/api'
import { useId } from 'vue'

import { formatMoney, type MoneyValue } from '../format'

defineProps<{
  totals: { total: MoneyValue; paid: MoneyValue; balanceDue: MoneyValue }
  /** freight and shipping are the frete the order took and its option's name: "Frete R$ 25,00 (Correios SEDEX)". Both come from the API; the total already includes it. */
  freight?: MoneyValue
  shipping?: StoreShippingChoice
  /** payViaLink says the client pays on the order's link that the store sent. */
  payViaLink?: boolean
  /** sinalDue is the sinal an order made before ADR 0048 still waits for, when no online payment is open; the API's `depositDue`, never worked out here. */
  sinalDue?: MoneyValue
}>()

const titleId = useId()
</script>

<template>
  <section
    class="payment"
    :aria-labelledby="titleId"
  >
    <h2
      :id="titleId"
      class="payment__title"
    >
      Pagamento
    </h2>

    <dl class="payment__totals">
      <div class="payment__row">
        <dt>Total</dt>
        <dd class="enc-number">
          {{ formatMoney(totals.total) }}
        </dd>
      </div>
      <div class="payment__row">
        <dt>Pago</dt>
        <dd class="enc-number">
          {{ formatMoney(totals.paid) }}
        </dd>
      </div>
      <div class="payment__row">
        <dt>Falta</dt>
        <dd class="enc-number">
          {{ formatMoney(totals.balanceDue) }}
        </dd>
      </div>
    </dl>

    <p
      v-if="freight && shipping"
      class="payment__freight"
    >
      Frete <span class="enc-number">{{ formatMoney(freight) }}</span> ({{ shipping.name }})
    </p>

    <p
      v-if="sinalDue && sinalDue.cents > 0"
      class="payment__sinal"
    >
      Sinal: <strong class="enc-number">{{ formatMoney(sinalDue) }}</strong>
    </p>

    <p
      v-if="payViaLink"
      class="payment__via"
    >
      Pague pelo link do pedido que a loja enviou.
    </p>
  </section>
</template>

<style scoped>
.payment {
  display: grid;
  gap: 12px;
  padding: 16px;
  border: 1px solid var(--enc-hairline);
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
}
.payment > * {
  margin: 0;
}
.payment__title {
  margin: 0;
  font-size: 18px;
}
.payment__totals {
  display: grid;
  gap: 4px;
  margin: 0;
}
.payment__totals dd {
  margin: 0;
}
.payment__row {
  display: flex;
  justify-content: space-between;
  gap: 12px;
}
</style>
