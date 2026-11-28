<script setup lang="ts">
/**
 * MinimumSheet is "Estoque mínimo": "Avisar quando o disponível ficar abaixo
 * de" and "Salvar". Empty means no warning. A full-screen sheet on the phone.
 */
import type { StockItem } from '@encomendo/api'
import { BaseButton, BaseDialog, BaseInput } from '@encomendo/ui'
import { ref } from 'vue'

import { stockName } from '../labels'
import SheetAlert from './SheetAlert.vue'

const props = defineProps<{
  item: StockItem
  error: string | null
  fieldErrors: Readonly<Record<string, string>>
  conflict: boolean
  busy: boolean
}>()

const emit = defineEmits<{
  submit: [text: string]
  reload: []
  close: []
}>()

const minimum = ref(props.item.minQuantity === null ? '' : String(props.item.minQuantity))
</script>

<template>
  <BaseDialog
    title="Estoque mínimo"
    variant="drawer"
    @close="emit('close')"
  >
    <form
      class="form"
      novalidate
      @submit.prevent="emit('submit', minimum)"
    >
      <SheetAlert
        :error="error"
        :conflict="conflict"
        @reload="emit('reload')"
      />
      <p class="subject">
        <strong>{{ stockName(item) }}</strong>
      </p>
      <BaseInput
        v-model="minimum"
        label="Avisar quando o disponível ficar abaixo de"
        hint="Vazio: sem aviso."
        inputmode="numeric"
        :error="fieldErrors.minQuantity ?? null"
      />
      <div class="buttons enc-sheet-actions">
        <BaseButton
          variant="primary"
          type="submit"
          :disabled="busy"
        >
          Salvar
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
.buttons {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}
</style>
