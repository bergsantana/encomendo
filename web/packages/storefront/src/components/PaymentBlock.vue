<script setup lang="ts">
/**
 * PaymentBlock is the money of an order for its client: the totals ("Total",
 * "Pago", "Falta") and, while the sinal is due, "Pague o sinal para
 * confirmar" with the store's PIX key. Without a key it says to agree the
 * payment with the store. The amounts and the key come from the API; the key
 * is shown as text and copied by the parent (`copyKey`). The store receives
 * no payment through Encomendo: the owner records the sinal on the order.
 * With `payViaLink` (Minhas encomendas of a store that takes online payment,
 * ADR 0039) there is no key and the block says to pay on the link the store
 * sent: that page has the Pix and the card.
 */
import type { Pix, StoreShippingChoice } from '@encomendo/api'
import { BaseButton } from '@encomendo/ui'
import { computed, useId } from 'vue'

import { formatMoney, type MoneyValue, safeWhatsappUrl } from '../format'

const props = defineProps<{
  /** totals are shown on the tracking page; the confirmation shows only the sinal. */
  totals?: { total: MoneyValue; paid: MoneyValue; balanceDue: MoneyValue }
  /** freight and shipping are the frete the order took and its option's name: "Frete R$ 25,00 (Correios SEDEX)". Both come from the API; the total already includes it. */
  freight?: MoneyValue
  shipping?: StoreShippingChoice
  /** deposit is the sinal still due; null or zero hides the "Pague o sinal" block. */
  deposit?: MoneyValue | null
  pix?: Pix
  /** payViaLink says the client pays on the order's link that the store sent, so the block names no key and does not say to agree the payment. */
  payViaLink?: boolean
  /** whatsappUrl is the `wa.me` link the API sends: the receipt with a key, "Falar com a loja" without. */
  whatsappUrl?: string
  /** copied shows "Chave copiada." once the parent has copied the key. */
  copied?: boolean
}>()

defineEmits<{ copyKey: [key: string] }>()

const pixKinds: Record<Pix['kind'], string> = {
  cpf: 'CPF',
  cnpj: 'CNPJ',
  email: 'E-mail',
  phone: 'Telefone',
  random: 'Chave aleatória',
}

const due = computed(() => props.deposit !== null && props.deposit !== undefined && props.deposit.cents > 0)
const whatsapp = computed(() => safeWhatsappUrl(props.whatsappUrl))

const titleId = useId()
</script>

<template>
  <section
    class="payment"
    :aria-labelledby="titleId"
  >
    <h2
      :id="titleId"
      class="payment__title"
    >
      {{ totals ? 'Pagamento' : 'Pague o sinal para confirmar' }}
    </h2>

    <dl
      v-if="totals"
      class="payment__totals"
    >
      <div class="payment__row">
        <dt>Total</dt>
        <dd class="enc-number">
          {{ formatMoney(totals.total) }}
        </dd>
      </div>
      <div class="payment__row">
        <dt>Pago</dt>
        <dd class="enc-number">
          {{ formatMoney(totals.paid) }}
        </dd>
      </div>
      <div class="payment__row">
        <dt>Falta</dt>
        <dd class="enc-number">
          {{ formatMoney(totals.balanceDue) }}
        </dd>
      </div>
    </dl>

    <p
      v-if="totals && freight && shipping"
      class="payment__freight"
    >
      Frete <span class="enc-number">{{ formatMoney(freight) }}</span> ({{ shipping.name }})
    </p>

    <div
      v-if="due && deposit"
      class="payment__deposit"
    >
      <h3
        v-if="totals"
        class="payment__subtitle"
      >
        Pague o sinal para confirmar
      </h3>
      <p class="payment__amount enc-number">
        {{ formatMoney(deposit) }}
      </p>
      <template v-if="pix">
        <p class="payment__key">
          Chave PIX ({{ pixKinds[pix.kind] }}): <strong class="payment__key-value">{{ pix.key }}</strong>
        </p>
        <BaseButton @click="$emit('copyKey', pix.key)">
          Copiar chave
        </BaseButton>
        <p
          v-if="copied"
          class="payment__copied"
          role="status"
        >
          Chave copiada.
        </p>
        <p v-if="pix.receiver">
          Nome: {{ pix.receiver }}
        </p>
        <a
          v-if="whatsapp"
          class="payment__link"
          :href="whatsapp"
          target="_blank"
          rel="noopener noreferrer"
        >Enviar o comprovante pelo WhatsApp</a>
      </template>
      <template v-else-if="!payViaLink">
        <p>Combine o pagamento do sinal com a loja.</p>
        <a
          v-if="whatsapp"
          class="payment__link"
          :href="whatsapp"
          target="_blank"
          rel="noopener noreferrer"
        >Falar com a loja</a>
      </template>
    </div>
    <p
      v-if="payViaLink"
      class="payment__via"
    >
      Pague pelo link do pedido que a loja enviou.
    </p>
  </section>
</template>

<style scoped>
.payment {
  display: grid;
  gap: 12px;
  padding: 16px;
  border: 1px solid var(--enc-hairline);
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
}
.payment > * {
  margin: 0;
}
.payment__title,
.payment__subtitle {
  margin: 0;
  font-size: 18px;
}
.payment__totals {
  display: grid;
  gap: 4px;
  margin: 0;
}
.payment__totals dd {
  margin: 0;
}
.payment__row {
  display: flex;
  justify-content: space-between;
  gap: 12px;
}
.payment__deposit {
  display: grid;
  gap: 8px;
  justify-items: start;
}
.payment__deposit > * {
  margin: 0;
}
.payment__amount {
  font-size: 24px;
}
.payment__key-value {
  font-family: var(--enc-font-mono);
  overflow-wrap: anywhere;
}
.payment__copied {
  color: var(--enc-ink);
  font-weight: 600;
}
.payment__link {
  display: inline-flex;
  align-items: center;
  min-height: var(--enc-control-height, 48px);
  padding: 0 16px;
  border: 1px solid var(--enc-secondary-border);
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
  color: var(--enc-ink);
  font-weight: 600;
  text-decoration: none;
}
</style>
