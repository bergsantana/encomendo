<script setup lang="ts">
/**
 * TrackingItems is "Itens": "{qtd}× {nome}", its options and one word for
 * where it is: "A caminho", "Separado para você", "Em produção" or "Pronto".
 * Before the sinal the API sends no state and the item shows no word. The
 * word is always with an icon, never color alone. It never shows a supplier,
 * a date or an alert.
 */
import type { ClientItemState, ClientOrder } from '@encomendo/api'
import { IconCircleCheck, IconPackage, IconTool, IconTruckDelivery } from '@tabler/icons-vue'

import { itemStateWords } from '../itemStates'

defineProps<{
  items: ClientOrder['items']
}>()

const icons = {
  waiting: IconTruckDelivery,
  reserved: IconPackage,
  in_production: IconTool,
  ready: IconCircleCheck,
}

const tones: Record<ClientItemState, string> = {
  waiting: 'waiting',
  reserved: 'planned',
  in_production: 'assembly',
  ready: 'ready',
}
</script>

<template>
  <section aria-labelledby="items-title">
    <h2
      id="items-title"
      class="items__title"
    >
      Itens
    </h2>
    <ul class="items">
      <li
        v-for="(item, index) in items"
        :key="index"
        class="items__item"
      >
        <div class="items__text">
          <span class="items__name">{{ item.quantity }}× {{ item.name }}</span>
          <span
            v-if="item.options.length > 0"
            class="items__options"
          >{{ item.options.join(', ') }}</span>
        </div>
        <span
          v-if="item.state"
          class="items__state"
          :class="`items__state--${tones[item.state]}`"
        >
          <component
            :is="icons[item.state]"
            :size="16"
            aria-hidden="true"
          />
          {{ itemStateWords[item.state] }}
        </span>
      </li>
    </ul>
  </section>
</template>

<style scoped>
.items__title {
  margin: 0 0 8px;
  font-size: 18px;
}
.items {
  display: grid;
  gap: 8px;
  margin: 0;
  padding: 0;
  list-style: none;
}
.items__item {
  display: flex;
  justify-content: space-between;
  align-items: flex-start;
  gap: 12px;
  padding: 8px 0;
  border-bottom: 1px solid var(--enc-hairline);
}
.items__text {
  display: grid;
  min-width: 0;
}
.items__name {
  overflow-wrap: anywhere;
}
.items__options {
  color: var(--enc-ink-secondary);
}
.items__state {
  display: inline-flex;
  flex: none;
  align-items: center;
  gap: 4px;
  padding: 2px 8px;
  border-radius: var(--enc-radius-badge);
  font-weight: 600;
}
.items__state--waiting {
  background: var(--enc-status-waiting-fill);
  color: var(--enc-status-waiting-text);
}
.items__state--planned {
  background: var(--enc-status-planned-fill);
  color: var(--enc-status-planned-text);
}
.items__state--assembly {
  background: var(--enc-status-assembly-fill);
  color: var(--enc-status-assembly-text);
}
.items__state--ready {
  background: var(--enc-status-ready-fill);
  color: var(--enc-status-ready-text);
}
</style>
