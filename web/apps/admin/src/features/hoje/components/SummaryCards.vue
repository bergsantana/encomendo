<script setup lang="ts">
/**
 * SummaryCards are the four numbers of Hoje, a quiet sheet beside the work
 * that needs attention (admin v2). Each is a link that
 * opens Pedidos with the filter it counts: the numbers are the server's, and
 * nothing here adds or compares them. "Entregas nos próximos 7 dias" opens
 * the plain list, because the order list has no delivery-window filter yet.
 * "Compras a enviar" is a fifth card, for the roles that buy: the items in "A
 * comprar", opening Compras. "Produção desta semana" is one more, for a store
 * that uses Produção: the units started against the weekly capacity, opening
 * Produção.
 */
import type { ProductionToday, Today } from '@encomendo/api'
import { type RouteLocationRaw, RouterLink } from 'vue-router'

import { weekUsed } from '../../producao/labels'

defineProps<{
  counts: Today['counts']
  /** toSend is the items in "A comprar", or null for a role that does not buy (no card). */
  toSend: number | null
  /** production is this week's units, or null while the store does not use Produção (no card). */
  production: ProductionToday | null
}>()

const orders = (query: Record<string, string> = {}): RouteLocationRaw => ({ name: 'orders', query })
</script>

<template>
  <section
    class="summary"
    aria-label="Resumo do dia"
  >
    <ul class="cards">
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
  </section>
</template>

<style scoped>
/* A sheet of counts: each row is a link, the label on the left and the number on the right; on a narrower screen the rows tile. */
.summary {
  padding: 8px 21px;
  border: 1px solid var(--enc-hairline);
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
}
.cards {
  display: flex;
  flex-direction: column;
  margin: 0;
  padding: 0;
  list-style: none;
}
.cards li + li {
  border-top: 1px solid var(--enc-hairline);
}
.card {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--enc-space-3);
  min-height: 48px;
  padding: var(--enc-space-2) 0;
  color: var(--enc-ink);
  text-decoration: none;
}
/* A row is a link: the label is underlined on hover, and greys tell it can be pressed. */
.card:hover .label {
  text-decoration: underline;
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
  text-align: right;
}
/* A sentence such as "12 de 40 unidades" is smaller than a count. */
.value--text {
  font-size: 18px;
}

/*
 * Below 1281 px (the menu's 220 px included, as in HojeView) the sheet runs the whole width,
 * so the counts tile two or three to a row, label over number, and a long
 * value ("1 de 12 unidades") wraps rather than leaving its tile.
 */
@media (max-width: 1280px) {
  .summary {
    padding: 13px 21px;
  }
  .cards {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(190px, 1fr));
    gap: var(--enc-space-3) var(--enc-space-5);
  }
  .cards li + li {
    border-top: 0;
  }
  .card {
    flex-direction: column;
    align-items: flex-start;
    justify-content: flex-start;
    gap: var(--enc-space-1);
    padding: 0;
  }
  .label,
  .value {
    overflow-wrap: anywhere;
    text-align: left;
  }
}

/* Phone: two compact tiles a row; label over number, each still a 48 px target. */
@media (max-width: 640px) {
  .summary {
    padding: 13px 14px;
  }
  .cards {
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: var(--enc-space-2) var(--enc-space-4);
  }
  .card {
    min-height: 48px;
    gap: 0;
  }
  .label {
    font-size: 13px;
    line-height: 16px;
  }
}
</style>
