<script setup lang="ts">
/**
 * AdjustSheet is "Ajustar": the new quantity on the shelf (starting at "Em
 * estoque"), the "Motivo", "Observação" and "Salvar ajuste". It writes one
 * adjustment of the difference; "Reservado" is shown so the person sees the
 * floor. A full-screen sheet on the phone.
 */
import type { StockItem } from '@encomendo/api'
import { BaseButton, BaseDialog, BaseInput, BaseSelect } from '@encomendo/ui'
import { ref } from 'vue'

import { reasonOptions, stockName } from '../labels'
import type { AdjustDraft } from '../store'
import SheetAlert from './SheetAlert.vue'

const props = defineProps<{
  item: StockItem
  error: string | null
  fieldErrors: Readonly<Record<string, string>>
  conflict: boolean
  busy: boolean
}>()

const emit = defineEmits<{
  submit: [draft: AdjustDraft]
  reload: []
  close: []
}>()

const onHand = ref(String(props.item.onHand))
const reason = ref('')
const note = ref('')

const reasons = [{ value: '', label: 'Escolha…' }, ...reasonOptions]
</script>

<template>
  <BaseDialog
    title="Ajustar"
    variant="drawer"
    @close="emit('close')"
  >
    <form
      class="form"
      novalidate
      @submit.prevent="emit('submit', { onHand, reason, note })"
    >
      <SheetAlert
        :error="error"
        :conflict="conflict"
        @reload="emit('reload')"
      />
      <p class="subject">
        <strong>{{ stockName(item) }}</strong>
        <span class="muted">Reservado: <span class="enc-number">{{ item.reserved }}</span></span>
      </p>
      <BaseInput
        v-model="onHand"
        label="Nova quantidade em estoque"
        inputmode="numeric"
        :error="fieldErrors.onHand ?? null"
      />
      <BaseSelect
        v-model="reason"
        label="Motivo"
        :options="reasons"
        :error="fieldErrors.reason ?? null"
      />
      <BaseInput
        v-model="note"
        label="Observação"
        hint="Opcional."
        :error="fieldErrors.note ?? null"
      />
      <div class="buttons enc-sheet-actions">
        <BaseButton
          variant="primary"
          type="submit"
          :disabled="busy"
        >
          Salvar ajuste
        </BaseButton>
        <BaseButton @click="emit('close')">
          Cancelar
        </BaseButton>
      </div>
    </form>
  </BaseDialog>
</template>

<style scoped>
.form {
  display: flex;
  flex-direction: column;
  gap: 16px;
}
p {
  margin: 0;
}
.subject {
  display: flex;
  flex-wrap: wrap;
  gap: 4px 16px;
}
.muted {
  color: var(--enc-ink-secondary);
}
.buttons {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}
</style>
