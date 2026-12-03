<script setup lang="ts">
/**
 * TrackingShipments is "Envio": for each package on its way, the carrier, the
 * "Código de rastreio" with "Copiar código", "Abrir site da transportadora"
 * and the events the carrier reported ("Postado", "Saiu para entrega",
 * "Entregue", "Não entregue") with date and time. A label bought and not yet
 * posted says "A loja já preparou o envio. O código de rastreio aparece aqui
 * quando o pacote for postado." Every event is a word with an icon, never
 * colour alone. It shows only what a client may see (ADR 0038, rule 7): never
 * the label's cost, the store's account or document, or a supplier's code.
 * The app copies the code (`copy`) and says whether it worked.
 */
import type { ClientShipment, ShipmentEvent } from '@encomendo/api'
import { BaseButton } from '@encomendo/ui'
import { IconAlertTriangle, IconCircleCheck, IconPackageExport, IconTruckDelivery } from '@tabler/icons-vue'
import { useId } from 'vue'

import { formatInstantDate, formatInstantTime, safeExternalUrl } from '../format'

defineProps<{
  shipments: ClientShipment[]
  /** copied shows "Código copiado." once the app has copied a code. */
  copied?: boolean
}>()

defineEmits<{ copy: [code: string] }>()

const eventWords: Record<ShipmentEvent['kind'], string> = {
  posted: 'Postado',
  out_for_delivery: 'Saiu para entrega',
  delivered: 'Entregue',
  undelivered: 'Não entregue',
}
const eventIcons = {
  posted: IconPackageExport,
  out_for_delivery: IconTruckDelivery,
  delivered: IconCircleCheck,
  undelivered: IconAlertTriangle,
}

function carrierWords(shipment: ClientShipment): string {
  return shipment.serviceName ? `${shipment.carrierName} ${shipment.serviceName}` : shipment.carrierName
}

function when(event: ShipmentEvent): string {
  return `${formatInstantDate(event.at)} às ${formatInstantTime(event.at)}`
}

const titleId = useId()
</script>

<template>
  <section :aria-labelledby="titleId">
    <h2
      :id="titleId"
      class="ship__title"
    >
      Envio
    </h2>
    <ul class="ship__list">
      <li
        v-for="(shipment, index) in shipments"
        :key="index"
        class="ship__item"
      >
        <p class="ship__carrier">
          Transportadora: <strong>{{ carrierWords(shipment) }}</strong>
        </p>
        <template v-if="shipment.tracking">
          <p class="ship__code">
            Código de rastreio: <strong class="enc-code">{{ shipment.tracking.trackingCode }}</strong>
          </p>
          <div class="ship__actions">
            <BaseButton
              :aria-label="shipments.length > 1 ? `Copiar código ${shipment.tracking.trackingCode}` : undefined"
              @click="$emit('copy', shipment.tracking.trackingCode)"
            >
              Copiar código
            </BaseButton>
            <a
              v-if="safeExternalUrl(shipment.tracking.site)"
              class="ship__button"
              :href="safeExternalUrl(shipment.tracking.site)"
              target="_blank"
              rel="noopener noreferrer"
            >Abrir site da transportadora</a>
          </div>
        </template>
        <p
          v-else-if="shipment.state === 'prepared'"
          class="ship__waiting"
        >
          A loja já preparou o envio. O código de rastreio aparece aqui quando o pacote for postado.
        </p>
        <ul
          v-if="shipment.events.length > 0"
          class="ship__events"
          aria-label="Andamento do envio"
        >
          <li
            v-for="(event, eventIndex) in shipment.events"
            :key="eventIndex"
            class="ship__event"
            :class="`ship__event--${event.kind}`"
          >
            <component
              :is="eventIcons[event.kind]"
              :size="18"
              aria-hidden="true"
            />
            <span>{{ eventWords[event.kind] }} em {{ when(event) }}</span>
          </li>
        </ul>
      </li>
    </ul>
    <!-- The live region is in the page before its text, or a screen reader may not announce it. -->
    <div
      class="ship__live"
      aria-live="polite"
    >
      <p
        v-if="copied"
        class="ship__copied"
      >
        Código copiado.
      </p>
    </div>
  </section>
</template>

<style scoped>
.ship__title {
  margin: 0 0 8px;
  font-size: 18px;
}
.ship__list {
  display: grid;
  gap: 12px;
  margin: 0;
  padding: 0;
  list-style: none;
}
.ship__item {
  display: grid;
  gap: 8px;
  min-width: 0;
  padding: 12px;
  border: 1px solid var(--enc-hairline);
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
}
.ship__item p {
  margin: 0;
}
.ship__code strong {
  overflow-wrap: anywhere;
}
.ship__actions {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}
.ship__button {
  display: inline-flex;
  align-items: center;
  box-sizing: border-box;
  min-height: var(--enc-control-height, 48px);
  padding: 0 16px;
  border: 1px solid var(--enc-secondary-border);
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
  color: var(--enc-ink);
  font: inherit;
  font-weight: 600;
  text-decoration: none;
  cursor: pointer;
}
.ship__waiting {
  color: var(--enc-ink-secondary);
}
.ship__events {
  display: grid;
  gap: 6px;
  margin: 0;
  padding: 0;
  list-style: none;
}
.ship__event {
  display: flex;
  align-items: flex-start;
  gap: 8px;
}
.ship__event svg {
  flex: none;
  margin-top: 2px;
}
.ship__event--undelivered {
  color: var(--enc-status-alert-text);
  font-weight: 600;
}
.ship__copied {
  margin: 8px 0 0;
  font-weight: 600;
}
</style>
