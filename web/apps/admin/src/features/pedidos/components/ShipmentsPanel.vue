<script setup lang="ts">
/**
 * ShipmentsPanel is "Envio" on a delivery order (ADR 0038), under "Entrega":
 * the frete the order took, and each package on its way with its "Código de
 * rastreio", its state and events and, for the Dono only, the label's cost.
 * "Comprar etiqueta" (the Dono and the Admin, `shipping:buy`) says beside it
 * why it cannot be used yet; "Informar código de rastreio" needs
 * `order:write`. A package's own actions sit behind "Mais ações" once there are
 * three. States, events, costs and the reasons' facts are the API's; this only
 * words them. The Dono also reads "Remuneração por postagem" and "Ganho no
 * frete" (ADR 0040), which only the Dono's answer carries and the server
 * computes. A carrier order in Pronto with no code yet says what moves it to
 * Enviado (ADR 0041), with the word of the store's own status. Nothing here is
 * shown to a client.
 */
import type { Order, OrderShipments, Shipment, ShipmentState } from '@encomendo/api'
import { ActionMenu, BaseButton, IconAlertTriangle, IconBan, IconCircleCheck, IconClock, IconTruckDelivery, PageSection } from '@encomendo/ui'
import { computed } from 'vue'
import { RouterLink } from 'vue-router'

import PaymentTag from '../../../components/PaymentTag.vue'
import TrackingCode from '../../../components/TrackingCode.vue'
import { formatMoney } from '../../../format'
import { daysLine, eventLine, optionName, shipmentStateLabels } from '../../../shippingLabels'
import { shippedStatusLabel, waitsForTrackingCode } from '../tracking'

const props = defineProps<{
  order: Order
  /** shipments is the API's answer, or null while it loads or when it could not be read. */
  shipments: OrderShipments | null
  loading: boolean
  loadError: string | null
  timeZone?: string
  /** canWrite is `order:write`, canBuy is `shipping:buy`, canChange offers "Alterar pedido" beside the stale frete. */
  canWrite: boolean
  canBuy: boolean
  canChange: boolean
  busy: boolean
  notice: string | null
  error: string | null
  /** printUrl is the label page the last "Imprimir etiqueta" got, offered as a link in case the browser did not open it. */
  printUrl: string | null
  /**
   * promote makes "Informar código de rastreio" the order's next action while
   * a code is what moves it on (admin v2): the one primary button of the
   * screen, with "Comprar etiqueta" quiet beside it. The screen decides it,
   * since it also drops the move to secondary.
   */
  promote?: boolean
}>()

const emit = defineEmits<{
  retry: []
  buy: []
  addCode: []
  print: [shipmentId: string]
  cancel: [shipmentId: string]
  send: [shipmentId: string]
  remove: [shipmentId: string]
}>()

const tags: Readonly<Record<ShipmentState, { icon: typeof IconClock; tone: 'ready' | 'waiting' | 'alert' | 'planned' | 'neutral' }>> = {
  cart: { icon: IconClock, tone: 'planned' },
  paid: { icon: IconClock, tone: 'planned' },
  generated: { icon: IconClock, tone: 'planned' },
  posted: { icon: IconClock, tone: 'waiting' },
  delivered: { icon: IconCircleCheck, tone: 'ready' },
  undelivered: { icon: IconAlertTriangle, tone: 'alert' },
  cancelled: { icon: IconBan, tone: 'neutral' },
}

const list = computed(() => props.shipments?.shipments ?? [])
const open = computed(() => props.order.status.phase !== 'cancelled')
const labelBought = computed(() => list.value.some((shipment) => shipment.kind === 'label' && shipment.state !== 'cancelled'))
/**
 * shippedHint says how a carrier order in Pronto reaches Enviado (ADR 0041),
 * using the label of the first status of phase shipped in the order's own
 * workflow; null when the order is not waiting for a code. It waits for the
 * shipments to be read, so it never shows over a code that is on its way.
 */
const shippedHint = computed<string | null>(() =>
  waitsForTrackingCode(props.order, props.shipments)
    ? `Informe o código de rastreio ou compre a etiqueta para marcar como ${String(shippedStatusLabel(props.order))}.`
    : null,
)
const money = (value: { cents: number; currency: string }) => formatMoney(value.cents, value.currency)

