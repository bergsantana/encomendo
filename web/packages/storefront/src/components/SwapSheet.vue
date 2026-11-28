<script setup lang="ts">
/**
 * SwapSheet is "Trocar {peça}": the alternatives of one kit item with the
 * difference to the kit's price and, when it changes the date, the days. A
 * kit that loses its discount on a swap says so before the client confirms.
 * The prices are the server's (`kitPrice` of each alternative); the sheet
 * only subtracts whole cents to show the difference.
 */
import type { StoreKit, StoreKitItem, StoreWords } from '@encomendo/api'
import { BaseButton, BaseDialog } from '@encomendo/ui'
import { computed } from 'vue'

import { formatDays, formatMoney, formatSignedDifference } from '../format'

const props = defineProps<{
  kit: StoreKit
  /** item is the kit item being swapped. */
  item: StoreKitItem
  words: StoreWords
  /** current is the item used now instead of the original, or null for the original. */
  current: string | null
}>()

const emit = defineEmits<{
  use: [withItemId: string]
  original: []
  close: []
}>()

const losesDiscount = computed(() => props.kit.swapDiscount === 'lose' && props.kit.discount.cents > 0)
</script>

<template>
  <BaseDialog
    :title="`Trocar ${words.item}`"
    @close="emit('close')"
  >
    <p class="swap__original">
      {{ item.quantity }}× {{ item.name }}
    </p>
    <ul class="swap__list">
      <li
        v-for="alternative in item.alternatives"
        :key="alternative.itemId"
        class="swap__alternative"
      >
        <p class="swap__name">
          {{ alternative.name }}
        </p>
        <p class="swap__difference enc-number">
          {{ formatSignedDifference(kit.price, alternative.kitPrice) }}
        </p>
        <p
          v-if="alternative.kitTotalDays !== kit.totalDays"
          class="swap__days"
        >
          Pronto em até {{ formatDays(alternative.kitTotalDays) }}
        </p>
        <p
          v-if="losesDiscount"
          class="swap__notice"
        >
          Com esta troca o kit passa a custar a soma das {{ words.items.toLocaleLowerCase('pt-BR') }}: {{ formatMoney(alternative.kitPrice) }}.
        </p>
        <BaseButton
          variant="primary"
          :disabled="current === alternative.itemId"
          :aria-label="`Usar esta (${alternative.name})`"
          @click="emit('use', alternative.itemId)"
        >
          Usar esta
        </BaseButton>
      </li>
    </ul>
    <div class="swap__actions enc-sheet-actions">
      <BaseButton
        v-if="current !== null"
        @click="emit('original')"
      >
        Voltar ao original
      </BaseButton>
      <BaseButton @click="emit('close')">
        Fechar
      </BaseButton>
    </div>
  </BaseDialog>
</template>

<style scoped>
.swap__original {
  margin: 0 0 12px;
  color: var(--enc-ink-secondary);
}
.swap__list {
  display: grid;
  gap: 12px;
  margin: 0 0 16px;
  padding: 0;
  list-style: none;
}
.swap__alternative {
  display: grid;
  gap: 4px;
  padding: 12px;
  border: 1px solid var(--enc-hairline);
  border-radius: var(--enc-radius-card);
}
.swap__alternative p {
  margin: 0;
}
.swap__name {
  font-weight: 600;
  overflow-wrap: anywhere;
}
.swap__days {
  color: var(--enc-ink-secondary);
}
.swap__notice {
  color: var(--enc-status-waiting-text);
}
.swap__actions {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}
</style>
