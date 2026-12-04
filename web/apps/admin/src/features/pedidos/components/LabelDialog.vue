<script setup lang="ts">
/**
 * LabelDialog is "Comprar etiqueta" (the Dono and the Admin, ADR 0038): the
 * service the order took and who it goes to, and the optional "Chave da nota
 * fiscal". The label takes the order's own CPF or CNPJ (ADR 0042), so "CPF de
 * quem recebe" shows only for an order made before that, which has none, and
 * only when the carrier asks for it (the API says so on the first try, and the
 * CPF is then typed and goes only to Melhor Envio). After the purchase it says so and offers "Imprimir etiqueta" for
 * each label (a cart Melhor Envio packed in more boxes makes one label per
 * volume). The cost and the balance are the Dono's business; they are not here.
 */
import type { LabelPurchase, Order } from '@encomendo/api'
import { BaseButton, BaseDialog, BaseInput, IconExternalLink } from '@encomendo/ui'
import { computed, ref } from 'vue'

import { type FieldCheck, useForm } from '../../../composables/useForm'
import { melhorEnvioUrl } from '../../../melhorEnvio'
import { optionName } from '../../../shippingLabels'
import { isCpf } from '../../../validators'
import type { LabelInput } from '../shipmentStore'

const props = defineProps<{
  order: Order
  /** needsDocument turns on "CPF de quem recebe": the API refused the purchase for the CPF. The order's own choice may say so up front (`shipping.needsRecipientDocument`). */
  needsDocument: boolean
  /** purchased is the answer of the purchase, once it worked. */
  purchased: LabelPurchase | null
  busy: boolean
  error: string | null
  /** fieldErrors are the API's messages by field (`recipientDocument`, `invoiceKey`). */
  fieldErrors: Readonly<Record<string, string>>
  /** balanceShort adds "Abrir o Melhor Envio" to the balance message. */
  balanceShort: boolean
}>()

const emit = defineEmits<{
  buy: [input: LabelInput]
  print: [shipmentId: string]
  close: []
}>()

const recipientDocument = ref('')
/** asksDocument is true when the CPF field shows: the order has no document of its own, and the carrier of its choice needs one or the API said so after a try. */
const asksDocument = computed(() => props.order.document === undefined && (props.needsDocument || props.order.shipping?.needsRecipientDocument === true))
const invoiceKey = ref('')
const local = useForm()

const errors = computed(() => ({ ...props.fieldErrors, ...local.fieldErrors.value }))
const message = computed(() => local.error.value ?? props.error)

const digits = (text: string): string => text.replace(/\D/g, '')

/** service is "{Transportadora} {serviço} para {cidade}/{UF}". */
const service = computed(() => {
  const choice = props.order.shipping
  const address = props.order.address
  const place = address === null ? '' : ` para ${address.city}/${address.state}`
  return `${choice === null || choice === undefined ? '' : optionName(choice)}${place}`.trim()
})

/** recipient is "Para: {nome}, {endereço}". */
const recipient = computed(() => {
  const address = props.order.address
  if (address === null) return `Para: ${props.order.customer.name}`
  const place = [address.street, address.number].filter((part) => part !== '').join(', ')
  const where = [place, address.district, `${address.city}/${address.state}`].filter((part) => part !== '').join(' - ')
  return `Para: ${props.order.customer.name}, ${where}`
})

const bought = computed(() => props.purchased?.shipments ?? [])
const boughtMessage = computed(() => (bought.value.length > 1 ? `${bought.value.length} etiquetas compradas, uma por volume.` : 'Etiqueta comprada. Imprima e cole no pacote.'))

async function buy(): Promise<void> {
  const checks: FieldCheck[] = []
  if (asksDocument.value) {
    checks.push(['recipientDocument', recipientDocument.value.trim(), 'Informe o CPF de quem recebe. Esta transportadora pede.'])
    checks.push(['recipientDocument', recipientDocument.value, 'Confira o CPF de quem recebe.', (text) => text.trim() === '' || isCpf(text)])
  }
  checks.push(['invoiceKey', invoiceKey.value, 'A chave da nota fiscal tem 44 números.', (text) => text.trim() === '' || digits(text).length === 44])
  await local.attempt(checks, {}, async () => {
    const input: LabelInput = {}
    if (asksDocument.value) input.recipientDocument = digits(recipientDocument.value)
    if (invoiceKey.value.trim() !== '') input.invoiceKey = digits(invoiceKey.value)
    emit('buy', input)
  })
}
</script>

<template>
  <BaseDialog
    title="Comprar etiqueta"
    @close="emit('close')"
  >
    <div
      v-if="purchased"
      class="done"
    >
      <p role="status">
        {{ boughtMessage }}
      </p>
      <div class="buttons">
        <BaseButton
          v-for="(label, index) in bought"
          :key="label.id"
          :variant="index === 0 ? 'primary' : 'secondary'"
          :aria-label="bought.length > 1 ? `Imprimir etiqueta ${index + 1} de ${bought.length}` : undefined"
          @click="emit('print', label.id)"
        >
          Imprimir etiqueta
        </BaseButton>
      </div>
      <div class="buttons enc-sheet-actions">
        <BaseButton @click="emit('close')">
          Fechar
        </BaseButton>
      </div>
    </div>

    <form
      v-else
      class="form"
      novalidate
      @submit.prevent="buy"
    >
      <div
        v-if="message"
        class="alert"
        role="alert"
      >
        <p>{{ message }}</p>
        <a
          v-if="balanceShort"
          :href="melhorEnvioUrl"
          target="_blank"
          rel="noopener"
          class="open"
        >
          <IconExternalLink
            :size="16"
            aria-hidden="true"
          />
          Abrir o Melhor Envio
        </a>
      </div>
      <p class="strong">
        {{ service }}
      </p>
      <p>{{ recipient }}</p>
      <BaseInput
        v-if="asksDocument"
        v-model="recipientDocument"
        label="CPF de quem recebe"
        hint="Esta transportadora pede o CPF de quem recebe. Ele vai só para o Melhor Envio; o Encomendo não guarda."
        inputmode="numeric"
        :error="errors.recipientDocument ?? null"
      />
      <BaseInput
        v-model="invoiceKey"
        label="Chave da nota fiscal"
        hint="Sem nota, a etiqueta sai com declaração de conteúdo."
        inputmode="numeric"
        :error="errors.invoiceKey ?? null"
      />
      <p class="muted">
        O valor sai do saldo da loja no Melhor Envio.
      </p>
      <p
        v-if="busy"
        role="status"
        class="muted"
      >
        Comprando a etiqueta…
      </p>
      <div class="buttons enc-sheet-actions">
        <BaseButton
          variant="primary"
          type="submit"
          :disabled="busy"
        >
          Comprar etiqueta
        </BaseButton>
        <BaseButton @click="emit('close')">
          Voltar
        </BaseButton>
      </div>
    </form>
  </BaseDialog>
</template>

<style scoped>
.form,
.done {
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-3);
}
p {
  margin: 0;
}
.strong {
  font-weight: 600;
}
.muted {
  color: var(--enc-ink-secondary);
}
.alert {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--enc-space-2) var(--enc-space-3);
  color: var(--enc-status-alert-text);
  font-weight: 600;
}
.open {
  display: inline-flex;
  align-items: center;
  gap: var(--enc-space-1);
  min-height: var(--enc-control-height);
}
.buttons {
  display: flex;
  flex-wrap: wrap;
  gap: var(--enc-space-2);
}
</style>
