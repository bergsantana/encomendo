<script setup lang="ts">
/**
 * OptionChoices lists the client options of one item ("Cor da costura") as
 * radio groups, each choice with "+ R$ {extra}" and "+ {n} dias" when it adds
 * them. A required option with no choice shows "Escolha {opção}." once the
 * parent asks for it with `showMissing`. Used by the kit detail and by the
 * options sheet of a loose item.
 */
import type { StoreOption } from '@encomendo/api'
import { useId } from 'vue'

import { formatDays, formatMoney } from '../format'
import { missingOptions, type OptionPick } from '../options'

const props = defineProps<{
  itemId: string
  options: StoreOption[]
  picks: OptionPick[]
  showMissing?: boolean
}>()

defineEmits<{ choose: [pick: OptionPick] }>()

const group = useId()

function chosen(optionId: string): string | undefined {
  return props.picks.find((pick) => pick.itemId === props.itemId && pick.optionId === optionId)?.choiceId
}

function isMissing(optionId: string): boolean {
  return missingOptions(props.itemId, props.options, props.picks).some((option) => option.id === optionId)
}
</script>

<template>
  <div class="choices">
    <fieldset
      v-for="option in options"
      :key="option.id"
      class="choices__option"
    >
      <legend class="choices__legend">
        {{ option.name }}
      </legend>
      <label
        v-for="choice in option.choices"
        :key="choice.id"
        class="enc-check choices__choice"
      >
        <input
          type="radio"
          :name="`${group}-${option.id}`"
          :value="choice.id"
          :checked="chosen(option.id) === choice.id"
          @change="$emit('choose', { itemId, optionId: option.id, choiceId: choice.id })"
        >
        <span>
          {{ choice.label }}
          <span
            v-if="choice.extraPrice.cents > 0"
            class="choices__extra enc-number"
          >+ {{ formatMoney(choice.extraPrice) }}</span>
          <span
            v-if="choice.extraDays > 0"
            class="choices__extra"
          >+ {{ formatDays(choice.extraDays) }}</span>
        </span>
      </label>
      <p
        v-if="showMissing && isMissing(option.id)"
        class="choices__error"
        role="alert"
      >
        Escolha {{ option.name }}.
      </p>
    </fieldset>
  </div>
</template>

<style scoped>
.choices {
  display: grid;
  gap: 12px;
}
.choices__option {
  margin: 0;
  padding: 8px 12px;
  border: 1px solid var(--enc-hairline);
  border-radius: var(--enc-radius-card);
}
.choices__legend {
  padding: 0 4px;
  font-weight: 600;
}
.choices__choice {
  min-height: var(--enc-control-height, 48px);
}
.choices__choice input {
  width: 24px;
  height: 24px;
}
.choices__extra {
  margin-left: 8px;
  color: var(--enc-ink-secondary);
}
.choices__error {
  margin: 4px 0 0;
  color: var(--enc-status-alert-text);
  font-weight: 600;
}
</style>
