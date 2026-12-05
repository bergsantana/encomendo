<script setup lang="ts">
/**
 * CustomerPanel is "Cliente" beside the order (admin v2): the customer's
 * name and WhatsApp number with "Abrir conversa no WhatsApp", the order's own
 * CPF or CNPJ (whole or masked, as the API gave it; nothing for an order made
 * before ADR 0042), the client's note from the store page, and the warning
 * when a store page order typed another document than the customer's, with a
 * link to the customer's record. "Ver cadastro" opens that record too. Its
 * slot holds the account and origin details, behind "Dados da conta e do
 * pedido": open on a desk, closed on a phone, where the promise and the next
 * action come first.
 */
import type { Order } from '@encomendo/api'
import { BaseButton, documentLine, IconBrandWhatsapp, useIsPhone } from '@encomendo/ui'
import { RouterLink } from 'vue-router'

import { formatWhatsapp } from '../../../phone'

const props = defineProps<{
  order: Order
  /** hasDetails is true when the disclosure has something to show, so an order with none shows no empty one. */
  hasDetails: boolean
}>()

const emit = defineEmits<{
  /** chat asks to open the customer's chat, with the link the API sent. */
  chat: []
}>()

// The one rendered choice made by width here: the native disclosure's starting state. A desk has room
// to show the store facts; a phone keeps the promise and the next step in the first screen (ADAPTATION.md).
const isPhone = useIsPhone()
const record = () => ({ name: 'customer', params: { customerId: props.order.customer.id } })
</script>

<template>
  <section
    class="customer"
    aria-labelledby="customer-title"
  >
    <div class="head">
      <h2
        id="customer-title"
        class="title"
      >
        Cliente
      </h2>
      <RouterLink :to="record()">
        Ver cadastro
      </RouterLink>
    </div>
    <div class="who">
      <strong>{{ order.customer.name }}</strong>
      <span class="muted">{{ formatWhatsapp(order.customer.phone) }}</span>
      <span v-if="order.document">{{ documentLine(order.document) }}</span>
    </div>
    <BaseButton
      class="chat"
      variant="quiet"
      @click="emit('chat')"
    >
      <IconBrandWhatsapp
        :size="19"
        stroke-width="1.65"
        aria-hidden="true"
      />
      Abrir conversa no WhatsApp
    </BaseButton>
    <div
      v-if="order.contact?.note"
      class="note"
    >
      <h3>Observação do cliente</h3>
      <p>{{ order.contact.note }}</p>
    </div>
    <div
      v-if="order.documentDiffers"
      class="callout"
    >
      <p><strong>O documento deste pedido não é o do cadastro do cliente.</strong></p>
      <RouterLink :to="record()">
        Conferir cadastro em Clientes
      </RouterLink>
    </div>
    <details
      v-if="hasDetails"
      class="details"
      :open="!isPhone"
    >
      <summary>Dados da conta e do pedido</summary>
      <slot />
    </details>
  </section>
</template>

<style scoped>
.customer {
  display: flex;
  flex-direction: column;
  align-items: stretch;
  gap: 10px;
  min-width: 0;
  padding: 19px 21px;
  border: 1px solid var(--enc-hairline);
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
}
p,
h3 {
  margin: 0;
}
.head {
  display: flex;
  flex-wrap: wrap;
  align-items: baseline;
  justify-content: space-between;
  gap: 8px;
}
.title {
  margin: 0;
  font-size: var(--enc-text-section, 19px);
  font-weight: 600;
  letter-spacing: -0.012em;
}
.who {
  display: flex;
  flex-direction: column;
  gap: 2px;
  overflow-wrap: anywhere;
}
.muted {
  color: var(--enc-ink-secondary);
}
/* A quiet button's own padding and border sit outside the text above it, so its icon lines up with it. */
.chat {
  align-self: flex-start;
  margin-left: -15px;
}
.note {
  display: flex;
  flex-direction: column;
  gap: 2px;
  margin-top: 4px;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}
.note h3 {
  font-size: 15px;
  font-weight: 600;
}
/* A warning to act on, not a status: the waiting family's tones, with its words. */
.callout {
  display: flex;
  flex-direction: column;
  gap: 4px;
  padding: 10px 12px;
  border-radius: 6px;
  background: var(--enc-status-waiting-fill);
  color: var(--enc-status-waiting-text);
}
.callout a {
  color: inherit;
}
.details {
  margin-top: 2px;
  padding-top: 5px;
  border-top: 1px solid var(--enc-hairline);
}
.details > summary {
  /* A list item keeps the native ▸ that says it opens. */
  display: list-item;
  padding: 8px 0;
  font-weight: 600;
  cursor: pointer;
}
.details[open] > summary {
  margin-bottom: 6px;
}

@media (max-width: 640px) {
  .customer {
    padding: 13px 14px;
  }
  .details > summary {
    box-sizing: border-box;
    min-height: var(--enc-control-height);
    padding: 13px 0;
  }
  /* Thumb-sized links on a phone, as every control. */
  .head a,
  .callout a {
    display: inline-flex;
    align-items: center;
    min-height: var(--enc-control-height);
  }
}
</style>
