<script setup lang="ts">
/**
 * SheetAlert is the refusal a sheet of Estoque shows above its fields. When
 * the refusal is a conflict (someone saved first) it offers "Recarregar",
 * which reads the list again and closes the sheet.
 */
import { BaseButton } from '@encomendo/ui'

defineProps<{
  error: string | null
  conflict: boolean
}>()

const emit = defineEmits<{ reload: [] }>()
</script>

<template>
  <div
    v-if="error"
    class="alert"
  >
    <p role="alert">
      {{ error }}
    </p>
    <BaseButton
      v-if="conflict"
      @click="emit('reload')"
    >
      Recarregar
    </BaseButton>
  </div>
</template>

<style scoped>
.alert {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px 12px;
}
p {
  margin: 0;
  color: var(--enc-status-alert-text);
  font-weight: 600;
}
</style>
