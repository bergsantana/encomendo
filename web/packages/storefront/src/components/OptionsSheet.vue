<script setup lang="ts">
/**
 * OptionsSheet opens when a loose item has client options ("Cor da costura"):
 * the options as required choices and "Adicionar". It does not emit `add`
 * while a required option has no choice; it shows "Escolha {opção}." instead.
 */
import type { StoreItem } from '@encomendo/api'
import { BaseButton, BaseDialog } from '@encomendo/ui'
import { ref } from 'vue'

import { missingOptions, type OptionPick } from '../options'
import OptionChoices from './OptionChoices.vue'

const props = defineProps<{
  item: StoreItem
  picks: OptionPick[]
}>()

const emit = defineEmits<{
  choose: [pick: OptionPick]
  add: []
  close: []
}>()

const attempted = ref(false)

function add(): void {
  attempted.value = true
  if (missingOptions(props.item.id, props.item.options, props.picks).length === 0) emit('add')
}
</script>

<template>
  <BaseDialog
    :title="item.name"
    @close="emit('close')"
  >
    <OptionChoices
      :item-id="item.id"
      :options="item.options"
      :picks="picks"
      :show-missing="attempted"
      @choose="emit('choose', $event)"
    />
    <div class="options__actions enc-sheet-actions">
      <BaseButton
        variant="primary"
        @click="add"
      >
        Adicionar
      </BaseButton>
      <BaseButton @click="emit('close')">
        Cancelar
      </BaseButton>
    </div>
  </BaseDialog>
</template>

<style scoped>
.options__actions {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  margin-top: 16px;
}
</style>
