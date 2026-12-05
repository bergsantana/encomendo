<script setup lang="ts">
/**
 * NeedsYou is "Precisa de você": the server's list, most urgent first, in one
 * list on a sheet (admin v2). An order entry reads, on a wide screen, as the
 * order and customer, what changed, "Entrega {data}" (the promised date, the
 * one that matters) and the verb; on a phone each part is a line of its own,
 * the date and the verb sharing the last one. Purchasing's entries, for the roles that buy, come first in the order
 * the server sent them, then the order entries, then, for the Dono and Admin
 * with Estoque on, "Estoque baixo: {item} ({disponível} de {mínimo})." Between the order
 * entries and "Estoque baixo" comes "{n} novos interessados esperando contato.", which
 * opens Interessados on "Novos". Each
 * entry names the order and the customer and opens it; the sentence depends on
 * the kind, and the days and the amount are the server's. Late and at-risk
 * items of one order are one row. Every row ends with the one verb it is for
 * ("Resolver", "Comprar"…), drawn inside the row's own link. Only the first
 * five rows show; "Ver os outros {n}" opens the rest in place. A low-stock row
 * opens Estoque on "Estoque baixo", and "Repor estoque" next to it opens that
 * item's restock sheet there.
 */
import type { PaymentAttentionList, PurchasingNeed, StockItem } from '@encomendo/api'
import { BaseButton, PageSection } from '@encomendo/ui'
import { computed, ref } from 'vue'
import { type RouteLocationRaw, RouterLink } from 'vue-router'

import AlertBadge from '../../../components/AlertBadge.vue'
import { formatCivilDate, formatDays, formatMoney } from '../../../format'
import { stockName } from '../../estoque/labels'
import { type GroupedNeed, groupAlertNeeds, type Need } from '../grouping'

const props = defineProps<{
  needs: readonly Need[]
  /** purchasing is Compras' entries: notices first, then pedidos de compra with no promised date, then items to send. */
  purchasing: readonly PurchasingNeed[]
  /** payments are the online payments "A devolver" and "Contestada"; empty when the server has no online payment or the role does not write orders. */
  payments?: PaymentAttentionList['items']
  /** reconnect is the Dono's "Reconecte o Melhor Envio para calcular fretes.", which opens Configurações › Envio (ADR 0038). */
  reconnect?: boolean
  /** newLeads is the count of Interessados in "Novo" (ADR 0043), for the roles that write orders; zero leaves the entry out. */
  newLeads?: number
  /** lowStock are the items de estoque below their minimum; empty for a role that does not change the stock. */
  lowStock: readonly StockItem[]
}>()

/** Row is one line of the list, whatever source it came from. */
interface Row {
  key: string
  to: RouteLocationRaw
  sentence: string
  /** verb is the one word at the row's right edge; low-stock rows have none, "Repor estoque" is theirs. */
  verb?: string
  /** order is set for an order entry, which names the order and the customer. */
  order?: Need['order']
  /** number and customerName name the order of an online payment entry ("P-0231 Ana Souza Pagamento contestado no cartão."). */
  number?: string
  customerName?: string
  /** alert is set for a late or at-risk entry, which carries the same tag the order list shows. */
  alert?: 'late' | 'at_risk'
  restock?: { to: RouteLocationRaw; label: string }
}

/** visibleRows is how many rows show before "Ver os outros {n}". */
const visibleRows = 5