/**
 * buyReason is why "Comprar etiqueta" cannot be used yet, in the design
 * document's words, or null when it can. The first reason that holds wins:
 * the order is not ready, it has no carrier frete, the account is not
 * connected or has to be reconnected.
 */
const buyReason = computed<string | null>(() => {
  if (props.order.status.phase !== 'ready') return 'A etiqueta pode ser comprada quando o pedido estiver pronto.'
  if (props.order.shipping?.source !== 'melhor_envio') return 'Este pedido não tem frete por transportadora. Calcule o frete em Alterar pedido.'
  if (props.shipments?.connection === 'needs_reconnect') return 'Reconecte o Melhor Envio para calcular fretes.'
  if (props.shipments?.connection === 'none') return 'Conecte o Melhor Envio em Configurações › Envio.'
  return null
})
// With Melhor Envio off on the server there are no labels at all: no button and no hint to connect.
const showBuy = computed(() => props.canBuy && open.value && !labelBought.value && props.shipments?.melhorEnvioEnabled === true)

interface Action {
  key: 'print' | 'cancel' | 'send' | 'remove'
  label: string
}

/** actionsOf are the actions a package offers this role in its state; a label that was posted can no longer be cancelled. */
function actionsOf(shipment: Shipment): Action[] {
  const actions: Action[] = []
  if (!open.value) return actions
  const label = shipment.kind === 'label'
  if (label && props.canWrite && (shipment.state === 'generated' || shipment.state === 'posted')) actions.push({ key: 'print', label: 'Imprimir etiqueta' })
  if (label && props.canBuy && (shipment.state === 'cart' || shipment.state === 'paid' || shipment.state === 'generated')) actions.push({ key: 'cancel', label: 'Cancelar etiqueta' })
  if (shipment.tracking !== undefined && props.canWrite && shipment.state !== 'cancelled') actions.push({ key: 'send', label: 'Enviar código pelo WhatsApp' })
  if (!label && props.canWrite) actions.push({ key: 'remove', label: 'Remover código' })
  return actions
}

function run(action: Action['key'], shipmentId: string): void {
  if (action === 'print') emit('print', shipmentId)
  else if (action === 'cancel') emit('cancel', shipmentId)
  else if (action === 'send') emit('send', shipmentId)
  else emit('remove', shipmentId)
}

const nameOf = (shipment: Shipment): string => optionName({ carrierName: shipment.carrierName, serviceName: shipment.serviceName ?? '' }).trim()
</script>

