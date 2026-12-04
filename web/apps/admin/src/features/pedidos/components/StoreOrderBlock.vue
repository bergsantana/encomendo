<script setup lang="ts">
/**
 * StoreOrderBlock sits under the customer on the order screen. For an order
 * made on the store page it says when, as whom (when the client typed a name
 * other than the customer's), the client's e-mail and "Observação do
 * cliente". For an order a client account holds it says "Na conta do
 * cliente", and the Dono and Admin may "Desvincular da conta do cliente". It
 * shows nothing for an order the team made that no account holds. Everything
 * the client typed is plain text.
 *
 * It also says where the order came from (ADR 0043, phase 4): "Veio do anúncio
 * {nome}" (a link to the ad when Anúncios is on and the role reads it, plain
 * text otherwise) for a store page order by a client who accepted the measuring,
 * or "Veio do formulário do anúncio {nome}" for an order made from an
 * Interessado of the ad's form; then the consent record, "Medição dos anúncios:
 * o cliente aceitou em {data}.", with "Parar a medição" for whoever may write
 * orders. Once stopped it reads "Medição dos anúncios parada em {data}." and the
 * ad is gone. These are staff data: the client never sees any of it (rule 7).
 */
import type { Order } from '@encomendo/api'
import { BaseButton } from '@encomendo/ui'
import { useId } from 'vue'
import { RouterLink } from 'vue-router'

import { formatDate } from '../../../format'

defineProps<{
  order: Order
  timeZone?: string
  /** canUnlink is `order:manage`; the API checks it again. */
  canUnlink: boolean
  /** canStopMeasurement is `order:write`; the API checks it again. */
  canStopMeasurement?: boolean
  /** adLinked says the ad's page can be opened: Anúncios is on and the role reads it. */
  adLinked?: boolean
  busy: boolean
}>()

const emit = defineEmits<{
  unlink: []
  stopMeasurement: []
}>()

const titleId = useId()
</script>

<template>
  <section
    v-if="order.origin === 'store' || order.clientLinked || order.fromAd || order.measurement"
    class="store-block"
    :aria-labelledby="titleId"
  >
    <h2
      :id="titleId"
      class="enc-visually-hidden"
    >
      Pedido da loja
    </h2>
    <template v-if="order.origin === 'store'">
      <p>Feito pela página da loja em {{ formatDate(order.createdAt, timeZone) }}</p>
      <p v-if="order.contact?.differsFromCustomer">
        Pedido feito como {{ order.contact.name }}
      </p>
      <p v-if="order.contact?.email">
        E-mail do cliente: {{ order.contact.email }}
      </p>
      <p v-if="order.contact?.note">
        <strong>Observação do cliente</strong>
        <span class="note">{{ order.contact.note }}</span>
      </p>
    </template>
    <p
      v-if="order.fromAd"
      class="ad"
    >
      {{ order.fromAd.via === 'lead_form' ? 'Veio do formulário do anúncio' : 'Veio do anúncio' }}
      <RouterLink
        v-if="adLinked"
        :to="{ name: 'ad', params: { adId: order.fromAd.id } }"
      >
        {{ order.fromAd.name }}
      </RouterLink>
      <template v-else>
        {{ order.fromAd.name }}
      </template>
    </p>
    <div
      v-if="order.measurement"
      class="measuring"
    >
      <p v-if="order.measurement.stoppedAt">
        Medição dos anúncios parada em {{ formatDate(order.measurement.stoppedAt, timeZone) }}.
      </p>
      <template v-else>
        <p>Medição dos anúncios: o cliente aceitou em {{ formatDate(order.measurement.acceptedAt, timeZone) }}.</p>
        <BaseButton
          v-if="canStopMeasurement"
          :disabled="busy"
          @click="emit('stopMeasurement')"
        >
          Parar a medição
        </BaseButton>
      </template>
    </div>
    <div
      v-if="order.clientLinked"
      class="linked"
    >
      <p><strong>Na conta do cliente</strong></p>
      <BaseButton
        v-if="canUnlink"
        :disabled="busy"
        @click="emit('unlink')"
      >
        Desvincular da conta do cliente
      </BaseButton>
    </div>
  </section>
</template>

<style scoped>
.store-block {
  display: flex;
  flex-direction: column;
  gap: 4px;
  align-items: flex-start;
  width: 100%;
}
p {
  margin: 0;
}
.note {
  display: block;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}
.linked,
.measuring {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px 12px;
}

@media (max-width: 640px) {
  /* The ad's link is a thumb target on a phone (the 48 px of every control), even inside its line of text. */
  .ad a {
    display: inline-flex;
    align-items: center;
    min-height: var(--enc-control-height);
  }
  .linked,
  .measuring {
    flex-direction: column;
    align-items: stretch;
  }
}
</style>
