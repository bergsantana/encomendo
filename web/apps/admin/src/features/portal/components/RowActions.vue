<script setup lang="ts">
/**
 * RowActions are the "Subir", "Descer" and "Remover" of one row of an ordered
 * list (header links, strip items). Each button's name says which row, so a
 * list of three is not three identical "Remover". The first row cannot go up
 * and the last cannot go down. `movable` false leaves only "Remover", for a
 * list with no order (social networks). The `data-row-action` attributes are
 * what `useListRows` looks for to keep the focus on the row that moved.
 */
import { BaseButton, IconArrowDown, IconArrowUp, IconX } from '@encomendo/ui'

withDefaults(
  defineProps<{
    /** noun is what the list holds, in the singular ("link", "item", "rede"). */
    noun: string
    /** index is the row's place, from 0. */
    index: number
    count: number
    movable?: boolean
  }>(),
  { movable: true },
)

const emit = defineEmits<{
  up: []
  down: []
  remove: []
}>()
</script>

<template>
  <div class="row-actions">
    <template v-if="movable">
      <BaseButton
        data-row-action="up"
        :disabled="index === 0"
        :aria-label="`Subir ${noun} ${index + 1}`"
        @click="emit('up')"
      >
        <IconArrowUp
          :size="16"
          aria-hidden="true"
        />
        Subir
      </BaseButton>
      <BaseButton
        data-row-action="down"
        :disabled="index === count - 1"
        :aria-label="`Descer ${noun} ${index + 1}`"
        @click="emit('down')"
      >
        <IconArrowDown
          :size="16"
          aria-hidden="true"
        />
        Descer
      </BaseButton>
    </template>
    <BaseButton
      data-row-action="remove"
      :aria-label="`Remover ${noun} ${index + 1}`"
      @click="emit('remove')"
    >
      <IconX
        :size="16"
        aria-hidden="true"
      />
      Remover
    </BaseButton>
  </div>
</template>

<style scoped>
.row-actions {
  display: flex;
  flex-wrap: wrap;
  gap: var(--enc-space-2);
}

@media (max-width: 640px) {
  .row-actions > * {
    flex: 1 1 auto;
  }
}
</style>