<template>
  <PageSection
    title="Envio"
    aria-label="Envio"
  >
    <template
      v-if="open && (showBuy || canWrite)"
      #actions
    >
      <BaseButton
        v-if="canWrite"
        :variant="promote ? 'primary' : 'secondary'"
        @click="emit('addCode')"
      >
        <IconTruckDelivery
          v-if="promote"
          :size="19"
          stroke-width="1.65"
          aria-hidden="true"
        />
        Informar código de rastreio
      </BaseButton>
      <BaseButton
        v-if="showBuy"
        :variant="promote ? 'quiet' : 'secondary'"
        :disabled="buyReason !== null || busy"
        @click="emit('buy')"
      >
        Comprar etiqueta
      </BaseButton>
    </template>

    <p
      v-if="showBuy && buyReason"
      class="muted"
    >
      {{ buyReason }}
    </p>

    <p
      v-if="shippedHint"
      class="muted"
    >
      {{ shippedHint }}
    </p>

    <div v-if="order.shipping">
      <p>
        Frete: {{ optionName(order.shipping) }}, <strong class="enc-number">{{ money(order.freight) }}</strong>
      </p>
      <p class="muted">
        {{ daysLine(order.shipping.days) }}
      </p>
      <p
        v-if="order.shipping.stale"
        class="stale"
      >
        <span>Os itens mudaram. Recalcular frete?</span>
        <RouterLink
          v-if="canChange"
          :to="{ name: 'change-order', params: { orderId: order.id } }"
        >
          Alterar pedido
        </RouterLink>
      </p>
    </div>

    <div
      v-if="shipments?.postingFee || shipments?.freightEarned"
      class="earnings"
    >
      <p v-if="shipments?.postingFee">
        Remuneração por postagem: <strong class="enc-number">{{ money(shipments.postingFee) }}</strong>
      </p>
      <p v-if="shipments?.freightEarned">
        Ganho no frete: <strong class="enc-number">{{ money(shipments.freightEarned) }}</strong>
      </p>
    </div>

    <p
      v-if="notice"
      role="status"
      class="strong"
    >
      {{ notice }}
    </p>
    <p
      v-if="error"
      role="alert"
      class="strong error"
    >
      {{ error }}
    </p>
    <p v-if="printUrl">
      <a
        :href="printUrl"
        target="_blank"
        rel="noopener"
      >Abrir a etiqueta</a>
    </p>

    <p
      v-if="loading"
      class="muted"
    >
      Carregando o envio…
    </p>
    <div v-else-if="loadError">
      <p
        role="alert"
        class="error"
      >
        {{ loadError }}
      </p>
      <BaseButton @click="emit('retry')">
        Tentar de novo
      </BaseButton>
    </div>

    <ul
      v-if="list.length > 0"
      class="shipments"
    >
      <li
        v-for="shipment in list"
        :key="shipment.id"
        class="shipment"
        role="group"
        :aria-label="nameOf(shipment)"
      >
        <div class="head">
          <strong>{{ nameOf(shipment) }}</strong>
          <PaymentTag
            v-if="shipment.kind === 'label'"
            :label="shipmentStateLabels[shipment.state]"
            :icon="tags[shipment.state].icon"
            :tone="tags[shipment.state].tone"
          />
        </div>
        <TrackingCode
          v-if="shipment.tracking"
          :tracking="shipment.tracking"
        />
        <p
          v-else-if="shipment.kind === 'label' && shipment.state !== 'cancelled' && shipment.state !== 'cart'"
          class="muted"
        >
          O código de rastreio aparece até 1 dia útil depois da postagem.
        </p>
        <ol
          v-if="shipment.events.length > 0"
          class="events"
        >
          <li
            v-for="event in shipment.events"
            :key="`${event.kind}-${event.at}`"
          >
            {{ eventLine(event.kind, event.at, timeZone) }}
          </li>
        </ol>
        <p
          v-if="shipment.labelCost"
          class="muted"
        >
          Custo da etiqueta: <span class="enc-number">{{ money(shipment.labelCost) }}</span>
        </p>
        <div
          v-if="actionsOf(shipment).length >= 3"
          class="actions"
        >
          <ActionMenu label="Mais ações">
            <BaseButton
              v-for="action in actionsOf(shipment)"
              :key="action.key"
              variant="quiet"
              :disabled="busy"
              @click="run(action.key, shipment.id)"
            >
              {{ action.label }}
            </BaseButton>
          </ActionMenu>
        </div>
        <div
          v-else-if="actionsOf(shipment).length > 0"
          class="actions"
        >
          <BaseButton
            v-for="action in actionsOf(shipment)"
            :key="action.key"
            variant="quiet"
            :disabled="busy"
            @click="run(action.key, shipment.id)"
          >
            {{ action.label }}
          </BaseButton>
        </div>
      </li>
    </ul>
  </PageSection>
</template>

<style scoped>
p {
  margin: 0;
}
.muted {
  color: var(--enc-ink-secondary);
}
.strong {
  font-weight: 600;
}
.error {
  color: var(--enc-status-alert-text);
}
.earnings {
  display: flex;
  flex-wrap: wrap;
  gap: var(--enc-space-1) var(--enc-space-4);
}
.stale {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--enc-space-1) var(--enc-space-3);
  margin-top: var(--enc-space-1);
  font-weight: 600;
}
.shipments {
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-3);
  margin: 0;
  padding: 0;
  list-style: none;
}
.shipment {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: var(--enc-space-2);
  padding: var(--enc-space-3);
  border: 1px solid var(--enc-hairline);
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
}
.head {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--enc-space-2) var(--enc-space-3);
}
.events {
  display: flex;
  flex-direction: column;
  gap: 2px;
  margin: 0;
  padding: 0;
  list-style: none;
  color: var(--enc-ink-secondary);
}
.actions {
  display: flex;
  flex-wrap: wrap;
  gap: var(--enc-space-1) var(--enc-space-2);
}

@media (max-width: 640px) {
  .shipment {
    align-self: stretch;
    align-items: stretch;
  }
  .actions {
    flex-direction: column;
    align-items: stretch;
  }
}
</style>
