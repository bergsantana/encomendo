<script setup lang="ts">
/**
 * StoreMark is a store's logo with its name beside it, or its initials when
 * it has no logo or the photo does not load (on `conta` the content security
 * policy may refuse another host's photo). The name is shown as text only.
 */
import { initials } from '@encomendo/storefront'
import { computed, ref } from 'vue'

const props = defineProps<{
  name: string
  logoUrl?: string
}>()

const broken = ref(false)
const showLogo = computed(() => props.logoUrl !== undefined && !broken.value)
</script>

<template>
  <span class="mark">
    <img
      v-if="showLogo"
      class="mark__logo"
      :src="logoUrl"
      alt=""
      @error="broken = true"
    >
    <span
      v-else
      class="mark__initials"
      aria-hidden="true"
    >{{ initials(name) }}</span>
    <span class="mark__name">{{ name }}</span>
  </span>
</template>

<style scoped>
.mark {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
}
.mark__logo,
.mark__initials {
  flex: none;
  width: 32px;
  height: 32px;
  border-radius: var(--enc-radius-card);
}
.mark__logo {
  object-fit: cover;
}
.mark__initials {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  background: var(--enc-ink);
  color: var(--enc-surface);
  font-size: 13px;
  font-weight: 700;
}
.mark__name {
  overflow-wrap: anywhere;
  font-weight: 600;
}
</style>
