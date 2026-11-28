<script setup lang="ts">
/**
 * RemoveRestockDialog asks before "Remover" takes a restock line out of
 * Compras: "Remover {qtd}× {item} de Compras?" with "Remover" and "Voltar".
 * If the line was sent meanwhile, the API refuses and its message shows above
 * the question. A sheet on the phone, with "Voltar" in the sticky footer.
 */
import type { RestockLine } from '@encomendo/api'
import { BaseButton, BaseDialog } from '@encomendo/ui'

import { removeRestockQuestion } from '../labels'

defineProps<{
  line: RestockLine
  error: string | null
  busy: boolean
}>()

const emit = defineEmits<{
  confirm: []
  close: []
}>()
</script>

<template>
  <BaseDialog
    title="Remover"
    @close="emit('close')"
  >
    <div class="body">
      <p
        v-if="error"
        role="alert"
      >
        {{ error }}
      </p>
      <p>{{ removeRestockQuestion(line.quantity, line.name) }}</p>
      <div class="buttons enc-sheet-actions">
        <BaseButton
          variant="primary"
          :disabled="busy"
          @click="emit('confirm')"
        >
          Remover
        </BaseButton>
        <BaseButton @click="emit('close')">
          Voltar
        </BaseButton>
      </div>
    </div>
  </BaseDialog>
</template>

<style scoped>
.body {
  display: flex;
  flex-direction: column;
  gap: 16px;
}
p {
  margin: 0;
}
[role='alert'] {
  color: var(--enc-status-alert-text);
  font-weight: 600;
}
.buttons {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}
</style>
