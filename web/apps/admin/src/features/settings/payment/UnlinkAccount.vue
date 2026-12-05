<script setup lang="ts">
/**
 * UnlinkAccount is "Desvincular conta do Asaas" at the end of Configurações ›
 * Pagamento (the Dono, `payment:account`, ADR 0047): a quiet button, a
 * confirmation that says what stops and what stays, and, when the API refuses
 * with `account_in_use`, the list of what is still open with a link to each
 * order behind it. What counts as open is the server's (`refusal`); this only
 * words it. Asaas is never asked, so nothing here depends on it being up.
 */
import { BaseButton, BaseDialog, IconUnlink } from '@encomendo/ui'
import { ref, watch } from 'vue'
import { RouterLink } from 'vue-router'

import type { UnlinkRefusal } from './store'
import { openItemLines } from './unlinkRefusal'

const props = defineProps<{
  /** busy is true while "Desvincular" sends. */
  busy: boolean
  /** refusal is the last `account_in_use` answer; the list shows while it is not null. */
  refusal: UnlinkRefusal | null
}>()

const emit = defineEmits<{
  unlink: []
  /** dismiss is "Entendi": the refusal was read. */
  dismiss: []
}>()

const asking = ref(false)

/** closeConfirmation is Escape or a tap outside: it does nothing while the unlink is sending. */
function closeConfirmation(): void {
  if (!props.busy) asking.value = false
}

// The confirmation stays open while it sends and closes with the answer, whichever it is.
watch(
  () => props.busy,
  (busy) => {
    if (!busy) asking.value = false
  },
)
</script>

<template>
  <div>
    <BaseButton
      variant="quiet"
      :disabled="busy"
      @click="asking = true"
    >
      <IconUnlink
        :size="16"
        aria-hidden="true"
      />
      Desvincular conta do Asaas
    </BaseButton>

    <BaseDialog
      v-if="asking"
      title="Desvincular a conta do Asaas?"
      @close="closeConfirmation"
    >
      <div class="body">
        <p>O Encomendo deixa de usar a conta do Asaas desta loja. A conta continua existindo no Asaas, com o saldo da loja: os saques e extratos seguem pelo app ou site do Asaas.</p>
        <p>A partir de agora:</p>
        <ul>
          <li>Pix e cartão saem da página da loja, que volta a mostrar a chave PIX de Página da loja.</li>
          <li>"Pagar ao fazer o pedido" fica pausado.</li>
          <li>Não é possível criar cobranças nem devolver pagamentos pelo Encomendo. Devoluções e contestações feitas no Asaas depois disso não aparecem no Encomendo.</li>
          <li>As cobranças e os pagamentos já feitos continuam nos pedidos.</li>
          <li>O Asaas pode avisar por e-mail que deixou de enviar avisos ao Encomendo.</li>
        </ul>
        <p>Para voltar a receber pelo Encomendo, é preciso criar uma conta nova no Asaas.</p>
        <div class="buttons enc-sheet-actions">
          <BaseButton
            variant="primary"
            :disabled="busy"
            @click="emit('unlink')"
          >
            {{ busy ? 'Desvinculando…' : 'Desvincular' }}
          </BaseButton>
          <BaseButton
            :disabled="busy"
            @click="asking = false"
          >
            Voltar
          </BaseButton>
        </div>
      </div>
    </BaseDialog>

    <BaseDialog
      v-if="refusal"
      title="Desvincular conta do Asaas"
      @close="emit('dismiss')"
    >
      <div class="body">
        <p>Não dá para desvincular agora. Resolva antes:</p>
        <ul>
          <li
            v-for="line in openItemLines(refusal.openItems)"
            :key="line.kind"
          >
            {{ line.text }}
          </li>
        </ul>
        <template v-if="refusal.orders.length > 0">
          <p>Pedidos:</p>
          <ul class="orders">
            <li
              v-for="order in refusal.orders"
              :key="order.id"
            >
              <RouterLink :to="{ name: 'order', params: { orderId: order.id } }">
                {{ order.name }}
              </RouterLink>
            </li>
          </ul>
          <p class="muted">
            Cancele as cobranças abertas no pedido, ou espere o cliente pagar. Pedidos aguardando pagamento são cancelados sozinhos em até 24 horas.
          </p>
        </template>
        <div class="buttons enc-sheet-actions">
          <BaseButton
            variant="primary"
            @click="emit('dismiss')"
          >
            Entendi
          </BaseButton>
        </div>
      </div>
    </BaseDialog>
  </div>
</template>

<style scoped>
.body {
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-3);
}
p,
ul {
  margin: 0;
}
ul {
  padding-left: var(--enc-space-4);
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-1);
}
.orders {
  flex-direction: row;
  flex-wrap: wrap;
  gap: var(--enc-space-1) var(--enc-space-4);
  font-family: var(--enc-font-mono);
}
.orders a {
  display: inline-flex;
  align-items: center;
  min-height: var(--enc-control-height);
}
.muted {
  color: var(--enc-ink-secondary);
}
.buttons {
  display: flex;
  flex-wrap: wrap;
  gap: var(--enc-space-2);
}
</style>
