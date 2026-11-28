<script setup lang="ts">
/**
 * BackLink is the way out of an inner screen: a plain link of at least 48 px,
 * so a thumb finds it. It goes where the parent says, never "back" in the
 * browser's history, which may lead off the store.
 */
import type { RouteLocationRaw } from 'vue-router'

defineProps<{ to: RouteLocationRaw }>()
</script>

<template>
  <RouterLink
    class="back"
    :to="to"
  >
    Voltar
  </RouterLink>
</template>

<style scoped>
.back {
  display: inline-flex;
  align-items: center;
  min-height: var(--enc-control-height);
  color: var(--enc-ink);
  font-weight: 600;
}
</style>
