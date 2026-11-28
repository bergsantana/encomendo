<script setup lang="ts">
/**
 * RestockSheet is "Repor estoque": "Quantidade" (the minimum less what is
 * available, at least 1) and "Adicionar a Compras", which puts a restock line
 * in "A comprar" for the item's main supplier. An item with no main supplier
 * says so and cannot be added. A full-screen sheet on the phone.
 */
import type { StockItem } from '@encomendo/api'
import { BaseButton, BaseDialog, BaseInput } from '@encomendo/ui'
import { computed, ref } from 'vue'

import { noMainSupplierMessage, restockHint, stockName } from '../labels'
import type { RestockInfo } from '../store'
import SheetAlert from './SheetAlert.vue'

const props = defineProps<{
  item: StockItem
  /** suggested is the quantity the field starts with. */
  suggested: number
  info: RestockInfo
  error: string | null
  fieldErrors: Readonly<Record<string, string>>
  busy: boolean
}>()

const emit = defineEmits<{
  submit: [quantity: string]
  close: []
}>()

const quantity = ref(String(props.suggested))
/** withoutSupplier is true once the catalog said the item has no main supplier. */
const withoutSupplier = computed(() => props.info.known && props.info.supplierName === null)
const hint = computed(() => (props.info.supplierName === null ? null : restockHint(props.info.supplierName)))
</script>

<template>
  <BaseDialog
    title="Repor estoque"
    variant="drawer"
    @close="emit('close')"
  >
    <form
      class="form"
      novalidate
      @submit.prevent="emit('submit', quantity)"
    >
      <SheetAlert
        :error="error"
        :conflict="false"
      />
      <p class="subject">
        <strong>{{ stockName(item) }}</strong>
      </p>
      <p
        v-if="withoutSupplier"
        class="warning"
      >
        {{ noMainSupplierMessage }}
      </p>
      <BaseInput
        v-model="quantity"
        label="Quantidade"
        :hint="hint"
        inputmode="numeric"
        :error="fieldErrors.quantity ?? null"
      />
      <div class="buttons enc-sheet-actions">
        <BaseButton
          variant="primary"
          type="submit"
          :disabled="busy || info.loading || withoutSupplier"
        >
          Adicionar a Compras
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
.warning {
  color: var(--enc-status-alert-text);
  font-weight: 600;
}
.buttons {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}
</style>
