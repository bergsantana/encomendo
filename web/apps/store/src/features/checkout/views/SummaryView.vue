<script setup lang="ts">
/**
 * SummaryView is "Seu pedido" at `/pedido`: the lines, the total, the sinal
 * and "Pronto até", all from the server's quote, live as the client changes
 * the order. A delivery adds the "Frete" block: the CEP, the options and the
 * client's choice (ADR 0038). "Continuar" goes to Finalizar.
 */
import { OrderSummary } from '@encomendo/storefront'
import { BaseButton } from '@encomendo/ui'
import { computed } from 'vue'
import { useRouter } from 'vue-router'

import BackLink from '../../../components/BackLink.vue'
import { useCartStore } from '../../../stores/cart'
import { usePageStore } from '../../../stores/page'
import { useCartShipping } from '../../shipping/useCartShipping'

const cart = useCartStore()
const page = usePageStore()
const router = useRouter()
const shipping = useCartShipping()

/** orphans are unavailable lines the quote has no line for, so OrderSummary has no "Remover" for them. */
const orphans = computed(() =>
  cart.unavailable.filter((index) => cart.quote === null || index >= cart.quote.lines.length).flatMap((index) => cart.entries[index] === undefined ? [] : [{ index, name: cart.entries[index].name }]),
)

/** chooseShipping takes the option; a client who picks a frete wants a delivery, so the order becomes one. */
function chooseShipping(optionId: string): void {
  cart.setHandover('delivery')
  shipping.choose(optionId)
}

function goOn(): void {
  cart.acknowledge()
  void router.push('/finalizar')
}
</script>

<template>
  <div>
    <BackLink to="/" />
    <div
      v-if="cart.quoteError"
      role="alert"
      class="summary-error"
    >
      <p>{{ cart.quoteError }}</p>
      <BaseButton @click="cart.retryQuote()">
        Tentar de novo
      </BaseButton>
    </div>
    <p
      v-if="!cart.empty && cart.quote === null && !cart.quoteError && orphans.length === 0"
      role="status"
    >
      Atualizando o total…
    </p>
    <OrderSummary
      v-if="cart.quote !== null || cart.empty"
      :quote="cart.quote"
      :handover="cart.handover"
      :loading="cart.quoting"
      :changed="cart.changed"
      :unavailable="cart.unavailableNames"
      :sections="page.sections"
      :shipping="shipping.view.value"
      @remove="cart.removeLine"
      @continue="goOn"
      @shipping-cep="shipping.setCep"
      @calculate-shipping="shipping.calculate"
      @choose-shipping="chooseShipping"
      @change-shipping="shipping.dropChoice"
      @show-kits="router.push({ name: 'home', query: page.sections.build ? { secao: 'kits' } : {} })"
      @show-build="router.push('/monte')"
    />
    <ul
      v-if="orphans.length > 0"
      class="summary-orphans"
    >
      <li
        v-for="orphan in orphans"
        :key="orphan.index"
      >
        <p
          v-if="cart.quote === null"
          role="alert"
        >
          {{ orphan.name }} não está mais disponível. Remova para continuar.
        </p>
        <BaseButton
          :aria-label="`Remover ${orphan.name}`"
          @click="cart.removeLine(orphan.index)"
        >
          Remover
        </BaseButton>
      </li>
    </ul>
  </div>
</template>

<style scoped>
.summary-orphans {
  margin: 12px 0 0;
  padding: 0;
  list-style: none;
}
.summary-error {
  margin: 0 0 12px;
}
</style>
