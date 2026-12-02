<script setup lang="ts">
/**
 * DelayBanner is the warning above the order's items: "{n} item pode atrasar
 * a entrega", "{n} itens podem atrasar a entrega", "{n} item atrasado" or
 * "{n} itens atrasados", then each item's expected date against "Precisa
 * chegar até". Its ways out are buttons: "Usar o fornecedor reserva" (while
 * the item is still "A comprar" and has a backup), "Falar com o fornecedor
 * ({fornecedor})" (only for an item the API sent a chat link for, which it
 * does for the roles that buy) and "Alterar a data de entrega". The item's
 * ways out are quiet buttons and the date change is the banner's one outlined
 * button, so the banner has one main action. Which items have an alert is the
 * API's call.
 */
import type { Order, OrderPurchase } from '@encomendo/api'
import { BaseButton, IconAlertTriangle, IconArrowsExchange, IconBrandWhatsapp } from '@encomendo/ui'
import { computed } from 'vue'

import { formatCivilDate, formatDays } from '../../../format'
import { offersDateFix } from '../delay'
import type { OrderItem } from '../labels'

const props = defineProps<{
  order: Order
  /** canFix is `order:manage`: the roles that may switch the supplier or change the date. */
  canFix: boolean
  busy: boolean
  /** purchases is what purchasing knows of the bought items, by order item: where the supplier chat link comes from. */
  purchases: Readonly<Record<string, OrderPurchase>>
}>()

const emit = defineEmits<{
  useBackup: [itemId: string]
  changeDate: []
  talkToSupplier: [itemId: string]
}>()

const late = computed(() => props.order.items.filter((item) => item.alerts.includes('late')))
const atRisk = computed(() => props.order.items.filter((item) => item.alerts.length > 0 && !item.alerts.includes('late')))
const flagged = computed(() => [...late.value, ...atRisk.value])

function lateTitle(count: number): string {
  return count === 1 ? '1 item atrasado' : `${count} itens atrasados`
}

function riskTitle(count: number): string {
  return count === 1 ? '1 item pode atrasar a entrega' : `${count} itens podem atrasar a entrega`
}

/** supplierName is the supplier of a delayed item, when the API sent the chat link for it. */
function chatSupplier(item: OrderItem): string | null {
  const purchase = props.purchases[item.id]
  return purchase?.supplierChatUrl === undefined ? null : purchase.supplierName
}

function canSwitch(item: OrderItem): boolean {
  return props.canFix && item.status === 'to_buy' && item.backupSupplier !== undefined
}
</script>

<template>
  <section
    v-if="flagged.length > 0"
    class="banner"
    aria-labelledby="delay-heading"
  >
    <h2 id="delay-heading">
      <IconAlertTriangle
        :size="18"
        stroke-width="2"
        aria-hidden="true"
      />
      <span class="words">
        <span v-if="late.length > 0">{{ lateTitle(late.length) }}</span>
        <span v-if="atRisk.length > 0">{{ riskTitle(atRisk.length) }}</span>
      </span>
    </h2>
    <ul>
      <li
        v-for="item in flagged"
        :key="item.id"
      >
        <p>{{ item.name }}: previsto para {{ formatCivilDate(item.expectedDate) }}, precisa chegar até {{ formatCivilDate(order.arrivalLimit) }}.</p>
        <div
          v-if="(canSwitch(item) && item.backupSupplier) || chatSupplier(item) !== null"
          class="fixes"
        >
          <BaseButton
            v-if="canSwitch(item) && item.backupSupplier"
            class="fix"
            variant="quiet"
            :disabled="busy"
            @click="emit('useBackup', item.id)"
          >
            <IconArrowsExchange
              :size="18"
              stroke-width="2"
              aria-hidden="true"
            />
            Usar o fornecedor reserva ({{ item.backupSupplier.name }}, {{ formatDays(item.backupSupplier.leadDays) }})
          </BaseButton>
          <BaseButton
            v-if="chatSupplier(item) !== null"
            class="fix"
            variant="quiet"
            :disabled="busy"
            @click="emit('talkToSupplier', item.id)"
          >
            <IconBrandWhatsapp
              :size="18"
              stroke-width="2"
              aria-hidden="true"
            />
            Falar com o fornecedor ({{ chatSupplier(item) }})
          </BaseButton>
        </div>
      </li>
    </ul>
    <div v-if="offersDateFix(order, canFix)">
      <BaseButton @click="emit('changeDate')">
        Alterar a data de entrega
      </BaseButton>
    </div>
  </section>
</template>

<style scoped>
.banner {
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-3);
  padding: var(--enc-space-3) var(--enc-space-4);
  border-radius: var(--enc-radius-card);
  background: var(--enc-status-alert-fill);
  color: var(--enc-status-alert-text);
}
h2 {
  display: flex;
  align-items: flex-start;
  gap: var(--enc-space-2);
  margin: 0;
  font-size: var(--enc-text-section, 16px);
}
.words {
  display: flex;
  flex-direction: column;
}
ul {
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-3);
  margin: 0;
  padding: 0;
  list-style: none;
}
li {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: var(--enc-space-2);
}
/* One item's ways out sit side by side, so the banner is not a column of equal buttons. */
.fixes {
  display: flex;
  flex-wrap: wrap;
  gap: var(--enc-space-2);
}
p {
  margin: 0;
}

@media (max-width: 640px) {
  li {
    align-items: stretch;
  }
  .fixes {
    flex-direction: column;
  }
  /* A long supplier name wraps beside its icon, left-aligned, and the quiet button lines up with the text above it. */
  .fix {
    justify-content: flex-start;
    height: auto;
    min-height: var(--enc-control-height);
    margin-left: -15px;
    padding-block: var(--enc-space-2);
    text-align: left;
  }
  .banner > div {
    display: flex;
    flex-direction: column;
  }
}
</style>