/** sentence is the product's wording for a need (docs/product/design-document.md, Hoje). A group of items is told by its count. */
function sentence(need: GroupedNeed): string {
  const item = need.itemName ?? 'Um item'
  switch (need.kind) {
    case 'late':
      return need.count > 1 ? `${need.count} itens estão atrasados.` : `${item} está atrasado.`
    case 'at_risk':
      return need.count > 1 ? `${need.count} itens podem atrasar a entrega.` : `${item} pode atrasar a entrega.`
    case 'awaiting_deposit':
      return `Aguardando o sinal há ${formatDays(need.days ?? 0)}.`
    case 'ready_not_handed_over':
      return `Pronto há ${formatDays(need.days ?? 0)} e ainda não entregue.`
    case 'refund_due':
      return need.amount === undefined ? 'Valor a devolver.' : `Valor a devolver: ${formatMoney(need.amount.cents, need.amount.currency)}.`
    case 'store_order':
      return 'Pedido da loja, aguardando o sinal.'
    case 'carrier_posted':
      // ADR 0038: "Pedido P-0231 postado, mas ainda em {status}"; the row already names the order.
      return `Postado, mas ainda em ${need.order.status.label}.`
    case 'carrier_delivered':
      // ADR 0041: the tracking said delivered but the order could not be handed over (usually the balance).
      return `Entregue pela transportadora, mas ainda em ${need.order.status.label}.`
    case 'carrier_undelivered':
      return 'Não entregue pela transportadora.'
    case 'shipped_long':
      // The days are the server's: a typed code in Enviado for longer than the carrier's days plus 5 (ADR 0041). The status word is the store's own (rule 9).
      return `${need.order.status.label} há ${formatDays(need.days ?? 0)}: confira a entrega.`
  }
}

/** verb is what the owner does on the order the entry opens. */
function verb(need: Need): string {
  return need.kind === 'late' || need.kind === 'at_risk' ? 'Resolver' : 'Abrir pedido'
}

/** paymentSentence is the product's wording for an online payment that needs the store (docs/product/design-document.md, Milestone 10 screens). */
function paymentSentence(payment: PaymentAttentionList['items'][number]): string {
  // The system gives back a payment that came after it cancelled an unpaid checkout order; the server lists it only when Asaas refused (ADR 0046).
  if (payment.kind === 'to_refund' && payment.orderCancelled === true) return 'Pago depois do cancelamento: a devolução automática falhou. Devolva pelo Asaas.'
  return payment.kind === 'to_refund' ? 'Pagamento online acima do que falta: devolva pelo Asaas.' : 'Pagamento contestado no cartão.'
}

/** purchasingSentence is the product's wording for a purchasing need (docs/product/design-document.md, Changes to Hoje). */
function purchasingSentence(need: PurchasingNeed): string {
  switch (need.kind) {
    case 'to_send':
      return `${need.count === 1 ? '1 item' : `${need.count} itens`} para comprar de ${need.supplierName}.`
    case 'no_promised_date':
      return `Pedido de compra ${need.number} sem prazo do fornecedor há ${formatDays(need.days)}.`
    case 'notify_supplier':
      return `Avise ${need.supplierName}: ${need.itemName} não é mais necessário (${need.number}).`
  }
}

/** purchasingVerb is what the entry is for: buying, giving the supplier's date, or telling the supplier. */
function purchasingVerb(need: PurchasingNeed): string {
  switch (need.kind) {
    case 'to_send':
      return 'Comprar'
    case 'no_promised_date':
      return 'Informar prazo'
    case 'notify_supplier':
      return 'Avisar'
  }
}

/** purchasingTarget is where an entry leads: always inside Compras. A late pedido de compra opens its own screen, where "Informar prazo" is. */
function purchasingTarget(need: PurchasingNeed): RouteLocationRaw {
  return need.kind === 'no_promised_date' ? { name: 'supplier-order', params: { supplierOrderId: need.supplierOrderId } } : { name: 'purchasing' }
}

/** newLeadsSentence is Hoje's entry for the Interessados waiting for contact: "{n} novos interessados esperando contato.". */
function newLeadsSentence(count: number): string {
  return count === 1 ? '1 novo interessado esperando contato.' : `${count} novos interessados esperando contato.`
}

/** lowStockSentence is "Estoque baixo: Camiseta · Tamanho: M (2 de 5)."; the numbers are the server's. */
function lowStockSentence(item: StockItem): string {
  return `Estoque baixo: ${stockName(item)} (${item.available} de ${item.minQuantity ?? 0}).`
}

