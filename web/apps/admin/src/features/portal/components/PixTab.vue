<script setup lang="ts">
/**
 * PixTab is "Pagamento": the store's PIX key ("Tipo", "Chave") and the name of
 * who receives, shown to the client after an order with the sinal's value.
 * Encomendo receives no payment; the team records the sinal on the order. An
 * empty key removes the PIX key. The server checks the key by its type. With
 * the Asaas account approved, a note says the page shows the Asaas Pix and not
 * this key (the key still shows below Asaas's minimum, which the note leaves
 * to Configurações › Pagamento).
 */
import { BaseButton, BaseInput, BaseSelect } from '@encomendo/ui'

import { type Issues, type PixDraft, pixKinds } from '../form'

defineProps<{
  issues: Issues
  busy: boolean
  /** onlinePaymentApproved is the store's Asaas account being approved: the page then shows the Asaas Pix and not this key. */
  onlinePaymentApproved?: boolean
}>()

const model = defineModel<PixDraft>({ required: true })

const emit = defineEmits<{
  save: []
}>()

const kindOptions = pixKinds.map((kind) => ({ value: kind.id, label: kind.label }))

function set(patch: Partial<PixDraft>): void {
  model.value = { ...model.value, ...patch }
}

function pickKind(value: string): void {
  const kind = pixKinds.find((candidate) => candidate.id === value)
  if (kind !== undefined) set({ kind: kind.id })
}
</script>

<template>
  <form
    class="tab"
    aria-label="Pagamento"
    novalidate
    @submit.prevent="emit('save')"
  >
    <h2>Chave PIX</h2>
    <p class="hint">
      Aparece para o cliente depois do pedido, com o valor do sinal. O Encomendo não recebe pagamentos; você registra o sinal no pedido.
    </p>
    <p
      v-if="onlinePaymentApproved"
      class="hint"
      role="note"
    >
      Com a conta do Asaas aprovada, a página da loja mostra o Pix do Asaas e não esta chave.
    </p>
    <BaseSelect
      :model-value="model.kind"
      label="Tipo"
      :options="kindOptions"
      @update:model-value="pickKind"
    />
    <BaseInput
      :model-value="model.key"
      label="Chave"
      :error="issues['pix.key'] ?? null"
      @update:model-value="set({ key: $event })"
    />
    <BaseInput
      :model-value="model.receiver"
      label="Nome de quem recebe"
      hint="Opcional."
      :error="issues['pix.receiver'] ?? null"
      @update:model-value="set({ receiver: $event })"
    />
    <p class="warning">
      Quem fizer um pedido vê esta chave e o nome de quem recebe. Prefira uma chave aleatória ou o CNPJ.
    </p>
    <div class="actions enc-sheet-actions">
      <BaseButton
        type="submit"
        :disabled="busy"
      >
        Salvar
      </BaseButton>
    </div>
  </form>
</template>

<style scoped>
.tab {
  display: flex;
  flex-direction: column;
  gap: 12px;
  max-width: 480px;
}
h2,
p {
  margin: 0;
}
/* An h2 because the page's h1 is the only heading above it; sized as a section title. */
h2 {
  font-size: var(--enc-text-section, 16px);
}
.hint {
  color: var(--enc-ink-secondary);
}
.warning {
  font-weight: 600;
}
.actions {
  display: flex;
  gap: 8px;
}
</style>
