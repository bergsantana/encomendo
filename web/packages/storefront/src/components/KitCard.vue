<script setup lang="ts">
/**
 * KitCard is one kit of "Kits prontos": photo, name, price, how many items,
 * the days it takes and, when the kit costs less than its items, the saving.
 * It shows the kit's days as one number: the store's assembly days and safety
 * margin are never split out for a client (ADR 0027).
 */
import type { StoreKit, StoreWords } from '@encomendo/api'
import { BaseButton } from '@encomendo/ui'
import { computed } from 'vue'

import { countWords, formatDays, formatMoney, safeUrl } from '../format'

const props = defineProps<{
  kit: StoreKit
  words: StoreWords
}>()

defineEmits<{ open: [kitId: string] }>()

const photo = computed(() => safeUrl(props.kit.photos[0]?.url))
const itemCount = computed(() => props.kit.items.reduce((sum, item) => sum + item.quantity, 0))
</script>

<template>
  <article class="kit-card">
    <img
      v-if="photo"
      class="kit-card__photo"
      :src="photo"
      alt=""
    >
    <div class="kit-card__body">
      <h3 class="kit-card__name">
        {{ kit.name }}
      </h3>
      <p class="kit-card__price enc-number">
        {{ formatMoney(kit.price) }}
      </p>
      <p class="kit-card__meta">
        {{ countWords(itemCount, words) }}
      </p>
      <p class="kit-card__meta">
        Pronto em até {{ formatDays(kit.totalDays) }}
      </p>
      <p
        v-if="kit.discount.cents > 0"
        class="kit-card__saving"
      >
        Economize {{ formatMoney(kit.discount) }}
      </p>
      <BaseButton
        variant="primary"
        :aria-label="`Ver kit ${kit.name}`"
        @click="$emit('open', kit.id)"
      >
        Ver kit
      </BaseButton>
    </div>
  </article>
</template>

<style scoped>
.kit-card {
  overflow: hidden;
  border: 1px solid var(--enc-hairline);
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
}
.kit-card__photo {
  display: block;
  width: 100%;
  aspect-ratio: 4 / 3;
  object-fit: cover;
}
.kit-card__body {
  display: grid;
  gap: 4px;
  padding: 12px 16px 16px;
}
.kit-card__name {
  margin: 0;
  font-size: 18px;
  overflow-wrap: anywhere;
}
.kit-card__price {
  margin: 0;
  font-size: 20px;
}
.kit-card__meta,
.kit-card__saving {
  margin: 0;
}
.kit-card__meta {
  color: var(--enc-ink-secondary);
}
.kit-card__saving {
  color: var(--enc-status-ready-text);
  font-weight: 600;
}
.kit-card__body :deep(.enc-button) {
  margin-top: 8px;
}
</style>