const rows = computed<Row[]>(() => [
  ...(props.reconnect === true
    ? [{ key: 'reconnect-melhor-envio', to: { name: 'settings', hash: '#envio' }, sentence: 'Reconecte o Melhor Envio para calcular fretes.', verb: 'Reconectar' }]
    : []),
  ...props.purchasing.map((need, index) => ({
    key: `purchasing-${need.kind}-${index}`,
    to: purchasingTarget(need),
    sentence: purchasingSentence(need),
    verb: purchasingVerb(need),
  })),
  ...groupAlertNeeds(props.needs).map((need, index) => ({
    key: `${need.kind}-${need.order.id}-${index}`,
    to: { name: 'order', params: { orderId: need.order.id } },
    sentence: sentence(need),
    verb: verb(need),
    order: need.order,
    alert: need.kind === 'late' || need.kind === 'at_risk' ? need.kind : undefined,
  })),
  ...(props.payments ?? []).map((payment) => ({
    key: `payment-${payment.attemptId}`,
    to: { name: 'order', params: { orderId: payment.orderId } },
    sentence: paymentSentence(payment),
    verb: payment.kind === 'to_refund' ? 'Resolver' : 'Abrir pedido',
    number: payment.number,
    customerName: payment.customerName,
  })),
  ...((props.newLeads ?? 0) > 0
    ? [{ key: 'new-leads', to: { name: 'leads', query: { status: 'new' } }, sentence: newLeadsSentence(props.newLeads ?? 0), verb: 'Ver' }]
    : []),
  ...props.lowStock.map((item) => ({
    key: `low-${item.id}`,
    to: { name: 'stock', query: { filter: 'low' } },
    sentence: lowStockSentence(item),
    restock: { to: { name: 'stock', query: { filter: 'low', repor: item.id } }, label: `Repor estoque: ${stockName(item)}` },
  })),
])

const expanded = ref(false)
const shown = computed(() => (expanded.value ? rows.value : rows.value.slice(0, visibleRows)))
const hidden = computed(() => rows.value.length - visibleRows)
</script>

<template>
  <PageSection
    title="Precisa de você"
    surface
  >
    <p
      v-if="rows.length === 0"
      class="muted"
    >
      Nada precisa de você agora.
    </p>
    <template v-else>
      <ul
        id="needs-you-list"
        class="list"
      >
        <li
          v-for="row in shown"
          :key="row.key"
          class="row"
        >
          <RouterLink
            class="entry"
            :class="{ 'entry--bare': !row.order && !row.number, 'entry--undated': !row.order }"
            :to="row.to"
          >
            <span
              v-if="row.order"
              class="who"
            >
              <span class="enc-code">{{ row.order.number }}</span>{{ ' ' }}
              <span>{{ row.order.customer.name }}</span>
            </span>
            <span
              v-else-if="row.number"
              class="who"
            >
              <span class="enc-code">{{ row.number }}</span>{{ ' ' }}
              <span>{{ row.customerName }}</span>
            </span>{{ ' ' }}
            <span class="what">
              <AlertBadge
                v-if="row.alert"
                :kind="row.alert"
              />{{ ' ' }}
              {{ row.sentence }}
            </span>{{ ' ' }}
            <span
              v-if="row.order"
              class="when"
            >Entrega {{ formatCivilDate(row.order.deliveryDate) }}</span>{{ ' ' }}
            <!-- The sentence already says what is wrong and the link opens the same place: the verb is for the eye, so it is not read twice. -->
            <span
              v-if="row.verb"
              class="verb"
              aria-hidden="true"
            >{{ row.verb }}</span>
          </RouterLink>
          <RouterLink
            v-if="row.restock"
            class="restock"
            :to="row.restock.to"
            :aria-label="row.restock.label"
          >
            Repor estoque
          </RouterLink>
        </li>
      </ul>
      <BaseButton
        v-if="hidden > 0"
        class="more"
        variant="quiet"
        aria-controls="needs-you-list"
        :aria-expanded="expanded"
        @click="expanded = !expanded"
      >
        {{ expanded ? 'Ver menos' : `Ver os outros ${hidden}` }}
      </BaseButton>
    </template>
  </PageSection>
