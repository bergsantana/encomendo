<script setup lang="ts">
/**
 * KitCard is one kit of "Kits prontos": photo, name, price, how many items,
 * the days it takes and, when the kit costs less than its items, the saving.
 * It shows the kit's days as one number: the store's assembly days and safety
 * margin are never split out for a client (ADR 0027). `variant` only arranges
 * it: 'tile' (the default) puts the photo on top; 'row' (Esportiva) does the
 * same until a phone-wide `store` container, where the photo shrinks to a
 * 72 px thumbnail beside the text, or is left out when the kit has none.
 */
import type { StoreKit, StoreWords } from '@encomendo/api'
import { BaseButton } from '@encomendo/ui'
import { computed } from 'vue'

import { countWords, formatDays, formatMoney, safeUrl } from '../format'

const props = withDefaults(
  defineProps<{
    kit: StoreKit
    words: StoreWords
    variant?: 'tile' | 'row'
  }>(),
  { variant: 'tile' },
)

defineEmits<{ open: [kitId: string] }>()

const photo = computed(() => safeUrl(props.kit.photos[0]?.url))
const itemCount = computed(() => props.kit.items.reduce((sum, item) => sum + item.quantity, 0))
</script>

<template>
  <article
    class="kit-card"
    :class="`kit-card--${variant}`"
  >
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
  color: var(--enc-ink);
  font-weight: 600;
}
.kit-card__body :deep(.enc-button) {
  margin-top: 8px;
}
@container store (max-width: 640px) {
  .kit-card--row {
    display: grid;
    grid-template-columns: 72px 1fr;
    gap: 12px;
    padding: 12px;
  }
  .kit-card--row:not(:has(.kit-card__photo)) {
    grid-template-columns: 1fr;
  }
  .kit-card--row .kit-card__photo {
    width: 72px;
    height: 72px;
    aspect-ratio: auto;
    border-radius: var(--enc-radius-card);
  }
  .kit-card--row .kit-card__body {
    padding: 0;
  }
  .kit-card--row .kit-card__price {
    font-size: 18px;
  }
}
</style>
