<script setup lang="ts">
/**
 * SummaryCards are the four numbers at the top of Hoje. Each is a link that
 * opens Pedidos with the filter it counts: the numbers are the server's, and
 * nothing here adds or compares them. "Entregas nos próximos 7 dias" opens
 * the plain list, because the order list has no delivery-window filter yet.
 * "Compras a enviar" is a fifth card, for the roles that buy: the items in "A
 * comprar", opening Compras. "Produção desta semana" is one more, for a store
 * that uses Produção: the units started against the weekly capacity, opening
 * Produção.
 */
import type { ProductionToday, Today } from '@encomendo/api'
import { computed } from 'vue'
import { type RouteLocationRaw, RouterLink } from 'vue-router'

import { weekUsed } from '../../producao/labels'

const props = defineProps<{
  counts: Today['counts']
  /** toSend is the items in "A comprar", or null for a role that does not buy (no card). */
  toSend: number | null
  /** production is this week's units, or null while the store does not use Produção (no card). */
  production: ProductionToday | null
}>()

const columns = computed(() => 4 + (props.toSend === null ? 0 : 1) + (props.production === null ? 0 : 1))

const orders = (query: Record<string, string> = {}): RouteLocationRaw => ({ name: 'orders', query })
</script>

<template>
  <ul
    class="cards"
    :style="{ '--cards': columns }"
  >
    <li>
      <RouterLink
        class="card"
        :to="orders()"
      >
        <span class="label">Pedidos ativos</span>{{ ' ' }}
        <span class="value enc-number">{{ counts.active }}</span>
      </RouterLink>
    </li>
    <li>
      <RouterLink
        class="card"
        :to="orders({ phase: 'awaiting_deposit' })"
      >
        <span class="label">Aguardando sinal</span>{{ ' ' }}
        <span class="value enc-number">{{ counts.awaitingDeposit }}</span>
      </RouterLink>
    </li>
    <li>
      <RouterLink
        class="card"
        :to="orders({ alert: 'true' })"
      >
        <span class="label">Com alerta</span>{{ ' ' }}
        <span class="value enc-number">{{ counts.withAlert }}</span>
      </RouterLink>
    </li>
    <li>
      <RouterLink
        class="card"
        :to="orders()"
      >
        <span class="label">Entregas nos próximos 7 dias</span>{{ ' ' }}
        <span class="value enc-number">{{ counts.dueIn7Days }}</span>
      </RouterLink>
    </li>
    <li v-if="toSend !== null">
      <RouterLink
        class="card"
        :to="{ name: 'purchasing' }"
      >
        <span class="label">Compras a enviar</span>{{ ' ' }}
        <span class="value enc-number">{{ toSend }}</span>
      </RouterLink>
    </li>
    <li v-if="production !== null">
      <RouterLink
        class="card"
        :to="{ name: 'production' }"
      >
        <span class="label">Produção desta semana</span>{{ ' ' }}
        <span class="value value--text enc-number">{{ weekUsed(production.startedThisWeek ?? 0, production.capacity ?? null) }}</span>
      </RouterLink>
    </li>
  </ul>
</template>

<style scoped>
.cards {
  display: grid;
  grid-template-columns: repeat(var(--cards, 4), minmax(0, 1fr));
  gap: var(--enc-space-3);
  margin: 0;
  padding: 0;
  list-style: none;
}
.card {
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-1);
  height: 100%;
  box-sizing: border-box;
  padding: var(--enc-space-3) var(--enc-space-4);
  border: 1px solid var(--enc-hairline);
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
  color: var(--enc-ink);
  text-decoration: none;
  transition:
    background-color var(--enc-duration) var(--enc-ease),
    border-color var(--enc-duration) var(--enc-ease);
}
/* A card is a link: greys on hover and press tell it can be opened. */
.card:hover {
  border-color: var(--enc-secondary-border);
  background: var(--enc-hover);
}
.card:active {
  background: var(--enc-pressed);
}
.label {
  color: var(--enc-ink-secondary);
}
.value {
  font-size: var(--enc-text-stat);
  line-height: 1.15;
}
/* A sentence such as "12 de 40 unidades" is smaller than a count. */
.value--text {
  font-size: 18px;
}

/*
 * Tablet and a small laptop: the admin menu is a fixed 220 px, so up to 1100 px the content is too narrow for six
 * cards in a row. Three a row, and a long value ("1 de 12 unidades") wraps rather than leaving the card.
 */
@media (min-width: 641px) and (max-width: 1100px) {
  .cards {
    grid-template-columns: repeat(3, minmax(0, 1fr));
  }
  .label,
  .value {
    overflow-wrap: anywhere;
  }
}

/* Phone: two compact cards a row; label over number, still a 44 px target. */
@media (max-width: 640px) {
  .cards {
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: var(--enc-space-2);
  }
  .card {
    gap: 0;
    padding: var(--enc-space-2) var(--enc-space-3);
  }
  .label {
    font-size: 13px;
    line-height: 16px;
  }
}
</style>