</template>

<style scoped>
.muted {
  margin: 0;
  color: var(--enc-ink-secondary);
}
/* The list is the container the entries measure, so they fit the sheet they are in, not the screen. */
.list {
  display: flex;
  flex-direction: column;
  margin: 0;
  padding: 0;
  list-style: none;
  container: needs / inline-size;
}
.row {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--enc-space-1) var(--enc-space-4);
  border-bottom: 1px solid var(--enc-hairline);
}
.row:last-child {
  border-bottom: 0;
}
/*
 * Narrow (and the fallback where container queries are missing): the order,
 * what changed and its date are lines, and the verb stays at the right edge.
 */
.entry {
  display: grid;
  flex: 1 1 auto;
  grid-template-columns: minmax(0, 1fr) auto;
  grid-template-areas:
    'who verb'
    'what verb'
    'when verb';
  align-items: center;
  gap: var(--enc-space-1) var(--enc-space-4);
  padding: var(--enc-space-3) 0;
  color: var(--enc-ink);
  text-decoration: none;
}
/* An entry with no date (no order) has two lines; one that names no order at all has one. */
.entry--undated {
  grid-template-areas:
    'who verb'
    'what verb';
}
.entry--bare {
  grid-template-areas: 'what verb';
}
.who {
  grid-area: who;
  display: flex;
  flex-wrap: wrap;
  gap: 0 var(--enc-space-2);
  font-weight: 600;
  min-width: 0;
}
.what {
  grid-area: what;
  display: inline-flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--enc-space-1) var(--enc-space-2);
  min-width: 0;
}
.when {
  grid-area: when;
  color: var(--enc-ink-secondary);
  font-variant-numeric: tabular-nums;
  white-space: nowrap;
}
/* The row's one verb draws as a secondary button; the whole row is the link, so it stays a span (aria-hidden, no nested control). */
.verb {
  grid-area: verb;
  display: inline-flex;
  align-items: center;
  box-sizing: border-box;
  height: var(--enc-control-height);
  padding: 0 var(--enc-space-3);
  border: 1px solid var(--enc-secondary-border);
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
  color: var(--enc-ink);
  font-weight: 600;
  text-decoration: none;
  transition: background-color var(--enc-duration) var(--enc-ease);
}
.entry:hover .verb,
.entry:focus-visible .verb {
  background: var(--enc-hover);
}
.entry:active .verb {
  background: var(--enc-pressed);
}
.restock {
  display: inline-flex;
  align-items: center;
  box-sizing: border-box;
  min-height: var(--enc-control-height, 32px);
  padding: 0 14px;
  border: 1px solid var(--enc-secondary-border);
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
  color: var(--enc-ink);
  font-weight: 600;
  text-decoration: none;
}
.more {
  align-self: flex-start;
  /* The quiet button's own padding and border (14 px + 1 px) sit outside the list's edge, so its words line up with the rows. */
  margin-left: -15px;
}

/* Wide sheet: the order, what changed, its date and its verb are columns, so a long list reads down; the code sits over the customer. */
@container needs (min-width: 720px) {
  .entry {
    grid-template-columns: minmax(180px, 1fr) minmax(0, 1.5fr) auto auto;
    grid-template-areas: 'who what when verb';
  }
  .entry--bare {
    grid-template-areas: 'what what when verb';
  }
  .who {
    flex-direction: column;
    gap: 0;
  }
}

/* Phone: the date and the verb share the last line, so a label and its action stay together; every entry is a thumb-sized target. */
@media (max-width: 640px) {
  .entry {
    min-height: var(--enc-control-height);
    grid-template-areas:
      'who who'
      'what what'
      'when verb';
  }
  .entry--undated {
    grid-template-areas:
      'who who'
      'what verb';
  }
  .entry--bare {
    grid-template-areas: 'what verb';
  }
  .when {
    align-self: center;
  }
}
</style>
