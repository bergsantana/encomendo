<script setup lang="ts">
/**
 * AdsTabs are the two tabs of Anúncios: "Anúncios" and "Campanhas de WhatsApp"
 * (ADR 0043, phase 5). They are links between two screens, so each tab is a
 * route and the current one is marked with `aria-current`. They scroll
 * sideways on a phone instead of wrapping. Drawn only while WhatsApp campaigns
 * are on, so a store without them sees one Anúncios screen as before.
 */
import { RouterLink } from 'vue-router'

defineProps<{ current: 'ads' | 'campaigns' }>()
</script>

<template>
  <nav
    class="tabs"
    aria-label="Seções de Anúncios"
  >
    <RouterLink
      :to="{ name: 'ads' }"
      class="tab"
      :aria-current="current === 'ads' ? 'page' : undefined"
    >
      Anúncios
    </RouterLink>
    <RouterLink
      :to="{ name: 'campaigns' }"
      class="tab"
      :aria-current="current === 'campaigns' ? 'page' : undefined"
    >
      Campanhas de WhatsApp
    </RouterLink>
  </nav>
</template>

<style scoped>
.tabs {
  display: flex;
  gap: var(--enc-space-1);
  align-self: stretch;
  overflow-x: auto;
  border-bottom: 1px solid var(--enc-hairline);
}
.tab {
  display: inline-flex;
  align-items: center;
  min-height: var(--enc-control-height);
  padding: 0 var(--enc-space-3);
  border-bottom: 3px solid transparent;
  color: var(--enc-ink);
  font-weight: 600;
  text-decoration: none;
  white-space: nowrap;
}
.tab:hover {
  background: var(--enc-hover);
}
.tab[aria-current='page'] {
  border-bottom-color: var(--enc-ink);
}
</style>
