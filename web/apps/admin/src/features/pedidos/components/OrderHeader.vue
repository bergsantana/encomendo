<script setup lang="ts">
/**
 * OrderHeader is "Pedido P-0231": the screen's title with the number in the
 * code face, the status badge (the words of the order's own workflow, the
 * color of its phase; "Aguardando pagamento" in its place while a store page
 * order waits for its payment at checkout, ADR 0046), the customer with the WhatsApp number and "Abrir
 * conversa no WhatsApp", the order's own CPF or CNPJ under it (the whole value
 * for the roles the API gives it to, the masked one for the rest; nothing for an
 * order made before ADR 0042) with the note when a store page order typed
 * another document than the customer's, and "Criado em {data}". Its `actions`
 * slot holds the order's "Mais ações" menu.
 */
import type { Order } from '@encomendo/api'
import { AwaitingPaymentBadge, BaseButton, documentLine, IconBrandWhatsapp, PageHeader, StatusBadge } from '@encomendo/ui'

import { formatDate } from '../../../format'
import { formatWhatsapp } from '../../../phone'

defineProps<{
  order: Order
  /** timeZone is the store's, so "Criado em" shows the day the store lived it. */
  timeZone?: string
}>()

const emit = defineEmits<{
  /** chat asks to open the customer's chat, with the link the API sent. */
  chat: []
}>()
</script>

<template>
  <div class="header">
    <PageHeader :title="`Pedido ${order.number}`">
      <template #title>
        Pedido <span class="enc-code">{{ order.number }}</span>
      </template>
      <div class="context">
        <AwaitingPaymentBadge v-if="order.checkout?.state === 'awaiting'" />
        <StatusBadge
          v-else
          class="badge"
          :label="order.status.label"
          :phase="order.status.phase"
        />
        <p class="customer">
          <strong>{{ order.customer.name }}</strong>
          <span>{{ formatWhatsapp(order.customer.phone) }}</span>
          <BaseButton
            class="chat"
            variant="quiet"
            @click="emit('chat')"
          >
            <IconBrandWhatsapp
              :size="18"
              stroke-width="2"
              aria-hidden="true"
            />
            Abrir conversa no WhatsApp
          </BaseButton>
        </p>
        <p v-if="order.document">
          {{ documentLine(order.document) }}
        </p>
        <p
          v-if="order.documentDiffers"
          class="differs"
        >
          O documento deste pedido não é o do cadastro do cliente. Confira em Clientes.
        </p>
        <p>Criado em {{ formatDate(order.createdAt, timeZone) }}</p>
      </div>
      <template
        v-if="$slots.actions"
        #actions
      >
        <slot name="actions" />
      </template>
    </PageHeader>
  </div>
</template>

<style scoped>
.header {
  width: 100%;
}
.context {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: var(--enc-space-2);
}
p {
  margin: 0;
}
.customer {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--enc-space-1) var(--enc-space-3);
}
.differs {
  color: var(--enc-ink);
  font-weight: 600;
}
.customer strong {
  color: var(--enc-ink);
}

/* Phone: the quiet chat button wraps under the phone number at its own width (the control height is the button's own). */
@media (max-width: 640px) {
  .customer {
    align-self: stretch;
  }
  /* A quiet button's own padding and border (14 px + 1 px) sit outside the text above it, so its icon lines up with it. */
  .chat {
    margin-left: -15px;
  }
}
</style>
